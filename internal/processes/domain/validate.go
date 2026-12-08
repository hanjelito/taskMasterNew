package domain

import (
	"fmt"
	"strconv"
	"strings"
)

// StopSignals are the signal names a program may use as stopsignal. The
// executor must be able to translate every one of them.
var StopSignals = []string{"HUP", "INT", "QUIT", "KILL", "USR1", "USR2", "TERM"}

// Validate checks that a program spec is usable before it is accepted into
// the running configuration.
func Validate(p Program) error {
	fail := func(format string, args ...any) error {
		return fmt.Errorf("%w: program %q: %s", ErrInvalidConfig, p.Name, fmt.Sprintf(format, args...))
	}

	if strings.TrimSpace(p.Cmd) == "" {
		return fail("cmd is required")
	}
	if p.NumProcs < 1 {
		return fail("numprocs must be >= 1, got %d", p.NumProcs)
	}
	switch p.AutoRestart {
	case AutoRestartAlways, AutoRestartNever, AutoRestartUnexpected:
	default:
		return fail("autorestart must be always, never or unexpected, got %q", p.AutoRestart)
	}
	for _, code := range p.ExitCodes {
		if code < 0 || code > 255 {
			return fail("exitcodes must be between 0 and 255, got %d", code)
		}
	}
	if p.StartTime < 0 {
		return fail("starttime must be >= 0, got %d", p.StartTime)
	}
	if p.StartRetries < 0 {
		return fail("startretries must be >= 0, got %d", p.StartRetries)
	}
	if p.StopTime < 0 {
		return fail("stoptime must be >= 0, got %d", p.StopTime)
	}
	if !isStopSignal(p.StopSignal) {
		return fail("unknown stopsignal %q (valid: %s)", p.StopSignal, strings.Join(StopSignals, ", "))
	}
	if p.Umask != "" {
		if v, err := strconv.ParseUint(p.Umask, 8, 32); err != nil || v > 0o777 {
			return fail("umask must be an octal value like 022, got %q", p.Umask)
		}
	}
	return nil
}

func isStopSignal(name string) bool {
	for _, s := range StopSignals {
		if s == name {
			return true
		}
	}
	return false
}
