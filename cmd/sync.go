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
	"github.com/verbaux/grove/internal/files"
	"github.com/verbaux/grove/internal/state"
)

var (
	syncDryRun   bool
	syncHooks    bool
	syncJSON     bool
	syncReattach bool
)

func init() {
	rootCmd.AddCommand(syncCmd)
	syncCmd.Flags().BoolVar(&syncDryRun, "dry-run", false, "show what sync would do without changing anything")
	syncCmd.Flags().BoolVar(&syncHooks, "hooks", false, "run afterCreate hooks after syncing files")
	syncCmd.Flags().BoolVar(&syncJSON, "json", false, "print sync result as JSON")
	syncCmd.Flags().BoolVar(&syncReattach, "reattach", false, "restore configured symlinks and attached sync behavior")
}

var syncCmd = &cobra.Command{
	Use:   "sync <name-or-number>",
	Short: "Sync a worktree with current .groverc.json setup",
	Long: `Bring a managed worktree up to the current .groverc.json setup.

Sync creates missing configured symlinks, copies missing .env* files, copies
new copyDirs that are absent in the worktree, and updates the stored config
hash. Detached worktrees continue to skip symlinks and honor
copyDirsOnDetach. Pass --reattach to restore configured symlinks and normal
copy-dir behavior; real destination conflicts keep the worktree detached.
Hooks are skipped by default; pass --hooks to run afterCreate commands.
Pass --dry-run to print the plan without changing files or state and without
running hooks. The plan assumes that hooks succeed and does not predict what
they change.`,
	Args:              cobra.ExactArgs(1),
	ValidArgsFunction: completeAliases,
	RunE:              runSync,
}

type syncResult struct {
	// dir is the worktree's project directory; it is not part of the output.
	dir               string
	Alias             string   `json:"alias"`
	Branch            string   `json:"branch"`
	Path              string   `json:"path"`
	Detached          bool     `json:"detached"`
	CopiedEnv         []string `json:"copiedEnv"`
	Symlinked         []string `json:"symlinked"`
	SkippedSymlinks   []string `json:"skippedSymlinks"`
	CopiedDirs        []string `json:"copiedDirs"`
	SkippedCopyDirs   []string `json:"skippedCopyDirs"`
	RanHooks          []string `json:"ranHooks"`
	UpdatedConfigHash bool     `json:"updatedConfigHash"`
}

func runSync(cmd *cobra.Command, args []string) error {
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
	resolved, err := resolveWorktree(root, args[0])
	if err != nil {
		return err
	}
	if resolved == nil {
		return fmt.Errorf("no worktree matching %q — run 'grove list' to see available worktrees", args[0])
	}
	if resolved.IsMain {
		return fmt.Errorf("refusing to sync the main worktree")
	}
	if !resolved.InState {
		return fmt.Errorf("worktree %q is not managed by Grove — run 'grove adopt' first", args[0])
	}

	entry, ok := s.Get(resolved.Alias)
	if !ok {
		return fmt.Errorf("state entry %q disappeared", resolved.Alias)
	}
	if syncDryRun {
		plan, err := planSync(root, cfg, resolved.Alias, entry, syncReattach, syncHooks)
		if err != nil {
			return err
		}
		if syncJSON {
			return printJSON(plan)
		}
		printSyncPlan(plan)
		return nil
	}
	result, err := syncManagedWorktree(root, cfg, &s, resolved.Alias, entry, syncJSON, syncReattach)
	if err != nil {
		return err
	}
	if syncJSON {
		return printJSON(result)
	}
	printSyncResult(result)
	return nil
}

// syncFiles performs the file steps of a sync, or predicts them.
type syncFiles interface {
	CopyMissingEnvFiles(srcDir, dstDir string, filter files.EnvFilter) ([]string, error)
	Symlink(srcDir, dstDir, name string) (bool, error)
	Exists(path string) (bool, error)
	CopyDir(src, dst string) (bool, error)
}

type diskSyncFiles struct{}

func (diskSyncFiles) CopyMissingEnvFiles(srcDir, dstDir string, filter files.EnvFilter) ([]string, error) {
	return files.CopyMissingEnvFiles(srcDir, dstDir, filter)
}

func (diskSyncFiles) Symlink(srcDir, dstDir, name string) (bool, error) {
	return files.Symlink(srcDir, dstDir, name)
}

func (diskSyncFiles) Exists(path string) (bool, error) { return files.Exists(path) }

func (diskSyncFiles) CopyDir(src, dst string) (bool, error) { return files.CopyDir(src, dst) }

type syncConflict struct {
	Kind   string `json:"kind"`
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// applySyncFiles runs the file steps shared by sync and its dry run. The
// returned result has the final detached mode.
func applySyncFiles(root string, cfg config.Config, alias string, entry state.WorktreeEntry, quiet, reattach bool, ops syncFiles) (syncResult, []syncConflict, error) {
	setupDetached := entry.Detached && !reattach
	run := &syncRun{root: root, ops: ops, conflicts: []syncConflict{}, result: syncResult{
		Alias:           alias,
		Branch:          entry.Branch,
		Path:            entry.Path,
		Detached:        setupDetached,
		CopiedEnv:       []string{},
		Symlinked:       []string{},
		SkippedSymlinks: []string{},
		CopiedDirs:      []string{},
		SkippedCopyDirs: []string{},
		RanHooks:        []string{},
	}}

	if _, err := os.Stat(entry.Path); errors.Is(err, os.ErrNotExist) {
		return run.result, run.conflicts, fmt.Errorf("worktree %q path missing: %s", alias, entry.Path)
	} else if err != nil {
		return run.result, run.conflicts, err
	}
	symlinks, copyDirs, err := expandSyncPaths(root, cfg, setupDetached)
	if err != nil {
		return run.result, run.conflicts, err
	}
	if run.dir, err = projectDir(root, entry.Path); err != nil {
		return run.result, run.conflicts, err
	}
	if err := requireProjectDir(entry.Path, run.dir); err != nil {
		return run.result, run.conflicts, err
	}
	run.result.dir = run.dir
	run.skipUnexpanded(symlinks.Warnings, copyDirs.Warnings, quiet)

	copiedEnv, err := ops.CopyMissingEnvFiles(root, run.dir, envFilter(cfg))
	if err != nil {
		return run.result, run.conflicts, err
	}
	run.result.CopiedEnv = copiedEnv

	symlinkConflict, err := run.createSymlinks(symlinks.Paths)
	if err != nil {
		return run.result, run.conflicts, err
	}
	if err := run.copyDirs(copyDirs.Paths); err != nil {
		return run.result, run.conflicts, err
	}

	run.result.Detached = setupDetached || (reattach && entry.Detached && symlinkConflict)
	return run.result, run.conflicts, nil
}

func expandSyncPaths(root string, cfg config.Config, detached bool) (symlinks, copyDirs config.PathExpansion, err error) {
	if !detached {
		if symlinks, err = config.ExpandSymlink(root, cfg); err != nil {
			return symlinks, copyDirs, err
		}
	}
	if cfg.ShouldCopyDirs(detached) {
		copyDirs, err = config.ExpandCopyDirs(root, cfg)
	}
	return symlinks, copyDirs, err
}

// syncRun collects what the file steps of one sync do or skip.
type syncRun struct {
	root string
	// dir is the directory in the worktree that corresponds to root.
	dir       string
	ops       syncFiles
	result    syncResult
	conflicts []syncConflict
}

func (r *syncRun) skipUnexpanded(symlinks, copyDirs []config.PathExpansionWarning, quiet bool) {
	symlinks = actionableExpansionWarnings(symlinks)
	copyDirs = actionableExpansionWarnings(copyDirs)
	r.result.SkippedSymlinks = append(r.result.SkippedSymlinks, expansionWarningValues(symlinks)...)
	r.result.SkippedCopyDirs = append(r.result.SkippedCopyDirs, expansionWarningValues(copyDirs)...)
	r.conflicts = append(r.conflicts, expansionConflicts("symlink", symlinks)...)
	r.conflicts = append(r.conflicts, expansionConflicts("copyDir", copyDirs)...)
	if !quiet {
		printExpansionWarnings("symlink", symlinks)
		printExpansionWarnings("copyDir", copyDirs)
	}
}

// createSymlinks reports whether a real destination blocked any link.
func (r *syncRun) createSymlinks(names []string) (bool, error) {
	blocked := false
	for _, name := range names {
		created, err := r.ops.Symlink(r.root, r.dir, name)
		if errors.Is(err, files.ErrSymlinkDestinationConflict) {
			r.result.SkippedSymlinks = append(r.result.SkippedSymlinks, name)
			r.conflicts = append(r.conflicts, syncConflict{Kind: "symlink", Path: name, Reason: "destination already exists and is not a symlink"})
			blocked = true
			continue
		}
		if err != nil {
			return blocked, fmt.Errorf("symlink %s: %w", name, err)
		}
		if created {
			r.result.Symlinked = append(r.result.Symlinked, name)
		}
	}
	return blocked, nil
}

func (r *syncRun) copyDirs(names []string) error {
	for _, name := range names {
		dst := filepath.Join(r.dir, name)
		if found, err := r.ops.Exists(dst); err != nil {
			return err
		} else if found {
			r.result.SkippedCopyDirs = append(r.result.SkippedCopyDirs, name)
			r.conflicts = append(r.conflicts, syncConflict{Kind: "copyDir", Path: name, Reason: "destination already exists"})
			continue
		}

		copied, err := r.ops.CopyDir(filepath.Join(r.root, name), dst)
		if err != nil {
			return fmt.Errorf("copy %s: %w", name, err)
		}
		if copied {
			r.result.CopiedDirs = append(r.result.CopiedDirs, name)
		}
	}
	return nil
}

// setCopiedEnvPort applies portEnv and the variables of the named ports in
// state to the .env files that this sync copied.
// If that fails, it removes the copies: a later sync skips files that already
// exist, so they would otherwise keep the port of the main worktree.
func setCopiedEnvPort(cfg config.Config, dir string, port int, named map[string]int, copied []string) error {
	err := setEnvVars(dir, copied, portEnvValues(cfg, port, named))
	if err == nil {
		return nil
	}
	errs := []error{fmt.Errorf("set port in .env files: %w", err)}
	for _, rel := range copied {
		if rmErr := os.Remove(filepath.Join(dir, rel)); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
			errs = append(errs, rmErr)
		}
	}
	return errors.Join(errs...)
}

func syncManagedWorktree(root string, cfg config.Config, s *state.State, alias string, entry state.WorktreeEntry, quiet, reattach bool) (syncResult, error) {
	result, _, err := applySyncFiles(root, cfg, alias, entry, quiet, reattach, diskSyncFiles{})
	if err != nil {
		return result, err
	}
	dir := result.dir
	if err := setCopiedEnvPort(cfg, dir, entry.Port, entry.Ports, result.CopiedEnv); err != nil {
		return result, err
	}

	if syncHooks {
		hookStdout := io.Writer(os.Stdout)
		if quiet {
			hookStdout = os.Stderr
		}
		env := groveEnv(cfg, alias, entry.Branch, entry.Path, entry.Port, entry.Ports)
		for i, command := range cfg.AfterCreate {
			if err := runShellIO(command.Run, filepath.Join(dir, command.Dir), env, hookStdout, os.Stderr); err != nil {
				return result, fmt.Errorf("afterCreate command %d failed: %w", i+1, err)
			}
			result.RanHooks = append(result.RanHooks, command.String())
		}
	}

	configHash, err := config.SetupHash(cfg)
	if err != nil {
		return result, err
	}
	finalDetached := result.Detached
	if entry.ConfigHash != configHash || entry.Detached != finalDetached {
		if err := updateManagedState(root, s, func(latest *state.State) error {
			current, ok := latest.Get(alias)
			if !ok {
				return fmt.Errorf("state entry %q disappeared while syncing", alias)
			}
			if current.Path != entry.Path || current.Branch != entry.Branch {
				return fmt.Errorf("state entry %q changed while syncing — retry", alias)
			}
			current.ConfigHash = configHash
			if reattach {
				current.Detached = finalDetached
			}
			latest.Worktrees[alias] = current
			return nil
		}); err != nil {
			return result, err
		}
		result.UpdatedConfigHash = entry.ConfigHash != configHash
	}

	return result, nil
}

func printSyncResult(result syncResult) {
	mode := ""
	if result.Detached {
		mode = " (detached)"
	}
	fmt.Printf("Synced %q%s.\n", result.Alias, mode)
	printSyncList("copied env", result.CopiedEnv)
	printSyncList("symlinked", result.Symlinked)
	printSyncList("copied dirs", result.CopiedDirs)
	printSyncList("skipped symlinks", result.SkippedSymlinks)
	printSyncList("skipped copyDirs", result.SkippedCopyDirs)
	printSyncList("ran hooks", result.RanHooks)
	if result.UpdatedConfigHash {
		fmt.Println("  ✓ updated config hash")
	}
}

func printSyncList(label string, values []string) {
	if len(values) == 0 {
		return
	}
	fmt.Printf("  ✓ %s: %s\n", label, strings.Join(values, ", "))
}
