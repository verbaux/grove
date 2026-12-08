package cmd

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"github.com/verbaux/grove/internal/config"
	"github.com/verbaux/grove/internal/git"
	"github.com/verbaux/grove/internal/state"
)

var (
	removeForce            bool
	removeIncludeProtected bool
	removeDeleteBranch     bool
	removeJSON             bool
	removeGitWorktree      = git.RemoveWorktree
)

// removeResult is the --json output.
type removeResult struct {
	Alias  string `json:"alias,omitempty"`
	Branch string `json:"branch"`
	Path   string `json:"path"`
	Port   int    `json:"port,omitempty"`
	// Ports holds the extra named ports of a managed worktree.
	Ports         map[string]int `json:"ports,omitempty"`
	Orphan        bool           `json:"orphan,omitempty"`
	BranchDeleted bool           `json:"branchDeleted,omitempty"`
}

// removeOut keeps progress messages and hook output off stdout when --json
// owns it.
func removeOut() io.Writer {
	if removeJSON {
		return os.Stderr
	}
	return os.Stdout
}

func init() {
	rootCmd.AddCommand(removeCmd)
	removeCmd.Flags().BoolVar(&removeForce, "force", false, "remove despite uncommitted changes or initialized submodules")
	removeCmd.Flags().BoolVar(&removeIncludeProtected, "include-protected", false, "allow removing protected worktrees")
	removeCmd.Flags().BoolVar(&removeDeleteBranch, "delete-branch", false, "delete the local branch after removing the worktree")
	removeCmd.Flags().BoolVar(&removeJSON, "json", false, "print the removed worktree as JSON; never prompts, so a worktree with changes needs --force")
}

var removeCmd = &cobra.Command{
	Use:   "remove <name-or-number>",
	Short: "Remove a worktree",
	Long: `Remove a worktree by alias or by its index number from 'grove list'.

Checks for uncommitted changes and asks for confirmation before removing.
Use --force to remove despite uncommitted changes or initialized submodule data.
Use --delete-branch to delete the local branch after removal.
With --json, remove never prompts: a worktree with uncommitted changes needs
--force. Progress and hook output go to stderr and stdout holds the JSON result.`,
	Args:              cobra.ExactArgs(1),
	ValidArgsFunction: completeAliases,
	RunE:              runRemove,
}

func runRemove(cmd *cobra.Command, args []string) error {
	ctx, err := resolveRemoveContext(args[0])
	if err != nil {
		return err
	}
	defaultBranch := ""
	if removeDeleteBranch {
		defaultBranch = git.DefaultBranch()
	}
	result := removeResult{Alias: ctx.target.Alias, Branch: ctx.target.Branch, Path: ctx.target.Path, Orphan: !ctx.target.InState}
	if entry, ok := ctx.state.Get(ctx.target.Alias); ok && ctx.target.InState {
		result.Port = entry.Port
		result.Ports = entry.Ports
	}
	removed, err := removeResolvedWorktree(&ctx)
	if removed && removeDeleteBranch {
		result.BranchDeleted = deleteBranchAfterRemoval(ctx.target.Branch, "", defaultBranch, removeForce)
	}
	// The worktree is gone even when a later step failed, so report it first.
	if removed && removeJSON {
		if jsonErr := printJSON(result); jsonErr != nil {
			return jsonErr
		}
	}
	if err != nil || !removed {
		return err
	}

	if err := git.PruneWorktrees(); err != nil {
		fmt.Fprintf(os.Stderr, "  warning: git worktree prune failed: %v\n", err)
	}
	if !removeJSON {
		fmt.Printf("Worktree %q removed.\n", ctx.label)
	}
	return nil
}

type removeContext struct {
	root   string
	config config.Config
	state  state.State
	target *resolvedWorktree
	label  string
}

func resolveRemoveContext(query string) (removeContext, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return removeContext{}, err
	}
	root, err := config.FindRoot(cwd)
	if err != nil {
		return removeContext{}, err
	}
	s, err := state.Load(root)
	if err != nil {
		return removeContext{}, err
	}
	cfg, err := config.Load(root)
	if err != nil {
		return removeContext{}, err
	}
	target, err := resolveWorktree(root, query)
	if err != nil {
		return removeContext{}, err
	}
	if target == nil {
		return removeContext{}, fmt.Errorf("no worktree matching %q — run 'grove list' to see available worktrees", query)
	}
	if target.IsMain {
		return removeContext{}, fmt.Errorf("refusing to remove the main worktree")
	}
	label := target.Alias
	if label == "" {
		label = target.Branch
	}
	return removeContext{root: root, config: cfg, state: s, target: target, label: label}, nil
}

func removeResolvedWorktree(ctx *removeContext) (bool, error) {
	if ctx.target.InState {
		return removeManagedTarget(ctx)
	}
	return removeOrphanTarget(ctx.target, ctx.label)
}

func removeManagedTarget(ctx *removeContext) (bool, error) {
	if ctx.target.Protected && !removeIncludeProtected {
		return false, fmt.Errorf("worktree %q is protected — pass --include-protected to remove it", ctx.target.Alias)
	}
	entry, ok := ctx.state.Get(ctx.target.Alias)
	if !ok {
		return false, fmt.Errorf("state entry %q disappeared", ctx.target.Alias)
	}
	force := removeForce
	if _, statErr := os.Stat(entry.Path); statErr == nil {
		status, err := git.Status(entry.Path)
		if err != nil {
			return false, err
		}
		var proceed bool
		force, proceed, err = confirmDirtyRemoval(ctx.label, entry.Path, status, removeForce)
		if err != nil || !proceed {
			return false, err
		}
	} else if !os.IsNotExist(statErr) {
		return false, statErr
	}
	return removeManagedWorktree(ctx.root, ctx.config, &ctx.state, managedRemoveTarget{
		Alias:            ctx.target.Alias,
		Branch:           entry.Branch,
		Path:             entry.Path,
		Port:             entry.Port,
		Ports:            entry.Ports,
		PR:               entry.PR,
		IncludeProtected: removeIncludeProtected,
	}, force)
}

func removeOrphanTarget(target *resolvedWorktree, label string) (bool, error) {
	if _, statErr := os.Stat(target.Path); os.IsNotExist(statErr) {
		fmt.Fprintf(removeOut(), "Worktree path %s no longer exists.\n", target.Path)
		return true, nil
	} else if statErr != nil {
		return false, statErr
	}
	status, err := git.Status(target.Path)
	if err != nil {
		return false, err
	}
	force, proceed, err := confirmDirtyRemoval(label, target.Path, status, removeForce)
	if err != nil || !proceed {
		return false, err
	}
	if err := git.RemoveWorktree(target.Path, force); err != nil {
		return false, err
	}
	fmt.Fprintf(removeOut(), "  ✓ removed worktree at %s\n", target.Path)
	return true, nil
}

// deleteBranchAfterRemoval reports whether it deleted the branch. A non-empty
// commit deletes the branch only while it still points there and no worktree
// has it checked out; force is then ignored.
func deleteBranchAfterRemoval(branch, commit, defaultBranch string, force bool) bool {
	if branch == "" || strings.HasPrefix(branch, "(detached") {
		fmt.Fprintf(os.Stderr, "  note: skipped branch deletion for %q (empty or detached branch)\n", branch)
		return false
	}
	if branch == defaultBranch {
		fmt.Fprintf(os.Stderr, "  note: kept default branch %q\n", branch)
		return false
	}
	if !git.LocalBranchExists(branch) {
		fmt.Fprintf(os.Stderr, "  note: branch %q no longer exists locally\n", branch)
		return false
	}
	var err error
	if commit != "" {
		err = git.DeleteBranchAt(branch, commit)
	} else {
		err = git.DeleteBranch(branch, force)
	}
	if errors.Is(err, git.ErrBranchConfigRemains) {
		fmt.Fprintf(os.Stderr, "  warning: %v\n", err)
		err = nil
	}
	if err != nil {
		switch {
		case errors.Is(err, git.ErrBranchMoved):
			fmt.Fprintf(os.Stderr, "  warning: kept branch %q: it moved after the merge check (%v)\n", branch, err)
		case errors.Is(err, git.ErrBranchCheckedOut):
			fmt.Fprintf(os.Stderr, "  warning: kept branch %q: %v\n", branch, err)
		case errors.Is(err, git.ErrBranchNotMerged):
			fmt.Fprintf(os.Stderr, "  warning: kept branch %q: not fully merged — delete it with: git branch -D %s\n", branch, branch)
		default:
			fmt.Fprintf(os.Stderr, "  warning: could not delete branch %q: %v\n", branch, err)
		}
		return false
	}
	fmt.Fprintf(removeOut(), "  ✓ deleted branch %s\n", branch)
	return true
}

func confirmDirtyRemoval(label, path, status string, explicitForce bool) (force, proceed bool, err error) {
	if explicitForce {
		return true, true, nil
	}
	if status == "clean" {
		return false, true, nil
	}
	if err := ensureNoBlockingSubmodules(path); err != nil {
		return false, false, err
	}
	if removeJSON {
		return false, false, fmt.Errorf("worktree %q has %s — --json does not prompt; rerun with --force to remove it", label, status)
	}
	fmt.Printf("Worktree %q has %s.\n", label, status)
	answer, err := promptWithError("Remove anyway? [y/N]", "n")
	if err != nil {
		return false, false, fmt.Errorf("removal confirmation unavailable: %w — rerun with --force to remove non-interactively", err)
	}
	if answer != "y" && answer != "Y" {
		fmt.Println("Aborted.")
		return false, false, nil
	}
	return true, true, nil
}

type managedRemoveTarget struct {
	Alias  string
	Branch string
	Path   string
	Port   int
	Ports  map[string]int
	// PR is the pull request number from state; hooks get it as GROVE_PR.
	PR               int
	IncludeProtected bool
	// Verify, when set, runs after the remove hooks and the state recheck,
	// immediately before the worktree directory is deleted. An error keeps
	// the worktree and its state entry.
	Verify func() error
}

func removeManagedWorktree(root string, cfg config.Config, s *state.State, wt managedRemoveTarget, force bool) (bool, error) {
	_, statErr := os.Stat(wt.Path)
	pathMissing := os.IsNotExist(statErr)

	if !pathMissing && !force {
		if err := ensureNoBlockingSubmodules(wt.Path); err != nil {
			return false, err
		}
	}

	env := groveEnv(cfg, wt.Alias, wt.Branch, wt.Path, wt.Port, wt.Ports)
	if !pathMissing {
		dir, err := projectDir(root, wt.Path)
		if err != nil {
			return false, err
		}
		// Removal must not depend on the branch containing the subdirectory.
		if err := requireProjectDir(wt.Path, dir); err != nil {
			fmt.Fprintf(os.Stderr, "  warning: %v; running remove hooks in the worktree's top\n", err)
			dir = wt.Path
		}
		if err := runLifecycleHook("beforeRemove", cfg.BeforeRemove, dir, env); err != nil {
			return false, err
		}
		if err := runEventHooks(cfg, config.HookBefore, config.EventRemove, dir, env, wt.PR, removeOut(), false); err != nil {
			return false, err
		}
	}

	latest, err := state.Load(root)
	if err != nil {
		return false, err
	}
	current, ok := latest.Get(wt.Alias)
	if !ok {
		return false, fmt.Errorf("state entry %q disappeared while removing", wt.Alias)
	}
	if current.Path != wt.Path || current.Branch != wt.Branch {
		return false, fmt.Errorf("state entry %q changed while removing — retry", wt.Alias)
	}
	if current.Protected && !wt.IncludeProtected {
		return false, fmt.Errorf("worktree %q became protected while removing — pass --include-protected to remove it", wt.Alias)
	}

	// Protection is rechecked immediately before deletion, but is not atomic with it.
	if !pathMissing {
		if wt.Verify != nil {
			if err := wt.Verify(); err != nil {
				return false, err
			}
		}
		if err := removeGitWorktree(wt.Path, force); err != nil {
			return false, err
		}
	}

	changedConcurrently := false
	if err := updateManagedState(root, s, func(latest *state.State) error {
		current, ok := latest.Get(wt.Alias)
		if !ok {
			return nil
		}
		if current.Path != wt.Path || current.Branch != wt.Branch {
			changedConcurrently = true
			return fmt.Errorf("worktree at %s was removed but the state entry changed concurrently; run 'grove doctor'", wt.Path)
		}
		return latest.Remove(wt.Alias)
	}); err != nil {
		if pathMissing {
			return false, err
		}
		if changedConcurrently {
			return true, err
		}
		return true, fmt.Errorf("worktree at %s was removed but its state entry could not be updated; run 'grove doctor --fix': %w", wt.Path, err)
	}

	if pathMissing {
		fmt.Fprintf(removeOut(), "  ✓ cleaned stale entry %s (path no longer exists)\n", wt.Alias)
		return true, nil
	}
	if err := runLifecycleHook("afterRemove", cfg.AfterRemove, root, env); err != nil {
		return true, err
	}
	if err := runEventHooks(cfg, config.HookAfter, config.EventRemove, root, env, wt.PR, removeOut(), false); err != nil {
		return true, err
	}
	fmt.Fprintf(removeOut(), "  ✓ removed %s\n", wt.Alias)
	return true, nil
}

func runLifecycleHook(name string, commands config.HookCommands, dir string, env []string) error {
	for i, command := range commands {
		fmt.Fprintf(removeOut(), "  running %s [%d/%d]: %s\n", name, i+1, len(commands), command)
		if err := runShellIO(command.Run, filepath.Join(dir, command.Dir), env, removeOut(), os.Stderr); err != nil {
			return fmt.Errorf("%s command %d failed: %w", name, i+1, err)
		}
	}
	return nil
}
