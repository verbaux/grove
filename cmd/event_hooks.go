package cmd

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"

	"github.com/verbaux/grove/internal/config"
)

// runEventHooks runs the commands that hooks.<phase>.<event> lists in cfg,
// in order, and stops at the first failure. Each command also gets
// GROVE_EVENT, and GROVE_PR when pr is positive. Progress lines go to stdout
// unless quiet is true.
func runEventHooks(cfg config.Config, phase, event, dir string, env []string, pr int, stdout io.Writer, quiet bool) error {
	commands := cfg.HooksFor(phase, event)
	if len(commands) == 0 {
		return nil
	}
	name := fmt.Sprintf("hooks.%s.%s", phase, event)
	env = append(append([]string(nil), env...), "GROVE_EVENT="+event)
	if pr > 0 {
		env = append(env, "GROVE_PR="+strconv.Itoa(pr))
	}
	for i, command := range commands {
		if !quiet {
			fmt.Fprintf(stdout, "  running %s [%d/%d]: %s\n", name, i+1, len(commands), command)
		}
		if err := runShellIO(command.Run, filepath.Join(dir, command.Dir), env, stdout, os.Stderr); err != nil {
			return fmt.Errorf("%s command %d failed: %w", name, i+1, err)
		}
	}
	return nil
}
