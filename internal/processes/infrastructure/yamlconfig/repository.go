package yamlconfig

import (
	"os"

	"taskmaster/internal/processes/domain"

	"gopkg.in/yaml.v3"
)

type Repository struct{}

func NewRepository() *Repository {
	return &Repository{}
}

func (r *Repository) Load(configPath string) ([]domain.Program, error) {
	data, err := os.ReadFile(configPath)
	if err != nil {
		return nil, err
	}

	var config ConfigFile
	if err := yaml.Unmarshal(data, &config); err != nil {
		return nil, err
	}

	var programs []domain.Program
	for name, raw := range config.Programs {
		programs = append(programs, toDomain(name, raw))
	}
	return programs, nil
}

func toDomain(name string, raw ProgramYAML) domain.Program {
	p := domain.Program{
		Name:         name,
		Cmd:          raw.Cmd,
		NumProcs:     valOrDefault(raw.NumProcs, 1),
		AutoStart:    boolOrDefault(raw.AutoStart, true),
		AutoRestart:  domain.AutoRestartPolicy(strOrDefault(raw.AutoRestart, "unexpected")),
		ExitCodes:    raw.ExitCodes,
		StartTime:    valOrDefault(raw.StartTime, 1),
		StartRetries: valOrDefault(raw.StartRetries, 3),
		StopSignal:   strOrDefault(raw.StopSignal, "TERM"),
		StopTime:     valOrDefault(raw.StopTime, 10),
		Stdout:       strOrDefault(raw.Stdout, ""),
		Stderr:       strOrDefault(raw.Stderr, ""),
		Env:          raw.Env,
		WorkingDir:   strOrDefault(raw.WorkingDir, ""),
		Umask:        strOrDefault(raw.Umask, "022"),
	}
	if p.ExitCodes == nil {
		p.ExitCodes = []int{0}
	}

	return p
}

func valOrDefault(ptr *int, def int) int {
	if ptr != nil {
		return *ptr
	}
	return def
}

func boolOrDefault(ptr *bool, def bool) bool {
	if ptr != nil {
		return *ptr
	}
	return def
}

func strOrDefault(ptr *string, def string) string {
	if ptr != nil {
		return *ptr
	}
	return def
}
