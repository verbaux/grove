package config

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// In Go, tests live next to the code they test (same package).
// Every test function starts with Test and takes *testing.T.
// t.Fatal = stop this test immediately (like throwing in JS).
// t.Errorf = log failure but keep going (like console.error + a flag).

func TestSaveAndLoad(t *testing.T) {
	// t.TempDir() creates a temp directory that's auto-cleaned after the test.
	// Like creating a temp folder in beforeEach and deleting in afterEach.
	dir := t.TempDir()

	want := Config{
		WorktreeDir: "../",
		Prefix:      "myproject",
		Symlink:     []string{"node_modules", ".yarn"},
		AfterCreate: Commands("make setup"),
	}

	if err := Save(dir, want); err != nil {
		t.Fatal("Save failed:", err)
	}

	got, err := Load(dir)
	if err != nil {
		t.Fatal("Load failed:", err)
	}

	// Go doesn't have deep equality built into == for slices,
	// so we compare field by field.
	if got.WorktreeDir != want.WorktreeDir {
		t.Errorf("WorktreeDir = %q, want %q", got.WorktreeDir, want.WorktreeDir)
	}
	if got.Prefix != want.Prefix {
		t.Errorf("Prefix = %q, want %q", got.Prefix, want.Prefix)
	}
	if len(got.AfterCreate) != len(want.AfterCreate) {
		t.Fatalf("AfterCreate len = %d, want %d", len(got.AfterCreate), len(want.AfterCreate))
	}
	for i := range want.AfterCreate {
		if got.AfterCreate[i] != want.AfterCreate[i] {
			t.Errorf("AfterCreate[%d] = %q, want %q", i, got.AfterCreate[i], want.AfterCreate[i])
		}
	}
	if len(got.Symlink) != len(want.Symlink) {
		t.Fatalf("Symlink length = %d, want %d", len(got.Symlink), len(want.Symlink))
	}
	for i := range want.Symlink {
		if got.Symlink[i] != want.Symlink[i] {
			t.Errorf("Symlink[%d] = %q, want %q", i, got.Symlink[i], want.Symlink[i])
		}
	}
}

func TestLoadMissing(t *testing.T) {
	dir := t.TempDir()

	_, err := Load(dir)
	if err == nil {
		t.Fatal("expected error when .groverc.json is missing")
	}
}

func TestLoadRejectsNegativeMaxWorktrees(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(`{"maxWorktrees": -1}`), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir); err == nil || !strings.Contains(err.Error(), "maxWorktrees") {
		t.Fatalf("Load error = %v, want maxWorktrees error", err)
	}
}

func TestSetupHashIgnoresMaxWorktrees(t *testing.T) {
	base := Config{WorktreeDir: "../", Prefix: "p"}
	limited := base
	limited.MaxWorktrees = 3
	a, err := SetupHash(base)
	if err != nil {
		t.Fatal(err)
	}
	b, err := SetupHash(limited)
	if err != nil {
		t.Fatal(err)
	}
	if a != b {
		t.Fatal("maxWorktrees must not change the setup hash")
	}
}

func TestLoadInvalidJSON(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, FileName)

	os.WriteFile(path, []byte("{bad json}"), 0644)

	_, err := Load(dir)
	if err == nil {
		t.Fatal("expected error for invalid JSON")
	}
}

func TestExpandSymlinkGlobsDeduplicatesAndSortsDirectories(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{
		"node_modules",
		"apps/web/node_modules",
		"apps/api/node_modules",
	} {
		if err := os.MkdirAll(filepath.Join(root, name), 0755); err != nil {
			t.Fatal(err)
		}
	}
	cfg := Config{Symlink: []string{
		"apps/*/node_modules",
		"node_modules",
		"apps/web/node_modules",
	}}

	got, err := ExpandSymlink(root, cfg)
	if err != nil {
		t.Fatal(err)
	}
	want := PathExpansion{Paths: []string{
		filepath.Join("apps", "api", "node_modules"),
		filepath.Join("apps", "web", "node_modules"),
		"node_modules",
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ExpandSymlink() = %#v, want %#v", got, want)
	}
	if !reflect.DeepEqual(cfg.Symlink, []string{"apps/*/node_modules", "node_modules", "apps/web/node_modules"}) {
		t.Fatalf("ExpandSymlink mutated raw config: %v", cfg.Symlink)
	}
}

func TestExpandCopyDirsWarnsForUnmatchedPatternsAndFiles(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "packages", "good", "dist"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "packages", "file"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "packages", "file", "dist"), []byte("not a directory"), 0644); err != nil {
		t.Fatal(err)
	}
	cfg := Config{CopyDirs: []string{"packages/*/dist", "apps/*/dist"}}

	got, err := ExpandCopyDirs(root, cfg)
	if err != nil {
		t.Fatal(err)
	}
	want := PathExpansion{
		Paths: []string{filepath.Join("packages", "good", "dist")},
		Warnings: []PathExpansionWarning{
			{Pattern: "packages/*/dist", Path: filepath.Join("packages", "file", "dist"), Reason: PathMatchNotDirectory},
			{Pattern: "apps/*/dist", Reason: PathPatternUnmatched},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ExpandCopyDirs() = %#v, want %#v", got, want)
	}
}

func TestExpandSymlinkRejectsInvalidGlob(t *testing.T) {
	_, err := ExpandSymlink(t.TempDir(), Config{Symlink: []string{"[invalid"}})
	if err == nil {
		t.Fatal("expected invalid glob to return an error")
	}
}

func TestExpandSymlinkSkipsEmptyEntry(t *testing.T) {
	got, err := ExpandSymlink(t.TempDir(), Config{Symlink: []string{""}})
	if err != nil {
		t.Fatal(err)
	}
	want := PathExpansion{}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ExpandSymlink() = %#v, want %#v", got, want)
	}
}

func TestExpandSymlinkHandlesGlobMetacharactersInRoot(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "proj[1]")
	if err := os.MkdirAll(filepath.Join(root, "node_modules"), 0755); err != nil {
		t.Fatal(err)
	}

	got, err := ExpandSymlink(root, Config{Symlink: []string{"node_modules"}})
	if err != nil {
		t.Fatal(err)
	}
	want := PathExpansion{Paths: []string{"node_modules"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ExpandSymlink() = %#v, want %#v", got, want)
	}
}

func TestExpandPathsConfinesGlobsToRootAndSkipsRootItself(t *testing.T) {
	root := t.TempDir()
	got, err := ExpandCopyDirs(root, Config{CopyDirs: []string{"../*", "/etc", "."}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Paths) != 0 {
		t.Fatalf("ExpandCopyDirs escaped or matched root: %v", got.Paths)
	}
}

func TestExpandPathsPreservesLiteralFilesButSkipsFilesMatchedByGlob(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "pnpm-lock.yaml"), []byte("lock"), 0644); err != nil {
		t.Fatal(err)
	}

	got, err := ExpandCopyDirs(root, Config{CopyDirs: []string{"pnpm-lock.yaml", "*.yaml"}})
	if err != nil {
		t.Fatal(err)
	}
	want := PathExpansion{
		Paths: []string{"pnpm-lock.yaml"},
		Warnings: []PathExpansionWarning{{
			Pattern: "*.yaml", Path: "pnpm-lock.yaml", Reason: PathMatchNotDirectory,
		}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ExpandCopyDirs() = %#v, want %#v", got, want)
	}
}

func TestExpandPathsSupportsEscapedGlobMetacharacters(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "app[dev]"), 0755); err != nil {
		t.Fatal(err)
	}

	got, err := ExpandSymlink(root, Config{Symlink: []string{`app\[dev\]`}})
	if err != nil {
		t.Fatal(err)
	}
	want := PathExpansion{Paths: []string{"app[dev]"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ExpandSymlink() = %#v, want %#v", got, want)
	}
}

func TestFindRootWalkUp(t *testing.T) {
	root := t.TempDir()
	if err := Save(root, Default()); err != nil {
		t.Fatal(err)
	}

	child := filepath.Join(root, "a", "b")
	if err := os.MkdirAll(child, 0755); err != nil {
		t.Fatal(err)
	}

	got, err := FindRoot(child)
	if err != nil {
		t.Fatal("FindRoot failed:", err)
	}

	// EvalSymlinks to normalize /tmp vs /private/tmp on macOS
	want, _ := filepath.EvalSymlinks(root)
	got, _ = filepath.EvalSymlinks(got)
	if got != want {
		t.Errorf("FindRoot = %q, want %q", got, want)
	}
}

func TestFindRootWorktree(t *testing.T) {
	root := t.TempDir()

	run := func(dir, name string, args ...string) {
		t.Helper()
		cmd := exec.Command(name, args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s %v failed: %s\n%s", name, args, err, out)
		}
	}

	run(root, "git", "init")
	run(root, "git", "config", "user.email", "test@test.com")
	run(root, "git", "config", "user.name", "Test")

	// Commit a dummy file so the repo has a HEAD commit
	os.WriteFile(filepath.Join(root, "README"), []byte("x"), 0644)
	run(root, "git", "add", ".")
	run(root, "git", "commit", "-m", "init")

	// Create the worktree BEFORE adding .groverc.json, so the worktree
	// won't have the config file (it's untracked in the main repo).
	wtDir := filepath.Join(t.TempDir(), "worktree")
	run(root, "git", "worktree", "add", wtDir, "-b", "test-branch")
	t.Cleanup(func() {
		cmd := exec.Command("git", "worktree", "remove", "--force", wtDir)
		cmd.Dir = root
		cmd.Run()
	})

	// Now place .groverc.json in the main repo (untracked)
	if err := Save(root, Default()); err != nil {
		t.Fatal(err)
	}

	got, err := FindRoot(wtDir)
	if err != nil {
		t.Fatal("FindRoot from worktree failed:", err)
	}

	want, _ := filepath.EvalSymlinks(root)
	got, _ = filepath.EvalSymlinks(got)
	if got != want {
		t.Errorf("FindRoot = %q, want %q", got, want)
	}
}

func TestFindRootNoConfig(t *testing.T) {
	dir := t.TempDir()

	_, err := FindRoot(dir)
	if err == nil {
		t.Fatal("expected error when no .groverc.json exists anywhere")
	}
}

func TestHookCommandsUnmarshalString(t *testing.T) {
	var a HookCommands
	if err := json.Unmarshal([]byte(`"npm install"`), &a); err != nil {
		t.Fatal(err)
	}
	if len(a) != 1 || a[0].Run != "npm install" {
		t.Errorf("got %v, want [npm install]", a)
	}
}

func TestHookCommandsUnmarshalArray(t *testing.T) {
	var a HookCommands
	if err := json.Unmarshal([]byte(`["npm ci","npm run build"]`), &a); err != nil {
		t.Fatal(err)
	}
	if len(a) != 2 || a[0].Run != "npm ci" || a[1].Run != "npm run build" {
		t.Errorf("got %v, want [npm ci, npm run build]", a)
	}
}

func TestHookCommandsUnmarshalEmpty(t *testing.T) {
	var a HookCommands
	if err := json.Unmarshal([]byte(`""`), &a); err != nil {
		t.Fatal(err)
	}
	if len(a) != 0 {
		t.Errorf("empty string should yield empty, got %v", a)
	}
}

func TestHookCommandsMarshalSingle(t *testing.T) {
	a := Commands("npm install")
	data, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != `"npm install"` {
		t.Errorf("got %s, want \"npm install\"", data)
	}
}

func TestHookCommandsMarshalArray(t *testing.T) {
	a := Commands("a", "b")
	data, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != `["a","b"]` {
		t.Errorf("got %s, want [a,b]", data)
	}
}

func TestHookCommandsMarshalEmpty(t *testing.T) {
	a := Commands()
	data, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != `""` {
		t.Errorf("got %s, want empty string", data)
	}
}

func TestSetupHashStableAcrossNonSetupFields(t *testing.T) {
	base := Config{
		Schema:      "https://example.com/schema.json",
		WorktreeDir: "../",
		Prefix:      "project",
		Symlink:     []string{"node_modules"},
		AfterCreate: Commands("npm install"),
		Editor:      "code",
	}
	changedNonSetup := base
	changedNonSetup.Schema = "https://example.com/other-schema.json"
	changedNonSetup.Editor = "vim"
	changedNonSetup.BaseBranch = "develop"

	baseHash, err := SetupHash(base)
	if err != nil {
		t.Fatal(err)
	}
	nonSetupHash, err := SetupHash(changedNonSetup)
	if err != nil {
		t.Fatal(err)
	}
	if baseHash != nonSetupHash {
		t.Fatalf("non-setup fields changed setup hash: %q != %q", baseHash, nonSetupHash)
	}

	changedSetup := base
	changedSetup.Symlink = append(changedSetup.Symlink, ".husky/_")
	setupHash, err := SetupHash(changedSetup)
	if err != nil {
		t.Fatal(err)
	}
	if setupHash == baseHash {
		t.Fatal("setup field change did not change setup hash")
	}
	if !strings.HasPrefix(baseHash, "sha256:") {
		t.Fatalf("hash should include algorithm prefix, got %q", baseHash)
	}
}

func TestCopyDirsOnDetachDefaultsToEnabled(t *testing.T) {
	cfg := Config{}
	if !cfg.ShouldCopyDirs(true) {
		t.Fatal("missing copyDirsOnDetach should preserve detached copies")
	}

	disabled := false
	cfg.CopyDirsOnDetach = &disabled
	if cfg.ShouldCopyDirs(true) {
		t.Fatal("copyDirsOnDetach=false should skip detached copies")
	}
	if !cfg.ShouldCopyDirs(false) {
		t.Fatal("copyDirsOnDetach must not affect normal creates")
	}
}

func TestCopyDirsOnDetachFalseRoundTrips(t *testing.T) {
	dir := t.TempDir()
	disabled := false
	want := Config{WorktreeDir: "../", Prefix: "project", CopyDirsOnDetach: &disabled}
	if err := Save(dir, want); err != nil {
		t.Fatal(err)
	}
	got, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got.CopyDirsOnDetach == nil || *got.CopyDirsOnDetach {
		t.Fatalf("CopyDirsOnDetach = %v, want explicit false", got.CopyDirsOnDetach)
	}
}

func TestCopyDirsOnDetachSetupHashUsesEffectiveValue(t *testing.T) {
	base := Config{WorktreeDir: "../", Prefix: "project", CopyDirs: []string{"dist"}}
	explicitEnabled := true
	enabled := base
	enabled.CopyDirsOnDetach = &explicitEnabled
	disabledValue := false
	disabled := base
	disabled.CopyDirsOnDetach = &disabledValue

	baseHash, err := SetupHash(base)
	if err != nil {
		t.Fatal(err)
	}
	enabledHash, err := SetupHash(enabled)
	if err != nil {
		t.Fatal(err)
	}
	disabledHash, err := SetupHash(disabled)
	if err != nil {
		t.Fatal(err)
	}
	if enabledHash != baseHash {
		t.Fatal("explicit default changed setup hash")
	}
	if disabledHash == baseHash {
		t.Fatal("copyDirsOnDetach=false did not change setup hash")
	}
}

func TestConfigBackwardCompatString(t *testing.T) {
	dir := t.TempDir()
	raw := `{"worktreeDir":"../","prefix":"x","symlink":["node_modules"],"afterCreate":"npm install"}`
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(raw), 0644); err != nil {
		t.Fatal(err)
	}
	got, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.AfterCreate) != 1 || got.AfterCreate[0].Run != "npm install" {
		t.Errorf("got %v", got.AfterCreate)
	}
}

func TestConfigArrayForm(t *testing.T) {
	dir := t.TempDir()
	raw := `{"worktreeDir":"../","prefix":"x","symlink":["node_modules"],"afterCreate":["npm ci","npm run build"]}`
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(raw), 0644); err != nil {
		t.Fatal(err)
	}
	got, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.AfterCreate) != 2 {
		t.Fatalf("got %v", got.AfterCreate)
	}
}

func TestRemoveHooksLoadStringOrArray(t *testing.T) {
	dir := t.TempDir()
	raw := `{"worktreeDir":"../","prefix":"x","symlink":[],"beforeRemove":"npm run stop","afterRemove":["docker compose down","rm -rf /tmp/x"]}`
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(raw), 0644); err != nil {
		t.Fatal(err)
	}
	got, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.BeforeRemove) != 1 || got.BeforeRemove[0].Run != "npm run stop" {
		t.Fatalf("beforeRemove = %v", got.BeforeRemove)
	}
	if len(got.AfterRemove) != 2 || got.AfterRemove[0].Run != "docker compose down" || got.AfterRemove[1].Run != "rm -rf /tmp/x" {
		t.Fatalf("afterRemove = %v", got.AfterRemove)
	}
}

func TestResolvedPortRange(t *testing.T) {
	tests := []struct {
		name     string
		r        *PortRange
		min, max int
	}{
		{"nil", nil, DefaultPortMin, DefaultPortMax},
		{"valid", &PortRange{Min: 4000, Max: 4999}, 4000, 4999},
		{"max port", &PortRange{Min: 65000, Max: MaxPort}, 65000, MaxPort},
		{"reversed", &PortRange{Min: 5000, Max: 4000}, DefaultPortMin, DefaultPortMax},
		{"above max port", &PortRange{Min: 60000, Max: 70000}, DefaultPortMin, DefaultPortMax},
	}
	for _, tt := range tests {
		gotMin, gotMax := Config{PortRange: tt.r}.ResolvedPortRange()
		if gotMin != tt.min || gotMax != tt.max {
			t.Errorf("%s: ResolvedPortRange() = %d-%d, want %d-%d", tt.name, gotMin, gotMax, tt.min, tt.max)
		}
	}
}

// initRepoWithWorktree makes a repository at a resolved temporary path,
// lets prepare add files before the first commit, and adds a linked worktree.
func initRepoWithWorktree(t *testing.T, prepare func(root string)) (root, wt string) {
	t.Helper()
	run := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	run(root, "init", "-b", "main")
	run(root, "config", "user.email", "test@test.com")
	run(root, "config", "user.name", "Test")
	prepare(root)
	// -f: a global excludes file can ignore .groverc.json.
	run(root, "add", "-f", ".")
	run(root, "commit", "-m", "init")
	parent, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	wt = filepath.Join(parent, "wt")
	run(root, "worktree", "add", "-b", "feature", wt)
	t.Cleanup(func() {
		cmd := exec.Command("git", "worktree", "remove", "--force", wt)
		cmd.Dir = root
		_ = cmd.Run()
	})
	return root, wt
}

func TestFindRootMapsTrackedConfigInLinkedWorktreeToMainCheckout(t *testing.T) {
	root, wt := initRepoWithWorktree(t, func(root string) {
		if err := Save(root, Default()); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(root, "apps", "web"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := Save(filepath.Join(root, "apps", "web"), Default()); err != nil {
			t.Fatal(err)
		}
	})
	src := filepath.Join(wt, "apps", "web", "src")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}

	for dir, want := range map[string]string{
		wt:  root,
		src: filepath.Join(root, "apps", "web"),
	} {
		got, err := FindRoot(dir)
		if err != nil {
			t.Fatalf("FindRoot(%s): %v", dir, err)
		}
		if got != want {
			t.Errorf("FindRoot(%s) = %q, want %q", dir, got, want)
		}
	}
}

func TestFindRootFindsUntrackedSubdirConfigFromLinkedWorktree(t *testing.T) {
	root, wt := initRepoWithWorktree(t, func(root string) {
		if err := os.MkdirAll(filepath.Join(root, "apps", "web"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "apps", "web", "index.js"), []byte("\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	})
	if err := Save(filepath.Join(root, "apps", "web"), Default()); err != nil {
		t.Fatal(err)
	}

	got, err := FindRoot(filepath.Join(wt, "apps", "web"))
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(root, "apps", "web"); got != want {
		t.Errorf("FindRoot = %q, want %q", got, want)
	}
}
