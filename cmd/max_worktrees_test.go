package cmd

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/verbaux/grove/internal/config"
	"github.com/verbaux/grove/internal/state"
)

func createWithFlags(t *testing.T, branch, alias string) error {
	t.Helper()
	createName, createFrom, createDetach, createJSON, createNoHooks = alias, "", false, false, false
	t.Cleanup(func() { createName = "" })
	return runCreate(createCmd, []string{branch})
}

func limitConfig(max int) config.Config {
	return config.Config{WorktreeDir: "../", Prefix: "limit", Symlink: []string{}, MaxWorktrees: max}
}

func TestCreateRefusesAtMaxWorktreesAndLeavesNothingBehind(t *testing.T) {
	dir := setupIntegrationRepo(t, limitConfig(1))
	if err := createWithFlags(t, "feature/one", "one"); err != nil {
		t.Fatal(err)
	}

	err := createWithFlags(t, "feature/two", "two")
	if err == nil || !strings.Contains(err.Error(), "limit reached: 1 of 1") {
		t.Fatalf("err = %v, want limit error", err)
	}
	s, loadErr := state.Load(dir)
	if loadErr != nil {
		t.Fatal(loadErr)
	}
	if len(s.Worktrees) != 1 {
		t.Fatalf("state has %d entries, want 1", len(s.Worktrees))
	}
	if exec.Command("git", "-C", dir, "rev-parse", "--verify", "refs/heads/feature/two").Run() == nil {
		t.Fatal("branch feature/two was created")
	}
}

func TestCreateHasNoLimitWhenMaxWorktreesIsZero(t *testing.T) {
	setupIntegrationRepo(t, limitConfig(0))
	for _, name := range []string{"a", "b", "c"} {
		if err := createWithFlags(t, "feature/"+name, name); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCreateRechecksLimitOnFreshStateAndRollsBack(t *testing.T) {
	dir := setupIntegrationRepo(t, limitConfig(1))
	stale, err := state.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	// Another process fills the only slot after this one loaded its snapshot.
	if err := createWithFlags(t, "feature/one", "one"); err != nil {
		t.Fatal(err)
	}

	_, err = doCreate(dir, limitConfig(1), &stale, createOptions{Branch: "feature/two", Alias: "two", Quiet: true})
	if err == nil || !strings.Contains(err.Error(), "limit reached") {
		t.Fatalf("err = %v, want limit error", err)
	}
	if path, _ := configuredWorktreePath(dir, limitConfig(1), "two"); path != "" {
		if _, statErr := os.Stat(path); statErr == nil {
			t.Fatalf("worktree %s was not rolled back", path)
		}
	}
	if exec.Command("git", "-C", dir, "rev-parse", "--verify", "refs/heads/feature/two").Run() == nil {
		t.Fatal("branch feature/two was not rolled back")
	}
	s, _ := state.Load(dir)
	if len(s.Worktrees) != 1 {
		t.Fatalf("state has %d entries, want 1", len(s.Worktrees))
	}
}

func TestReviewRefusesAtMaxWorktreesBeforeFetching(t *testing.T) {
	for _, cross := range []string{"false", "true"} {
		t.Run("isCrossRepository="+cross, func(t *testing.T) {
			dir := setupIntegrationRepo(t, limitConfig(1))
			if err := createWithFlags(t, "feature/one", "one"); err != nil {
				t.Fatal(err)
			}
			for _, args := range [][]string{{"branch", "feature/pr"}, {"remote", "add", "origin", dir}} {
				if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
					t.Fatalf("git %v: %s", args, out)
				}
			}
			bin := t.TempDir()
			called := filepath.Join(bin, "gh-called")
			gh := "#!/bin/sh\ntouch " + called + "\necho '{\"headRefName\":\"feature/pr\",\"number\":7,\"title\":\"T\",\"isCrossRepository\":" + cross + "}'\n"
			if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(gh), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
			reviewName, reviewJSON = "", false

			err := runReviewCheckout(githubHost, "7")
			if err == nil || !strings.Contains(err.Error(), "limit reached") {
				t.Fatalf("err = %v, want limit error", err)
			}
			if _, statErr := os.Stat(called); statErr == nil {
				t.Fatal("gh was called: the limit must be checked before fetching PR data")
			}
			if exec.Command("git", "-C", dir, "rev-parse", "--verify", "refs/heads/pr-7").Run() == nil {
				t.Fatal("branch pr-7 was created")
			}
			s, loadErr := state.Load(dir)
			if loadErr != nil {
				t.Fatal(loadErr)
			}
			if len(s.Worktrees) != 1 {
				t.Fatalf("state has %d entries, want 1", len(s.Worktrees))
			}
		})
	}
}
