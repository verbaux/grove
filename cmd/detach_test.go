package cmd

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/verbaux/grove/internal/config"
	"github.com/verbaux/grove/internal/state"
)

func TestDetachExpandsGlobPatterns(t *testing.T) {
	dir := setupIntegrationRepo(t, config.Config{
		WorktreeDir: "../",
		Prefix:      "testproject",
		Symlink:     []string{"apps/*/node_modules"},
	})
	for _, name := range []string{"apps/web/node_modules", "apps/api/node_modules"} {
		if err := os.MkdirAll(filepath.Join(dir, name), 0755); err != nil {
			t.Fatal(err)
		}
	}
	createName, createFrom, createDetach, createJSON = "detach-globs", "", false, false
	t.Cleanup(func() { createName, detachCopy = "", false })
	if err := runCreate(createCmd, []string{"feature/detach-globs"}); err != nil {
		t.Fatal(err)
	}
	s, err := state.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	entry, ok := s.Get("detach-globs")
	if !ok {
		t.Fatal("missing detach-globs state entry")
	}
	if err := os.Chdir(entry.Path); err != nil {
		t.Fatal(err)
	}
	detachCopy = true
	if err := runDetach(detachCmd, nil); err != nil {
		t.Fatal(err)
	}
	s, err = state.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	entry, ok = s.Get("detach-globs")
	if !ok || !entry.Detached {
		t.Fatalf("detached state entry = %+v", entry)
	}
	for _, name := range []string{"apps/web/node_modules", "apps/api/node_modules"} {
		info, err := os.Lstat(filepath.Join(entry.Path, name))
		if err != nil {
			t.Fatal(err)
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			t.Fatalf("%s was not detached into a real directory", name)
		}
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	remove := exec.Command("git", "worktree", "remove", "--force", entry.Path)
	remove.Dir = dir
	if out, err := remove.CombinedOutput(); err != nil {
		t.Fatalf("cleanup failed: %s", out)
	}
}

func TestDetachRecordsModeWhenNoSymlinksRemain(t *testing.T) {
	dir := setupIntegrationRepo(t, config.Config{
		WorktreeDir: "../",
		Prefix:      "testproject",
		Symlink:     []string{},
	})
	createName, createFrom, createDetach, createJSON = "detach-migration", "", false, false
	t.Cleanup(func() { createName = "" })
	if err := runCreate(createCmd, []string{"feature/detach-migration"}); err != nil {
		t.Fatal(err)
	}
	s, err := state.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	entry, ok := s.Get("detach-migration")
	if !ok {
		t.Fatal("missing detach-migration state entry")
	}
	t.Cleanup(func() {
		_ = os.Chdir(dir)
		cleanupWorktree(t, dir, entry.Path)
	})
	if err := os.Chdir(entry.Path); err != nil {
		t.Fatal(err)
	}
	if err := runDetach(detachCmd, nil); err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}

	s, err = state.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	entry, ok = s.Get("detach-migration")
	if !ok || !entry.Detached {
		t.Fatalf("migration did not record detached mode: %+v", entry)
	}
}

func TestDetachDoesNotRecordModeWhenAnySymlinkRemovalFails(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can remove files from a read-only directory")
	}
	dir := setupIntegrationRepo(t, config.Config{
		WorktreeDir: "../",
		Prefix:      "testproject",
		Symlink:     []string{"node_modules", "packages/ui/node_modules"},
	})
	for _, name := range []string{"node_modules", "packages/ui/node_modules"} {
		if err := os.MkdirAll(filepath.Join(dir, name), 0755); err != nil {
			t.Fatal(err)
		}
	}
	createName, createFrom, createDetach, createJSON = "detach-failure", "", false, false
	t.Cleanup(func() { createName = "" })
	if err := runCreate(createCmd, []string{"feature/detach-failure"}); err != nil {
		t.Fatal(err)
	}
	s, err := state.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	entry, ok := s.Get("detach-failure")
	if !ok {
		t.Fatal("missing detach-failure state entry")
	}
	t.Cleanup(func() {
		_ = os.Chdir(dir)
		cleanupWorktree(t, dir, entry.Path)
	})
	if err := os.Chdir(entry.Path); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(entry.Path, 0555); err != nil {
		t.Fatal(err)
	}
	err = runDetach(detachCmd, nil)
	if chmodErr := os.Chmod(entry.Path, 0755); chmodErr != nil {
		t.Fatal(chmodErr)
	}
	if err == nil {
		t.Fatal("expected symlink removal failure")
	}
	for _, want := range []string{"1 symlink removal(s) failed after 1 succeeded", "detached mode was not recorded", "grove sync detach-failure"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("detach error %q does not contain %q", err, want)
		}
	}
	if _, err := os.Lstat(filepath.Join(entry.Path, "node_modules")); err != nil {
		t.Fatalf("expected failed root symlink removal: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(entry.Path, "packages/ui/node_modules")); !os.IsNotExist(err) {
		t.Fatalf("expected nested symlink to be removed: %v", err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}

	s, err = state.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	entry, ok = s.Get("detach-failure")
	if !ok || entry.Detached {
		t.Fatalf("failed detach changed state: %+v", entry)
	}
}

func TestIsSubdir(t *testing.T) {
	parent := filepath.Join(string(filepath.Separator), "repo", "wt")
	tests := []struct {
		child string
		want  bool
	}{
		{filepath.Join(parent, "src"), true},
		{filepath.Join(parent, ".github"), true},
		{filepath.Join(parent, "..hidden"), true},
		{filepath.Join(parent, ".husky", "_"), true},
		{parent, false},
		{filepath.Dir(parent), false},
		{filepath.Join(filepath.Dir(parent), "wt-other"), false},
	}
	for _, tt := range tests {
		if got := isSubdir(tt.child, parent); got != tt.want {
			t.Errorf("isSubdir(%q, %q) = %v, want %v", tt.child, parent, got, tt.want)
		}
	}
}

func TestDetachCopyFailureKeepsSymlink(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can read a file with mode 0000")
	}
	dir := setupIntegrationRepo(t, config.Config{
		WorktreeDir: "../",
		Prefix:      "testproject",
		Symlink:     []string{"node_modules"},
	})
	if err := os.MkdirAll(filepath.Join(dir, "node_modules"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "node_modules", "a.js"), "ok\n")
	unreadable := filepath.Join(dir, "node_modules", "z.js")
	writeFile(t, unreadable, "secret\n")
	if err := os.Chmod(unreadable, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(unreadable, 0o600) })

	createName, createFrom, createDetach, createJSON = "detach-copy", "", false, false
	t.Cleanup(func() { createName = "" })
	if err := runCreate(createCmd, []string{"feature/detach-copy"}); err != nil {
		t.Fatal(err)
	}
	s, err := state.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	entry := s.Worktrees["detach-copy"]
	t.Cleanup(func() {
		_ = os.Chdir(dir)
		cleanupWorktree(t, dir, entry.Path)
	})
	if err := os.Chdir(entry.Path); err != nil {
		t.Fatal(err)
	}
	detachCopy = true
	t.Cleanup(func() { detachCopy = false })

	err = runDetach(detachCmd, nil)
	if err == nil || !strings.Contains(err.Error(), "detached mode was not recorded") {
		t.Fatalf("runDetach error = %v, want a failure that records nothing", err)
	}
	info, err := os.Lstat(filepath.Join(entry.Path, "node_modules"))
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("node_modules is no longer a symlink: %v", err)
	}
	leftovers, err := filepath.Glob(filepath.Join(entry.Path, ".grove-detach-*"))
	if err != nil || len(leftovers) != 0 {
		t.Fatalf("staging directories left behind: %v %v", leftovers, err)
	}
	s, err = state.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if s.Worktrees["detach-copy"].Detached {
		t.Fatal("failed copy recorded detached mode")
	}
}

func TestDetachCopyReplacesSymlinkWithCopy(t *testing.T) {
	dir := setupIntegrationRepo(t, config.Config{
		WorktreeDir: "../",
		Prefix:      "testproject",
		Symlink:     []string{"node_modules"},
	})
	if err := os.MkdirAll(filepath.Join(dir, "node_modules"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "node_modules", "a.js"), "ok\n")
	createName, createFrom, createDetach, createJSON = "detach-copied", "", false, false
	t.Cleanup(func() { createName = "" })
	if err := runCreate(createCmd, []string{"feature/detach-copied"}); err != nil {
		t.Fatal(err)
	}
	s, err := state.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	entry := s.Worktrees["detach-copied"]
	t.Cleanup(func() {
		_ = os.Chdir(dir)
		cleanupWorktree(t, dir, entry.Path)
	})
	if err := os.Chdir(entry.Path); err != nil {
		t.Fatal(err)
	}
	detachCopy = true
	t.Cleanup(func() { detachCopy = false })

	if err := runDetach(detachCmd, nil); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(filepath.Join(entry.Path, "node_modules"))
	if err != nil || !info.IsDir() {
		t.Fatalf("node_modules is not a copied directory: %v", err)
	}
	assertFileText(t, filepath.Join(entry.Path, "node_modules", "a.js"), "ok")
	s, err = state.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !s.Worktrees["detach-copied"].Detached {
		t.Fatal("detached mode was not recorded")
	}
}

func TestDetachCopyMissingTargetKeepsSymlink(t *testing.T) {
	dir := setupIntegrationRepo(t, config.Config{
		WorktreeDir: "../",
		Prefix:      "testproject",
		Symlink:     []string{"node_modules"},
	})
	if err := os.MkdirAll(filepath.Join(dir, "node_modules"), 0o755); err != nil {
		t.Fatal(err)
	}
	createName, createFrom, createDetach, createJSON = "detach-missing", "", false, false
	t.Cleanup(func() { createName = "" })
	if err := runCreate(createCmd, []string{"feature/detach-missing"}); err != nil {
		t.Fatal(err)
	}
	s, err := state.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	entry := s.Worktrees["detach-missing"]
	t.Cleanup(func() {
		_ = os.Chdir(dir)
		cleanupWorktree(t, dir, entry.Path)
	})
	link := filepath.Join(entry.Path, "node_modules")
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "gone"), link); err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(entry.Path); err != nil {
		t.Fatal(err)
	}
	detachCopy = true
	t.Cleanup(func() { detachCopy = false })

	err = runDetach(detachCmd, nil)
	if err == nil || !strings.Contains(err.Error(), "detached mode was not recorded") {
		t.Fatalf("runDetach error = %v, want a failure that records nothing", err)
	}
	info, err := os.Lstat(filepath.Join(entry.Path, "node_modules"))
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("node_modules symlink was removed: %v", err)
	}
	s, err = state.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if s.Worktrees["detach-missing"].Detached {
		t.Fatal("detach with a missing target recorded detached mode")
	}
}

// createDetachWorktree creates a managed worktree with the given symlink
// config, runs prepare in the main checkout first, and changes into it.
func createDetachWorktree(t *testing.T, alias string, symlink []string, prepare func(dir string)) (dir string, entry state.WorktreeEntry) {
	t.Helper()
	dir = setupIntegrationRepo(t, config.Config{WorktreeDir: "../", Prefix: "testproject", Symlink: symlink})
	prepare(dir)
	createName, createFrom, createDetach, createJSON = alias, "", false, false
	t.Cleanup(func() { createName = "" })
	if err := runCreate(createCmd, []string{"feature/" + alias}); err != nil {
		t.Fatal(err)
	}
	s, err := state.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	entry = s.Worktrees[alias]
	t.Cleanup(func() {
		_ = os.Chdir(dir)
		cleanupWorktree(t, dir, entry.Path)
	})
	if err := os.Chdir(entry.Path); err != nil {
		t.Fatal(err)
	}
	detachCopy = true
	t.Cleanup(func() { detachCopy = false })
	return dir, entry
}

func assertDetachFailedKeepingLink(t *testing.T, dir, alias, link string) {
	t.Helper()
	err := runDetach(detachCmd, nil)
	if err == nil || !strings.Contains(err.Error(), "detached mode was not recorded") {
		t.Fatalf("runDetach error = %v, want a failure that records nothing", err)
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("%s is no longer a symlink: %v", link, err)
	}
	s, err := state.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if s.Worktrees[alias].Detached {
		t.Fatal("failed detach recorded detached mode")
	}
}

func TestDetachCopyKeepsLinkWhoseMainSourceIsGone(t *testing.T) {
	dir, entry := createDetachWorktree(t, "gone-src", []string{"node_modules"}, func(dir string) {
		if err := os.Mkdir(filepath.Join(dir, "node_modules"), 0o755); err != nil {
			t.Fatal(err)
		}
	})
	if err := os.Remove(filepath.Join(dir, "node_modules")); err != nil {
		t.Fatal(err)
	}
	assertDetachFailedKeepingLink(t, dir, "gone-src", filepath.Join(entry.Path, "node_modules"))
}

func TestDetachCopyKeepsGlobLinkWhoseMainSourceIsGone(t *testing.T) {
	dir, entry := createDetachWorktree(t, "gone-glob", []string{"packages/*/node_modules"}, func(dir string) {
		if err := os.MkdirAll(filepath.Join(dir, "packages", "ui", "node_modules"), 0o755); err != nil {
			t.Fatal(err)
		}
	})
	if err := os.Remove(filepath.Join(dir, "packages", "ui", "node_modules")); err != nil {
		t.Fatal(err)
	}
	assertDetachFailedKeepingLink(t, dir, "gone-glob", filepath.Join(entry.Path, "packages", "ui", "node_modules"))
}

func TestDetachCopyWithLinkMissingInBothCheckoutsRecordsDetached(t *testing.T) {
	dir, _ := createDetachWorktree(t, "no-link", []string{"node_modules", "packages/*/node_modules"}, func(string) {})
	if err := runDetach(detachCmd, nil); err != nil {
		t.Fatal(err)
	}
	s, err := state.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !s.Worktrees["no-link"].Detached {
		t.Fatal("detach without any link did not record detached mode")
	}
}

func TestDetachCandidatesSkipsInvalidLiteralPaths(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "project")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, link := range []string{filepath.Join(dir, "node_modules"), filepath.Join(base, "outside")} {
		if err := os.Symlink(filepath.Join(base, "missing"), link); err != nil {
			t.Fatal(err)
		}
	}

	got, err := detachCandidates(dir, []string{"./node_modules", "../outside", "node_modules"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"node_modules"}; !slices.Equal(got, want) {
		t.Fatalf("detachCandidates = %q, want %q", got, want)
	}
}
