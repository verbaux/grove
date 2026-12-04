package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/verbaux/grove/internal/config"
	"github.com/verbaux/grove/internal/state"
)

func runJSON(t *testing.T, fn func() error) (stdout, stderr string, err error) {
	t.Helper()
	stderr, err = captureStderr(t, func() error {
		var runErr error
		stdout, runErr = captureStdout(t, fn)
		return runErr
	})
	return stdout, stderr, err
}

func decodeObject(t *testing.T, out string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(out), &m); err != nil {
		t.Fatalf("stdout is not a single JSON object: %v\n%s", err, out)
	}
	return m
}

func TestProtectAndUnprotectJSON(t *testing.T) {
	setupIntegrationRepo(t, baseConfig())
	if err := createWithFlags(t, "feature/x", "x"); err != nil {
		t.Fatal(err)
	}
	protectJSON = true
	t.Cleanup(func() { protectJSON = false })

	out, _, err := runJSON(t, func() error { return runProtect(protectCmd, []string{"x"}) })
	if err != nil {
		t.Fatal(err)
	}
	if m := decodeObject(t, out); m["alias"] != "x" || m["protected"] != true || m["branch"] != "feature/x" {
		t.Fatalf("protect JSON = %v", m)
	}
	out, _, err = runJSON(t, func() error { return runUnprotect(unprotectCmd, []string{"x"}) })
	if err != nil {
		t.Fatal(err)
	}
	if m := decodeObject(t, out); m["protected"] != false {
		t.Fatalf("unprotect JSON = %v, want protected=false present", m)
	}
}

func TestNoteJSONShowSetAndClear(t *testing.T) {
	setupIntegrationRepo(t, baseConfig())
	if err := createWithFlags(t, "feature/x", "x"); err != nil {
		t.Fatal(err)
	}
	noteJSON = true
	t.Cleanup(func() { noteJSON, noteClear = false, false })

	out, _, err := runJSON(t, func() error { return runNote(noteCmd, []string{"x"}) })
	if err != nil {
		t.Fatal(err)
	}
	if m := decodeObject(t, out); m["note"] != nil || m["alias"] != "x" {
		t.Fatalf("show without a note: JSON = %v, want note omitted", m)
	}
	out, _, err = runJSON(t, func() error { return runNote(noteCmd, []string{"x", "fix", "login"}) })
	if err != nil {
		t.Fatal(err)
	}
	if m := decodeObject(t, out); m["note"] != "fix login" || m["alias"] != "x" {
		t.Fatalf("set JSON = %v", m)
	}
	out, _, err = runJSON(t, func() error { return runNote(noteCmd, []string{"x"}) })
	if err != nil {
		t.Fatal(err)
	}
	if m := decodeObject(t, out); m["note"] != "fix login" {
		t.Fatalf("show JSON = %v", m)
	}
	noteClear = true
	out, _, err = runJSON(t, func() error { return runNote(noteCmd, []string{"x"}) })
	if err != nil {
		t.Fatal(err)
	}
	if m := decodeObject(t, out); m["note"] != nil {
		t.Fatalf("cleared JSON = %v, want note omitted", m)
	}
}

func setAdoptFlags(t *testing.T, jsonOut bool, name string) {
	t.Helper()
	adoptJSON, adoptName = jsonOut, name
	t.Cleanup(func() { adoptJSON, adoptName = false, "" })
}

func TestAdoptJSONNeverPromptsAndHonorsName(t *testing.T) {
	repo := setupIntegrationRepo(t, baseConfig())
	one := addOrphan(t, repo, "orphan-one")
	addOrphan(t, repo, "orphan-two")
	setAdoptFlags(t, true, "")
	noInput(t)

	out, stderr, err := runJSON(t, func() error { return runAdopt(adoptCmd, nil) })
	if err == nil || !strings.Contains(err.Error(), "pass a branch or path") {
		t.Fatalf("err = %v, want guidance to pass a branch or path", err)
	}
	if out != "" || !strings.Contains(stderr, "Multiple orphan worktrees found") {
		t.Fatalf("stdout=%q stderr=%q, want empty stdout and the list on stderr", out, stderr)
	}

	adoptName = "custom"
	out, _, err = runJSON(t, func() error { return runAdopt(adoptCmd, []string{"orphan-one"}) })
	if err != nil {
		t.Fatal(err)
	}
	m := decodeObject(t, out)
	if m["alias"] != "custom" || m["branch"] != "orphan-one" || m["port"] == nil {
		t.Fatalf("adopt JSON = %v", m)
	}
	if got := filepath.Base(m["path"].(string)); got != filepath.Base(one) {
		t.Fatalf("path = %v, want %s", m["path"], one)
	}
	if s, _ := state.Load(repo); len(s.Worktrees) != 1 {
		t.Fatalf("state has %d entries, want 1", len(s.Worktrees))
	}
}

func TestAdoptNameSkipsAliasPrompt(t *testing.T) {
	repo := setupIntegrationRepo(t, baseConfig())
	addOrphan(t, repo, "orphan-one")
	setAdoptFlags(t, false, "picked")
	noInput(t)

	if _, err := captureStdout(t, func() error { return runAdopt(adoptCmd, nil) }); err != nil {
		t.Fatal(err)
	}
	if s, _ := state.Load(repo); func() bool { _, ok := s.Get("picked"); return !ok }() {
		t.Fatalf("alias picked was not adopted: %v", s.Worktrees)
	}
}

func setRemoveFlags(t *testing.T, jsonOut, force, deleteBranch bool) {
	t.Helper()
	removeJSON, removeForce, removeDeleteBranch, removeIncludeProtected = jsonOut, force, deleteBranch, false
	t.Cleanup(func() { removeJSON, removeForce, removeDeleteBranch = false, false, false })
}

func TestRemoveJSONKeepsStdoutCleanAndReportsBranchDeletion(t *testing.T) {
	cfg := baseConfig()
	cfg.BeforeRemove = config.HookCommands{"echo noisy-before"}
	cfg.AfterRemove = config.HookCommands{"echo noisy-after"}
	repo := setupIntegrationRepo(t, cfg)
	if err := createWithFlags(t, "feature/x", "x"); err != nil {
		t.Fatal(err)
	}
	setRemoveFlags(t, true, false, true)

	out, stderr, err := runJSON(t, func() error { return runRemove(removeCmd, []string{"x"}) })
	if err != nil {
		t.Fatal(err)
	}
	m := decodeObject(t, out)
	if m["alias"] != "x" || m["branch"] != "feature/x" || m["branchDeleted"] != true || m["orphan"] != nil || m["port"] == nil {
		t.Fatalf("remove JSON = %v", m)
	}
	if !strings.Contains(stderr, "noisy-before") || !strings.Contains(stderr, "noisy-after") {
		t.Fatalf("hook output missing from stderr: %q", stderr)
	}
	if s, _ := state.Load(repo); len(s.Worktrees) != 0 {
		t.Fatalf("state has %d entries, want 0", len(s.Worktrees))
	}
}

func TestRemoveJSONRefusesDirtyWorktreeWithoutForce(t *testing.T) {
	repo := setupIntegrationRepo(t, baseConfig())
	if err := createWithFlags(t, "feature/x", "x"); err != nil {
		t.Fatal(err)
	}
	s, _ := state.Load(repo)
	if err := os.WriteFile(filepath.Join(s.Worktrees["x"].Path, "wip.txt"), []byte("wip\n"), 0644); err != nil {
		t.Fatal(err)
	}
	setRemoveFlags(t, true, false, false)

	out, _, err := runJSON(t, func() error { return runRemove(removeCmd, []string{"x"}) })
	if err == nil || !strings.Contains(err.Error(), "--json does not prompt") || !strings.Contains(err.Error(), "--force") {
		t.Fatalf("err = %v, want JSON-mode refusal naming --force", err)
	}
	if out != "" {
		t.Fatalf("stdout = %q, want empty on refusal", out)
	}
	if _, statErr := os.Stat(s.Worktrees["x"].Path); statErr != nil {
		t.Fatalf("worktree removed despite refusal: %v", statErr)
	}

	removeForce = true
	out, _, err = runJSON(t, func() error { return runRemove(removeCmd, []string{"x"}) })
	if err != nil {
		t.Fatal(err)
	}
	if m := decodeObject(t, out); m["alias"] != "x" {
		t.Fatalf("remove JSON = %v", m)
	}
}

func TestRemoveJSONOrphan(t *testing.T) {
	repo := setupIntegrationRepo(t, baseConfig())
	path := addOrphan(t, repo, "orphan-one")
	setRemoveFlags(t, true, false, false)

	out, _, err := runJSON(t, func() error { return runRemove(removeCmd, []string{"orphan-one"}) })
	if err != nil {
		t.Fatal(err)
	}
	m := decodeObject(t, out)
	if m["orphan"] != true || m["alias"] != nil || m["branch"] != "orphan-one" {
		t.Fatalf("remove JSON = %v", m)
	}
	if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
		t.Fatalf("orphan worktree still exists: %v", statErr)
	}
}

func TestRemoveJSONReportsRemovalWhenAfterRemoveFails(t *testing.T) {
	cfg := baseConfig()
	cfg.AfterRemove = config.HookCommands{"exit 1"}
	repo := setupIntegrationRepo(t, cfg)
	if err := createWithFlags(t, "feature/x", "x"); err != nil {
		t.Fatal(err)
	}
	setRemoveFlags(t, true, false, false)

	out, _, err := runJSON(t, func() error { return runRemove(removeCmd, []string{"x"}) })
	if err == nil || !strings.Contains(err.Error(), "afterRemove") {
		t.Fatalf("err = %v, want afterRemove failure", err)
	}
	if m := decodeObject(t, out); m["alias"] != "x" {
		t.Fatalf("JSON must report the removal that happened: %v", m)
	}
	if s, _ := state.Load(repo); len(s.Worktrees) != 0 {
		t.Fatalf("state has %d entries, want 0", len(s.Worktrees))
	}
}
