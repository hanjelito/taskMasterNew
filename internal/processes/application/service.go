package application

import (
	"context"
	"sync"
	"taskmaster/internal/processes/domain"
)

type Service struct {
	runner     domain.ProcessRunner
	repository domain.ProgramRepository
	logger     Logger
	configPath string

	mu        sync.Mutex
	programs  map[string]domain.Program
	instances map[string]*domain.ProcessInstance

	subscribers   map[int]chan Event
	subscriberSeq int
}

func NewService(
	runner domain.ProcessRunner,
	repository domain.ProgramRepository,
	logger Logger,
	configPath string,
) *Service {
	return &Service{
		runner:      runner,
		repository:  repository,
		logger:      logger,
		configPath:  configPath,
		programs:    make(map[string]domain.Program),
		instances:   make(map[string]*domain.ProcessInstance),
		subscribers: make(map[int]chan Event),
	}
}

func (s *Service) StartProgram(ctx context.Context, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	program, exists := s.programs[name]
	if !exists {
		return domain.ErrProgramNotFound
	}
	_ = program
	return nil
}

func (s *Service) StopProgram(ctx context.Context, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, exists := s.programs[name]
	if !exists {
		return domain.ErrProgramNotFound
	}
	return nil
}

func (s *Service) RestartProgram(ctx context.Context, name string) error {
	return nil
}

func (s *Service) ReloadConfig(ctx context.Context) error {
	return nil
}

func (s *Service) GetStatus(ctx context.Context) ([]ProgramStatus, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var statuses []ProgramStatus
	for _, inst := range s.instances {
		statuses = append(statuses, ProgramStatus{
			ProgramName:  inst.ProgramName,
			InstanceName: inst.InstanceName,
			State:        string(inst.State),
			PID:          inst.PID,
		})
	}
	return statuses, nil
}

func (s *Service) Subscribe(ctx context.Context) (<-chan Event, func(), error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	ch := make(chan Event, 64)
	id := s.subscriberSeq
	s.subscriberSeq++
	s.subscribers[id] = ch

	cancel := func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.subscribers, id)
		close(ch)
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
