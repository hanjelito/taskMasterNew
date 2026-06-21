package domain

import "time"

type ProcessState string

const (
	ProcessStarting ProcessState = "STARTING"
	ProcessRunning  ProcessState = "RUNNING"
	ProcessStopping ProcessState = "STOPPING"
	ProcessStopped  ProcessState = "STOPPED"
	ProcessExited   ProcessState = "EXITED"
	ProcessFatal    ProcessState = "FATAL"
	ProcessBackoff  ProcessState = "BACKOFF"
)

type ProcessInstance struct {
	ProgramName  string
	InstanceName string
	State        ProcessState
	PID          int
	ExitCode     int
	StartedAt    time.Time
	StoppedAt    time.Time
	Retries      int
}

type ProcessExit struct {
	ExitCode int
	Signal   string
}
