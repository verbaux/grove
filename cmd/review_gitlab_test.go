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

func TestRemoteHost(t *testing.T) {
	cases := map[string]string{
		"https://gitlab.com/group/project.git":     "gitlab.com",
		"git@gitlab.example.com:group/project.git": "gitlab.example.com",
		"ssh://git@gitlab.corp:2222/group/p.git":   "gitlab.corp",
		"https://github.com/owner/repo":            "github.com",
		"gitlab.local:group/project.git":           "gitlab.local",
		"/srv/git/gitlab-mirror.git":               "",
		"./relative/gitlab:repo":                   "",
	}
	for remote, want := range cases {
		if got := remoteHost(remote); got != want {
			t.Errorf("remoteHost(%q) = %q, want %q", remote, got, want)
		}
	}
}

func TestResolveReviewHost(t *testing.T) {
	setReviewTestHome(t)
	dir := t.TempDir()
	gitIn(t, dir, "init", "-b", "main")

	host, err := resolveReviewHost(dir, "")
	if err != nil || host.name != "github" {
		t.Fatalf("no origin: host = %q, err = %v, want github", host.name, err)
	}
	gitIn(t, dir, "remote", "add", "origin", "git@gitlab.example.com:group/project.git")
	if host, _ := resolveReviewHost(dir, ""); host.name != "gitlab" {
		t.Fatalf("gitlab origin: host = %q, want gitlab", host.name)
	}
	if host, _ := resolveReviewHost(dir, "github"); host.name != "github" {
		t.Fatalf("--provider github: host = %q, want github", host.name)
	}
	gitIn(t, dir, "remote", "set-url", "origin", "https://github.com/owner/repo.git")
	if host, _ := resolveReviewHost(dir, ""); host.name != "github" {
		t.Fatalf("github origin: host = %q, want github", host.name)
	}
	if host, _ := resolveReviewHost(dir, "gitlab"); host.name != "gitlab" {
		t.Fatalf("--provider gitlab: host = %q, want gitlab", host.name)
	}
	if _, err := resolveReviewHost(dir, "bitbucket"); err == nil || !strings.Contains(err.Error(), "use github or gitlab") {
		t.Fatalf("unknown provider: err = %v", err)
	}
}

func TestReviewCheckoutGitLabSameProjectMR(t *testing.T) {
	setReviewTestHome(t)
	dir := setupIntegrationRepo(t, config.Config{WorktreeDir: "../", Prefix: "gl", Symlink: []string{}})
	gitIn(t, dir, "branch", "feature/mr")
	gitIn(t, dir, "remote", "add", "origin", dir)
	argsFile := fakeGlab(t, `{"iid":7,"title":"T","source_branch":"feature/mr","source_project_id":1,"target_project_id":1}`)

	result := runReviewJSON(t, gitlabHost, "7")
	if result.Alias != "pr-7" || result.Branch != "feature/mr" || result.PR != 7 || result.Fork || result.Provider != "gitlab" {
		t.Fatalf("unexpected review JSON: %+v", result)
	}
	if args := readFile(t, argsFile); args != "mr view 7 --output json" {
		t.Fatalf("glab args = %q", args)
	}
	s, err := state.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if entry, _ := s.Get("pr-7"); entry.PR != 7 {
		t.Fatalf("state entry PR = %d, want 7", entry.PR)
	}
}

func TestReviewCheckoutGitLabForkMR(t *testing.T) {
	setReviewTestHome(t)
	dir := setupIntegrationRepo(t, config.Config{WorktreeDir: "../", Prefix: "gl", Symlink: []string{}})
	gitIn(t, dir, "commit", "--allow-empty", "-m", "fork commit")
	forkTip := gitIn(t, dir, "rev-parse", "HEAD")
	gitIn(t, dir, "update-ref", "refs/merge-requests/9/head", forkTip)
	gitIn(t, dir, "reset", "--hard", "HEAD~1")
	gitIn(t, dir, "remote", "add", "origin", dir)
	fakeGlab(t, `{"iid":9,"title":"From a fork","source_branch":"main","source_project_id":2,"target_project_id":1}`)

	result := runReviewJSON(t, gitlabHost, "9")
	if result.Alias != "pr-9" || result.Branch != "pr-9" || !result.Fork || result.Provider != "gitlab" {
		t.Fatalf("unexpected review JSON: %+v", result)
	}
	if got := gitIn(t, dir, "rev-parse", "pr-9"); got != forkTip {
		t.Fatalf("pr-9 = %s, want the merge request head %s", got, forkTip)
	}
	if got := gitIn(t, dir, "rev-parse", "main"); got == forkTip {
		t.Fatal("the fork head must not be written into the local main branch")
	}
}

func TestReviewListGitLab(t *testing.T) {
	setReviewTestHome(t)
	argsFile := fakeGlab(t, `[{"iid":3,"title":"Fix","source_branch":"fix/x","author":{"username":"dev"}}]`)
	reviewJSON = true
	t.Cleanup(func() { reviewJSON = false })

	out, err := captureStdout(t, func() error { return runReviewList(gitlabHost) })
	if err != nil {
		t.Fatal(err)
	}
	items := decodeJSON[[]prListItem](t, out)
	if len(items) != 1 || items[0].Number != 3 || items[0].Title != "Fix" || items[0].HeadRefName != "fix/x" || items[0].Author.Login != "dev" {
		t.Fatalf("unexpected list: %+v", items)
	}
	if args := readFile(t, argsFile); args != "mr list --output json --per-page 20" {
		t.Fatalf("glab args = %q", args)
	}
}

func TestFetchMRInfoRejectsIncompleteResponse(t *testing.T) {
	setReviewTestHome(t)
	for name, response := range map[string]string{
		"no source branch":  `{"iid":7,"title":"T","source_project_id":1,"target_project_id":1}`,
		"no project ids":    `{"iid":7,"title":"T","source_branch":"main"}`,
		"no source project": `{"iid":7,"title":"T","source_branch":"main","target_project_id":1}`,
	} {
		t.Run(name, func(t *testing.T) {
			fakeGlab(t, response)
			if _, err := fetchMRInfo("7"); err == nil || !strings.Contains(err.Error(), "response lacks") {
				t.Fatalf("err = %v, want an incomplete response error", err)
			}
		})
	}
}

func TestReviewCheckoutRejectsBangNumber(t *testing.T) {
	err := runReviewCheckout(gitlabHost, "!7")
	if err == nil || !strings.Contains(err.Error(), "expected a PR or MR number (without !)") {
		t.Fatalf("err = %v", err)
	}
}

func TestPruneStaleRefusesGitLabOrigin(t *testing.T) {
	setReviewTestHome(t)
	dir := t.TempDir()
	gitIn(t, dir, "init", "-b", "main")
	gitIn(t, dir, "remote", "add", "origin", "https://gitlab.com/group/project.git")
	bin := t.TempDir()
	marker := filepath.Join(bin, "called")
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte("#!/bin/sh\ntouch '"+marker+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	_, _, err := stalePruneBranches(dir)
	if err == nil || !strings.Contains(err.Error(), "GitLab origins are not supported yet") {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("gh must not run for a GitLab origin")
	}
}

func TestDoctorChecksGlabForGitLabOrigin(t *testing.T) {
	setReviewTestHome(t)
	dir := t.TempDir()
	gitIn(t, dir, "init", "-b", "main")
	gitIn(t, dir, "remote", "add", "origin", "https://gitlab.com/group/project.git")
	fakeGlab(t, `{}`)
	got := diagReviewCLI(dir)
	if got.Level != levelOK || !strings.HasPrefix(got.Message, "glab CLI available (code host from origin: gitlab;") || !strings.Contains(got.Message, "--provider gitlab") {
		t.Fatalf("diagReviewCLI = %+v", got)
	}
}

func setReviewTestHome(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
}

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %s", args, out)
	}
	return strings.TrimSpace(string(out))
}

// fakeGlab puts a glab script first in PATH. The script prints response and
// writes its arguments to the returned file.
func fakeGlab(t *testing.T, response string) string {
	t.Helper()
	bin := t.TempDir()
	argsFile := filepath.Join(bin, "args")
	script := "#!/bin/sh\necho \"$*\" > '" + argsFile + "'\ncat <<'EOF'\n" + response + "\nEOF\n"
	if err := os.WriteFile(filepath.Join(bin, "glab"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return argsFile
}

type reviewJSONResult struct {
	Alias, Branch, Path string
	PR                  int
	Fork                bool
	Provider            string
}

func runReviewJSON(t *testing.T, host reviewHost, number string) reviewJSONResult {
	t.Helper()
	reviewName, reviewJSON = "", true
	t.Cleanup(func() { reviewJSON = false })
	out, err := captureStdout(t, func() error { return runReviewCheckout(host, number) })
	if err != nil {
		t.Fatal(err)
	}
	result := decodeJSON[reviewJSONResult](t, out)
	if result.Path == "" {
		t.Fatalf("review JSON lacks a path: %s", out)
	}
	return result
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(data))
}
