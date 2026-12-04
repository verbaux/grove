package cmd

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/verbaux/grove/internal/config"
	"github.com/verbaux/grove/internal/state"
)

var overlapConfig = config.Config{WorktreeDir: "../", Prefix: "overlap", Symlink: []string{}}

func createOverlapWorktrees(t *testing.T, aliases ...string) (string, state.State) {
	t.Helper()
	dir := setupIntegrationRepo(t, overlapConfig)
	for _, alias := range aliases {
		createName = alias
		createFrom = ""
		createDetach = false
		createJSON = false
		if err := runCreate(createCmd, []string{"feature/" + alias}); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { createName = "" })
	s, err := state.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	return dir, s
}

func touch(t *testing.T, s state.State, alias, name string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(s.Worktrees[alias].Path, name), []byte(alias+"\n"), 0644); err != nil {
		t.Fatal(err)
	}
}

func TestFindParallelEditsReportsSharedUncommittedFiles(t *testing.T) {
	root, s := createOverlapWorktrees(t, "a", "b", "c")
	touch(t, s, "a", "shared.txt")
	touch(t, s, "b", "shared.txt")
	touch(t, s, "a", "only-a.txt")
	touch(t, s, "c", "only-c.txt")

	got, skipped, err := findParallelEdits(root, overlapConfig, s, "")
	if err != nil || len(skipped) != 0 {
		t.Fatalf("err=%v skipped=%v", err, skipped)
	}
	want := []parallelEdit{{Files: []string{"shared.txt"}, Worktrees: []string{"a", "b"}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("findParallelEdits = %+v, want %+v", got, want)
	}
	if got, _, _ := findParallelEdits(root, overlapConfig, s, "c"); len(got) != 0 {
		t.Fatalf("selected c should have no overlaps, got %+v", got)
	}
}

func TestStatusCheckOverlapExitsNonZeroAndPrintsOnlyOverlaps(t *testing.T) {
	_, s := createOverlapWorktrees(t, "a", "b")
	statusCheckOverlap = true
	t.Cleanup(func() { statusCheckOverlap = false })

	out, err := captureStdout(t, func() error { return runStatus(statusCmd, nil) })
	if err != nil || out != "" {
		t.Fatalf("clean: err=%v out=%q, want nil and empty", err, out)
	}

	touch(t, s, "a", "shared.txt")
	touch(t, s, "b", "shared.txt")
	out, err = captureStdout(t, func() error { return runStatus(statusCmd, nil) })
	if err == nil {
		t.Fatal("expected error when worktrees overlap")
	}
	if !strings.Contains(out, "a, b change the same files: shared.txt") || strings.Contains(out, "Managed:") {
		t.Fatalf("unexpected output: %q", out)
	}
}

func TestStatusJSONIncludesParallelEditsOnlyWhenPresent(t *testing.T) {
	_, s := createOverlapWorktrees(t, "a", "b")
	statusJSON = true
	t.Cleanup(func() { statusJSON = false })

	out, err := captureStdout(t, func() error { return runStatus(statusCmd, nil) })
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "parallelEdits") {
		t.Fatalf("parallelEdits should be omitted: %s", out)
	}

	touch(t, s, "a", "shared.txt")
	touch(t, s, "b", "shared.txt")
	out, err = captureStdout(t, func() error { return runStatus(statusCmd, nil) })
	if err != nil {
		t.Fatal(err)
	}
	var result statusJSONResult
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatal(err)
	}
	if len(result.ParallelEdits) != 1 || result.ParallelEdits[0].Files[0] != "shared.txt" {
		t.Fatalf("ParallelEdits = %+v", result.ParallelEdits)
	}
}

func TestDiagParallelEditsWarns(t *testing.T) {
	root, s := createOverlapWorktrees(t, "a", "b")
	touch(t, s, "a", "shared.txt")
	touch(t, s, "b", "shared.txt")

	diags := diagParallelEdits(root, overlapConfig, s)
	if len(diags) != 1 || diags[0].Level != levelWarn || !strings.Contains(diags[0].Message, "shared.txt") {
		t.Fatalf("diags = %+v", diags)
	}
}

func TestFindParallelEditsGroupsThreeWorktreesAndCommittedFiles(t *testing.T) {
	root, s := createOverlapWorktrees(t, "a", "b", "c")
	for _, alias := range []string{"a", "b", "c"} {
		touch(t, s, alias, "all.txt")
	}
	touch(t, s, "a", "ab.txt")
	touch(t, s, "b", "ab.txt")
	path := s.Worktrees["a"].Path
	for _, args := range [][]string{{"add", "ab.txt"}, {"-c", "user.email=t@t", "-c", "user.name=T", "commit", "-m", "ab"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = path
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}

	got, _, err := findParallelEdits(root, overlapConfig, s, "")
	if err != nil {
		t.Fatal(err)
	}
	want := []parallelEdit{
		{Files: []string{"ab.txt"}, Worktrees: []string{"a", "b"}},
		{Files: []string{"all.txt"}, Worktrees: []string{"a", "b", "c"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("findParallelEdits = %+v, want %+v", got, want)
	}
}

func TestFindParallelEditsSkipsDetachedBaseAndGroveCreatedPaths(t *testing.T) {
	root, s := createOverlapWorktrees(t, "a", "b", "c")
	touch(t, s, "a", "shared.txt")
	touch(t, s, "b", "shared.txt")
	touch(t, s, "a", "linked")
	touch(t, s, "b", "linked")

	c := s.Worktrees["c"]
	c.Detached = true
	s.Worktrees["c"] = c
	touch(t, s, "c", "shared.txt")
	// A managed entry on the base branch is never compared.
	s.Worktrees["on-base"] = state.WorktreeEntry{Branch: "main", Path: root}
	touch(t, s, "on-base", "shared.txt")

	cfg := overlapConfig
	cfg.Symlink = []string{"linked"}
	got, _, err := findParallelEdits(root, cfg, s, "")
	if err != nil {
		t.Fatal(err)
	}
	want := []parallelEdit{{Files: []string{"shared.txt"}, Worktrees: []string{"a", "b"}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("findParallelEdits = %+v, want %+v", got, want)
	}
}

func TestStatusCheckOverlapFailsWhenCheckCannotRun(t *testing.T) {
	root, _ := createOverlapWorktrees(t, "a", "b")
	cfg := overlapConfig
	cfg.BaseBranch = "no-such-branch"
	if err := config.Save(root, cfg); err != nil {
		t.Fatal(err)
	}
	statusCheckOverlap = true
	t.Cleanup(func() { statusCheckOverlap = false })

	_, err := captureStdout(t, func() error { return runStatus(statusCmd, nil) })
	if err == nil || !strings.Contains(err.Error(), "could not check parallel edits") {
		t.Fatalf("err = %v, want could-not-check error", err)
	}
}

func TestStatusCheckOverlapWithJSONPrintsFullStatus(t *testing.T) {
	_, s := createOverlapWorktrees(t, "a", "b")
	touch(t, s, "a", "shared.txt")
	touch(t, s, "b", "shared.txt")
	statusCheckOverlap, statusJSON = true, true
	t.Cleanup(func() { statusCheckOverlap, statusJSON = false, false })

	out, err := captureStdout(t, func() error { return runStatus(statusCmd, nil) })
	if err == nil {
		t.Fatal("expected error when worktrees overlap")
	}
	var result statusJSONResult
	if jerr := json.Unmarshal([]byte(out), &result); jerr != nil {
		t.Fatalf("not valid JSON: %v\n%s", jerr, out)
	}
	if len(result.ParallelEdits) != 1 || result.Summary.Total != 2 {
		t.Fatalf("unexpected result: %+v", result)
	}
}
