package domain

type ProcessRunner interface {
	Start(spec Program, instanceName string) (RuntimeProcess, error)
	Signal(process RuntimeProcess, sig string) error
	IsAlive(process RuntimeProcess) bool
	Wait(process RuntimeProcess) ProcessExit
}

type RuntimeProcess struct {
	PID    int
	Handle any
}

type ProgramRepository interface {
	Load(configPath string) ([]Program, error)
}
