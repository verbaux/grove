package git

import (
	"os"
	"path/filepath"
	"testing"
)

func TestUpstreamStatus(t *testing.T) {
	dir := setupTestRepo(t)
	gitIn(t, dir, "branch", "-M", "main")
	bare := filepath.Join(t.TempDir(), "remote.git")
	gitIn(t, dir, "init", "--bare", bare)

	want := func(branch, expected string) {
		t.Helper()
		got, err := UpstreamStatus(branch)
		if err != nil {
			t.Fatal(err)
		}
		if got != expected {
			t.Fatalf("UpstreamStatus(%q) = %q, want %q", branch, got, expected)
		}
	}

	want("main", "none")

	gitIn(t, dir, "remote", "add", "origin", bare)
	gitIn(t, dir, "push", "-u", "origin", "main")
	want("main", "in sync")

	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a\n"), 0644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "add", "a.txt")
	gitIn(t, dir, "commit", "-m", "a")
	want("main", "ahead 1")

	gitIn(t, dir, "push", "origin", "main")
	gitIn(t, dir, "reset", "--hard", "HEAD~1")
	want("main", "behind 1")

	gitIn(t, dir, "checkout", "-b", "feature")
	if err := os.WriteFile(filepath.Join(dir, "b.txt"), []byte("b\n"), 0644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "add", "b.txt")
	gitIn(t, dir, "commit", "-m", "b")
	gitIn(t, dir, "push", "-u", "origin", "feature")
	want("feature", "in sync")

	// Delete the branch on the remote directly, as a merged PR does. The
	// remote-tracking ref stays until a pruning fetch.
	gitIn(t, bare, "branch", "-D", "feature")
	want("feature", "in sync")
	gitIn(t, dir, "fetch", "--prune")
	want("feature", "gone")

	if _, err := UpstreamStatus("no-such-branch"); err == nil {
		t.Fatal("expected an error for an unknown branch")
	}
}
