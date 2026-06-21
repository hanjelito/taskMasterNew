package domain

func IsExpectedExitCode(program Program, exitCode int) bool {
	for _, code := range program.ExitCodes {
		if code == exitCode {
			return true
		}
	}
	return false
}
func ShouldRestart(program Program, exit ProcessExit) bool {
	switch program.AutoRestart {
	case AutoRestartAlways:
		return true
	case AutoRestartNever:
		return false
	case AutoRestartUnexpected:
		return !IsExpectedExitCode(program, exit.ExitCode)
	default:
		return false
	}
}
