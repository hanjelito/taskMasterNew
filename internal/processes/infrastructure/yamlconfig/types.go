package yamlconfig

type ConfigFile struct {
	Programs map[string]ProgramYAML `yaml:"programs"`
}

type ProgramYAML struct {
	Cmd          string            `yaml:"cmd"`
	NumProcs     *int              `yaml:"numprocs"`
	AutoStart    *bool             `yaml:"autostart"`
	AutoRestart  *string           `yaml:"autorestart"`
	ExitCodes    []int             `yaml:"exitcodes"`
	StartTime    *int              `yaml:"starttime"`
	StartRetries *int              `yaml:"startretries"`
	StopSignal   *string           `yaml:"stopsignal"`
	StopTime     *int              `yaml:"stoptime"`
	Stdout       *string           `yaml:"stdout"`
	Stderr       *string           `yaml:"stderr"`
	Env          map[string]string `yaml:"env"`
	WorkingDir   *string           `yaml:"workingdir"`
	Umask        *string           `yaml:"umask"`
}
