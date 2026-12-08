package application

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"sync"
	"time"

	"taskmaster/internal/processes/domain"
)

type Service struct {
	runner     domain.ProcessRunner
	repository domain.ProgramRepository
	logger     Logger
	configPath string

	// opMu serialises control operations (start, stop, restart, reload)
	// for their whole duration, so that e.g. a reload from the shell, a
	// SIGHUP reload and a start never interleave halfway through. It is
	// always taken before mu, and never by the supervisor goroutines, so
	// waiting for an instance to stop while holding it is safe. GetStatus
	// only takes mu and stays responsive during long operations.
	opMu     sync.Mutex
	shutdown bool // set by Shutdown under opMu; no operation runs after it

	mu        sync.Mutex
	programs  map[string]domain.Program
	instances map[string]*domain.ProcessInstance

	wg      sync.WaitGroup
	cancels map[string]context.CancelFunc
	done    map[string]chan struct{}
	ctx     context.Context
	cancel  context.CancelFunc

	subscribers   map[int]chan Event
	subscriberSeq int
}

func NewService(
	runner domain.ProcessRunner,
	repository domain.ProgramRepository,
	logger Logger,
	configPath string,
) *Service {
	ctx, cancel := context.WithCancel(context.Background())
	return &Service{
		runner:      runner,
		repository:  repository,
		logger:      logger,
		configPath:  configPath,
		programs:    make(map[string]domain.Program),
		instances:   make(map[string]*domain.ProcessInstance),
		cancels:     make(map[string]context.CancelFunc),
		done:        make(map[string]chan struct{}),
		ctx:         ctx,
		cancel:      cancel,
		subscribers: make(map[int]chan Event),
	}
}

func (s *Service) StartProgram(ctx context.Context, name string) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	return s.startProgram(name)
}

// startProgram launches every instance of name that is not already
// supervised. The caller must hold opMu.
func (s *Service) startProgram(name string) error {
	if s.shutdown {
		return domain.ErrShuttingDown
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	program, exists := s.programs[name]
	if !exists {
		return domain.ErrProgramNotFound
	}

	launched := 0
	for i := 0; i < program.NumProcs; i++ {
		instanceName := instanceNameFor(name, i)
		if _, running := s.cancels[instanceName]; running {
			continue
		}
		launched++

		s.instances[instanceName] = &domain.ProcessInstance{
			ProgramName:  name,
			InstanceName: instanceName,
			State:        domain.ProcessStarting,
		}

		instCtx, cancel := context.WithCancel(s.ctx)
		doneCh := make(chan struct{})
		s.cancels[instanceName] = cancel
		s.done[instanceName] = doneCh

		s.wg.Add(1)
		go s.runInstance(instCtx, cancel, doneCh, program, instanceName)
	}
	if launched == 0 {
		return domain.ErrProgramAlreadyRunning
	}
	s.logger.Info("%s: start requested (%d instance(s))", name, launched)
	return nil
}

func instanceNameFor(program string, i int) string {
	return fmt.Sprintf("%s-%d", program, i)
}

func (s *Service) StopProgram(ctx context.Context, name string) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	return s.stopProgram(ctx, name)
}

// stopProgram cancels every running instance of name and waits for each
// to exit (or ctx to end). It does not hold mu while waiting. The caller
// must hold opMu.
func (s *Service) stopProgram(ctx context.Context, name string) error {
	doneChs, err := s.cancelInstances(name)
	if err != nil {
		return err
	}
	if len(doneChs) == 0 {
		return domain.ErrProgramNotRunning
	}
	s.logger.Info("%s: stop requested", name)

	for _, doneCh := range doneChs {
		select {
		case <-doneCh:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}

func (s *Service) cancelInstances(name string) ([]chan struct{}, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.programs[name]; !exists {
		return nil, domain.ErrProgramNotFound
	}

	var doneChs []chan struct{}
	for instanceName, inst := range s.instances {
		if inst.ProgramName != name {
			continue
		}
		if cancel, ok := s.cancels[instanceName]; ok {
			cancel()
		}
		if doneCh, ok := s.done[instanceName]; ok {
			doneChs = append(doneChs, doneCh)
		}
	}
	return doneChs, nil
}

// RestartProgram stops the program's instances, waits for them to fully
// exit (via StopProgram), and starts fresh ones in their place.
func (s *Service) RestartProgram(ctx context.Context, name string) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()

	if err := s.stopProgram(ctx, name); err != nil && !errors.Is(err, domain.ErrProgramNotRunning) {
		return err
	}
	return s.startProgram(name)
}

// runInstance owns one supervised process slot for the lifetime of the
// service (or until ctx is cancelled): run one attempt via spawnAndWait,
// decide whether to restart per the program's policy, and repeat.
func (s *Service) runInstance(
	ctx context.Context,
	cancel context.CancelFunc,
	doneCh chan struct{},
	program domain.Program,
	instanceName string,
) {

	// doneCh is closed only after the bookkeeping is gone, so whoever waits
	// on it (StopProgram, RestartProgram) sees the slot as free right away.
	defer func() {
		cancel()
		s.mu.Lock()
		delete(s.cancels, instanceName)
		delete(s.done, instanceName)
		s.mu.Unlock()
		close(doneCh)
		s.wg.Done()
	}()

	retries := 0
	for {
		exit, stopped, started, reachedRunning := s.spawnAndWait(ctx, program, instanceName)
		if !started || stopped {
			return
		}
		if reachedRunning {
			retries = 0
		}

		if domain.IsExpectedExitCode(program, exit.ExitCode) {
			s.logger.Info("%s: exited (expected) code=%d", instanceName, exit.ExitCode)
		} else {
			s.logger.Error("%s: died unexpectedly code=%d signal=%s", instanceName, exit.ExitCode, exit.Signal)
		}

		if !domain.ShouldRestart(program, exit) {
			state := domain.ProcessExited
			if !domain.IsExpectedExitCode(program, exit.ExitCode) {
				state = domain.ProcessFatal
			}
			s.updateInstance(instanceName, state, 0, exit.ExitCode)
			return
		}

		retries++
		if retries > program.StartRetries {
			s.logger.Error("%s: exceeded startretries (%d), giving up", instanceName, program.StartRetries)
			s.updateInstance(instanceName, domain.ProcessFatal, 0, exit.ExitCode)
			return
		}

		s.updateInstance(instanceName, domain.ProcessBackoff, 0, exit.ExitCode)
		s.logger.Info("%s: restarting (attempt %d/%d)", instanceName, retries, program.StartRetries)

		if !s.waitBackoff(ctx, retries) {
			s.updateInstance(instanceName, domain.ProcessStopped, 0, 0)
			return
		}
	}
}

// spawnAndWait runs a single attempt at the instance: start the process,
// confirm it's alive past StartTime (marking it Running), then wait for it
// to exit. If ctx is cancelled at any point, it stops the process and marks
// the instance Stopped.
//
// started is false only if runner.Start itself failed (instance already
// marked Fatal). stopped is true if ctx was cancelled (instance already
// marked Stopped). reachedRunning is true when the process survived StartTime.
// exit is only meaningful when started && !stopped.
func (s *Service) spawnAndWait(
	ctx context.Context,
	program domain.Program,
	instanceName string,
) (exit domain.ProcessExit, stopped bool, started bool, reachedRunning bool) {

	process, err := s.runner.Start(program, instanceName)
	if err != nil {
		s.logger.Error("%s: failed to start: %v", instanceName, err)
		s.updateInstance(instanceName, domain.ProcessFatal, 0, 0)
		return domain.ProcessExit{}, false, false, false
	}

	s.updateInstance(instanceName, domain.ProcessStarting, process.PID, 0)
	s.logger.Info("%s: started, pid=%d", instanceName, process.PID)

	exitCh := make(chan domain.ProcessExit, 1)
	go func() { exitCh <- s.runner.Wait(process) }()

	startTimer := time.NewTimer(time.Duration(program.StartTime) * time.Second)
	defer startTimer.Stop()

	select {
	case exit = <-exitCh:
		return exit, false, true, false
	case <-startTimer.C:
		s.updateInstance(instanceName, domain.ProcessRunning, process.PID, 0)
		reachedRunning = true
	case <-ctx.Done():
		s.stopProcess(instanceName, process, program, exitCh)
		s.updateInstance(instanceName, domain.ProcessStopped, 0, 0)
		s.logger.Info("%s: stopped", instanceName)
		return domain.ProcessExit{}, true, true, false
	}

	select {
	case exit = <-exitCh:
		return exit, false, true, reachedRunning
	case <-ctx.Done():
		s.stopProcess(instanceName, process, program, exitCh)
		s.updateInstance(instanceName, domain.ProcessStopped, 0, 0)
		s.logger.Info("%s: stopped", instanceName)
		return domain.ProcessExit{}, true, true, reachedRunning
	}
}

// waitBackoff pauses before the next restart attempt, growing 1s per retry
// up to a 10s cap. It returns false if ctx is cancelled during the wait
// (caller stopped the instance mid-backoff), true if the wait completed.
func (s *Service) waitBackoff(ctx context.Context, retries int) bool {
	backoff := min(time.Duration(retries)*time.Second, 10*time.Second)

	timer := time.NewTimer(backoff)
	defer timer.Stop()

	select {
	case <-timer.C:
		return true
	case <-ctx.Done():
		return false
	}
}

// stopProcess sends the program's configured stop signal and waits up to
// StopTime for the exit that's already in flight on exitCh (fed by the
// runner.Wait goroutine started in runInstance); it escalates to SIGKILL on
// timeout. It never calls runner.Wait itself, since a process can only be
// waited on once.
func (s *Service) stopProcess(
	instanceName string,
	process domain.RuntimeProcess,
	program domain.Program,
	exitCh <-chan domain.ProcessExit,
) {

	if err := s.runner.Signal(process, program.StopSignal); err != nil {
		s.logger.Error("%s: failed to send stop signal: %v", instanceName, err)
	}

	timer := time.NewTimer(time.Duration(program.StopTime) * time.Second)
	defer timer.Stop()

	select {
	case <-exitCh:
	case <-timer.C:
		s.logger.Info("%s: did not stop within stoptime, killing", instanceName)
		if err := s.runner.Signal(process, "KILL"); err != nil {
			s.logger.Error("%s: failed to kill: %v", instanceName, err)
		}
		<-exitCh
	}
}

// updateInstance records a state transition for instanceName under s.mu.
// pid == 0 means "process no longer running"; non-terminal states (Starting,
// Running) pass exitCode 0, which is ignored.
func (s *Service) updateInstance(instanceName string, state domain.ProcessState, pid, exitCode int) {
	s.mu.Lock()
	defer s.mu.Unlock()

	inst, ok := s.instances[instanceName]
	if !ok {
		return
	}

	inst.State = state
	switch state {
	case domain.ProcessStarting:
		inst.PID = pid
		inst.StartedAt = time.Now()
	case domain.ProcessRunning:
		inst.PID = pid
		inst.Retries = 0 // successfully started: the retry budget is renewed
	case domain.ProcessStopped, domain.ProcessExited, domain.ProcessFatal, domain.ProcessBackoff:
		inst.PID = 0
		inst.ExitCode = exitCode
		inst.StoppedAt = time.Now()
		if state == domain.ProcessBackoff {
			inst.Retries++
		}
	}
}

// ReloadConfig reads the config file and reconciles it with the running
// state: programs that were removed or whose spec changed are stopped (and
// their instances forgotten), changed and new programs are registered, and
// those with AutoStart are started. Unchanged programs are left untouched.
func (s *Service) ReloadConfig(ctx context.Context) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if s.shutdown {
		return domain.ErrShuttingDown
	}

	loaded, err := s.repository.Load(s.configPath)
	if err != nil {
		return err
	}

	next := make(map[string]domain.Program, len(loaded))
	for _, p := range loaded {
		next[p.Name] = p
	}

	s.mu.Lock()
	var toStop, toStart []string
	for name, old := range s.programs {
		if p, ok := next[name]; !ok || !reflect.DeepEqual(old, p) {
			toStop = append(toStop, name)
		}
	}
	for name, p := range next {
		if old, ok := s.programs[name]; (!ok || !reflect.DeepEqual(old, p)) && p.AutoStart {
			toStart = append(toStart, name)
		}
	}
	s.mu.Unlock()

	for _, name := range toStop {
		s.logger.Info("%s: stopping (removed or changed in config)", name)
		if err := s.stopProgram(ctx, name); err != nil && !errors.Is(err, domain.ErrProgramNotRunning) {
			return fmt.Errorf("stopping %s: %w", name, err)
		}
		s.forgetInstances(name)
	}

	s.mu.Lock()
	s.programs = next
	s.mu.Unlock()
	s.logger.Info("config loaded from %s (%d program(s))", s.configPath, len(next))

	sort.Strings(toStart)
	for _, name := range toStart {
		s.logger.Info("%s: starting (autostart)", name)
		if err := s.startProgram(name); err != nil {
			return fmt.Errorf("starting %s: %w", name, err)
		}
	}
	return nil
}

// forgetInstances drops the status records of every instance of name. It
// must only be called once those instances have fully stopped.
func (s *Service) forgetInstances(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for instanceName, inst := range s.instances {
		if inst.ProgramName == name {
			delete(s.instances, instanceName)
		}
	}
}

func (s *Service) GetStatus(ctx context.Context) ([]ProgramStatus, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var statuses []ProgramStatus
	for name, program := range s.programs {
		for i := 0; i < program.NumProcs; i++ {
			instanceName := instanceNameFor(name, i)
			st := ProgramStatus{
				ProgramName:  name,
				InstanceName: instanceName,
				State:        string(domain.ProcessStopped),
			}
			if inst, ok := s.instances[instanceName]; ok {
				st.State = string(inst.State)
				st.PID = inst.PID
				st.ExitCode = inst.ExitCode
				st.StartedAt = inst.StartedAt
				st.Retries = inst.Retries
			}
			statuses = append(statuses, st)
		}
	}
	sort.Slice(statuses, func(i, j int) bool {
		return statuses[i].InstanceName < statuses[j].InstanceName
	})
	return statuses, nil
}

func (s *Service) Subscribe(ctx context.Context) (<-chan Event, func(), error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	ch := make(chan Event, 64)
	id := s.subscriberSeq
	s.subscriberSeq++
	s.subscribers[id] = ch

	var once sync.Once
	cancel := func() {
		once.Do(func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			delete(s.subscribers, id)
			close(ch)
		})
	}
	return ch, cancel, nil
}

func (s *Service) publish(event Event) {
	for _, ch := range s.subscribers {
		select {
		case ch <- event:
		default:
		}
	}
}

// Shutdown stops every instance and waits for them to exit. It waits for
// any control operation in progress, and every later one is refused.
func (s *Service) Shutdown() {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	s.shutdown = true
	s.cancel()
	s.wg.Wait()
}
