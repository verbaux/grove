package cmd

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"github.com/verbaux/grove/internal/config"
	"github.com/verbaux/grove/internal/git"
	"github.com/verbaux/grove/internal/ports"
	"github.com/verbaux/grove/internal/state"
)

var errAdoptTargetChanged = errors.New("worktree is no longer present in git worktree list")
var errAdoptTargetUnavailable = errors.New("worktree path is no longer available")

var (
	adoptJSON bool
	adoptName string
)

func init() {
	rootCmd.AddCommand(adoptCmd)
	adoptCmd.Flags().BoolVar(&adoptJSON, "json", false, "print the adopted worktree as JSON; never prompts")
	adoptCmd.Flags().StringVar(&adoptName, "name", "", "alias for the adopted worktree (default: derived from the branch)")
}

type adoptResult struct {
	Alias  string `json:"alias"`
	Branch string `json:"branch"`
	Path   string `json:"path"`
	Port   int    `json:"port"`
	// Ports holds the extra named ports; omitted when the config has none.
	Ports map[string]int `json:"ports,omitempty"`
}

// adoptOut keeps progress messages off stdout when --json owns it.
func adoptOut() io.Writer {
	if adoptJSON {
		return os.Stderr
	}
	return os.Stdout
}

var adoptCmd = &cobra.Command{
	Use:   "adopt [branch-or-path]",
	Short: "Register an existing worktree with grove",
	Long: `Adopt a git worktree that was created outside of grove.

If there is only one orphan worktree, it will be selected automatically.
Otherwise, pass a branch name or path to identify which one to adopt.
You will be prompted for an alias (defaults to the branch name) unless you pass
--name. With --json, adopt never prompts: pass a branch or path when several
orphans exist, and optionally --name; the result is printed as JSON.`,
	Args:              cobra.MaximumNArgs(1),
	ValidArgsFunction: completeOrphans,
	RunE:              runAdopt,
}

func runAdopt(cmd *cobra.Command, args []string) error {
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}

	root, err := config.FindRoot(cwd)
	if err != nil {
		return err
	}

	cfg, err := config.Load(root)
	if err != nil {
		return err
	}

	s, err := state.Load(root)
	if err != nil {
		return err
	}

	orphans, err := findOrphans(s)
	if err != nil {
		return err
	}

	out := adoptOut()
	if len(orphans) == 0 {
		if len(args) == 1 {
			return fmt.Errorf("no orphan worktree matching %q — all worktrees are tracked by grove", args[0])
		}
		if adoptJSON {
			return errors.New("no orphan worktrees found — all worktrees are tracked by grove")
		}
		fmt.Println("No orphan worktrees found. All worktrees are tracked by grove.")
		return nil
	}

	var target orphanWorktree

	if len(args) == 1 {
		target = findOrphan(orphans, args[0])
		if target.Path == "" {
			fmt.Fprintln(out, "Available orphans:")
			for _, o := range orphans {
				fmt.Fprintf(out, "  %s → %s\n", o.Branch, o.Path)
			}
			return fmt.Errorf("no orphan worktree matching %q", args[0])
		}
	} else if len(orphans) == 1 {
		target = orphans[0]
		fmt.Fprintf(out, "Found orphan worktree: %s (%s)\n", target.Branch, target.Path)
	} else {
		fmt.Fprintln(out, "Multiple orphan worktrees found:")
		for i, o := range orphans {
			fmt.Fprintf(out, "  [%d] %s → %s\n", i+1, o.Branch, o.Path)
		}
		fmt.Fprintln(out)
		if adoptJSON {
			return errors.New("multiple orphan worktrees — pass a branch or path: grove adopt <branch-or-path> --json")
		}
		answer, err := promptWithError("Which one? (number)", "")
		if err != nil {
			return fmt.Errorf("choice unavailable: %w — pass a branch or path: grove adopt <branch-or-path>", err)
		}
		var idx int
		if _, err := fmt.Sscanf(answer, "%d", &idx); err != nil || idx < 1 || idx > len(orphans) {
			fmt.Println("Aborted.")
			return nil
		}
		target = orphans[idx-1]
	}

	defaultAlias := branchAlias(target.Branch)
	alias := adoptName
	if alias == "" {
		alias = defaultAlias
		if !adoptJSON {
			alias = prompt(fmt.Sprintf("Alias [%s]", defaultAlias), defaultAlias)
		}
	}
	alias = strings.TrimSpace(alias)

	if err := validateAlias(alias); err != nil {
		return err
	}

	if s.AliasExists(alias) {
		return fmt.Errorf("alias %q already exists — choose a different one", alias)
	}

	port, named, err := adoptWorktree(root, cfg, target, alias)
	if err != nil {
		return err
	}

	if adoptJSON {
		return printJSON(adoptResult{Alias: alias, Branch: target.Branch, Path: target.Path, Port: port, Ports: named})
	}
	fmt.Printf("Worktree %q adopted (%s, port %s).\n", alias, target.Path, portsText(port, named))
	return nil
}

// findOrphan returns the orphan whose branch or path matches query, or a zero
// value when none does.
func findOrphan(orphans []orphanWorktree, query string) orphanWorktree {
	queryPath := normalizeWorktreePath(query)
	for _, o := range orphans {
		if o.Branch == query || normalizeWorktreePath(o.Path) == queryPath {
			return o
		}
	}
	return orphanWorktree{}
}

func adoptWorktree(root string, cfg config.Config, target orphanWorktree, alias string) (int, map[string]int, error) {
	if err := validateAlias(alias); err != nil {
		return 0, nil, err
	}

	var port int
	var named map[string]int
	if err := state.Update(root, func(latest *state.State) error {
		if latest.AliasExists(alias) {
			return fmt.Errorf("alias %q already exists — choose a different one", alias)
		}
		for existingAlias, entry := range latest.Worktrees {
			if entry.Path == target.Path {
				return fmt.Errorf("worktree path %s is already managed as %q", target.Path, existingAlias)
			}
		}
		info, err := os.Stat(target.Path)
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%w: %s", errAdoptTargetUnavailable, target.Path)
		}
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return fmt.Errorf("worktree path is not a directory: %s", target.Path)
		}
		worktrees, err := git.ListWorktrees()
		if err != nil {
			return err
		}
		if !containsOrphanWorktree(worktrees, target) {
			return errAdoptTargetChanged
		}

		portMin, portMax := cfg.ResolvedPortRange()
		allocated, allocatedNamed, err := ports.AllocateSet(alias, cfg.PortNames(), portMin, portMax, statePorts(*latest))
		if err != nil {
			return fmt.Errorf("port allocation: %w", err)
		}
		port, named = allocated, allocatedNamed
		if err := latest.Add(alias, target.Branch, target.Path, port); err != nil {
			return err
		}
		if len(named) > 0 {
			return latest.SetPorts(alias, named)
		}
		return nil
	}); err != nil {
		return 0, nil, err
	}
	return port, named, nil
}

func containsOrphanWorktree(worktrees []git.Worktree, target orphanWorktree) bool {
	for _, worktree := range worktrees {
		if !worktree.IsMain && worktree.Path == target.Path && worktree.Branch == target.Branch {
			return true
		}
	}
	return false
}
