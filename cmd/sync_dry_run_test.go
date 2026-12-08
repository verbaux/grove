package cmd

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/verbaux/grove/internal/config"
	"github.com/verbaux/grove/internal/files"
	"github.com/verbaux/grove/internal/git"
	"github.com/verbaux/grove/internal/state"
)

// snapshotTree records the type, permissions, modification time, and content or
// link target of everything under dir.
func snapshotTree(t *testing.T, dir string) map[string]string {
	t.Helper()
	snapshot := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		value := info.Mode().String() + " " + info.ModTime().String()
		switch {
		case info.Mode()&os.ModeSymlink != 0:
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			value += " -> " + target
		case info.Mode().IsRegular():
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			value += " " + string(data)
		}
		snapshot[path] = value
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return snapshot
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

func createSyncTestWorktree(t *testing.T, dir, alias string, detached bool) state.WorktreeEntry {
	t.Helper()
	createName, createFrom, createDetach, createJSON = alias, "", detached, false
	t.Cleanup(func() { createName, createDetach = "", false })
	if err := runCreate(createCmd, []string{"feature/" + alias}); err != nil {
		t.Fatal(err)
	}
	s, err := state.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	entry, ok := s.Get(alias)
	if !ok {
		t.Fatalf("missing %s state entry", alias)
	}
	t.Cleanup(func() { _ = git.RemoveWorktree(entry.Path, true) })
	return entry
}

func runSyncCapture(t *testing.T, alias string, dryRun, reattach, hooks, asJSON bool) (string, error) {
	t.Helper()
	syncDryRun, syncReattach, syncHooks, syncJSON = dryRun, reattach, hooks, asJSON
	t.Cleanup(func() { syncDryRun, syncReattach, syncHooks, syncJSON = false, false, false, false })
	return captureStdout(t, func() error { return runSync(syncCmd, []string{alias}) })
}

func decodeJSON[T any](t *testing.T, out string) T {
	t.Helper()
	var value T
	if err := json.Unmarshal([]byte(out), &value); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, out)
	}
	return value
}

// assertDryRunMatchesSync previews a sync, checks that the preview changed
// nothing, then runs the real sync and compares it with the plan.
func assertDryRunMatchesSync(t *testing.T, root, alias, worktree string, reattach bool) (syncPlan, syncResult) {
	t.Helper()
	treeBefore := snapshotTree(t, worktree)
	rootBefore := snapshotTree(t, root)

	out, err := runSyncCapture(t, alias, true, reattach, false, true)
	if err != nil {
		t.Fatalf("dry run: %v", err)
	}
	plan := decodeJSON[syncPlan](t, out)

	if after := snapshotTree(t, worktree); !reflect.DeepEqual(treeBefore, after) {
		t.Fatalf("dry run changed the worktree:\nbefore %v\nafter %v", treeBefore, after)
	}
	if after := snapshotTree(t, root); !reflect.DeepEqual(rootBefore, after) {
		t.Fatalf("dry run changed the main checkout:\nbefore %v\nafter %v", rootBefore, after)
	}

	out, err = runSyncCapture(t, alias, false, reattach, false, true)
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	result := decodeJSON[syncResult](t, out)

	for _, check := range []struct {
		name          string
		planned, done []string
	}{
		{"env", plan.EnvToCopy, result.CopiedEnv},
		{"symlinks", plan.SymlinksToCreate, result.Symlinked},
		{"dirs", plan.DirsToCopy, result.CopiedDirs},
		{"skipped symlinks", conflictPaths(plan, "symlink"), result.SkippedSymlinks},
		{"skipped copyDirs", conflictPaths(plan, "copyDir"), result.SkippedCopyDirs},
	} {
		// slices.Equal because sync prints null when it copies no env files.
		if !slices.Equal(check.planned, check.done) {
			t.Fatalf("%s: planned %v, sync did %v", check.name, check.planned, check.done)
		}
	}
	if (plan.Mode.Planned == "detached") != result.Detached {
		t.Fatalf("planned mode %q, sync detached = %v", plan.Mode.Planned, result.Detached)
	}
	if plan.ConfigHash.Changes != result.UpdatedConfigHash {
		t.Fatalf("planned hash change %v, sync reported %v", plan.ConfigHash.Changes, result.UpdatedConfigHash)
	}
	s, err := state.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Worktrees[alias].ConfigHash; got != plan.ConfigHash.Planned {
		t.Fatalf("planned hash %q, state has %q", plan.ConfigHash.Planned, got)
	}
	return plan, result
}

func conflictPaths(plan syncPlan, kind string) []string {
	paths := []string{}
	for _, conflict := range plan.Conflicts {
		if conflict.Kind == kind {
			paths = append(paths, conflict.Path)
		}
	}
	return paths
}

func TestSyncDryRunReattachWithConflictMatchesSync(t *testing.T) {
	dir := setupIntegrationRepo(t, config.Config{
		WorktreeDir: "../",
		Prefix:      "testproject",
		Symlink:     []string{"node_modules"},
	})
	writeTestFile(t, filepath.Join(dir, "node_modules", "main.js"), "main")
	entry := createSyncTestWorktree(t, dir, "api", true)
	writeTestFile(t, filepath.Join(entry.Path, "node_modules", "local.js"), "local")
	writeTestFile(t, filepath.Join(dir, ".env.local"), "TOKEN=1\n")

	plan, _ := assertDryRunMatchesSync(t, dir, "api", entry.Path, true)

	if !plan.DryRun {
		t.Fatal("plan is not marked as a dry run")
	}
	if !reflect.DeepEqual(plan.EnvToCopy, []string{".env.local"}) {
		t.Fatalf("EnvToCopy = %v", plan.EnvToCopy)
	}
	want := []syncConflict{{Kind: "symlink", Path: "node_modules", Reason: "destination already exists and is not a symlink"}}
	if !reflect.DeepEqual(plan.Conflicts, want) {
		t.Fatalf("Conflicts = %+v", plan.Conflicts)
	}
	if plan.Mode != (syncChange{Current: "detached", Planned: "detached"}) {
		t.Fatalf("Mode = %+v", plan.Mode)
	}
}

func TestSyncDryRunAccountsForEarlierSteps(t *testing.T) {
	for _, tc := range []struct {
		name      string
		mainFiles []string
		symlink   []string
		copyDirs  []string
		conflicts []string
		// links and treeLinks map a path to a link target in the main
		// checkout and in the worktree.
		links     map[string]string
		treeLinks map[string]string
		treeDirs  []string
		foldsCase bool
	}{
		{
			name:      "earlier step repairs a broken link",
			mainFiles: []string{"apps/.env", "conf/f"},
			treeLinks: map[string]string{"conf": "apps"},
			copyDirs:  []string{"conf"},
			conflicts: []string{"conf"},
		},
		{
			name:      "existing links alias two destinations",
			mainFiles: []string{"real/x/f"},
			links:     map[string]string{"l": "real"},
			treeDirs:  []string{"real"},
			treeLinks: map[string]string{"l": "real"},
			copyDirs:  []string{"real/x", "l/x"},
			conflicts: []string{"real/x"},
		},
		{
			name:      "file system ignores case",
			mainFiles: []string{"Conf/.env", "Conf/f"},
			copyDirs:  []string{"conf"},
			conflicts: []string{"conf"},
			foldsCase: true,
		},
		{
			name:      "planned symlink reached through another case",
			mainFiles: []string{"Shared/cache/data.txt"},
			symlink:   []string{"Shared"},
			copyDirs:  []string{"shared/cache"},
			conflicts: []string{"shared/cache"},
			foldsCase: true,
		},
		{
			name:      "env copy creates a symlink destination",
			mainFiles: []string{"apps/web/.env"},
			symlink:   []string{"apps/web"},
			conflicts: []string{"apps/web"},
		},
		{
			name:      "env copy creates a copyDirs destination",
			mainFiles: []string{"conf/.env", "conf/app.txt"},
			copyDirs:  []string{"conf"},
			conflicts: []string{"conf"},
		},
		{
			name:      "symlink provides a copyDirs destination",
			mainFiles: []string{"shared/cache/data.txt"},
			symlink:   []string{"shared"},
			copyDirs:  []string{"shared/cache"},
			conflicts: []string{"shared/cache"},
		},
		{
			name:      "symlink covers a nested symlink",
			mainFiles: []string{"shared/cache/data.txt"},
			symlink:   []string{"shared", "shared/cache"},
			conflicts: []string{"shared/cache"},
		},
		{
			name:      "copied dir covers a nested copy",
			mainFiles: []string{"out/cache/data.txt"},
			copyDirs:  []string{"out", "out/cache"},
			conflicts: []string{"out/cache"},
		},
		{
			name:      "copy creates a parent for a later copy",
			mainFiles: []string{"a/b/data.txt", "a/c/data.txt", "file.txt"},
			copyDirs:  []string{"a/b", "a/c", "file.txt", "missing"},
			conflicts: []string{},
		},
		{
			name:      "unmatched glob",
			symlink:   []string{"none/*"},
			conflicts: []string{"none/*"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := config.Config{WorktreeDir: "../", Prefix: "testproject", Symlink: []string{}}
			dir := setupIntegrationRepo(t, cfg)
			if tc.foldsCase {
				skipUnlessCaseInsensitive(t, dir)
			}
			entry := createSyncTestWorktree(t, dir, "api", false)
			for _, name := range tc.mainFiles {
				writeTestFile(t, filepath.Join(dir, name), name)
			}
			for _, name := range tc.treeDirs {
				if err := os.MkdirAll(filepath.Join(entry.Path, name), 0755); err != nil {
					t.Fatal(err)
				}
			}
			writeTestLinks(t, dir, tc.links)
			writeTestLinks(t, entry.Path, tc.treeLinks)
			cfg.Symlink, cfg.CopyDirs = tc.symlink, tc.copyDirs
			if err := config.Save(dir, cfg); err != nil {
				t.Fatal(err)
			}

			plan, _ := assertDryRunMatchesSync(t, dir, "api", entry.Path, false)

			got := []string{}
			for _, conflict := range plan.Conflicts {
				got = append(got, filepath.ToSlash(conflict.Path))
				if conflict.Reason == "" {
					t.Fatalf("conflict without a reason: %+v", conflict)
				}
			}
			if !reflect.DeepEqual(got, tc.conflicts) {
				t.Fatalf("conflicts = %v, want %v", got, tc.conflicts)
			}
		})
	}
}

func TestSyncDryRunFailsWhenSyncWouldFail(t *testing.T) {
	for _, tc := range []struct {
		name     string
		symlink  []string
		copyDirs []string
		blocker  func(t *testing.T, worktree string)
		// main and links prepare the main checkout, which is the working
		// directory.
		main  []string
		links map[string]string
	}{
		{
			name:  "env source is a broken link",
			links: map[string]string{".env": "nowhere"},
		},
		{
			name:  "env source links to a directory",
			main:  []string{"envdir/f"},
			links: map[string]string{".env": "envdir"},
		},
		{
			name: "env destination links into a missing directory",
			main: []string{".env"},
			blocker: func(t *testing.T, worktree string) {
				writeTestLinks(t, worktree, map[string]string{".env": "missing/dir/file"})
			},
		},
		{
			name:     "file copy destination links into a missing directory",
			main:     []string{"file.txt"},
			copyDirs: []string{"file.txt"},
			blocker: func(t *testing.T, worktree string) {
				writeTestLinks(t, worktree, map[string]string{"file.txt": "missing/file"})
			},
		},
		{
			name:     "relative link breaks inside a copied dir",
			main:     []string{"b/f", "d/f"},
			links:    map[string]string{"d/lnk": "../b"},
			copyDirs: []string{"d", "d/lnk"},
		},
		{
			name:    "file blocks a parent directory",
			symlink: []string{"apps/cache"},
			blocker: func(t *testing.T, worktree string) {
				writeTestFile(t, filepath.Join(worktree, "apps"), "file")
			},
		},
		{
			name:    "broken link blocks a parent directory",
			symlink: []string{"apps/cache"},
			blocker: func(t *testing.T, worktree string) {
				if err := os.Symlink("nowhere", filepath.Join(worktree, "apps")); err != nil {
					t.Fatal(err)
				}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := config.Config{WorktreeDir: "../", Prefix: "testproject", Symlink: []string{}}
			dir := setupIntegrationRepo(t, cfg)
			entry := createSyncTestWorktree(t, dir, "api", false)
			writeTestFile(t, filepath.Join(dir, "apps", "cache", "data.txt"), "data")
			for _, name := range tc.main {
				writeTestFile(t, filepath.Join(dir, name), name)
			}
			writeTestLinks(t, dir, tc.links)
			if tc.blocker != nil {
				tc.blocker(t, entry.Path)
			}
			cfg.Symlink, cfg.CopyDirs = tc.symlink, tc.copyDirs
			if err := config.Save(dir, cfg); err != nil {
				t.Fatal(err)
			}
			before := snapshotTree(t, entry.Path)
			mainBefore := snapshotTree(t, dir)

			if _, err := runSyncCapture(t, "api", true, false, false, true); err == nil {
				t.Fatal("dry run succeeded")
			}
			if !reflect.DeepEqual(before, snapshotTree(t, entry.Path)) ||
				!reflect.DeepEqual(mainBefore, snapshotTree(t, dir)) {
				t.Fatal("dry run changed the worktree or the main checkout")
			}
			if _, err := runSyncCapture(t, "api", false, false, false, true); err == nil {
				t.Fatal("sync succeeded, so the dry run error is wrong")
			}
		})
	}
}

func TestSyncDryRunListsHooksWithoutRunningThem(t *testing.T) {
	cfg := config.Config{WorktreeDir: "../", Prefix: "testproject", Symlink: []string{}}
	dir := setupIntegrationRepo(t, cfg)
	entry := createSyncTestWorktree(t, dir, "api", true)
	cfg.AfterCreate = config.Commands("touch first.txt", "touch second.txt")
	cfg.AfterDetachedCreate = config.Commands("touch detached.txt")
	if err := config.Save(dir, cfg); err != nil {
		t.Fatal(err)
	}
	treeBefore := snapshotTree(t, entry.Path)
	stateBefore := snapshotTree(t, filepath.Join(dir, ".grove"))

	out, err := runSyncCapture(t, "api", true, true, true, true)
	if err != nil {
		t.Fatal(err)
	}
	plan := decodeJSON[syncPlan](t, out)
	if !reflect.DeepEqual(plan.HooksToRun, cfg.AfterCreate.Strings()) {
		t.Fatalf("HooksToRun = %v", plan.HooksToRun)
	}
	if !plan.ConfigHash.Changes || plan.Mode != (syncChange{Current: "detached", Planned: "attached", Changes: true}) {
		t.Fatalf("plan = %+v", plan)
	}

	out, err = runSyncCapture(t, "api", true, true, true, false)
	if err != nil {
		t.Fatal(err)
	}
	want := `Dry run: plan to sync "api". Nothing was changed.
  mode: would change from detached to attached
  config hash: would be updated
  would run hooks, in order:
    1. touch first.txt
    2. touch second.txt
`
	if out != want {
		t.Fatalf("text plan =\n%s", out)
	}

	out, err = runSyncCapture(t, "api", true, false, false, true)
	if err != nil {
		t.Fatal(err)
	}
	if plan := decodeJSON[syncPlan](t, out); len(plan.HooksToRun) != 0 {
		t.Fatalf("HooksToRun without --hooks = %v", plan.HooksToRun)
	}
	if !reflect.DeepEqual(treeBefore, snapshotTree(t, entry.Path)) ||
		!reflect.DeepEqual(stateBefore, snapshotTree(t, filepath.Join(dir, ".grove"))) {
		t.Fatal("dry run changed the worktree or state")
	}

	out, err = runSyncCapture(t, "api", false, true, true, true)
	if err != nil {
		t.Fatal(err)
	}
	if result := decodeJSON[syncResult](t, out); !reflect.DeepEqual(result.RanHooks, plan.HooksToRun) {
		t.Fatalf("RanHooks = %v", result.RanHooks)
	}
}

func writeTestLinks(t *testing.T, dir string, links map[string]string) {
	t.Helper()
	for name, target := range links {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, path); err != nil {
			t.Fatal(err)
		}
	}
}

func skipUnlessCaseInsensitive(t *testing.T, dir string) {
	t.Helper()
	writeTestFile(t, filepath.Join(dir, "case-probe"), "")
	if _, err := os.Stat(filepath.Join(dir, "CASE-PROBE")); os.IsNotExist(err) {
		t.Skip("file system is case-sensitive")
	} else if err != nil {
		t.Fatal(err)
	}
}

func TestSyncDryRunTextListsPlannedWork(t *testing.T) {
	cfg := config.Config{WorktreeDir: "../", Prefix: "testproject", Symlink: []string{"node_modules", "vendor"}}
	dir := setupIntegrationRepo(t, cfg)
	writeTestFile(t, filepath.Join(dir, "node_modules", "f"), "f")
	writeTestFile(t, filepath.Join(dir, "vendor", "f"), "f")
	entry := createSyncTestWorktree(t, dir, "api", true)
	writeTestFile(t, filepath.Join(entry.Path, "vendor", "local"), "local")
	writeTestFile(t, filepath.Join(dir, ".env"), "A=1")
	writeTestFile(t, filepath.Join(dir, "cache", "f"), "f")
	cfg.CopyDirs = []string{"cache"}
	if err := config.Save(dir, cfg); err != nil {
		t.Fatal(err)
	}

	out, err := runSyncCapture(t, "api", true, true, false, false)
	if err != nil {
		t.Fatal(err)
	}
	want := `Dry run: plan to sync "api". Nothing was changed.
  would copy env: .env
  would create symlinks: node_modules
  would copy dirs: cache
  conflicts (would be skipped):
    symlink vendor: destination already exists and is not a symlink
  mode: would stay detached
  config hash: would be updated
`
	if out != want {
		t.Fatalf("text plan =\n%s", out)
	}
	plan, _ := assertDryRunMatchesSync(t, dir, "api", entry.Path, true)
	if !reflect.DeepEqual(plan.SymlinksToCreate, []string{"node_modules"}) {
		t.Fatalf("SymlinksToCreate = %v", plan.SymlinksToCreate)
	}
}

func TestSyncDryRunRefusesDanglingEnvLinkLikeSync(t *testing.T) {
	dir := setupIntegrationRepo(t, config.Config{WorktreeDir: "../", Prefix: "testproject", Symlink: []string{}})
	createName, createFrom, createDetach, createJSON = "dangling-env", "", false, false
	t.Cleanup(func() { createName = "" })
	if err := runCreate(createCmd, []string{"feature/dangling-env"}); err != nil {
		t.Fatal(err)
	}
	s, err := state.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	entry := s.Worktrees["dangling-env"]
	t.Cleanup(func() { cleanupWorktree(t, dir, entry.Path) })
	if err := os.WriteFile(filepath.Join(dir, ".env.local"), []byte("PORT=3000\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(entry.Path, ".env.local")
	if err := os.Symlink(".env.missing", link); err != nil {
		t.Fatal(err)
	}
	stateBefore, err := os.ReadFile(filepath.Join(dir, ".grove", "state.json"))
	if err != nil {
		t.Fatal(err)
	}

	syncHooks, syncReattach, syncDryRun, syncJSON = false, false, true, true
	t.Cleanup(func() { syncDryRun, syncJSON = false, false })
	out, dryErr := captureStdout(t, func() error { return runSync(syncCmd, []string{"dangling-env"}) })
	if !errors.Is(dryErr, files.ErrUnsafeEnvDestination) {
		t.Fatalf("dry run error = %v, plan %s; want ErrUnsafeEnvDestination", dryErr, out)
	}
	if strings.TrimSpace(out) != "" {
		t.Fatalf("dry run printed a plan despite the error: %s", out)
	}
	if target, err := os.Readlink(link); err != nil || target != ".env.missing" {
		t.Fatalf("dry run changed the link: %q %v", target, err)
	}
	if _, err := os.Lstat(filepath.Join(entry.Path, ".env.missing")); !os.IsNotExist(err) {
		t.Fatalf("dry run created the link target: %v", err)
	}
	if stateAfter, _ := os.ReadFile(filepath.Join(dir, ".grove", "state.json")); string(stateAfter) != string(stateBefore) {
		t.Fatal("dry run changed state")
	}

	syncDryRun, syncJSON = false, false
	_, realErr := captureStdout(t, func() error { return runSync(syncCmd, []string{"dangling-env"}) })
	if realErr == nil || realErr.Error() != dryErr.Error() {
		t.Fatalf("sync error = %v, dry run error = %v; want the same", realErr, dryErr)
	}
}
