package application

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"taskmaster/internal/processes/domain"
)

// ---- fakes ----------------------------------------------------------------

// fakeProc is a process that runs until it is signalled.
type fakeProc struct {
	exit chan domain.ProcessExit
	once sync.Once
}

// fakeRunner tracks every live fake process by PID and counts launches per
// program, so tests can check that taskmaster never loses track of one.
type fakeRunner struct {
	mu       sync.Mutex
	nextPID  int
	alive    map[int]*fakeProc
	launches map[string]int
}

func newFakeRunner() *fakeRunner {
	return &fakeRunner{nextPID: 1000, alive: map[int]*fakeProc{}, launches: map[string]int{}}
}

func (r *fakeRunner) Start(spec domain.Program, _ string) (domain.RuntimeProcess, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.nextPID++
	p := &fakeProc{exit: make(chan domain.ProcessExit, 1)}
	r.alive[r.nextPID] = p
	r.launches[spec.Name]++
	return domain.RuntimeProcess{PID: r.nextPID, Handle: p}, nil
}

func (r *fakeRunner) Signal(process domain.RuntimeProcess, sig string) error {
	p := process.Handle.(*fakeProc)
	p.once.Do(func() { p.exit <- domain.ProcessExit{ExitCode: -1, Signal: sig} })
	return nil
}

func (r *fakeRunner) IsAlive(process domain.RuntimeProcess) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, ok := r.alive[process.PID]
	return ok
}

func (r *fakeRunner) Wait(process domain.RuntimeProcess) domain.ProcessExit {
	exit := <-process.Handle.(*fakeProc).exit
	r.mu.Lock()
	delete(r.alive, process.PID)
	r.mu.Unlock()
	return exit
}

func (r *fakeRunner) alivePIDs() map[int]bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	pids := make(map[int]bool, len(r.alive))
	for pid := range r.alive {
		pids[pid] = true
	}
	return pids
}

func (r *fakeRunner) launchCount(name string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.launches[name]
}

type fakeRepo struct {
	mu       sync.Mutex
	programs []domain.Program
}

func (f *fakeRepo) set(programs ...domain.Program) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.programs = programs
}

func (f *fakeRepo) Load(string) ([]domain.Program, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]domain.Program(nil), f.programs...), nil
}

type nopLogger struct{}

func (nopLogger) Info(string, ...any)  {}
func (nopLogger) Error(string, ...any) {}

func prog(name, cmd string, numprocs int) domain.Program {
	return domain.Program{
		Name:         name,
		Cmd:          cmd,
		NumProcs:     numprocs,
		AutoStart:    true,
		AutoRestart:  domain.AutoRestartUnexpected,
		ExitCodes:    []int{0},
		StartTime:    0,
		StartRetries: 3,
		StopSignal:   "TERM",
		StopTime:     1,
	}
}

func newTestService(t *testing.T, programs ...domain.Program) (*Service, *fakeRunner, *fakeRepo) {
	t.Helper()
	runner, repo := newFakeRunner(), &fakeRepo{}
	repo.set(programs...)
	s := NewService(runner, repo, nopLogger{}, "test.yaml")
	t.Cleanup(s.Shutdown)
	if err := s.ReloadConfig(context.Background()); err != nil {
		t.Fatalf("initial load: %v", err)
	}
	return s, runner, repo
}

// ---- helpers --------------------------------------------------------------

func statusByInstance(t *testing.T, s *Service) map[string]ProgramStatus {
	t.Helper()
	statuses, err := s.GetStatus(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	m := make(map[string]ProgramStatus, len(statuses))
	for _, st := range statuses {
		m[st.InstanceName] = st
	}
	return m
}

// waitSettled waits until every live process is accounted for by exactly
// one instance record with a matching PID, and no supervisor goroutine is
// still spawning. It fails the test if that never happens: a live process
// with no record is a process taskmaster has lost control of.
func waitSettled(t *testing.T, s *Service, r *fakeRunner) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	var problem string
	for time.Now().Before(deadline) {
		problem = checkAccounted(s, r)
		if problem == "" {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal(problem)
}

func checkAccounted(s *Service, r *fakeRunner) string {
	alive := r.alivePIDs()

	s.mu.Lock()
	defer s.mu.Unlock()

	tracked := map[int]string{}
	for name, inst := range s.instances {
		if inst.PID != 0 {
			tracked[inst.PID] = name
		}
	}
	for pid := range alive {
		if _, ok := tracked[pid]; !ok {
			return fmt.Sprintf("process pid %d is alive but no instance tracks it", pid)
		}
	}
	for pid, name := range tracked {
		if !alive[pid] {
			return fmt.Sprintf("%s reports pid %d, which is not alive", name, pid)
		}
		if _, ok := s.cancels[name]; !ok {
			return fmt.Sprintf("%s has a live pid but no supervisor", name)
		}
	}
	for name := range s.cancels {
		if inst, ok := s.instances[name]; !ok || inst.PID == 0 {
			return fmt.Sprintf("%s has a supervisor but no live pid yet", name)
		}
	}
	return ""
}

// ---- tests ----------------------------------------------------------------

func TestReloadAppliesOnlyChanges(t *testing.T) {
	s, runner, repo := newTestService(t,
		prog("same", "sleep 1", 2),
		prog("changed", "sleep 1", 1),
		prog("removed", "sleep 1", 1),
	)
	waitSettled(t, s, runner)
	before := statusByInstance(t, s)

	manual := prog("manual", "sleep 1", 1)
	manual.AutoStart = false
	repo.set(
		prog("same", "sleep 1", 2),
		prog("changed", "sleep 2", 1),
		prog("added", "sleep 1", 1),
		manual,
	)
	if err := s.ReloadConfig(context.Background()); err != nil {
		t.Fatal(err)
	}
	waitSettled(t, s, runner)
	after := statusByInstance(t, s)

	for _, name := range []string{"same-0", "same-1"} {
		if after[name].PID != before[name].PID {
			t.Errorf("%s was respawned by reload (pid %d -> %d) although unchanged",
				name, before[name].PID, after[name].PID)
		}
	}
	if after["changed-0"].PID == before["changed-0"].PID || after["changed-0"].PID == 0 {
		t.Errorf("changed-0 should run with a new pid, got %d (was %d)",
			after["changed-0"].PID, before["changed-0"].PID)
	}
	if _, ok := after["removed-0"]; ok {
		t.Error("removed-0 is still listed after being removed from the config")
	}
	if after["added-0"].PID == 0 {
		t.Error("added-0 (autostart) was not started")
	}
	if st, ok := after["manual-0"]; !ok || st.State != string(domain.ProcessStopped) {
		t.Errorf("manual-0 (autostart: false) should be listed as STOPPED, got %+v", st)
	}
}

func TestRestartRespawnsEveryInstance(t *testing.T) {
	s, runner, _ := newTestService(t, prog("web", "sleep 1", 3))
	waitSettled(t, s, runner)

	for i := 0; i < 50; i++ {
		if err := s.RestartProgram(context.Background(), "web"); err != nil {
			t.Fatalf("restart %d: %v", i, err)
		}
	}
	waitSettled(t, s, runner)

	if got := len(runner.alivePIDs()); got != 3 {
		t.Fatalf("want 3 live processes after restarts, got %d", got)
	}
	if got, want := runner.launchCount("web"), 3*51; got != want {
		t.Errorf("want %d launches (3 initial + 3 per restart), got %d", want, got)
	}
}

func TestStartStopErrors(t *testing.T) {
	s, runner, _ := newTestService(t, prog("web", "sleep 1", 1))
	waitSettled(t, s, runner)
	ctx := context.Background()

	if err := s.StartProgram(ctx, "web"); !errors.Is(err, domain.ErrProgramAlreadyRunning) {
		t.Errorf("start on running program: want ErrProgramAlreadyRunning, got %v", err)
	}
	if err := s.StopProgram(ctx, "web"); err != nil {
		t.Fatalf("stop: %v", err)
	}
	if err := s.StopProgram(ctx, "web"); !errors.Is(err, domain.ErrProgramNotRunning) {
		t.Errorf("stop on stopped program: want ErrProgramNotRunning, got %v", err)
	}
	if err := s.StartProgram(ctx, "nope"); !errors.Is(err, domain.ErrProgramNotFound) {
		t.Errorf("start unknown program: want ErrProgramNotFound, got %v", err)
	}
	if len(runner.alivePIDs()) != 0 {
		t.Error("process still alive after stop")
	}
}

// TestConcurrentControlNeverLosesProcesses hammers reload (as if from the
// shell and from SIGHUP at once), start, stop and restart in parallel while
// the config keeps changing. Whatever the interleaving, every live process
// must still be tracked by an instance record afterwards.
func TestConcurrentControlNeverLosesProcesses(t *testing.T) {
	v1 := []domain.Program{prog("a", "sleep 1", 2), prog("b", "sleep 1", 2)}
	v2 := []domain.Program{prog("a", "sleep 1", 2), prog("b", "sleep 2", 2)}
	s, runner, repo := newTestService(t, v1...)
	ctx := context.Background()

	var wg sync.WaitGroup
	run := func(n int, f func(i int)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < n; i++ {
				f(i)
			}
		}()
	}

	run(300, func(i int) {
		if i%2 == 0 {
			repo.set(v2...)
		} else {
			repo.set(v1...)
		}
		_ = s.ReloadConfig(ctx)
	})
	run(300, func(int) { _ = s.ReloadConfig(ctx) })
	run(300, func(int) { _ = s.StartProgram(ctx, "b") })
	run(300, func(int) { _ = s.RestartProgram(ctx, "b") })
	run(300, func(int) { _ = s.StopProgram(ctx, "a"); _ = s.StartProgram(ctx, "a") })
	run(300, func(int) { _, _ = s.GetStatus(ctx) })
	wg.Wait()

	waitSettled(t, s, runner)

	s.Shutdown()
	if alive := runner.alivePIDs(); len(alive) != 0 {
		t.Errorf("%d process(es) still alive after Shutdown", len(alive))
	}
}

// TestRetriesResetOnceRunning kills a running instance more times than
// startretries allows: since it reaches RUNNING each time, it must keep
// being restarted and status must not accumulate retries.
func TestRetriesResetOnceRunning(t *testing.T) {
	s, runner, _ := newTestService(t, prog("web", "sleep 1", 1))

	var lastPID int
	for kill := 0; kill < 5; kill++ {
		var st ProgramStatus
		deadline := time.Now().Add(3 * time.Second)
		for {
			st = statusByInstance(t, s)["web-0"]
			if st.State == string(domain.ProcessRunning) && st.PID != lastPID {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("kill %d: web-0 did not come back RUNNING, got %+v", kill, st)
			}
			time.Sleep(10 * time.Millisecond)
		}
		if st.Retries != 0 {
			t.Fatalf("kill %d: RUNNING instance reports %d retries, want 0", kill, st.Retries)
		}
		lastPID = st.PID

		runner.mu.Lock()
		p := runner.alive[st.PID]
		runner.mu.Unlock()
		_ = runner.Signal(domain.RuntimeProcess{PID: st.PID, Handle: p}, "KILL")
	}
}
