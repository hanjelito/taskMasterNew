// Package cli provides taskmaster's interactive control shell, in the
// spirit of supervisorctl: line editing, history and completion of
// commands and program names.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/chzyer/readline"

	"taskmaster/internal/processes/application"
)

type Shell struct {
	service application.ProcessControlService
	rl      *readline.Instance
	out     io.Writer
}

type command struct {
	usage string
	help  string
	run   func(s *Shell, ctx context.Context, args []string) (quit bool)
}

var commands map[string]command

func init() {
	commands = map[string]command{
		"status":  {"status [program...]", "show the state of every (or the given) program", (*Shell).cmdStatus},
		"start":   {"start <program...|all>", "start programs", (*Shell).cmdStart},
		"stop":    {"stop <program...|all>", "stop programs (waits for them to exit)", (*Shell).cmdStop},
		"restart": {"restart <program...|all>", "stop then start programs", (*Shell).cmdRestart},
		"reload":  {"reload", "re-read the config file and apply the changes", (*Shell).cmdReload},
		"help":    {"help", "show this help", (*Shell).cmdHelp},
		"quit":    {"quit", "stop every program and exit taskmaster", (*Shell).cmdQuit},
		"exit":    {"exit", "same as quit", (*Shell).cmdQuit},
	}
}

func NewShell(service application.ProcessControlService) (*Shell, error) {
	s := &Shell{service: service}

	historyFile := ""
	if home, err := os.UserHomeDir(); err == nil {
		historyFile = filepath.Join(home, ".taskmaster_history")
	}

	rl, err := readline.NewEx(&readline.Config{
		Prompt:          "taskmaster> ",
		HistoryFile:     historyFile,
		AutoComplete:    s.completer(),
		InterruptPrompt: "^C",
		EOFPrompt:       "quit",
	})
	if err != nil {
		return nil, err
	}
	s.rl = rl
	s.out = rl.Stdout()
	return s, nil
}

// Run reads and executes commands until the user quits (quit, exit or
// Ctrl-D) or ctx is cancelled (e.g. taskmaster received SIGTERM).
func (s *Shell) Run(ctx context.Context) {
	defer s.rl.Close()

	// Unblock Readline if taskmaster is asked to stop from outside.
	stop := context.AfterFunc(ctx, func() { s.rl.Close() })
	defer stop()

	fmt.Fprintln(s.out, `taskmaster control shell. Type "help" for the list of commands.`)
	for {
		line, err := s.rl.Readline()
		if errors.Is(err, readline.ErrInterrupt) {
			continue // Ctrl-C clears the line, like a regular shell
		}
		if err != nil { // io.EOF (Ctrl-D) or closed from ctx
			return
		}
		if ctx.Err() != nil {
			return
		}

		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		cmd, ok := commands[fields[0]]
		if !ok {
			fmt.Fprintf(s.out, "*** unknown command: %s (type \"help\")\n", fields[0])
			continue
		}
		if cmd.run(s, ctx, fields[1:]) {
			return
		}
	}
}

func (s *Shell) cmdHelp(_ context.Context, _ []string) bool {
	names := make([]string, 0, len(commands))
	for name := range commands {
		names = append(names, name)
	}
	sort.Strings(names)

	w := tabwriter.NewWriter(s.out, 0, 0, 3, ' ', 0)
	for _, name := range names {
		fmt.Fprintf(w, "  %s\t%s\n", commands[name].usage, commands[name].help)
	}
	w.Flush()
	return false
}

func (s *Shell) cmdQuit(_ context.Context, _ []string) bool {
	return true
}

func (s *Shell) cmdStatus(ctx context.Context, args []string) bool {
	statuses, err := s.service.GetStatus(ctx)
	if err != nil {
		fmt.Fprintf(s.out, "*** status: %v\n", err)
		return false
	}

	filter := make(map[string]bool, len(args))
	for _, a := range args {
		filter[a] = true
	}

	w := tabwriter.NewWriter(s.out, 0, 0, 3, ' ', 0)
	shown := map[string]bool{}
	for _, st := range statuses {
		if len(filter) > 0 && !filter[st.ProgramName] && !filter[st.InstanceName] {
			continue
		}
		shown[st.ProgramName] = true
		shown[st.InstanceName] = true
		fmt.Fprintf(w, "%s\t%s\t%s\n", st.InstanceName, st.State, describe(st))
	}
	w.Flush()

	for _, a := range args {
		if !shown[a] {
			fmt.Fprintf(s.out, "*** %s: no such program\n", a)
		}
	}
	if len(statuses) == 0 {
		fmt.Fprintln(s.out, "no programs configured")
	}
	return false
}

func describe(st application.ProgramStatus) string {
	switch st.State {
	case "RUNNING", "STARTING":
		if st.PID == 0 {
			return "" // spawning, not forked yet
		}
		uptime := time.Since(st.StartedAt).Truncate(time.Second)
		return fmt.Sprintf("pid %d, uptime %s", st.PID, uptime)
	case "EXITED", "FATAL":
		return fmt.Sprintf("exit code %d, retries %d", st.ExitCode, st.Retries)
	case "BACKOFF":
		return fmt.Sprintf("retry %d, last exit code %d", st.Retries, st.ExitCode)
	default:
		return ""
	}
}

func (s *Shell) cmdStart(ctx context.Context, args []string) bool {
	s.forEach(ctx, "start", args, s.service.StartProgram, "started")
	return false
}

func (s *Shell) cmdStop(ctx context.Context, args []string) bool {
	s.forEach(ctx, "stop", args, s.service.StopProgram, "stopped")
	return false
}

func (s *Shell) cmdRestart(ctx context.Context, args []string) bool {
	s.forEach(ctx, "restart", args, s.service.RestartProgram, "restarted")
	return false
}

func (s *Shell) cmdReload(ctx context.Context, _ []string) bool {
	if err := s.service.ReloadConfig(ctx); err != nil {
		fmt.Fprintf(s.out, "*** reload failed: %v\n", err)
		return false
	}
	fmt.Fprintln(s.out, "config reloaded")
	return false
}

// forEach applies action to every program named in args ("all" expands to
// every configured program) and reports the result of each one.
func (s *Shell) forEach(
	ctx context.Context,
	verb string,
	args []string,
	action func(context.Context, string) error,
	done string,
) {
	if len(args) == 0 {
		fmt.Fprintf(s.out, "*** usage: %s\n", commands[verb].usage)
		return
	}
	names := args
	if len(args) == 1 && args[0] == "all" {
		names = s.programNames(ctx)
	}
	for _, name := range names {
		if err := action(ctx, name); err != nil {
			fmt.Fprintf(s.out, "%s: %v\n", name, err)
			continue
		}
		fmt.Fprintf(s.out, "%s: %s\n", name, done)
	}
}

func (s *Shell) programNames(ctx context.Context) []string {
	statuses, err := s.service.GetStatus(ctx)
	if err != nil {
		return nil
	}
	seen := map[string]bool{}
	var names []string
	for _, st := range statuses {
		if !seen[st.ProgramName] {
			seen[st.ProgramName] = true
			names = append(names, st.ProgramName)
		}
	}
	sort.Strings(names)
	return names
}

func (s *Shell) completer() *readline.PrefixCompleter {
	programs := readline.PcItemDynamic(func(string) []string {
		return append(s.programNames(context.Background()), "all")
	})
	statusPrograms := readline.PcItemDynamic(func(string) []string {
		return s.programNames(context.Background())
	})
	return readline.NewPrefixCompleter(
		readline.PcItem("status", statusPrograms),
		readline.PcItem("start", programs),
		readline.PcItem("stop", programs),
		readline.PcItem("restart", programs),
		readline.PcItem("reload"),
		readline.PcItem("help"),
		readline.PcItem("quit"),
		readline.PcItem("exit"),
	)
}
