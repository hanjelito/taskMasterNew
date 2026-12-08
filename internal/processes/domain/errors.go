package domain

import "errors"

var (
	ErrProgramNotFound       = errors.New("program not found")
	ErrProgramAlreadyRunning = errors.New("program already running")
	ErrProgramNotRunning     = errors.New("program not running")
	ErrInvalidConfig         = errors.New("invalid configuration")
	ErrShuttingDown          = errors.New("taskmaster is shutting down")
)
