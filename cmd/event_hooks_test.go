package cmd

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/verbaux/grove/internal/config"
	"github.com/verbaux/grove/internal/state"
)

// logHook returns a shell command that appends "<tag> event=<GROVE_EVENT>
// pr=<GROVE_PR> dir=<basename of cwd>" to log.
func logHook(log, tag string) string {
	return "echo \"" + tag + " event=$GROVE_EVENT pr=$GROVE_PR dir=$(basename \"$(pwd -P)\")\" >> " + log
}

func readLog(t *testing.T, log string) []string {
	t.Helper()
	data, err := os.ReadFile(log)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(data)), "\n")
}

func hookConfig(log string, hooks config.Hooks) config.Config {
	return config.Config{
		WorktreeDir:  "../",
		Prefix:       "hooks",
		Symlink:      []string{},
		AfterCreate:  config.Commands(logHook(log, "legacy-after-create")),
		BeforeRemove: config.Commands(logHook(log, "legacy-before-remove")),
		AfterRemove:  config.Commands(logHook(log, "legacy-after-remove")),
		Hooks:        &hooks,
	}
}

func branchExists(dir, branch string) bool {
	return exec.Command("git", "-C", dir, "rev-parse", "--verify", "refs/heads/"+branch).Run() == nil
}

func TestCreateRunsEventHooksAroundLegacyHooks(t *testing.T) {
	log := filepath.Join(t.TempDir(), "log")
	dir := setupIntegrationRepo(t, hookConfig(log, config.Hooks{
		Before: config.EventHooks{Create: config.Commands(logHook(log, "before-create"))},
		After:  config.EventHooks{Create: config.Commands(logHook(log, "after-create"))},
	}))

	if err := createWithFlags(t, "feature/x", "x"); err != nil {
		t.Fatal(err)
	}

	got := readLog(t, log)
	want := []string{
		"before-create event=create pr= dir=" + filepath.Base(dir),
		"legacy-after-create event= pr= dir=hooks-x",
		"after-create event=create pr= dir=hooks-x",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("hook log = %q, want %q", got, want)
	}
}

func TestCreateNoHooksSkipsEveryCreateHook(t *testing.T) {
	log := filepath.Join(t.TempDir(), "log")
	cfg := hookConfig(log, config.Hooks{
		Before: config.EventHooks{Create: config.Commands(logHook(log, "before-create"))},
		After:  config.EventHooks{Create: config.Commands(logHook(log, "after-create"))},
	})
	cfg.AfterDetachedCreate = config.Commands(logHook(log, "after-detached-create"))
	dir := setupIntegrationRepo(t, cfg)

	createName, createFrom, createDetach, createJSON, createNoHooks = "x", "", true, false, true
	t.Cleanup(func() { createName, createDetach, createNoHooks = "", false, false })
	if err := runCreate(createCmd, []string{"feature/x"}); err != nil {
		t.Fatal(err)
	}

	if got := readLog(t, log); len(got) != 0 {
		t.Fatalf("hook log = %q, want no hooks", got)
	}
	s, _ := state.Load(dir)
	if _, ok := s.Get("x"); !ok {
		t.Fatal("worktree x missing from state")
	}
}

func TestCreateNoHooksStillRollsBackFailedSetup(t *testing.T) {
	repo, root := setupSubdirProject(t, config.Config{})
	// HEAD~1 predates apps/web, so the new worktree lacks the project directory.
	createName, createFrom, createDetach, createJSON, createNoHooks = "old", "HEAD~1", false, false, true
	t.Cleanup(func() { createName, createFrom, createNoHooks = "", "", false })

	if err := runCreate(createCmd, []string{"feature/old"}); err == nil {
		t.Fatal("create succeeded without the project directory")
	}
	s, err := state.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Worktrees) != 0 {
		t.Fatalf("state after failed create = %v, want no entries", s.Worktrees)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(repo), "sub-old")); !os.IsNotExist(err) {
		t.Errorf("rollback failed: worktree directory still exists, stat err: %v", err)
	}
	if branchExistsIn(t, repo, "feature/old") {
		t.Error("rollback failed: branch created by create still exists")
	}
}

func TestBeforeCreateFailureStopsBeforeAnyChange(t *testing.T) {
	log := filepath.Join(t.TempDir(), "log")
	dir := setupIntegrationRepo(t, hookConfig(log, config.Hooks{
		Before: config.EventHooks{Create: config.Commands("exit 3")},
	}))

	err := createWithFlags(t, "feature/x", "x")
	if err == nil || !strings.Contains(err.Error(), "hooks.before.create command 1 failed") {
		t.Fatalf("err = %v", err)
	}
	if branchExists(dir, "feature/x") {
		t.Fatal("branch was created")
	}
	s, _ := state.Load(dir)
	if len(s.Worktrees) != 0 || len(readLog(t, log)) != 0 {
		t.Fatalf("state=%v log=%v, want nothing", s.Worktrees, readLog(t, log))
	}
}

func TestAfterCreateEventHookFailureRollsBack(t *testing.T) {
	log := filepath.Join(t.TempDir(), "log")
	dir := setupIntegrationRepo(t, hookConfig(log, config.Hooks{
		After: config.EventHooks{Create: config.Commands("exit 1")},
	}))

	if err := createWithFlags(t, "feature/x", "x"); err == nil {
		t.Fatal("expected error")
	}
	if branchExists(dir, "feature/x") {
		t.Fatal("branch was not rolled back")
	}
	s, _ := state.Load(dir)
	if len(s.Worktrees) != 0 {
		t.Fatalf("state has %d entries, want 0", len(s.Worktrees))
	}
}

func TestRemoveRunsEventHooksAfterLegacyHooksAndBeforeCanBlock(t *testing.T) {
	log := filepath.Join(t.TempDir(), "log")
	cfg := hookConfig(log, config.Hooks{
		Before: config.EventHooks{Remove: config.Commands(logHook(log, "before-remove"))},
		After:  config.EventHooks{Remove: config.Commands(logHook(log, "after-remove"))},
	})
	dir := setupIntegrationRepo(t, cfg)
	if err := createWithFlags(t, "feature/x", "x"); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(log); err != nil {
		t.Fatal(err)
	}
	s, _ := state.Load(dir)
	entry := s.Worktrees["x"]
	target := managedRemoveTarget{Alias: "x", Branch: entry.Branch, Path: entry.Path, Port: entry.Port}

	blocked := cfg
	blocked.Hooks = &config.Hooks{Before: config.EventHooks{Remove: config.Commands("exit 1")}}
	if removed, err := removeManagedWorktree(dir, blocked, &s, target, false); err == nil || removed {
		t.Fatalf("before.remove failure must block removal: removed=%v err=%v", removed, err)
	}
	if _, err := os.Stat(entry.Path); err != nil {
		t.Fatalf("worktree was removed despite failing before hook: %v", err)
	}
	if err := os.Remove(log); err != nil {
		t.Fatal(err)
	}

	if removed, err := removeManagedWorktree(dir, cfg, &s, target, false); err != nil || !removed {
		t.Fatalf("removed=%v err=%v", removed, err)
	}
	got := readLog(t, log)
	want := []string{
		"legacy-before-remove event= pr= dir=hooks-x",
		"before-remove event=remove pr= dir=hooks-x",
		"legacy-after-remove event= pr= dir=" + filepath.Base(dir),
		"after-remove event=remove pr= dir=" + filepath.Base(dir),
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("hook log = %q, want %q", got, want)
	}
}

func TestRemoveHooksGetPRForReviewWorktrees(t *testing.T) {
	for _, tc := range []struct {
		name   string
		remove func() error
	}{
		{"remove", func() error { return runRemove(removeCmd, []string{"pr-7"}) }},
		{"clean", func() error {
			cleanYes = true
			t.Cleanup(func() { cleanYes = false })
			return runClean(cleanCmd, nil)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			log := filepath.Join(t.TempDir(), "log")
			dir := setupIntegrationRepo(t, hookConfig(log, config.Hooks{
				Before: config.EventHooks{Remove: config.Commands(logHook(log, "before-remove"))},
				After:  config.EventHooks{Remove: config.Commands(logHook(log, "after-remove"))},
			}))
			stubGH(t, dir, "false")
			if err := runReviewCheckout(githubHost, "7"); err != nil {
				t.Fatal(err)
			}

			if err := tc.remove(); err != nil {
				t.Fatal(err)
			}
			got := readLog(t, log)
			want := []string{
				"legacy-before-remove event= pr= dir=hooks-pr-7",
				"before-remove event=remove pr=7 dir=hooks-pr-7",
				"legacy-after-remove event= pr= dir=" + filepath.Base(dir),
				"after-remove event=remove pr=7 dir=" + filepath.Base(dir),
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("hook log = %q, want %q", got, want)
			}
		})
	}
}

func stubGH(t *testing.T, dir, cross string) {
	t.Helper()
	for _, args := range [][]string{{"branch", "feature/pr"}, {"remote", "add", "origin", dir}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	bin := t.TempDir()
	gh := "#!/bin/sh\necho '{\"headRefName\":\"feature/pr\",\"number\":7,\"title\":\"T\",\"isCrossRepository\":" + cross + "}'\n"
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(gh), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	reviewName, reviewJSON, reviewSetup, reviewNoHooks = "", false, false, false
}

func TestReviewDefaultSkipsCreateHooksAndRunsReviewHooks(t *testing.T) {
	log := filepath.Join(t.TempDir(), "log")
	dir := setupIntegrationRepo(t, hookConfig(log, config.Hooks{
		Before: config.EventHooks{
			Create: config.Commands(logHook(log, "before-create")),
			Review: config.Commands(logHook(log, "before-review")),
		},
		After: config.EventHooks{
			Create: config.Commands(logHook(log, "after-create")),
			Review: config.Commands(logHook(log, "after-review")),
		},
	}))
	stubGH(t, dir, "false")

	out, err := captureStdout(t, func() error { return runReviewCheckout(githubHost, "7") })
	if err != nil {
		t.Fatal(err)
	}
	got := readLog(t, log)
	want := []string{
		"before-review event=review pr=7 dir=" + filepath.Base(dir),
		"after-review event=review pr=7 dir=hooks-pr-7",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("hook log = %q, want %q", got, want)
	}
	if !strings.Contains(out, "--setup") || !strings.Contains(out, "grove sync --hooks") {
		t.Fatalf("expected skip notice with --setup and grove sync --hooks, got:\n%s", out)
	}
}

func TestReviewSetupRunsCreateHooksThenReviewHooksWithPR(t *testing.T) {
	log := filepath.Join(t.TempDir(), "log")
	dir := setupIntegrationRepo(t, hookConfig(log, config.Hooks{
		Before: config.EventHooks{Review: config.Commands(logHook(log, "before-review"))},
		After: config.EventHooks{
			Create: config.Commands(logHook(log, "after-create")),
			Review: config.Commands(logHook(log, "after-review")),
		},
	}))
	stubGH(t, dir, "false")
	reviewSetup = true
	t.Cleanup(func() { reviewSetup = false })

	if err := runReviewCheckout(githubHost, "7"); err != nil {
		t.Fatal(err)
	}
	got := readLog(t, log)
	want := []string{
		"before-review event=review pr=7 dir=" + filepath.Base(dir),
		"legacy-after-create event= pr= dir=hooks-pr-7",
		"after-create event=create pr=7 dir=hooks-pr-7",
		"after-review event=review pr=7 dir=hooks-pr-7",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("hook log = %q, want %q", got, want)
	}
}

func TestReviewNoHooksSkipsCreateAndReviewHooks(t *testing.T) {
	log := filepath.Join(t.TempDir(), "log")
	dir := setupIntegrationRepo(t, hookConfig(log, config.Hooks{
		Before: config.EventHooks{
			Create: config.Commands(logHook(log, "before-create")),
			Review: config.Commands(logHook(log, "before-review")),
		},
		After: config.EventHooks{
			Create: config.Commands(logHook(log, "after-create")),
			Review: config.Commands(logHook(log, "after-review")),
		},
	}))
	stubGH(t, dir, "false")
	reviewNoHooks = true
	t.Cleanup(func() { reviewNoHooks = false })

	if err := runReviewCheckout(githubHost, "7"); err != nil {
		t.Fatal(err)
	}
	if got := readLog(t, log); len(got) != 0 {
		t.Fatalf("hook log = %q, want no hooks", got)
	}
	s, _ := state.Load(dir)
	if entry, ok := s.Get("pr-7"); !ok || entry.PR != 7 {
		t.Fatalf("state entry = %+v, ok=%v", entry, ok)
	}
}

func TestBeforeReviewFailureStopsBeforeFetch(t *testing.T) {
	log := filepath.Join(t.TempDir(), "log")
	dir := setupIntegrationRepo(t, hookConfig(log, config.Hooks{
		Before: config.EventHooks{Review: config.Commands("exit 1")},
	}))
	stubGH(t, dir, "true")

	err := runReviewCheckout(githubHost, "7")
	if err == nil || !strings.Contains(err.Error(), "hooks.before.review") {
		t.Fatalf("err = %v", err)
	}
	if branchExists(dir, "pr-7") {
		t.Fatal("fork PR branch pr-7 was fetched despite failing before hook")
	}
	s, _ := state.Load(dir)
	if len(s.Worktrees) != 0 {
		t.Fatalf("state has %d entries, want 0", len(s.Worktrees))
	}
}

func TestAfterReviewFailureKeepsWorktree(t *testing.T) {
	log := filepath.Join(t.TempDir(), "log")
	dir := setupIntegrationRepo(t, hookConfig(log, config.Hooks{
		After: config.EventHooks{Review: config.Commands("exit 1")},
	}))
	stubGH(t, dir, "false")

	err := runReviewCheckout(githubHost, "7")
	if err == nil || !strings.Contains(err.Error(), "was created and kept") {
		t.Fatalf("err = %v", err)
	}
	s, _ := state.Load(dir)
	entry, ok := s.Get("pr-7")
	if !ok || entry.PR != 7 {
		t.Fatalf("state entry = %+v, ok=%v", entry, ok)
	}
	if _, statErr := os.Stat(entry.Path); statErr != nil {
		t.Fatalf("worktree missing: %v", statErr)
	}
}

func TestAfterRemoveEventHookFailureReportsErrorAfterRemoval(t *testing.T) {
	log := filepath.Join(t.TempDir(), "log")
	cfg := hookConfig(log, config.Hooks{After: config.EventHooks{Remove: config.Commands("exit 1")}})
	dir := setupIntegrationRepo(t, cfg)
	if err := createWithFlags(t, "feature/x", "x"); err != nil {
		t.Fatal(err)
	}
	s, _ := state.Load(dir)
	entry := s.Worktrees["x"]

	removed, err := removeManagedWorktree(dir, cfg, &s, managedRemoveTarget{Alias: "x", Branch: entry.Branch, Path: entry.Path, Port: entry.Port}, false)
	if !removed || err == nil || !strings.Contains(err.Error(), "hooks.after.remove command 1 failed") {
		t.Fatalf("removed=%v err=%v, want removed with after.remove error", removed, err)
	}
	if _, statErr := os.Stat(entry.Path); !os.IsNotExist(statErr) {
		t.Fatalf("worktree still exists: %v", statErr)
	}
	latest, _ := state.Load(dir)
	if _, ok := latest.Get("x"); ok {
		t.Fatal("state entry was not removed")
	}
}

func TestReviewChecksAliasBeforeRunningBeforeReview(t *testing.T) {
	log := filepath.Join(t.TempDir(), "log")
	dir := setupIntegrationRepo(t, hookConfig(log, config.Hooks{
		Before: config.EventHooks{Review: config.Commands(logHook(log, "before-review"))},
	}))
	if err := createWithFlags(t, "feature/other", "pr-7"); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(log); err != nil {
		t.Fatal(err)
	}
	stubGH(t, dir, "false")

	err := runReviewCheckout(githubHost, "7")
	if err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("err = %v, want alias error", err)
	}
	if got := readLog(t, log); len(got) != 0 {
		t.Fatalf("before.review ran for a doomed review: %q", got)
	}
}
