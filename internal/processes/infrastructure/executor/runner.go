package executor

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"taskmaster/internal/processes/domain"
)

type Runner struct{}

func NewRunner() *Runner {
	return &Runner{}
}

func (r *Runner) Start(spec domain.Program, instanceName string) (domain.RuntimeProcess, error) {
	parts := strings.Fields(spec.Cmd)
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
	var umaskVal uint64
	if spec.Umask != "" {
		var err error
		umaskVal, err = strconv.ParseUint(spec.Umask, 8, 32)
		if err != nil {
			return domain.RuntimeProcess{}, fmt.Errorf("invalid umask: %s", spec.Umask)
		}
	}
	// Process groyp propio para poder matar todo el arbol
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setpgid: true,
	}

	// Stdout/Stderr
	if err := setupOutput(cmd, spec.Stdout, spec.Stderr); err != nil {
		return domain.RuntimeProcess{}, err
	}

	//Aplicar umask lanzar, restaurar
	if umaskVal > 0 {
		oldUmask := syscall.Umask(int(umaskVal))
		defer syscall.Umask(oldUmask)
	}

	if err := cmd.Start(); err != nil {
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

	return cmd.Process.Signal(osSig)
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

func setupOutput(cmd *exec.Cmd, stdout, stderr string) error {
	if stdout != "" {
		f, err := os.OpenFile(stdout, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
		if err != nil {
			return fmt.Errorf("stdout file: %w", err)
		}
		cmd.Stdout = f
	}
	if stderr != "" {
		f, err := os.OpenFile(stderr, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
		if err != nil {
			return fmt.Errorf("stderr file: %w", err)
		}
		cmd.Stderr = f
	}
	return nil
}
