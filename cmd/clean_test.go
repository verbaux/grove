package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/verbaux/grove/internal/state"
)

func TestCleanDryRunSubmodule(t *testing.T) {
	root := setupIntegrationRepo(t, baseConfig())
	sub := t.TempDir()
	gitInRepo(t, sub, "init")
	gitInRepo(t, sub, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "--allow-empty", "-m", "initial")
	gitInRepo(t, root, "-c", "protocol.file.allow=always", "submodule", "add", sub, "vendor/sub")
	gitInRepo(t, root, "commit", "-am", "add submodule")
	managed := createManagedRemoveTestWorktree(t, root, "managed", "feature/managed", false)
	orphan := filepath.Join(t.TempDir(), "orphan")
	gitInRepo(t, root, "worktree", "add", "-b", "orphan", orphan)
	for _, path := range []string{managed, orphan} {
		gitInRepo(t, path, "-c", "protocol.file.allow=always", "submodule", "update", "--init")
	}
	cleanDryRun, cleanJSON, cleanForce = true, true, false
	t.Cleanup(func() { cleanDryRun, cleanJSON, cleanForce = false, false, false })
	for _, force := range []bool{false, true} {
		cleanForce = force
		out, err := captureStdout(t, func() error { return runClean(cleanCmd, nil) })
		if err != nil {
			t.Fatal(err)
		}
		var plan struct {
			DryRun              bool
			Candidates, Orphans []map[string]string
		}
		if err := json.Unmarshal([]byte(out), &plan); err != nil {
			t.Fatal(err)
		}
		if !plan.DryRun || len(plan.Candidates) != 1 || plan.Candidates[0]["branch"] != "feature/managed" || len(plan.Orphans) != 1 || plan.Orphans[0]["branch"] != "orphan" {
			t.Fatalf("unexpected preview: %+v", plan)
		}
		row := plan.Orphans[0]
		if _, ok := row["alias"]; ok {
			t.Fatalf("orphan has alias: %v", row)
		}
		if normalizeWorktreePath(row["path"]) != normalizeWorktreePath(orphan) || row["status"] != "clean" {
			t.Fatalf("unexpected orphan path or status: %v", row)
		}
		for _, row := range append(plan.Candidates, plan.Orphans...) {
			if strings.Contains(row["reason"], "--force") == force {
				t.Fatalf("force=%v, unexpected reason for %s: %q", force, row["branch"], row["reason"])
			}
		}
	}
	for _, path := range []string{managed, orphan} {
		if _, err := os.Stat(filepath.Join(path, ".git")); err != nil {
			t.Fatal(err)
		}
	}
	s, err := state.Load(root)
	if err != nil || !s.AliasExists("managed") {
		t.Fatalf("state after preview: %+v, %v", s, err)
	}
	cleanDryRun = false
	if err := runClean(cleanCmd, nil); err == nil || !strings.Contains(err.Error(), "--json requires --dry-run") {
		t.Fatalf("unexpected validation result: %v", err)
	}
}

func TestCleanDryRunContinuesAfterBrokenWorktree(t *testing.T) {
	root := setupIntegrationRepo(t, baseConfig())
	broken := createManagedRemoveTestWorktree(t, root, "broken", "feature/broken", false)
	createManagedRemoveTestWorktree(t, root, "healthy", "feature/healthy", false)
	if err := os.WriteFile(filepath.Join(broken, ".git"), []byte("gitdir: missing-gitdir\n"), 0644); err != nil {
		t.Fatal(err)
	}

	cleanDryRun, cleanJSON = true, true
	t.Cleanup(func() { cleanDryRun, cleanJSON = false, false })
	out, err := captureStdout(t, func() error { return runClean(cleanCmd, nil) })
	if err != nil {
		t.Fatal(err)
	}
	var plan struct {
		Candidates []struct{ Alias, Reason string }
	}
	if err := json.Unmarshal([]byte(out), &plan); err != nil {
		t.Fatal(err)
	}
	if len(plan.Candidates) != 2 {
		t.Fatalf("unexpected candidates: %+v", plan.Candidates)
	}
	for _, row := range plan.Candidates {
		switch row.Alias {
		case "broken":
			if !strings.Contains(row.Reason, "cannot verify removal:") || !strings.Contains(row.Reason, "rev-parse") {
				t.Errorf("missing Git failure: %q", row.Reason)
			}
		case "healthy":
			if row.Reason != "" {
				t.Errorf("healthy worktree: %s", row.Reason)
			}
		default:
			t.Errorf("unexpected alias %q", row.Alias)
		}
	}
}
