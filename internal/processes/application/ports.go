package application

import (
	"context"
	"time"
)

type Event struct {
	Type        string
	ProgramName string
	Message     string
}

type ProcessControlService interface {
	StartProgram(ctx context.Context, name string) error
	StopProgram(ctx context.Context, name string) error
	RestartProgram(ctx context.Context, name string) error
	ReloadConfig(ctx context.Context) error
	GetStatus(ctx context.Context) ([]ProgramStatus, error)
	Subscribe(ctx context.Context) (<-chan Event, func(), error)
}

type ProgramStatus struct {
	ProgramName  string
	InstanceName string
	State        string
	PID          int
	ExitCode     int
	StartedAt    time.Time
	Retries      int
}

type Logger interface {
	Info(msg string, arg ...any)
	Error(msg string, arg ...any)
}
