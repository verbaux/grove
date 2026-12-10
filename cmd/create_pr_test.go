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

func resetCreatePRFlags(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		createName = ""
		createFrom = ""
		createDetach = false
		createJSON = false
		createNoHooks = false
		createPR = ""
		createProvider = ""
		reviewName = ""
		reviewJSON = false
		reviewProvider = ""
		reviewNoHooks = false
		reviewSetup = false
	})
}

func stubGHCustom(t *testing.T, dir, headRef string, number int, cross bool) {
	t.Helper()
	for _, args := range [][]string{{"branch", headRef}, {"remote", "add", "origin", dir}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	if cross {
		ref := "refs/pull/" + strconv.Itoa(number) + "/head"
		if out, err := exec.Command("git", "-C", dir, "update-ref", ref, "HEAD").CombinedOutput(); err != nil {
			t.Fatalf("git update-ref %s: %s", ref, out)
		}
	}
	bin := t.TempDir()
	crossStr := "false"
	if cross {
		crossStr = "true"
	}
	gh := "#!/bin/sh\necho '{\"headRefName\":\"" + headRef + "\",\"number\":" + strconv.Itoa(number) + ",\"title\":\"T\",\"isCrossRepository\":" + crossStr + "}'\n"
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(gh), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestCreatePRRunsCreateHooksNotReviewHooksAndSkipsPruneReviews(t *testing.T) {
	resetCreatePRFlags(t)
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
	stubGHCustom(t, dir, "feature/auth", 7, false)

	createPR = "7"
	if err := runCreate(createCmd, nil); err != nil {
		t.Fatal(err)
	}

	got := readLog(t, log)
	want := []string{
		"before-create event=create pr=7 dir=" + filepath.Base(dir),
		"legacy-after-create event= pr= dir=hooks-auth",
		"after-create event=create pr=7 dir=hooks-auth",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("hook log = %q, want %q", got, want)
	}

	s, err := state.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	entry, ok := s.Get("auth")
	if !ok {
		t.Fatalf("expected alias %q derived from branch feature/auth, state=%+v", "auth", s.Worktrees)
	}
	if entry.PR != 7 || entry.Source != state.SourceCreate {
		t.Fatalf("entry PR=%d Source=%q, want PR=7 Source=%q", entry.PR, entry.Source, state.SourceCreate)
	}
	if reason := reviewReason("auth", entry); reason != "" {
		t.Fatalf("reviewReason(auth) = %q, want empty", reason)
	}
}

func TestCreatePRForkSkippedByPruneReviews(t *testing.T) {
	resetCreatePRFlags(t)
	dir := setupIntegrationRepo(t, config.Config{WorktreeDir: "../", Prefix: "cp", Symlink: []string{}})
	stubGHCustom(t, dir, "fork-head", 42, true)

	createPR = "42"
	createJSON = true
	out, err := captureStdout(t, func() error { return runCreate(createCmd, nil) })
	if err != nil {
		t.Fatal(err)
	}

	var result createResult
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatalf("create --pr --json stdout is not JSON: %v\n%s", err, out)
	}
	if result.Alias != "pr-42" || result.Branch != "pr-42" || result.PR != 42 || !result.Fork || result.Provider != "github" {
		t.Fatalf("unexpected create --pr --json result: %+v", result)
	}

	s, err := state.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	entry, ok := s.Get("pr-42")
	if !ok {
		t.Fatalf("missing pr-42 entry in state")
	}
	if entry.Source != state.SourceCreate || entry.PR != 42 {
		t.Fatalf("entry = %+v, want Source=%q PR=42", entry, state.SourceCreate)
	}
	if reason := reviewReason("pr-42", entry); reason != "" {
		t.Fatalf("fork PR created via grove create --pr must be skipped by prune --reviews, got reason %q", reason)
	}
}

func TestCreatePRFlagValidation(t *testing.T) {
	cases := []struct {
		name     string
		args     []string
		pr       string
		from     string
		provider string
		wantErr  string
	}{
		{name: "missing both", wantErr: "requires a branch argument or --pr"},
		{name: "branch and pr", args: []string{"feat/x"}, pr: "7", wantErr: "--pr cannot be combined with a branch"},
		{name: "pr and from", pr: "7", from: "main", wantErr: "--pr cannot be combined with --from"},
		{name: "provider without pr", args: []string{"feat/x"}, provider: "gitlab", wantErr: "--provider can only be used with --pr"},
		{name: "pr with bang", pr: "!7", wantErr: "expected a PR or MR number (without !)"},
		{name: "pr zero", pr: "0", wantErr: "expected a PR or MR number (without !)"},
		{name: "pr negative", pr: "-3", wantErr: "expected a PR or MR number (without !)"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resetCreatePRFlags(t)
			createPR = tc.pr
			createFrom = tc.from
			createProvider = tc.provider
			err := runCreate(createCmd, tc.args)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("err = %v, want substring %q", err, tc.wantErr)
			}
		})
	}
}

func TestReviewSetupAndNoHooksConflict(t *testing.T) {
	resetCreatePRFlags(t)
	reviewSetup = true
	reviewNoHooks = true
	err := runReview(reviewCmd, []string{"7"})
	if err == nil || !strings.Contains(err.Error(), "--setup and --no-hooks cannot be combined") {
		t.Fatalf("err = %v, want conflict error", err)
	}
}

func TestReviewSkipNoticeDependsOnConfiguredHooks(t *testing.T) {
	t.Run("no create hooks configured", func(t *testing.T) {
		if got := reviewSkipNotice(config.Config{}); got != "" {
			t.Fatalf("got %q, want empty", got)
		}
	})
	t.Run("only event create hooks configured", func(t *testing.T) {
		cfg := config.Config{
			Hooks: &config.Hooks{Before: config.EventHooks{Create: config.Commands("echo hi")}},
		}
		got := reviewSkipNotice(cfg)
		if !strings.Contains(got, "--setup") || strings.Contains(got, "sync --hooks") {
			t.Fatalf("got %q, want --setup without sync --hooks", got)
		}
	})
	t.Run("afterCreate configured", func(t *testing.T) {
		cfg := config.Config{AfterCreate: config.Commands("npm install")}
		got := reviewSkipNotice(cfg)
		if !strings.Contains(got, "--setup") || !strings.Contains(got, "grove sync --hooks") {
			t.Fatalf("got %q, want --setup and grove sync --hooks", got)
		}
	})
}

func TestCreatePRForkReopensBranchWithLocalCommits(t *testing.T) {
	resetCreatePRFlags(t)
	dir := setupIntegrationRepo(t, config.Config{WorktreeDir: "../", Prefix: "cp", Symlink: []string{}})
	stubGHCustom(t, dir, "fork-head", 42, true)

	createPR = "42"
	if err := runCreate(createCmd, nil); err != nil {
		t.Fatal(err)
	}

	s, err := state.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	entry, ok := s.Get("pr-42")
	if !ok {
		t.Fatal("missing pr-42 entry")
	}

	// Make a local commit on pr-42 so it is ahead of refs/pull/42/head.
	if out, err := exec.Command("git", "-C", entry.Path, "commit", "--allow-empty", "-m", "local work").CombinedOutput(); err != nil {
		t.Fatalf("git commit: %s", out)
	}
	tipOut, err := exec.Command("git", "-C", entry.Path, "rev-parse", "HEAD").CombinedOutput()
	if err != nil {
		t.Fatalf("git rev-parse: %s", tipOut)
	}
	wantTip := strings.TrimSpace(string(tipOut))

	if err := runRemove(removeCmd, []string{"pr-42"}); err != nil {
		t.Fatal(err)
	}

	// Reopening the fork PR must succeed and preserve the local commit.
	createPR = "42"
	if err := runCreate(createCmd, nil); err != nil {
		t.Fatalf("reopening fork PR with local commits failed: %v", err)
	}
	gotTipOut, err := exec.Command("git", "-C", dir, "rev-parse", "refs/heads/pr-42").CombinedOutput()
	if err != nil {
		t.Fatalf("git rev-parse: %s", gotTipOut)
	}
	if gotTip := strings.TrimSpace(string(gotTipOut)); gotTip != wantTip {
		t.Fatalf("pr-42 tip = %s, want preserved local commit %s", gotTip, wantTip)
	}
}

func TestCreatePRForkRollsBackCreatedBranchOnHookFailure(t *testing.T) {
	cases := []struct {
		name string
		cfg  config.Config
	}{
		{
			name: "before.create fails",
			cfg: config.Config{
				WorktreeDir: "../",
				Prefix:      "cp",
				Hooks: &config.Hooks{
					Before: config.EventHooks{Create: config.Commands("exit 1")},
				},
			},
		},
		{
			name: "afterCreate fails",
			cfg: config.Config{
				WorktreeDir: "../",
				Prefix:      "cp",
				AfterCreate: config.Commands("exit 1"),
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resetCreatePRFlags(t)
			dir := setupIntegrationRepo(t, tc.cfg)
			stubGHCustom(t, dir, "fork-head", 42, true)

			createPR = "42"
			if err := runCreate(createCmd, nil); err == nil {
				t.Fatal("expected hook failure")
			}
			if git.LocalBranchExists("pr-42") {
				t.Fatal("newly fetched fork branch pr-42 was not rolled back")
			}
		})
	}
}

func TestCreateRegularWithPRAliasSkippedByPruneReviews(t *testing.T) {
	resetCreatePRFlags(t)
	dir := setupIntegrationRepo(t, config.Config{WorktreeDir: "../", Prefix: "cp", Symlink: []string{}})

	createName = "pr-5"
	if err := runCreate(createCmd, []string{"feature/x"}); err != nil {
		t.Fatal(err)
	}

	s, err := state.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	entry, ok := s.Get("pr-5")
	if !ok {
		t.Fatal("missing pr-5 entry")
	}
	if entry.Source != state.SourceCreate {
		t.Fatalf("entry.Source = %q, want %q", entry.Source, state.SourceCreate)
	}
	if reason := reviewReason("pr-5", entry); reason != "" {
		t.Fatalf("grove create with --name pr-5 must be skipped by prune --reviews, got reason %q", reason)
	}
}
