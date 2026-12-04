package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/verbaux/grove/internal/config"
	"github.com/verbaux/grove/internal/git"
	"github.com/verbaux/grove/internal/ports"
	"github.com/verbaux/grove/internal/state"
)

func TestWhyPortInfoSource(t *testing.T) {
	cfg := config.Config{PortRange: &config.PortRange{Min: 4000, Max: 4009}}
	hash := ports.ForAlias("auth", 4000, 4009)
	other := 4000 + (hash-4000+1)%10

	cases := []struct {
		port int
		want string
	}{
		{hash, "hash"},
		{other, "probed"},
		{5000, "outside-range"},
		{0, "unassigned"},
	}
	for _, c := range cases {
		got := whyPortInfo(cfg, "auth", c.port, nil)
		if got.Source != c.want || got.Hash != hash {
			t.Errorf("port %d: source=%q hash=%d, want source=%q hash=%d", c.port, got.Source, got.Hash, c.want, hash)
		}
	}
}

func TestBuildWhyMarksCustomPath(t *testing.T) {
	root := t.TempDir()
	cfg := config.Config{WorktreeDir: "wts", Prefix: "p"}
	standard, err := configuredWorktreePath(root, cfg, "x")
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{standard: "standard", filepath.Join(root, "elsewhere"): "custom"} {
		got, err := buildWhy(root, cfg, "x", state.WorktreeEntry{Branch: "b", Path: path, Port: 1})
		if err != nil {
			t.Fatal(err)
		}
		if got.PathSource != want || got.StandardPath != standard {
			t.Errorf("path %q: source=%q standard=%q, want source=%q standard=%q", path, got.PathSource, got.StandardPath, want, standard)
		}
	}
}

func TestBuildWhyDetachedSkipsSymlinksAndListsDetachedHook(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "node_modules"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{
		WorktreeDir:         "wts",
		Symlink:             []string{"node_modules"},
		AfterCreate:         config.Commands("a"),
		AfterDetachedCreate: config.Commands("d"),
	}
	linked, err := buildWhy(root, cfg, "x", state.WorktreeEntry{Branch: "b", Path: "/p"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(linked.Symlinks, []string{"node_modules"}) || linked.Hooks.AfterDetachedCreate != nil {
		t.Fatalf("attached: symlinks=%v detachedHook=%v", linked.Symlinks, linked.Hooks.AfterDetachedCreate)
	}
	detached, err := buildWhy(root, cfg, "x", state.WorktreeEntry{Branch: "b", Path: "/p", Detached: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(detached.Symlinks) != 0 || !slices.Equal(detached.Hooks.AfterDetachedCreate, []string{"d"}) {
		t.Fatalf("detached: symlinks=%v detachedHook=%v", detached.Symlinks, detached.Hooks.AfterDetachedCreate)
	}
}

func TestWhyJSONForManagedWorktree(t *testing.T) {
	dir := setupIntegrationRepo(t, config.Config{
		WorktreeDir:    "wts",
		Prefix:         "Shop",
		PortEnv:        []string{"PORT"},
		ComposeProject: true,
		AfterCreate:    config.Commands("true"),
	})
	setCreateJSONFlags(t)
	if _, err := captureStdout(t, func() error { return runCreate(createCmd, []string{"feature/cart"}) }); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(filepath.Join(dir, ".grove", "state.json"))
	if err != nil {
		t.Fatal(err)
	}

	whyJSON = true
	t.Cleanup(func() { whyJSON = false })
	out, err := captureStdout(t, func() error { return runWhy(whyCmd, []string{"cart"}) })
	if err != nil {
		t.Fatal(err)
	}
	var got whyResult
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, out)
	}
	s, _ := state.Load(dir)
	entry := s.Worktrees["cart"]
	if got.Alias != "cart" || got.Path != entry.Path || got.PathSource != "standard" || got.ConfigStatus != "ok" {
		t.Fatalf("unexpected result: %+v", got)
	}
	if got.Port.Value != entry.Port || !slices.Equal(got.Port.PortEnv, []string{"PORT"}) {
		t.Fatalf("port = %+v, want value %d with portEnv PORT", got.Port, entry.Port)
	}
	if !slices.Contains(got.Env, "COMPOSE_PROJECT_NAME=shop-cart") || !slices.Equal(got.Hooks.AfterCreate, []string{"true"}) {
		t.Fatalf("env=%v hooks=%+v", got.Env, got.Hooks)
	}

	if got.EventHooks != nil {
		t.Fatalf("eventHooks = %v, want omitted when the hooks block is not configured", got.EventHooks)
	}
	if strings.Contains(out, `"envFiles"`) {
		t.Fatalf("envFiles must be omitted when envInclude and envExclude are not set:\n%s", out)
	}

	after, err := os.ReadFile(filepath.Join(dir, ".grove", "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("why changed .grove/state.json")
	}

	if err := runWhy(whyCmd, []string{"1"}); err == nil {
		t.Fatal("expected an error for the main worktree")
	}
	orphanPath := filepath.Join(t.TempDir(), "orphan")
	if _, err := git.AddWorktree(orphanPath, "feature/why-orphan", ""); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = git.RemoveWorktree(orphanPath, true) })
	if err := runWhy(whyCmd, []string{orphanPath}); err == nil {
		t.Fatal("expected an error for an orphan worktree")
	}
	if err := runWhy(whyCmd, []string{"missing"}); err == nil {
		t.Fatal("expected an error for an unknown worktree")
	}
}
