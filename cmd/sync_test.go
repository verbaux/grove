package cmd

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/verbaux/grove/internal/config"
	"github.com/verbaux/grove/internal/git"
	"github.com/verbaux/grove/internal/state"
)

func TestSyncAppliesMissingSetupAndUpdatesConfigHash(t *testing.T) {
	dir := setupIntegrationRepo(t, config.Config{
		WorktreeDir: "../",
		Prefix:      "testproject",
		Symlink:     []string{},
		AfterCreate: nil,
	})
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("old=1\n"), 0644); err != nil {
		t.Fatal(err)
	}

	createName = "sync-me"
	createFrom = ""
	createDetach = false
	createJSON = false
	t.Cleanup(func() { createName = "" })
	if err := runCreate(createCmd, []string{"feature/sync-me"}); err != nil {
		t.Fatal(err)
	}

	s, err := state.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	entry, ok := s.Get("sync-me")
	if !ok {
		t.Fatal("expected sync-me entry")
	}
	oldHash := entry.ConfigHash
	if oldHash == "" {
		t.Fatal("expected initial config hash")
	}
	if err := os.WriteFile(filepath.Join(entry.Path, ".env"), []byte("worktree=keep\n"), 0644); err != nil {
		t.Fatal(err)
	}

	if err := os.Mkdir(filepath.Join(dir, "node_modules"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, ".next", "cache"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".next", "cache", "data.txt"), []byte("cache\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "subdir"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "subdir", ".env.local"), []byte("new=1\n"), 0644); err != nil {
		t.Fatal(err)
	}
	newCfg := config.Config{
		WorktreeDir: "../",
		Prefix:      "testproject",
		Symlink:     []string{"node_modules"},
		CopyDirs:    []string{".next/cache"},
		AfterCreate: nil,
	}
	if err := config.Save(dir, newCfg); err != nil {
		t.Fatal(err)
	}

	syncHooks = false
	syncJSON = true
	t.Cleanup(func() { syncJSON = false })
	out, err := captureStdout(t, func() error {
		return runSync(syncCmd, []string{"sync-me"})
	})
	if err != nil {
		t.Fatal(err)
	}

	var result syncResult
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatalf("sync --json output is not valid JSON: %v\n%s", err, out)
	}
	if result.Alias != "sync-me" || !result.UpdatedConfigHash {
		t.Fatalf("unexpected sync result: %+v", result)
	}
	if len(result.Symlinked) != 1 || result.Symlinked[0] != "node_modules" {
		t.Fatalf("expected node_modules symlinked, got %+v", result.Symlinked)
	}
	if len(result.CopiedDirs) != 1 || result.CopiedDirs[0] != ".next/cache" {
		t.Fatalf("expected .next/cache copied, got %+v", result.CopiedDirs)
	}
	if len(result.CopiedEnv) != 1 || result.CopiedEnv[0] != filepath.Join("subdir", ".env.local") {
		t.Fatalf("expected only missing env copied, got %+v", result.CopiedEnv)
	}

	linkInfo, err := os.Lstat(filepath.Join(entry.Path, "node_modules"))
	if err != nil {
		t.Fatal(err)
	}
	if linkInfo.Mode()&os.ModeSymlink == 0 {
		t.Fatal("expected node_modules to be a symlink")
	}
	if _, err := os.Stat(filepath.Join(entry.Path, ".next", "cache", "data.txt")); err != nil {
		t.Fatal(err)
	}
	envData, err := os.ReadFile(filepath.Join(entry.Path, ".env"))
	if err != nil {
		t.Fatal(err)
	}
	if string(envData) != "worktree=keep\n" {
		t.Fatalf(".env was overwritten: %q", string(envData))
	}

	s, err = state.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	entry, ok = s.Get("sync-me")
	if !ok {
		t.Fatal("expected sync-me entry after sync")
	}
	newHash, err := config.SetupHash(newCfg)
	if err != nil {
		t.Fatal(err)
	}
	if entry.ConfigHash != newHash || entry.ConfigHash == oldHash {
		t.Fatalf("ConfigHash = %q, want new hash %q", entry.ConfigHash, newHash)
	}
}

func TestSyncRunsHooksOnlyWhenRequested(t *testing.T) {
	dir := setupIntegrationRepo(t, config.Config{
		WorktreeDir: "../",
		Prefix:      "testproject",
		Symlink:     []string{},
		AfterCreate: nil,
	})

	createName = "sync-hooks"
	createFrom = ""
	createDetach = false
	createJSON = false
	t.Cleanup(func() { createName = "" })
	if err := runCreate(createCmd, []string{"feature/sync-hooks"}); err != nil {
		t.Fatal(err)
	}

	s, err := state.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	entry, ok := s.Get("sync-hooks")
	if !ok {
		t.Fatal("expected sync-hooks entry")
	}
	if err := config.Save(dir, config.Config{
		WorktreeDir: "../",
		Prefix:      "testproject",
		Symlink:     []string{},
		AfterCreate: config.Commands("printf noisy; printf hook > hook.txt"),
	}); err != nil {
		t.Fatal(err)
	}

	syncHooks = false
	syncJSON = false
	if err := runSync(syncCmd, []string{"sync-hooks"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(entry.Path, "hook.txt")); !os.IsNotExist(err) {
		t.Fatalf("hook should not run without --hooks, stat err: %v", err)
	}

	syncHooks = true
	syncJSON = true
	t.Cleanup(func() {
		syncHooks = false
		syncJSON = false
	})
	out, err := captureStdout(t, func() error {
		return runSync(syncCmd, []string{"sync-hooks"})
	})
	if err != nil {
		t.Fatal(err)
	}
	var result syncResult
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatalf("sync --json output with hook stdout is not valid JSON: %v\n%s", err, out)
	}
	data, err := os.ReadFile(filepath.Join(entry.Path, "hook.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "hook" {
		t.Fatalf("hook.txt = %q, want hook", string(data))
	}
}

func TestSyncExpandsGlobPatterns(t *testing.T) {
	dir := setupIntegrationRepo(t, config.Config{
		WorktreeDir: "../",
		Prefix:      "testproject",
		Symlink:     []string{},
	})
	createName, createFrom, createDetach, createJSON = "sync-globs", "", false, false
	t.Cleanup(func() { createName = "" })
	if err := runCreate(createCmd, []string{"feature/sync-globs"}); err != nil {
		t.Fatal(err)
	}
	s, err := state.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	entry, ok := s.Get("sync-globs")
	if !ok {
		t.Fatal("missing sync-globs state entry")
	}
	for _, name := range []string{"apps/web/node_modules", "packages/ui/dist"} {
		if err := os.MkdirAll(filepath.Join(dir, name), 0755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "packages", "ui", "dist", "ui.js"), []byte("ui"), 0644); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{
		WorktreeDir: "../",
		Prefix:      "testproject",
		Symlink:     []string{"apps/*/node_modules"},
		CopyDirs:    []string{"packages/*/dist"},
	}

	result, err := syncManagedWorktree(dir, cfg, &s, "sync-globs", entry, true, false)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(result.Symlinked, []string{filepath.Join("apps", "web", "node_modules")}) {
		t.Fatalf("Symlinked = %v", result.Symlinked)
	}
	if !reflect.DeepEqual(result.CopiedDirs, []string{filepath.Join("packages", "ui", "dist")}) {
		t.Fatalf("CopiedDirs = %v", result.CopiedDirs)
	}

	remove := exec.Command("git", "worktree", "remove", "--force", entry.Path)
	remove.Dir = dir
	if out, err := remove.CombinedOutput(); err != nil {
		t.Fatalf("cleanup failed: %s", out)
	}
}

func TestSyncPreservesDetachedSetup(t *testing.T) {
	disabled := false
	dir := setupIntegrationRepo(t, config.Config{
		WorktreeDir:      "../",
		Prefix:           "testproject",
		Symlink:          []string{"node_modules"},
		CopyDirs:         []string{"dist"},
		CopyDirsOnDetach: &disabled,
	})
	for _, name := range []string{"node_modules", "dist"} {
		if err := os.MkdirAll(filepath.Join(dir, name), 0755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "dist", "bundle.js"), []byte("built"), 0644); err != nil {
		t.Fatal(err)
	}

	createName, createFrom, createDetach, createJSON = "sync-detached", "", true, false
	t.Cleanup(func() { createName, createDetach = "", false })
	if err := runCreate(createCmd, []string{"feature/sync-detached"}); err != nil {
		t.Fatal(err)
	}
	s, err := state.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	entry, ok := s.Get("sync-detached")
	if !ok || !entry.Detached {
		t.Fatalf("detached state entry = %+v", entry)
	}
	t.Cleanup(func() { _ = git.RemoveWorktree(entry.Path, true) })
	if err := os.WriteFile(filepath.Join(dir, ".env.detached"), []byte("copied=1\n"), 0644); err != nil {
		t.Fatal(err)
	}

	syncHooks, syncJSON, syncReattach = false, true, false
	t.Cleanup(func() { syncJSON, syncReattach = false, false })
	out, err := captureStdout(t, func() error {
		return runSync(syncCmd, []string{"sync-detached"})
	})
	if err != nil {
		t.Fatal(err)
	}
	var result syncResult
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatalf("sync JSON invalid: %v\n%s", err, out)
	}
	if !result.Detached {
		t.Fatalf("sync JSON omitted detached mode: %+v", result)
	}
	for _, name := range []string{"node_modules", "dist"} {
		if _, err := os.Lstat(filepath.Join(entry.Path, name)); !os.IsNotExist(err) {
			t.Fatalf("sync recreated %s in detached worktree: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(entry.Path, ".env.detached")); err != nil {
		t.Fatalf("sync did not copy missing env file: %v", err)
	}

	syncReattach = true
	out, err = captureStdout(t, func() error {
		return runSync(syncCmd, []string{"sync-detached"})
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatalf("reattach JSON invalid: %v\n%s", err, out)
	}
	if result.Detached {
		t.Fatalf("reattach result remained detached: %+v", result)
	}
	info, err := os.Lstat(filepath.Join(entry.Path, "node_modules"))
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("reattach did not restore node_modules symlink: %v", err)
	}
	if _, err := os.Stat(filepath.Join(entry.Path, "dist", "bundle.js")); err != nil {
		t.Fatalf("reattach did not restore copyDirs: %v", err)
	}
	s, err = state.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	entry, ok = s.Get("sync-detached")
	if !ok || entry.Detached {
		t.Fatalf("reattach did not update state: %+v", entry)
	}
}

func TestSyncReattachKeepsDetachedModeOnSymlinkConflict(t *testing.T) {
	dir := setupIntegrationRepo(t, config.Config{
		WorktreeDir: "../",
		Prefix:      "testproject",
		Symlink:     []string{"node_modules"},
	})
	if err := os.Mkdir(filepath.Join(dir, "node_modules"), 0755); err != nil {
		t.Fatal(err)
	}
	createName, createFrom, createDetach, createJSON = "reattach-conflict", "", true, false
	t.Cleanup(func() { createName, createDetach = "", false })
	if err := runCreate(createCmd, []string{"feature/reattach-conflict"}); err != nil {
		t.Fatal(err)
	}
	s, err := state.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	entry, ok := s.Get("reattach-conflict")
	if !ok || !entry.Detached {
		t.Fatalf("detached state entry = %+v", entry)
	}
	t.Cleanup(func() { _ = git.RemoveWorktree(entry.Path, true) })
	if err := os.Mkdir(filepath.Join(entry.Path, "node_modules"), 0755); err != nil {
		t.Fatal(err)
	}

	syncHooks, syncJSON, syncReattach = false, true, true
	t.Cleanup(func() { syncJSON, syncReattach = false, false })
	out, err := captureStdout(t, func() error {
		return runSync(syncCmd, []string{"reattach-conflict"})
	})
	if err != nil {
		t.Fatal(err)
	}
	var result syncResult
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatalf("reattach JSON invalid: %v\n%s", err, out)
	}
	if !result.Detached || !reflect.DeepEqual(result.SkippedSymlinks, []string{"node_modules"}) {
		t.Fatalf("conflicted reattach result = %+v", result)
	}
	s, err = state.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	entry, ok = s.Get("reattach-conflict")
	if !ok || !entry.Detached {
		t.Fatalf("conflicted reattach changed detached mode: %+v", entry)
	}
}

func TestSyncPreservesConcurrentProtectionChange(t *testing.T) {
	dir := setupIntegrationRepo(t, baseConfig())
	createName, createFrom, createDetach, createJSON = "sync-lock", "", false, false
	t.Cleanup(func() { createName = "" })
	if err := runCreate(createCmd, []string{"feature/sync-lock"}); err != nil {
		t.Fatal(err)
	}

	stale, err := state.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	entry, ok := stale.Get("sync-lock")
	if !ok {
		t.Fatal("expected sync-lock entry")
	}
	t.Cleanup(func() { _ = git.RemoveWorktree(entry.Path, true) })

	if err := state.Update(dir, func(latest *state.State) error {
		return latest.SetProtected("sync-lock", true)
	}); err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg.AfterCreate = config.Commands("true")
	if _, err := syncManagedWorktree(dir, cfg, &stale, "sync-lock", entry, true, false); err != nil {
		t.Fatal(err)
	}

	loaded, err := state.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	updated, ok := loaded.Get("sync-lock")
	if !ok {
		t.Fatal("sync-lock entry is missing")
	}
	if !updated.Protected {
		t.Fatal("concurrent protection change was lost")
	}
}

func TestPrintSyncResultShowsDetachedMode(t *testing.T) {
	out, err := captureStdout(t, func() error {
		printSyncResult(syncResult{Alias: "auth", Detached: true})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `Synced "auth" (detached).`) {
		t.Fatalf("sync output omitted detached mode: %q", out)
	}
}

func TestSyncRetrySetsPortsInEnvFilesCopiedBeforeFailure(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can read a file with mode 0000")
	}
	dir := setupIntegrationRepo(t, config.Config{
		WorktreeDir: "../",
		Prefix:      "testproject",
		Symlink:     []string{},
		PortEnv:     []string{"PORT"},
	})
	createName, createFrom, createDetach, createJSON = "ports-retry", "", false, false
	t.Cleanup(func() { createName = "" })
	if err := runCreate(createCmd, []string{"feature/ports-retry"}); err != nil {
		t.Fatal(err)
	}
	s, err := state.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	entry := s.Worktrees["ports-retry"]
	t.Cleanup(func() { cleanupWorktree(t, dir, entry.Path) })
	port := "PORT=" + strconv.Itoa(entry.Port)

	// The walk copies .env, then fails on the unreadable b/.env.
	writeFile(t, filepath.Join(dir, ".env"), "PORT=3000\n")
	for _, sub := range []string{"b", "keep"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(dir, sub, ".env"), "PORT=3000\n")
	}
	unreadable := filepath.Join(dir, "b", ".env")
	if err := os.Chmod(unreadable, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(unreadable, 0o600) })
	if err := os.MkdirAll(filepath.Join(entry.Path, "keep"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(entry.Path, "keep", ".env"), "PORT=4242\n")

	syncHooks, syncJSON, syncDryRun, syncReattach = false, false, false, false
	if _, err := captureStdout(t, func() error { return runSync(syncCmd, []string{"ports-retry"}) }); err == nil {
		t.Fatal("expected sync to fail on the unreadable .env")
	}
	assertFileText(t, filepath.Join(entry.Path, ".env"), port)

	if err := os.Chmod(unreadable, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := captureStdout(t, func() error { return runSync(syncCmd, []string{"ports-retry"}) }); err != nil {
		t.Fatal(err)
	}
	assertFileText(t, filepath.Join(entry.Path, ".env"), port)
	assertFileText(t, filepath.Join(entry.Path, "b", ".env"), port)
	assertFileText(t, filepath.Join(entry.Path, "keep", ".env"), "PORT=4242")
}

func TestSyncFromLinkedWorktreeWithTrackedConfigUsesMainState(t *testing.T) {
	dir := setupIntegrationRepo(t, config.Config{WorktreeDir: "../", Prefix: "testproject", Symlink: []string{}})
	// -f: a global excludes file can ignore .groverc.json.
	gitInRepo(t, dir, "add", "-f", config.FileName)
	gitInRepo(t, dir, "commit", "-m", "track config")
	createName, createFrom, createDetach, createJSON = "tracked", "", false, false
	t.Cleanup(func() { createName = "" })
	if err := runCreate(createCmd, []string{"feature/tracked"}); err != nil {
		t.Fatal(err)
	}
	s, err := state.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	entry := s.Worktrees["tracked"]
	t.Cleanup(func() {
		_ = os.Chdir(dir)
		cleanupWorktree(t, dir, entry.Path)
	})
	if _, err := os.Stat(filepath.Join(entry.Path, config.FileName)); err != nil {
		t.Fatalf("linked worktree lacks the tracked config: %v", err)
	}
	if err := os.Chdir(entry.Path); err != nil {
		t.Fatal(err)
	}

	syncHooks, syncJSON, syncDryRun, syncReattach = false, true, false, false
	t.Cleanup(func() { syncJSON = false })
	out, err := captureStdout(t, func() error { return runSync(syncCmd, []string{"tracked"}) })
	if err != nil {
		t.Fatalf("sync from the linked worktree: %v", err)
	}
	var result syncResult
	if err := json.Unmarshal([]byte(out), &result); err != nil || result.Alias != "tracked" {
		t.Fatalf("unexpected sync result %q: %v", out, err)
	}
	if _, err := os.Stat(filepath.Join(entry.Path, ".grove")); !os.IsNotExist(err) {
		t.Fatalf("command created state in the linked worktree: %v", err)
	}
}
