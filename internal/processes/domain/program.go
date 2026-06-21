package domain

type AutoRestartPolicy string

const (
	AutoRestartAlways     AutoRestartPolicy = "always"
	AutoRestartNever      AutoRestartPolicy = "never"
	AutoRestartUnexpected AutoRestartPolicy = "unexpected"
)

type Program struct {
	Name         string
	Cmd          string
	NumProcs     int
	AutoStart    bool
	AutoRestart  AutoRestartPolicy
	ExitCodes    []int
	StartTime    int
	StartRetries int
	StopSignal   string
	StopTime     int
	Stdout       string
	Stderr       string
	Env          map[string]string
	WorkingDir   string
	Umask        string
}
