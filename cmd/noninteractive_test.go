package cmd

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/verbaux/grove/internal/state"
)

func noInput(t *testing.T) {
	t.Helper()
	reader = bufio.NewReader(strings.NewReader(""))
	t.Cleanup(func() { reader = nil })
}

func setCleanFlags(t *testing.T, yes, force bool) {
	t.Helper()
	cleanYes, cleanForce, cleanDryRun, cleanJSON, cleanIncludeProtected = yes, force, false, false, false
	t.Cleanup(func() { cleanYes, cleanForce = false, false })
}

func addOrphan(t *testing.T, repo, branch string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), branch)
	gitInRepo(t, repo, "worktree", "add", "-b", branch, path)
	return path
}

func TestCleanYesRemovesManagedWithoutPrompting(t *testing.T) {
	dir := setupIntegrationRepo(t, baseConfig())
	for _, name := range []string{"a", "b"} {
		if err := createWithFlags(t, "feature/"+name, name); err != nil {
			t.Fatal(err)
		}
	}
	noInput(t)
	setCleanFlags(t, true, false)

	if _, err := captureStdout(t, func() error { return runClean(cleanCmd, nil) }); err != nil {
		t.Fatal(err)
	}
	if s, _ := state.Load(dir); len(s.Worktrees) != 0 {
		t.Fatalf("state has %d entries, want 0", len(s.Worktrees))
	}
}

func TestCleanYesSkipsDirtyUnlessForced(t *testing.T) {
	dir := setupIntegrationRepo(t, baseConfig())
	for _, name := range []string{"tidy", "dirty"} {
		if err := createWithFlags(t, "feature/"+name, name); err != nil {
			t.Fatal(err)
		}
	}
	s, _ := state.Load(dir)
	if err := os.WriteFile(filepath.Join(s.Worktrees["dirty"].Path, "wip.txt"), []byte("wip\n"), 0644); err != nil {
		t.Fatal(err)
	}
	noInput(t)
	setCleanFlags(t, true, false)

	if _, err := captureStdout(t, func() error { return runClean(cleanCmd, nil) }); err != nil {
		t.Fatal(err)
	}
	s, _ = state.Load(dir)
	if _, ok := s.Get("tidy"); ok {
		t.Fatal("clean worktree was not removed")
	}
	if _, ok := s.Get("dirty"); !ok {
		t.Fatal("dirty worktree was removed without --force")
	}

	setCleanFlags(t, true, true)
	if _, err := captureStdout(t, func() error { return runClean(cleanCmd, nil) }); err != nil {
		t.Fatal(err)
	}
	if s, _ = state.Load(dir); len(s.Worktrees) != 0 {
		t.Fatalf("state has %d entries after --yes --force, want 0", len(s.Worktrees))
	}
}

func TestCleanWithoutInputFailsInsteadOfAborting(t *testing.T) {
	dir := setupIntegrationRepo(t, baseConfig())
	if err := createWithFlags(t, "feature/a", "a"); err != nil {
		t.Fatal(err)
	}
	noInput(t)
	setCleanFlags(t, false, false)

	_, err := captureStdout(t, func() error { return runClean(cleanCmd, nil) })
	if err == nil || !strings.Contains(err.Error(), "confirmation unavailable") || !strings.Contains(err.Error(), "--yes") {
		t.Fatalf("err = %v, want confirmation error naming --yes", err)
	}
	if s, _ := state.Load(dir); len(s.Worktrees) != 1 {
		t.Fatalf("worktree was removed: %d entries", len(s.Worktrees))
	}
}

func TestCleanAnsweringNoStillAbortsSuccessfully(t *testing.T) {
	dir := setupIntegrationRepo(t, baseConfig())
	if err := createWithFlags(t, "feature/a", "a"); err != nil {
		t.Fatal(err)
	}
	reader = bufio.NewReader(strings.NewReader("n\n"))
	t.Cleanup(func() { reader = nil })
	setCleanFlags(t, false, false)

	out, err := captureStdout(t, func() error { return runClean(cleanCmd, nil) })
	if err != nil || !strings.Contains(out, "Aborted.") {
		t.Fatalf("err=%v out=%q, want Aborted. and no error", err, out)
	}
	if s, _ := state.Load(dir); len(s.Worktrees) != 1 {
		t.Fatalf("worktree was removed: %d entries", len(s.Worktrees))
	}
}

func TestCleanOrphansYesAndWithoutInput(t *testing.T) {
	repo := setupIntegrationRepo(t, baseConfig())
	tidy := addOrphan(t, repo, "orphan-tidy")
	dirty := addOrphan(t, repo, "orphan-dirty")
	if err := os.WriteFile(filepath.Join(dirty, "wip.txt"), []byte("wip\n"), 0644); err != nil {
		t.Fatal(err)
	}

	noInput(t)
	setCleanFlags(t, false, false)
	if _, err := captureStdout(t, func() error { return runClean(cleanCmd, nil) }); err == nil || !strings.Contains(err.Error(), "--yes") {
		t.Fatalf("err = %v, want confirmation error for orphans", err)
	}
	if _, statErr := os.Stat(tidy); statErr != nil {
		t.Fatalf("orphan removed without confirmation: %v", statErr)
	}

	setCleanFlags(t, true, false)
	if _, err := captureStdout(t, func() error { return runClean(cleanCmd, nil) }); err != nil {
		t.Fatal(err)
	}
	if _, statErr := os.Stat(tidy); !os.IsNotExist(statErr) {
		t.Fatalf("clean orphan still exists: %v", statErr)
	}
	if _, statErr := os.Stat(dirty); statErr != nil {
		t.Fatalf("dirty orphan removed without --force: %v", statErr)
	}
}

func TestPruneWithoutInputFailsInsteadOfAborting(t *testing.T) {
	repo, paths := setupReviewPrune(t, map[string]int{"pr-5": 5}, "pr-5")
	pruneDryRun, pruneJSON = false, false
	noInput(t)

	_, err := captureStdout(t, func() error { return runPrune(pruneCmd, nil) })
	if err == nil || !strings.Contains(err.Error(), "confirmation unavailable") || !strings.Contains(err.Error(), "--yes") {
		t.Fatalf("err = %v, want confirmation error naming --yes", err)
	}
	if _, statErr := os.Stat(paths["pr-5"]); statErr != nil {
		t.Fatalf("worktree removed without confirmation: %v", statErr)
	}
	if s, _ := state.Load(repo); len(s.Worktrees) != 1 {
		t.Fatalf("state has %d entries, want 1", len(s.Worktrees))
	}
}

func TestTemplateSaveOverwriteNeedsForceWithoutInput(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	setupIntegrationRepo(t, baseConfig())
	if _, err := captureStdout(t, func() error { return runTemplateSave(templateSaveCmd, []string{"t1"}) }); err != nil {
		t.Fatal(err)
	}
	noInput(t)

	_, err := captureStdout(t, func() error { return runTemplateSave(templateSaveCmd, []string{"t1"}) })
	if err == nil || !strings.Contains(err.Error(), "--force") {
		t.Fatalf("err = %v, want confirmation error naming --force", err)
	}

	if err := templateSaveCmd.Flags().Set("force", "true"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = templateSaveCmd.Flags().Set("force", "false") })
	if _, err := captureStdout(t, func() error { return runTemplateSave(templateSaveCmd, []string{"t1"}) }); err != nil {
		t.Fatalf("--force overwrite failed: %v", err)
	}
}

func TestAdoptWithSeveralOrphansAndNoInputFails(t *testing.T) {
	repo := setupIntegrationRepo(t, baseConfig())
	addOrphan(t, repo, "orphan-one")
	addOrphan(t, repo, "orphan-two")
	noInput(t)

	_, err := captureStdout(t, func() error { return runAdopt(adoptCmd, nil) })
	if err == nil || !strings.Contains(err.Error(), "grove adopt <branch-or-path>") {
		t.Fatalf("err = %v, want guidance to pass a branch or path", err)
	}
	if s, _ := state.Load(repo); len(s.Worktrees) != 0 {
		t.Fatalf("an orphan was adopted: %d entries", len(s.Worktrees))
	}
}
