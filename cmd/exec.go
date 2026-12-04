package cmd

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"

	"github.com/spf13/cobra"
	"github.com/verbaux/grove/internal/config"
	"github.com/verbaux/grove/internal/state"
)

func init() {
	rootCmd.AddCommand(execCmd)
}

var execCmd = &cobra.Command{
	Use:   "exec <name-or-number> -- <command> [args...]",
	Short: "Run a command inside a worktree",
	Long: `Run a command inside a worktree. The working directory is the worktree's
counterpart of the directory that holds .groverc.json: the worktree's top,
unless .groverc.json is in a subdirectory of the repository.

The command gets GROVE_PATH and GROVE_BRANCH. Managed worktrees also get
GROVE_ALIAS, GROVE_PORT, and GROVE_PORT_<NAME> for each named port. The
command also gets COMPOSE_PROJECT_NAME when composeProject is enabled. The
command replaces the grove process, so its exit code and output pass
through unchanged. It runs without a shell; use sh -c for pipes:

  grove exec auth -- npm test
  grove exec 2 -- sh -c 'npm run dev -- --port "$GROVE_PORT"'`,
	Args: func(cmd *cobra.Command, args []string) error {
		if cmd.ArgsLenAtDash() != 1 || len(args) < 2 {
			return fmt.Errorf("usage: grove exec <name-or-number> -- <command> [args...]")
		}
		return nil
	},
	ValidArgsFunction: func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		if len(args) == 0 {
			return completeAliases(cmd, args, toComplete)
		}
		return nil, cobra.ShellCompDirectiveDefault // the command and its arguments
	},
	RunE: runExec,
}

func runExec(cmd *cobra.Command, args []string) error {
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	root, err := config.FindRoot(cwd)
	if err != nil {
		return err
	}

	dir, env, err := execTarget(root, args[0])
	if err != nil {
		return err
	}
	// Chdir first so relative commands like ./script.sh resolve in the worktree.
	if err := os.Chdir(dir); err != nil {
		return err
	}
	bin, err := exec.LookPath(args[1])
	if err != nil {
		return err
	}
	// ponytail: syscall.Exec is unsupported on Windows, same as grove open;
	// switch to exec.Command with exit-code passthrough if Windows users need it.
	return syscall.Exec(bin, args[1:], env)
}

// execTarget resolves the worktree directory and the environment for grove exec.
func execTarget(root, query string) (string, []string, error) {
	resolved, err := resolveWorktree(root, query)
	if err != nil {
		return "", nil, err
	}
	if resolved == nil {
		return "", nil, fmt.Errorf("no worktree matching %q — run 'grove list' to see available worktrees", query)
	}

	grove := []string{"GROVE_PATH=" + resolved.Path, "GROVE_BRANCH=" + resolved.Branch}
	if resolved.InState {
		s, err := state.Load(root)
		if err != nil {
			return "", nil, err
		}
		if entry, ok := s.Get(resolved.Alias); ok {
			cfg, err := config.Load(root)
			if err != nil {
				// An unreadable config must not block exec; skip the config-driven variables.
				fmt.Fprintf(os.Stderr, "warning: %v; COMPOSE_PROJECT_NAME is not set\n", err)
			}
			grove = groveEnv(cfg, resolved.Alias, resolved.Branch, resolved.Path, entry.Port, entry.Ports)
		}
	}

	// Drop inherited worktree variables so a nested call (e.g. from a hook)
	// cannot leak another worktree's values; duplicate keys resolve to the first.
	// COMPOSE_PROJECT_NAME is dropped only when grove sets its own value.
	// Every GROVE_PORT_<NAME> is dropped, because another worktree's config can
	// name ports that this one does not have.
	drop := map[string]bool{"GROVE_PATH": true, "GROVE_BRANCH": true, "GROVE_ALIAS": true, "GROVE_PORT": true}
	for _, kv := range grove {
		name, _, _ := strings.Cut(kv, "=")
		drop[name] = true
	}
	env := make([]string, 0, len(os.Environ())+len(grove))
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if !drop[name] && !strings.HasPrefix(name, "GROVE_PORT_") {
			env = append(env, kv)
		}
	}
	dir, err := projectDir(root, resolved.Path)
	if err != nil {
		return "", nil, err
	}
	if err := requireProjectDir(resolved.Path, dir); err != nil {
		return "", nil, err
	}
	return dir, append(env, grove...), nil
}
