package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os/exec"
	"strings"

	"github.com/verbaux/grove/internal/git"
)

// reviewHost describes the code host that grove review talks to through its
// CLI. view and list return data in the GitHub CLI's shape.
type reviewHost struct {
	name    string
	cli     string
	install string
	// item prefixes a request number in messages, such as "PR #" or "MR !".
	item string
	// items names requests in plural messages.
	items string
	// forkRef is the refspec source of a fork request's head, with %d for
	// its number.
	forkRef string
	view    func(number string) (prInfo, error)
	list    func() ([]prListItem, error)
}

var (
	githubHost = reviewHost{
		name:    "github",
		cli:     "gh",
		install: "GitHub CLI (gh) is required — install from https://cli.github.com",
		item:    "PR #",
		items:   "pull requests",
		forkRef: "pull/%d/head",
		view:    fetchPRInfo,
		list:    fetchPRList,
	}
	gitlabHost = reviewHost{
		name:    "gitlab",
		cli:     "glab",
		install: "GitLab CLI (glab) is required — install from https://gitlab.com/gitlab-org/cli",
		item:    "MR !",
		items:   "merge requests",
		forkRef: "refs/merge-requests/%d/head",
		view:    fetchMRInfo,
		list:    fetchMRList,
	}
)

func (h reviewHost) require() error {
	if _, err := exec.LookPath(h.cli); err != nil {
		return errors.New(h.install)
	}
	return nil
}

// resolveReviewHost returns the host named by provider, or, when provider is
// empty, the host that detectReviewHost finds.
func resolveReviewHost(dir, provider string) (reviewHost, error) {
	switch provider {
	case "github":
		return githubHost, nil
	case "gitlab":
		return gitlabHost, nil
	case "":
		return detectReviewHost(dir), nil
	}
	return reviewHost{}, fmt.Errorf("unknown provider %q: use github or gitlab", provider)
}

// detectReviewHost returns the host that the origin remote of the repository
// at dir points to. An origin whose host name contains "gitlab" means GitLab.
// Anything else means GitHub, including an unreadable or missing origin,
// because gh then reports the problem itself.
func detectReviewHost(dir string) reviewHost {
	remote, err := git.RemoteURL(dir, "origin")
	if err == nil && strings.Contains(strings.ToLower(remoteHost(remote)), "gitlab") {
		return gitlabHost
	}
	return githubHost
}

// remoteHost returns the host name of a git remote URL in URL form
// (https://host/path, ssh://user@host:port/path) or scp-like form
// (user@host:path). It returns "" for a local path.
func remoteHost(remote string) string {
	if strings.Contains(remote, "://") {
		u, err := url.Parse(remote)
		if err != nil {
			return ""
		}
		return u.Hostname()
	}
	host, _, ok := strings.Cut(remote, ":")
	if !ok || strings.Contains(host, "/") {
		return ""
	}
	if _, after, found := strings.Cut(host, "@"); found {
		host = after
	}
	return host
}

// glabMR holds the GitLab merge request fields that grove review reads.
type glabMR struct {
	IID             int    `json:"iid"`
	Title           string `json:"title"`
	SourceBranch    string `json:"source_branch"`
	SourceProjectID int    `json:"source_project_id"`
	TargetProjectID int    `json:"target_project_id"`
	Author          struct {
		Username string `json:"username"`
	} `json:"author"`
}

func fetchMRInfo(number string) (prInfo, error) {
	out, err := exec.Command("glab", "mr", "view", number, "--output", "json").Output()
	if err != nil {
		return prInfo{}, fmt.Errorf("glab mr view: %s", commandErrorDetail(err))
	}
	var mr glabMR
	if err := json.Unmarshal(out, &mr); err != nil {
		return prInfo{}, fmt.Errorf("failed to parse MR info: %w", err)
	}
	// Missing project IDs would make a fork merge request look like a
	// same-project one, whose source branch is fetched into a local branch.
	if mr.IID <= 0 || mr.SourceBranch == "" || mr.SourceProjectID <= 0 || mr.TargetProjectID <= 0 {
		return prInfo{}, errors.New("glab mr view: response lacks iid, source_branch, source_project_id, or target_project_id")
	}
	return prInfo{
		HeadRefName: mr.SourceBranch,
		Number:      mr.IID,
		Title:       mr.Title,
		// A merge request from another project than its target is from a fork.
		IsCrossRepository: mr.SourceProjectID != mr.TargetProjectID,
	}, nil
}

func fetchMRList() ([]prListItem, error) {
	out, err := exec.Command("glab", "mr", "list", "--output", "json", "--per-page", "20").Output()
	if err != nil {
		return nil, fmt.Errorf("glab mr list: %s", commandErrorDetail(err))
	}
	var mrs []glabMR
	if err := json.Unmarshal(out, &mrs); err != nil {
		return nil, fmt.Errorf("failed to parse MR list: %w", err)
	}
	items := make([]prListItem, len(mrs))
	for i, mr := range mrs {
		items[i] = prListItem{Number: mr.IID, Title: mr.Title, HeadRefName: mr.SourceBranch}
		items[i].Author.Login = mr.Author.Username
	}
	return items, nil
}

// commandErrorDetail returns the stderr of a failed command, or the error
// itself when stderr is empty.
func commandErrorDetail(err error) string {
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		if stderr := strings.TrimSpace(string(exitErr.Stderr)); stderr != "" {
			return stderr
		}
	}
	return err.Error()
}
