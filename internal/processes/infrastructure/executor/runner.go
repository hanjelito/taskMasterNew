package executor

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"sync"
	"syscall"
	"taskmaster/internal/processes/domain"
)

// Runner launches programs as child processes. umask is process-wide in
// Unix, so mu serialises the "set umask, fork, restore umask" sequence
// across concurrent Start calls.
type Runner struct {
	mu sync.Mutex
}

func NewRunner() *Runner {
	return &Runner{}
}

func (r *Runner) Start(spec domain.Program, instanceName string) (domain.RuntimeProcess, error) {
	parts, err := splitCommand(spec.Cmd)
	if err != nil {
		return domain.RuntimeProcess{}, err
	}
	if len(parts) == 0 {
		return domain.RuntimeProcess{}, fmt.Errorf("empty command")
	}
	cmd := exec.Command(parts[0], parts[1:]...)

	// Working directory
	if spec.WorkingDir != "" {
		cmd.Dir = spec.WorkingDir
	}
	// Enviroment
	if len(spec.Env) > 0 {
		cmd.Env = os.Environ()
		for k, v := range spec.Env {
			cmd.Env = append(cmd.Env, k+"="+v)
		}
	}

	// Umask
	umaskVal := -1
	if spec.Umask != "" {
		v, err := strconv.ParseUint(spec.Umask, 8, 32)
		if err != nil {
			return domain.RuntimeProcess{}, fmt.Errorf("invalid umask: %s", spec.Umask)
		}
		umaskVal = int(v)
	}
	// Process groyp propio para poder matar todo el arbol
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setpgid: true,
	}

	// Stdout/Stderr. The child gets its own copy of these descriptors at
	// fork, so the parent's copies are closed once Start returns.
	files, err := setupOutput(cmd, spec.Stdout, spec.Stderr)
	defer closeAll(files)
	if err != nil {
		return domain.RuntimeProcess{}, err
	}

	// Aplicar umask, lanzar, restaurar (bajo lock: umask es global al proceso)
	r.mu.Lock()
	if umaskVal >= 0 {
		oldUmask := syscall.Umask(umaskVal)
		err = cmd.Start()
		syscall.Umask(oldUmask)
	} else {
		err = cmd.Start()
	}
	r.mu.Unlock()
	if err != nil {
		return domain.RuntimeProcess{}, err
	}

	return domain.RuntimeProcess{
		PID:    cmd.Process.Pid,
		Handle: cmd,
	}, nil
}

func (r *Runner) Signal(process domain.RuntimeProcess, sig string) error {
	cmd, ok := process.Handle.(*exec.Cmd)
	if !ok || cmd.Process == nil {
		return fmt.Errorf("invalid process handle")
	}

	osSig, found := LookupSignal(sig)
	if !found {
		return fmt.Errorf("unknown signal: %s", sig)
	}

	// Negative pid: signal the whole process group (Setpgid in Start), so
	// children spawned by the program (e.g. via sh -c) are reached too.
	return syscall.Kill(-cmd.Process.Pid, osSig)
}

func (r *Runner) IsAlive(process domain.RuntimeProcess) bool {
	cmd, ok := process.Handle.(*exec.Cmd)
	if !ok || cmd.Process == nil {
		return false
	}

	err := cmd.Process.Signal(syscall.Signal(0))
	return err == nil
}

func (r *Runner) Wait(process domain.RuntimeProcess) domain.ProcessExit {
	cmd, ok := process.Handle.(*exec.Cmd)
	if !ok {
		return domain.ProcessExit{ExitCode: -1}
	}

	err := cmd.Wait()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			status := exitErr.Sys().(syscall.WaitStatus)
			if status.Signaled() {
				return domain.ProcessExit{
					ExitCode: -1,
					Signal:   status.Signal().String(),
				}
			}
			return domain.ProcessExit{ExitCode: exitErr.ExitCode()}
		}
		return domain.ProcessExit{ExitCode: -1}
	}
	return domain.ProcessExit{ExitCode: 0}
}

// setupOutput redirects stdout/stderr to the given files. An empty path
// leaves the stream nil, which os/exec connects to /dev/null (discard).
// It returns the opened files so the caller can close them.
func setupOutput(cmd *exec.Cmd, stdout, stderr string) ([]*os.File, error) {
	var files []*os.File
	if stdout != "" {
		f, err := os.OpenFile(stdout, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
		if err != nil {
			return files, fmt.Errorf("stdout file: %w", err)
		}
		files = append(files, f)
		cmd.Stdout = f
	}
	if stderr != "" {
		f, err := os.OpenFile(stderr, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
		if err != nil {
			return files, fmt.Errorf("stderr file: %w", err)
		}
		files = append(files, f)
		cmd.Stderr = f
	}
	return files, nil
}

func closeAll(files []*os.File) {
	for _, f := range files {
		f.Close()
	}
}
