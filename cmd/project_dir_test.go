package cmd

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/verbaux/grove/internal/config"
	"github.com/verbaux/grove/internal/files"
	"github.com/verbaux/grove/internal/state"
)

// setupSubdirProject makes a repository whose .groverc.json is in apps/web,
// commits apps/web so worktrees contain it, and runs from that directory.
// apps/web has a .env with PORT=3000 and an untracked "shared" directory.
func setupSubdirProject(t *testing.T, cfg config.Config) (repo, root string) {
	t.Helper()
	repo = setupIntegrationRepo(t, config.Config{})
	if err := os.Remove(filepath.Join(repo, config.FileName)); err != nil {
		t.Fatal(err)
	}
	root = filepath.Join(repo, "apps", "web")
	if err := os.MkdirAll(filepath.Join(root, "shared"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(root, "index.js"), "\n")
	writeFile(t, filepath.Join(root, ".env"), "PORT=3000\n")
	gitInRepo(t, repo, "add", "apps/web/index.js")
	gitInRepo(t, repo, "commit", "-m", "add web app")
	if cfg.WorktreeDir == "" {
		cfg.WorktreeDir = "../../../"
	}
	if cfg.Prefix == "" {
		cfg.Prefix = "sub"
	}
	if cfg.Symlink == nil {
		cfg.Symlink = []string{}
	}
	if err := config.Save(root, cfg); err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	return repo, root
}

// createSubdirWorktree creates feature/<alias> and returns its state entry
// and its apps/web directory.
func createSubdirWorktree(t *testing.T, root, alias string, detach bool) (state.WorktreeEntry, string) {
	t.Helper()
	createName, createFrom, createDetach, createJSON = "", "", detach, false
	t.Cleanup(func() { createDetach = false })
	if err := runCreate(createCmd, []string{"feature/" + alias}); err != nil {
		t.Fatal(err)
	}
	s, err := state.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	entry := s.Worktrees[alias]
	return entry, filepath.Join(entry.Path, "apps", "web")
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func assertFileText(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(got)) != strings.TrimSpace(want) {
		t.Fatalf("%s = %q, want %q", path, strings.TrimSpace(string(got)), strings.TrimSpace(want))
	}
}

func mustLoadConfig(t *testing.T, root string) config.Config {
	t.Helper()
	cfg, err := config.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestSubdirCreateMapsSetupIntoSubdir(t *testing.T) {
	_, root := setupSubdirProject(t, config.Config{
		Symlink:     []string{"shared"},
		AfterCreate: config.Commands("pwd > hook-cwd.txt"),
		Hooks:       &config.Hooks{After: config.EventHooks{Create: config.Commands("pwd > event-cwd.txt")}},
		PortEnv:     []string{"PORT"},
	})
	entry, webDir := createSubdirWorktree(t, root, "web", false)

	assertFileText(t, filepath.Join(webDir, ".env"), "PORT="+strconv.Itoa(entry.Port))
	if _, err := os.Stat(filepath.Join(entry.Path, ".env")); !os.IsNotExist(err) {
		t.Fatalf(".env must not be copied to the worktree's top, stat err: %v", err)
	}
	if info, err := os.Lstat(filepath.Join(webDir, "shared")); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("apps/web/shared in worktree is not a symlink: %v", err)
	}
	assertFileText(t, filepath.Join(webDir, "hook-cwd.txt"), webDir)
	assertFileText(t, filepath.Join(webDir, "event-cwd.txt"), webDir)
}

func TestSubdirDetachedCreateRunsHooksInSubdir(t *testing.T) {
	_, root := setupSubdirProject(t, config.Config{
		AfterDetachedCreate: config.Commands("pwd > detached-cwd.txt"),
	})
	_, webDir := createSubdirWorktree(t, root, "web", true)
	assertFileText(t, filepath.Join(webDir, "detached-cwd.txt"), webDir)
}

func TestSubdirSyncCopiesIntoSubdir(t *testing.T) {
	_, root := setupSubdirProject(t, config.Config{})
	_, webDir := createSubdirWorktree(t, root, "web", false)
	if err := os.Remove(filepath.Join(webDir, ".env")); err != nil {
		t.Fatal(err)
	}

	syncHooks, syncReattach, syncDryRun, syncJSON = false, false, true, true
	t.Cleanup(func() { syncDryRun, syncJSON = false, false })
	out, err := captureStdout(t, func() error { return runSync(syncCmd, []string{"web"}) })
	if err != nil {
		t.Fatal(err)
	}
	var plan struct {
		EnvToCopy []string `json:"envToCopy"`
	}
	if err := json.Unmarshal([]byte(out), &plan); err != nil {
		t.Fatalf("dry-run output: %v\n%s", err, out)
	}
	if !slices.Equal(plan.EnvToCopy, []string{".env"}) {
		t.Fatalf("envToCopy = %v, want [.env]", plan.EnvToCopy)
	}
	if _, err := os.Stat(filepath.Join(webDir, ".env")); !os.IsNotExist(err) {
		t.Fatalf("dry run copied .env, stat err: %v", err)
	}

	syncDryRun, syncJSON = false, false
	if _, err := captureStdout(t, func() error { return runSync(syncCmd, []string{"web"}) }); err != nil {
		t.Fatal(err)
	}
	assertFileText(t, filepath.Join(webDir, ".env"), "PORT=3000")
}

func TestSubdirReadOnlyChecksUseSubdir(t *testing.T) {
	_, root := setupSubdirProject(t, config.Config{Symlink: []string{"shared"}})
	_, webDir := createSubdirWorktree(t, root, "web", false)
	cfg := mustLoadConfig(t, root)

	if dir, _, err := execTarget(root, "web"); err != nil || dir != webDir {
		t.Fatalf("execTarget dir = %q, %v; want %q", dir, err, webDir)
	}
	s, err := state.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	status, err := buildStatus(root, cfg, s, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(status.Worktrees) != 1 || status.Worktrees[0].SymlinkStatus != "ok" {
		t.Fatalf("status rows = %+v, want one row with symlinks ok", status.Worktrees)
	}
	doctorOut, _ := captureStdout(t, func() error { return runDoctor(doctorCmd, nil) })
	if !strings.Contains(doctorOut, "1 symlink(s) checked, all healthy") {
		t.Fatalf("doctor did not check the symlink in apps/web:\n%s", doctorOut)
	}
	ignored, err := groveCreatedPaths(root, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(ignored, []string{filepath.Join("apps", "web", "shared")}) {
		t.Fatalf("overlap ignores %v, want the symlink relative to the worktree's top", ignored)
	}
}

func TestSubdirDoctorFixRepairsSymlinkInSubdir(t *testing.T) {
	_, root := setupSubdirProject(t, config.Config{Symlink: []string{"shared"}})
	_, webDir := createSubdirWorktree(t, root, "web", false)
	link := filepath.Join(webDir, "shared")
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "missing"), link); err != nil {
		t.Fatal(err)
	}

	doctorFixMode = true
	t.Cleanup(func() { doctorFixMode = false })
	_, _ = captureStdout(t, func() error { return runDoctor(doctorCmd, nil) })

	target, err := os.Readlink(link)
	if err != nil || target != filepath.Join(root, "shared") {
		t.Fatalf("apps/web/shared → %q, %v; want %q", target, err, filepath.Join(root, "shared"))
	}
}

func TestSubdirAfterReviewRunsInSubdir(t *testing.T) {
	repo, root := setupSubdirProject(t, config.Config{
		Hooks: &config.Hooks{After: config.EventHooks{Review: config.Commands("pwd > review-cwd.txt")}},
	})
	gitInRepo(t, repo, "branch", "feature/pr")
	gitInRepo(t, repo, "remote", "add", "origin", repo)
	bin := t.TempDir()
	stubTool(t, bin, "gh", `echo '{"headRefName":"feature/pr","number":7,"title":"T","isCrossRepository":false}'`)
	prependPath(t, bin)
	reviewName, reviewJSON = "", true
	t.Cleanup(func() { reviewJSON = false })
	if _, err := captureStdout(t, func() error { return runReviewCheckout(githubHost, "7") }); err != nil {
		t.Fatal(err)
	}

	s, err := state.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	webDir := filepath.Join(s.Worktrees["pr-7"].Path, "apps", "web")
	assertFileText(t, filepath.Join(webDir, "review-cwd.txt"), webDir)
}

func TestSubdirCreateFailsWhenBranchLacksSubdir(t *testing.T) {
	_, root := setupSubdirProject(t, config.Config{})
	createName, createFrom, createDetach, createJSON = "", "HEAD~1", false, false
	t.Cleanup(func() { createFrom = "" })

	err := runCreate(createCmd, []string{"feature/old"})
	if err == nil || !strings.Contains(err.Error(), "has no "+filepath.Join("apps", "web")) {
		t.Fatalf("create error = %v, want one that names apps/web", err)
	}
	s, loadErr := state.Load(root)
	if loadErr != nil {
		t.Fatal(loadErr)
	}
	if len(s.Worktrees) != 0 {
		t.Fatalf("state after failed create = %v, want no entries", s.Worktrees)
	}
	if _, statErr := os.Stat(filepath.Join(filepath.Dir(filepath.Dir(filepath.Dir(root))), "sub-old")); !os.IsNotExist(statErr) {
		t.Fatalf("worktree was not rolled back, stat err: %v", statErr)
	}
	if branchExistsIn(t, root, "feature/old") {
		t.Error("rollback failed: branch created by create still exists")
	}
}

func TestSubdirMissingDirBlocksExecButNotRemove(t *testing.T) {
	hookLog := filepath.Join(t.TempDir(), "before-remove.txt")
	_, root := setupSubdirProject(t, config.Config{BeforeRemove: config.Commands("pwd > " + hookLog)})
	entry, webDir := createSubdirWorktree(t, root, "web", false)
	if err := os.RemoveAll(webDir); err != nil {
		t.Fatal(err)
	}

	if _, _, err := execTarget(root, "web"); err == nil || !strings.Contains(err.Error(), "has no") {
		t.Fatalf("execTarget error = %v, want a missing-directory error", err)
	}

	removeForce, removeJSON, removeDeleteBranch, removeIncludeProtected = true, false, false, false
	t.Cleanup(func() { removeForce = false })
	if _, err := captureStdout(t, func() error { return runRemove(removeCmd, []string{"web"}) }); err != nil {
		t.Fatal(err)
	}
	assertFileText(t, hookLog, entry.Path)
}

func TestHookCommandDirRunsInThatDirectory(t *testing.T) {
	repo := setupIntegrationRepo(t, config.Config{
		WorktreeDir: "../",
		Prefix:      "hd",
		Symlink:     []string{},
		AfterCreate: config.HookCommands{{Run: "pwd > cwd.txt", Dir: filepath.Join("packages", "api")}},
		Hooks:       &config.Hooks{After: config.EventHooks{Create: config.HookCommands{{Run: "pwd > event-cwd.txt", Dir: "packages"}}}},
	})
	if err := os.MkdirAll(filepath.Join(repo, "packages", "api"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(repo, "packages", "api", "main.go"), "package main\n")
	gitInRepo(t, repo, "add", "packages/api/main.go")
	gitInRepo(t, repo, "commit", "-m", "add api")

	entry, _ := createSubdirWorktree(t, repo, "api", false)
	apiDir := filepath.Join(entry.Path, "packages", "api")
	assertFileText(t, filepath.Join(apiDir, "cwd.txt"), apiDir)
	assertFileText(t, filepath.Join(entry.Path, "packages", "event-cwd.txt"), filepath.Join(entry.Path, "packages"))

	why, err := buildWhy(repo, mustLoadConfig(t, repo), "api", entry)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"pwd > cwd.txt (in " + filepath.Join("packages", "api") + ")"}; !slices.Equal(why.Hooks.AfterCreate, want) {
		t.Fatalf("why afterCreate = %v, want %v", why.Hooks.AfterCreate, want)
	}
}

func TestHookCommandMissingDirRollsBackCreate(t *testing.T) {
	repo := setupIntegrationRepo(t, config.Config{
		WorktreeDir: "../",
		Prefix:      "hm",
		Symlink:     []string{},
		AfterCreate: config.HookCommands{{Run: "true", Dir: "missing"}},
	})
	createName, createFrom, createDetach, createJSON = "", "", false, false
	if err := runCreate(createCmd, []string{"feature/miss"}); err == nil {
		t.Fatal("create succeeded with a hook dir that does not exist")
	}
	s, err := state.Load(repo)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Worktrees) != 0 {
		t.Fatalf("state after failed create = %v, want no entries", s.Worktrees)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(repo), "hm-miss")); !os.IsNotExist(err) {
		t.Errorf("rollback failed: worktree directory still exists, stat err: %v", err)
	}
	if branchExistsIn(t, repo, "feature/miss") {
		t.Error("rollback failed: branch created by create still exists")
	}
}

func TestSubdirSyncRefusesProjectDirLinkedOutOfWorktree(t *testing.T) {
	_, root := setupSubdirProject(t, config.Config{})
	entry, _ := createSubdirWorktree(t, root, "web", false)
	outside := t.TempDir()
	if err := os.MkdirAll(filepath.Join(outside, "web"), 0o755); err != nil {
		t.Fatal(err)
	}
	apps := filepath.Join(entry.Path, "apps")
	if err := os.RemoveAll(apps); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, apps); err != nil {
		t.Fatal(err)
	}

	syncHooks, syncReattach, syncDryRun, syncJSON = false, false, false, false
	_, err := captureStdout(t, func() error { return runSync(syncCmd, []string{"web"}) })
	if !errors.Is(err, files.ErrUnsafeEnvDestination) {
		t.Fatalf("sync error = %v, want ErrUnsafeEnvDestination", err)
	}
	if _, err := os.Stat(filepath.Join(outside, "web", ".env")); !os.IsNotExist(err) {
		t.Fatalf(".env written outside the worktree: %v", err)
	}
}
