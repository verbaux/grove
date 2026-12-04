package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"github.com/verbaux/grove/internal/config"
	"github.com/verbaux/grove/internal/files"
	"github.com/verbaux/grove/internal/state"
)

var detachCopy bool

func init() {
	rootCmd.AddCommand(detachCmd)
	detachCmd.Flags().BoolVar(&detachCopy, "copy", false, "copy symlink targets before removing")
}

var detachCmd = &cobra.Command{
	Use:   "detach",
	Short: "Remove symlinks in the current worktree",
	Long: `Remove all symlinked directories in the current worktree so it
becomes fully independent.

By default, prompts whether to copy each symlink's contents.
Use --copy to copy all without prompting.

After detaching without copying, install dependencies manually.`,
	RunE: runDetach,
}

func runDetach(cmd *cobra.Command, args []string) error {
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}

	root, err := config.FindRoot(cwd)
	if err != nil {
		return err
	}

	cwd, err = filepath.EvalSymlinks(cwd)
	if err != nil {
		return err
	}

	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return err
	}

	s, err := state.Load(root)
	if err != nil {
		return err
	}

	var worktreeAlias, worktreePath string
	for alias, entry := range s.Worktrees {
		resolved, err := filepath.EvalSymlinks(entry.Path)
		if err != nil {
			continue
		}
		if cwd == resolved || isSubdir(cwd, resolved) {
			worktreeAlias = alias
			worktreePath = resolved
			break
		}
	}

	if worktreePath == "" {
		return fmt.Errorf("not inside a worktree — run this from a grove-managed worktree directory")
	}

	cfg, err := config.Load(root)
	if err != nil {
		return err
	}

	symlinks, err := config.ExpandSymlink(root, cfg)
	if err != nil {
		return err
	}
	printExpansionWarnings("symlink", actionableExpansionWarnings(symlinks.Warnings))
	setupDir, err := projectDir(root, worktreePath)
	if err != nil {
		return err
	}
	removed := 0
	removalFailures := 0
	for _, name := range symlinks.Paths {
		link := filepath.Join(setupDir, name)
		fi, err := os.Lstat(link)
		if err != nil {
			if !os.IsNotExist(err) {
				fmt.Printf("  ✗ could not inspect %s: %v\n", name, err)
				removalFailures++
			}
			continue
		}
		if fi.Mode()&os.ModeSymlink == 0 {
			continue
		}

		target, err := os.Readlink(link)
		if err != nil {
			fmt.Printf("  ✗ could not read symlink %s: %v\n", name, err)
			removalFailures++
			continue
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(filepath.Dir(link), target)
		}

		shouldCopy := detachCopy
		if !shouldCopy {
			answer := prompt(
				fmt.Sprintf("  %s → %s\n  Copy contents before removing? [y/N]", name, target),
				"n",
			)
			shouldCopy = strings.EqualFold(answer, "y") || strings.EqualFold(answer, "yes")
		}

		if err := os.Remove(link); err != nil {
			fmt.Printf("  ✗ could not remove %s: %v\n", name, err)
			removalFailures++
			continue
		}

		if shouldCopy {
			copied, err := files.CopyDir(target, link)
			if err != nil {
				fmt.Printf("  ✗ failed to copy %s: %v\n", name, err)
				removed++
				continue
			}
			if copied {
				fmt.Printf("  ✓ copied %s\n", name)
			}
		}

		fmt.Printf("  ✓ removed symlink %s\n", name)
		removed++
	}
	if removalFailures > 0 {
		if removed > 0 {
			return fmt.Errorf("%d symlink removal(s) failed after %d succeeded; detached mode was not recorded, so 'grove sync %s' will restore removed symlinks", removalFailures, removed, worktreeAlias)
		}
		return fmt.Errorf("%d symlink removal(s) failed; detached mode was not recorded", removalFailures)
	}
	if err := updateManagedState(root, &s, func(latest *state.State) error {
		return latest.SetDetached(worktreeAlias, true)
	}); err != nil {
		return err
	}

	if removed == 0 {
		fmt.Println("No symlinks found to remove.")
		return nil
	}

	fmt.Println()
	fmt.Println("Worktree detached.")
	return nil
}

func isSubdir(child, parent string) bool {
	rel, err := filepath.Rel(parent, child)
	if err != nil {
		return false
	}
	return rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
