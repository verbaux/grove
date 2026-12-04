package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/verbaux/grove/internal/config"
	"github.com/verbaux/grove/internal/state"
)

func TestStatusJSONReportsDirtyAndConfigDrift(t *testing.T) {
	dir := setupIntegrationRepo(t, config.Config{
		WorktreeDir: "../",
		Prefix:      "testproject",
		Symlink:     []string{},
		AfterCreate: nil,
	})

	createName = "status-drift"
	createFrom = ""
	createDetach = false
	createJSON = false
	t.Cleanup(func() { createName = "" })
	if err := runCreate(createCmd, []string{"feature/status-drift"}); err != nil {
		t.Fatal(err)
	}

	s, err := state.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	entry, ok := s.Get("status-drift")
	if !ok {
		t.Fatal("expected status-drift entry")
	}
	if err := os.WriteFile(filepath.Join(entry.Path, "dirty.txt"), []byte("dirty\n"), 0644); err != nil {
		t.Fatal(err)
	}

	if err := config.Save(dir, config.Config{
		WorktreeDir: "../",
		Prefix:      "testproject",
		Symlink:     []string{"node_modules"},
		AfterCreate: nil,
	}); err != nil {
		t.Fatal(err)
	}

	statusJSON = true
	t.Cleanup(func() { statusJSON = false })
	out, err := captureStdout(t, func() error {
		return runStatus(statusCmd, nil)
	})
	if err != nil {
		t.Fatal(err)
	}

	var result statusJSONResult
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatalf("status --json output is not valid JSON: %v\n%s", err, out)
	}
	if result.Base != "main" {
		t.Fatalf("Base = %q, want main", result.Base)
	}
	if result.Summary.Total != 1 || result.Summary.Dirty != 1 || result.Summary.ConfigDrift != 1 {
		t.Fatalf("unexpected summary: %+v", result.Summary)
	}
	if len(result.Worktrees) != 1 {
		t.Fatalf("expected one worktree, got %+v", result.Worktrees)
	}
	row := result.Worktrees[0]
	if row.Alias != "status-drift" {
		t.Fatalf("Alias = %q, want status-drift", row.Alias)
	}
	if row.WorktreeStatus != "1 untracked" {
		t.Fatalf("WorktreeStatus = %q, want 1 untracked", row.WorktreeStatus)
	}
	if row.ConfigStatus != "drift" {
		t.Fatalf("ConfigStatus = %q, want drift", row.ConfigStatus)
	}
	if row.PortStatus == "" || row.Freshness == "" {
		t.Fatalf("expected port and freshness status, got %+v", row)
	}
}

func TestStatusHumanNoManagedWorktrees(t *testing.T) {
	setupIntegrationRepo(t, config.Config{
		WorktreeDir: "../",
		Prefix:      "testproject",
	})

	statusJSON = false
	out, err := captureStdout(t, func() error {
		return runStatus(statusCmd, nil)
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "No managed worktrees.") {
		t.Fatalf("expected empty status message, got %q", out)
	}
}

func TestStatusHumanNoManagedWorktreesSuggestsDoctorFixForOrphans(t *testing.T) {
	out, err := captureStdout(t, func() error {
		printStatus(statusJSONResult{Summary: statusSummary{Orphans: 1}})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "run 'grove adopt' or 'grove doctor --fix'") {
		t.Fatalf("expected actionable orphan repair hint, got %q", out)
	}
}

func TestStatusOutputsWorktreeNote(t *testing.T) {
	root := setupIntegrationRepo(t, baseConfig())
	createName, createFrom, createDetach, createJSON = "", "", false, false
	if err := runCreate(createCmd, []string{"feature/noted-status"}); err != nil {
		t.Fatal(err)
	}
	if err := state.Update(root, func(latest *state.State) error {
		if err := latest.SetNote("noted-status", "blocked by upstream"); err != nil {
			return err
		}
		return latest.SetDetached("noted-status", true)
	}); err != nil {
		t.Fatal(err)
	}
	loaded, err := state.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	entry, _ := loaded.Get("noted-status")
	t.Cleanup(func() { cleanupWorktree(t, root, entry.Path) })

	statusJSON = true
	t.Cleanup(func() { statusJSON = false })
	jsonOut, err := captureStdout(t, func() error { return runStatus(statusCmd, nil) })
	if err != nil {
		t.Fatal(err)
	}
	var result statusJSONResult
	if err := json.Unmarshal([]byte(jsonOut), &result); err != nil {
		t.Fatalf("status JSON invalid: %v\n%s", err, jsonOut)
	}
	if len(result.Worktrees) != 1 || result.Worktrees[0].Note != "blocked by upstream" || !result.Worktrees[0].Detached {
		t.Fatalf("status JSON omitted note: %+v", result.Worktrees)
	}
	if result.Worktrees[0].SymlinkStatus != "detached" || result.Summary.SymlinkIssues != 0 {
		t.Fatalf("detached worktree reported symlink issues: %+v", result)
	}

	statusJSON = false
	humanOut, err := captureStdout(t, func() error { return runStatus(statusCmd, nil) })
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(humanOut, "NOTE") || !strings.Contains(humanOut, "blocked by upstream") || !strings.Contains(humanOut, "detached") {
		t.Fatalf("human status omitted note column: %q", humanOut)
	}
}

func TestStatusHelpersReportSymlinkAndPortIssues(t *testing.T) {
	dir := t.TempDir()
	if err := os.Symlink("/definitely/missing/target", filepath.Join(dir, "node_modules")); err != nil {
		t.Fatal(err)
	}

	if got, _ := symlinkStatus(dir, dir, []string{"node_modules", ".husky/_"}); got != "1 broken, 1 missing" {
		t.Fatalf("symlinkStatus = %q, want broken and missing counts", got)
	}
	if got := portStatus(state.WorktreeEntry{Port: 3001}, map[int]int{3001: 2}); got != "collision on 3001" {
		t.Fatalf("portStatus = %q, want collision on 3001", got)
	}
	if got := isDirtyStatus("stale"); got {
		t.Fatal("stale state should not count as dirty worktree changes")
	}
}

func TestStatusUsesConfiguredBaseBranch(t *testing.T) {
	repo := setupIntegrationRepo(t, config.Config{WorktreeDir: "../", Prefix: "testproject", BaseBranch: "develop"})
	gitInRepo(t, repo, "branch", "develop")

	statusJSON = true
	t.Cleanup(func() { statusJSON = false })
	out, err := captureStdout(t, func() error { return runStatus(statusCmd, nil) })
	if err != nil {
		t.Fatal(err)
	}
	var result statusJSONResult
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatalf("status --json output is not valid JSON: %v\n%s", err, out)
	}
	if result.Base != "develop" {
		t.Fatalf("Base = %q, want develop", result.Base)
	}
}

func TestStatusChecksSymlinkDestination(t *testing.T) {
	cfg := baseConfig()
	cfg.Symlink = []string{"deps"}
	root := setupIntegrationRepo(t, cfg)
	expected := filepath.Join(root, "deps")
	if err := os.Mkdir(expected, 0755); err != nil {
		t.Fatal(err)
	}
	path := createManagedRemoveTestWorktree(t, root, "auth", "feature/auth", false)
	link := filepath.Join(path, "deps")
	relative, err := filepath.Rel(path, expected)
	if err != nil {
		t.Fatal(err)
	}
	wrong := t.TempDir()
	t.Cleanup(func() { statusJSON = false })
	for _, target := range []string{relative, wrong} {
		if err := os.Remove(link); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		statusJSON = true
		out, err := captureStdout(t, func() error { return runStatus(statusCmd, []string{"auth"}) })
		if err != nil {
			t.Fatal(err)
		}
		var result struct {
			Summary   statusSummary
			Worktrees []struct {
				SymlinkStatus     string
				SymlinkMismatches json.RawMessage
			}
		}
		if err := json.Unmarshal([]byte(out), &result); err != nil {
			t.Fatal(err)
		}
		if len(result.Worktrees) != 1 {
			t.Fatalf("unexpected rows: %s", out)
		}
		row := result.Worktrees[0]
		if target == relative {
			if row.SymlinkStatus != "ok" || row.SymlinkMismatches != nil || result.Summary.SymlinkIssues != 0 {
				t.Fatalf("healthy link: %s", out)
			}
			continue
		}
		var details []map[string]string
		if row.SymlinkStatus != "1 misdirected" || result.Summary.SymlinkIssues != 1 {
			t.Fatalf("unexpected summary: %s", out)
		}
		if err := json.Unmarshal(row.SymlinkMismatches, &details); err != nil {
			t.Fatal(err)
		}
		if len(details) != 1 || details[0]["name"] != "deps" || details[0]["actual"] != wrong || details[0]["expected"] != expected {
			t.Fatalf("unexpected mismatch: %v", details)
		}
	}
	statusJSON = false
	out, err := captureStdout(t, func() error { return runStatus(statusCmd, []string{"auth"}) })
	if err != nil {
		t.Fatal(err)
	}
	table, details, ok := strings.Cut(out, "Misdirected symlinks:\n")
	if !ok || !strings.Contains(table, "1 misdirected") || strings.Contains(table, wrong) || strings.Contains(table, expected) || details != fmt.Sprintf("  auth: deps → %s (expected %s)\n", wrong, expected) {
		t.Fatalf("unexpected status output:\n%s", out)
	}
}

func TestStatusSelectsOnlyManagedWorktree(t *testing.T) {
	root := setupIntegrationRepo(t, baseConfig())
	createManagedRemoveTestWorktree(t, root, "one", "feature/one", false)
	createManagedRemoveTestWorktree(t, root, "two", "feature/two", false)
	gitInRepo(t, root, "worktree", "add", "-b", "orphan", filepath.Join(t.TempDir(), "orphan"))
	statusJSON = true
	t.Cleanup(func() { statusJSON = false })
	out, err := captureStdout(t, func() error { return runStatus(statusCmd, []string{"two"}) })
	if err != nil {
		t.Fatal(err)
	}
	var result statusJSONResult
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatal(err)
	}
	if result.Summary.Total != 1 || len(result.Worktrees) != 1 || result.Worktrees[0].Alias != "two" {
		t.Fatalf("unexpected selection: %+v", result)
	}
	for _, query := range []string{"1", "orphan", "unknown"} {
		if err := runStatus(statusCmd, []string{query}); err == nil || err.Error() != fmt.Sprintf("no managed worktree matching %q", query) {
			t.Errorf("status %q: %v", query, err)
		}
	}
}
