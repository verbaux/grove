package cmd

import (
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/spf13/cobra"
	"github.com/verbaux/grove/internal/config"
	"github.com/verbaux/grove/internal/git"
	"github.com/verbaux/grove/internal/state"
)

var (
	cleanDryRun, cleanJSON bool
	cleanForce             bool
	cleanIncludeProtected  bool
)

func init() {
	rootCmd.AddCommand(cleanCmd)
	cleanCmd.Flags().BoolVar(&cleanDryRun, "dry-run", false, "preview managed and orphan cleanup without removing worktrees")
	cleanCmd.Flags().BoolVar(&cleanJSON, "json", false, "print dry-run result as JSON")
	cleanCmd.Flags().BoolVar(&cleanForce, "force", false, "remove despite uncommitted changes or initialized submodules")
	cleanCmd.Flags().BoolVar(&cleanIncludeProtected, "include-protected", false, "include protected worktrees")
}

var cleanCmd = &cobra.Command{
	Use:   "clean",
	Short: "Remove all worktrees except the main one",
	Long: `Remove all grove-managed worktrees, keeping the main working tree intact.

Shows a list of what will be removed and asks for confirmation.
Use --dry-run to preview managed and orphan worktrees, or --dry-run --json
to read the preview as JSON.
Use --force to remove despite uncommitted changes or initialized submodules.`,
	RunE: runClean,
}

func runClean(cmd *cobra.Command, args []string) error {
	if cleanJSON && !cleanDryRun {
		return fmt.Errorf("--json requires --dry-run")
	}
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}

	root, err := config.FindRoot(cwd)
	if err != nil {
		return err
	}

	s, err := state.Load(root)
	if err != nil {
		return err
	}
	cfg, err := config.Load(root)
	if err != nil {
		return err
	}

	aliases := make([]string, 0, len(s.Worktrees))
	for alias := range s.Worktrees {
		aliases = append(aliases, alias)
	}
	sort.Strings(aliases)

	toRemove := []pruneCandidate{}
	skipped := []pruneSkipped{}
	var dirty []string
	for _, alias := range aliases {
		entry := s.Worktrees[alias]
		if entry.Protected && !cleanIncludeProtected {
			skipped = append(skipped, pruneSkipped{Alias: alias, Branch: entry.Branch, Reason: "protected"})
			continue
		}
		status := worktreeStatus(entry.Path)
		toRemove = append(toRemove, pruneCandidate{Alias: alias, Branch: entry.Branch, Path: entry.Path, Port: entry.Port, Protected: entry.Protected, Status: status})
		if hasUncommittedWork(status) {
			dirty = append(dirty, fmt.Sprintf("  %s (%s)", alias, status))
		}
	}
	if cleanDryRun {
		return previewClean(s, toRemove, skipped)
	}
	for _, wt := range skipped {
		fmt.Printf("  skipping protected worktree %s — pass --include-protected to remove\n", wt.Alias)
	}
	if len(toRemove) == 0 {
		if len(s.Worktrees) == 0 {
			fmt.Println("No managed worktrees to clean.")
		} else {
			fmt.Println("No removable managed worktrees.")
		}
		if _, err := cleanOrphans(s, cleanForce); err != nil {
			return err
		}
		return nil
	}

	if len(dirty) > 0 && !cleanForce {
		fmt.Println("The following worktrees have uncommitted changes:")
		fmt.Println(strings.Join(dirty, "\n"))
		fmt.Println()
	}

	fmt.Println("Will remove:")
	for _, wt := range toRemove {
		fmt.Printf("  %s → %s\n", wt.Alias, wt.Path)
	}
	fmt.Println()

	dirtyConfirmed := false
	if len(dirty) > 0 && !cleanForce {
		answer := prompt("Some worktrees have changes. Remove all anyway? [y/N]", "n")
		if answer != "y" && answer != "Y" {
			fmt.Println("Aborted.")
			return nil
		}
		dirtyConfirmed = true
	} else {
		answer := prompt(fmt.Sprintf("Remove %d worktree(s)? [y/N]", len(toRemove)), "n")
		if answer != "y" && answer != "Y" {
			fmt.Println("Aborted.")
			return nil
		}
	}

	// If one removal fails, keep going — state stays consistent with what was actually removed.
	var removed int
	var removalFailures []error
	for _, wt := range toRemove {
		force, err := forceForRemoval(wt.Path, wt.Status, cleanForce, dirtyConfirmed)
		if err != nil {
			fmt.Fprintf(os.Stderr, "  failed to remove %q: %v\n", wt.Alias, err)
			removalFailures = append(removalFailures, err)
			continue
		}
		ok, err := removeManagedWorktree(root, cfg, &s, managedRemoveTarget{
			Alias:            wt.Alias,
			Branch:           wt.Branch,
			Path:             wt.Path,
			Port:             wt.Port,
			IncludeProtected: cleanIncludeProtected,
		}, force)
		if err != nil {
			fmt.Fprintf(os.Stderr, "  failed to remove %q: %v\n", wt.Alias, err)
			removalFailures = append(removalFailures, err)
			continue
		}
		if ok {
			removed++
		}
	}

	if err := git.PruneWorktrees(); err != nil {
		fmt.Fprintf(os.Stderr, "  warning: git worktree prune failed: %v\n", err)
	}

	fmt.Printf("\nRemoved %d of %d worktree(s).\n", removed, len(toRemove))

	// Phase 2: orphan worktrees (git knows, grove doesn't)
	if _, err := cleanOrphans(s, cleanForce); err != nil {
		var batchErr *batchRemovalError
		if !errors.As(err, &batchErr) {
			return err
		}
		removalFailures = append(removalFailures, batchErr.failures...)
	}

	return newBatchRemovalError(removalFailures)
}

func cleanOrphans(s state.State, force bool) (int, error) {
	orphans, err := findOrphans(s)
	if err != nil {
		return 0, err
	}

	if len(orphans) == 0 {
		return 0, nil
	}

	fmt.Printf("\nFound %d orphan worktree(s) not managed by grove:\n", len(orphans))

	var dirty []string
	statuses := make(map[string]string, len(orphans))
	for _, o := range orphans {
		status, err := git.Status(o.Path)
		if err != nil {
			status = "unknown"
		}
		statuses[o.Path] = status
		marker := ""
		if status != "clean" {
			marker = " (" + status + ")"
			dirty = append(dirty, o.Branch)
		}
		fmt.Printf("  %s → %s%s\n", o.Branch, o.Path, marker)
	}
	fmt.Println()

	dirtyConfirmed := false
	if len(dirty) > 0 && !force {
		answer := prompt("Some orphan worktrees have changes. Remove all anyway? [y/N]", "n")
		if answer != "y" && answer != "Y" {
			fmt.Println("Skipped orphan cleanup.")
			return 0, nil
		}
		dirtyConfirmed = true
	} else {
		answer := prompt(fmt.Sprintf("Remove %d orphan worktree(s)? [y/N]", len(orphans)), "n")
		if answer != "y" && answer != "Y" {
			fmt.Println("Skipped orphan cleanup.")
			return 0, nil
		}
	}

	var removed int
	var removalFailures []error
	for _, o := range orphans {
		orphanForce, err := forceForRemoval(o.Path, statuses[o.Path], force, dirtyConfirmed)
		if err != nil {
			fmt.Fprintf(os.Stderr, "  failed to remove orphan %q: %v\n", o.Branch, err)
			removalFailures = append(removalFailures, err)
			continue
		}
		if err := git.RemoveWorktree(o.Path, orphanForce); err != nil {
			fmt.Fprintf(os.Stderr, "  failed to remove orphan %q: %v\n", o.Branch, err)
			removalFailures = append(removalFailures, err)
			continue
		}
		removed++
		fmt.Printf("  ✓ removed orphan %s\n", o.Branch)
	}

	if removed > 0 {
		fmt.Printf("Removed %d orphan worktree(s).\n", removed)
	}
	return removed, newBatchRemovalError(removalFailures)
}

type cleanOrphanRow struct {
	Branch string `json:"branch"`
	Path   string `json:"path"`
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
}

func previewClean(s state.State, candidates []pruneCandidate, skipped []pruneSkipped) error {
	orphans, err := findOrphans(s)
	if err != nil {
		return err
	}
	for i := range candidates {
		row := &candidates[i]
		row.Reason = cleanPreviewReason(row.Path, row.Status)
	}
	orphanRows := make([]cleanOrphanRow, 0, len(orphans))
	for _, orphan := range orphans {
		status := worktreeStatus(orphan.Path)
		orphanRows = append(orphanRows, cleanOrphanRow{
			Branch: orphan.Branch, Path: orphan.Path, Status: status,
			Reason: cleanPreviewReason(orphan.Path, status),
		})
	}
	if cleanJSON {
		return printJSON(struct {
			DryRun     bool             `json:"dryRun"`
			Candidates []pruneCandidate `json:"candidates"`
			Orphans    []cleanOrphanRow `json:"orphans"`
			Skipped    []pruneSkipped   `json:"skipped"`
		}{true, candidates, orphanRows, skipped})
	}
	fmt.Printf("Cleanup preview: %d managed, %d orphan, %d skipped\n", len(candidates), len(orphanRows), len(skipped))
	for _, wt := range candidates {
		fmt.Printf("  managed %s → %s (%s)\n", wt.Alias, wt.Path, cleanPreviewStatus(wt.Status, wt.Reason))
	}
	for _, wt := range orphanRows {
		fmt.Printf("  orphan %s → %s (%s)\n", wt.Branch, wt.Path, cleanPreviewStatus(wt.Status, wt.Reason))
	}
	for _, wt := range skipped {
		fmt.Printf("  skipping %s (%s)\n", wt.Alias, wt.Reason)
	}
	return nil
}

func cleanPreviewReason(path, status string) string {
	if cleanForce || status == "stale" {
		return ""
	}
	err := ensureNoBlockingSubmodules(path)
	switch {
	case err == nil:
		return ""
	case errors.Is(err, git.ErrSubmoduleForceRequired):
		return "requires --force (initialized or retained submodule data)"
	case errors.Is(err, git.ErrSubmoduleSafetyUnknown):
		return err.Error()
	default:
		return "cannot verify removal: " + err.Error()
	}
}

func cleanPreviewStatus(status, reason string) string {
	if reason != "" {
		return status + ", " + reason
	}
	return status
}
