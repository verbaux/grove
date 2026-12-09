package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/spf13/cobra"
	"github.com/verbaux/grove/internal/config"
	"github.com/verbaux/grove/internal/git"
	"github.com/verbaux/grove/internal/state"
)

var (
	reviewName     string
	reviewJSON     bool
	reviewProvider string
	reviewNoHooks  bool
)

func init() {
	rootCmd.AddCommand(reviewCmd)
	reviewCmd.Flags().StringVar(&reviewName, "name", "", "alias for the worktree (default: pr-<number>)")
	reviewCmd.Flags().BoolVar(&reviewJSON, "json", false, "print the PR list or created worktree as JSON")
	reviewCmd.Flags().StringVar(&reviewProvider, "provider", "", "code host: github or gitlab (default: detected from the origin remote)")
	reviewCmd.Flags().BoolVar(&reviewNoHooks, "no-hooks", false, "skip afterCreate and the create and review event hooks")
}

var reviewCmd = &cobra.Command{
	Use:   "review [number]",
	Short: "Check out a pull or merge request into a new worktree",
	Long: `Create a new worktree for a GitHub pull request or a GitLab merge request.

Without arguments, lists open pull requests.
With a PR number, or a merge request number without the !, creates a
worktree for it.

Grove will:
  - Fetch the PR branch (via the gh or glab CLI)
  - Create a worktree for the PR
  - Assign a port the same way grove create does
  - Copy all .env* files and create symlinks as usual

The code host comes from the origin remote: a host name that contains
"gitlab" means GitLab, anything else GitHub. Use --provider for a
self-hosted GitLab on another domain.

With --no-hooks, no hook runs: afterCreate, hooks.before.review,
hooks.before.create, hooks.after.create, and hooks.after.review are skipped.

Requires the GitHub CLI (gh) or the GitLab CLI (glab) to be installed and
authenticated.`,
	Args: cobra.MaximumNArgs(1),
	RunE: runReview,
}

type prInfo struct {
	HeadRefName       string `json:"headRefName"`
	Number            int    `json:"number"`
	Title             string `json:"title"`
	IsCrossRepository bool   `json:"isCrossRepository"`
}

type prListItem struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	Author struct {
		Login string `json:"login"`
	} `json:"author"`
	HeadRefName string `json:"headRefName"`
}

func requireGH() error {
	return githubHost.require()
}

func fetchPRInfo(number string) (prInfo, error) {
	cmd := exec.Command("gh", "pr", "view", number,
		"--json", "headRefName,number,title,isCrossRepository")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return prInfo{}, fmt.Errorf("gh pr view: %s", strings.TrimSpace(string(out)))
	}

	var info prInfo
	if err := json.Unmarshal(out, &info); err != nil {
		return prInfo{}, fmt.Errorf("failed to parse PR info: %w", err)
	}
	return info, nil
}

func fetchPRList() ([]prListItem, error) {
	cmd := exec.Command("gh", "pr", "list",
		"--json", "number,title,author,headRefName",
		"--limit", "20")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("gh pr list: %s", strings.TrimSpace(string(out)))
	}

	var items []prListItem
	if err := json.Unmarshal(out, &items); err != nil {
		return nil, fmt.Errorf("failed to parse PR list: %w", err)
	}
	return items, nil
}

func runReview(cmd *cobra.Command, args []string) error {
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	host, err := resolveReviewHost(cwd, reviewProvider)
	if err != nil {
		return err
	}
	if err := host.require(); err != nil {
		return err
	}

	if len(args) == 0 {
		return runReviewList(host)
	}
	return runReviewCheckout(host, args[0])
}

func runReviewList(host reviewHost) error {
	fmt.Fprintf(reviewOut(), "Fetching open %s...\n", host.items)

	items, err := host.list()
	if err != nil {
		return err
	}
	if reviewJSON {
		return printJSON(items)
	}

	if len(items) == 0 {
		fmt.Printf("No open %s.\n", host.items)
		return nil
	}

	fmt.Println(renderPRTable(items))
	fmt.Println("Run: grove review <number>")

	return nil
}

func renderPRTable(items []prListItem) string {
	header := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("241"))
	numStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("33"))
	titleStyle := lipgloss.NewStyle().Bold(true)
	authorStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("241"))
	rows := make([]prListItem, len(items))
	for i, item := range items {
		rows[i] = item
		rows[i].Title = terminalSafe(item.Title)
		rows[i].Author.Login = terminalSafe(item.Author.Login)
		rows[i].HeadRefName = terminalSafe(item.HeadRefName)
	}

	numW := len("#")
	titleW := lipgloss.Width("TITLE")
	authorW := lipgloss.Width("AUTHOR")

	for _, item := range rows {
		w := len(fmt.Sprintf("%d", item.Number))
		if w > numW {
			numW = w
		}
		if w := lipgloss.Width(item.Title); w > titleW {
			titleW = w
		}
		if w := lipgloss.Width(item.Author.Login); w > authorW {
			authorW = w
		}
	}

	const maxTitle = 60
	if titleW > maxTitle {
		titleW = maxTitle
	}

	pad := func(s string, w int) string {
		if lipgloss.Width(s) > w {
			value := ansi.Truncate(s, w, "…")
			return value + strings.Repeat(" ", w-lipgloss.Width(value)+2)
		}
		return s + strings.Repeat(" ", w-lipgloss.Width(s)+2)
	}

	var sb strings.Builder

	sb.WriteString(
		header.Render(pad("#", numW)) +
			header.Render(pad("TITLE", titleW)) +
			header.Render(pad("AUTHOR", authorW)) +
			header.Render("BRANCH") + "\n",
	)

	for _, item := range rows {
		sb.WriteString(
			numStyle.Render(pad(fmt.Sprintf("%d", item.Number), numW)) +
				titleStyle.Render(pad(item.Title, titleW)) +
				authorStyle.Render(pad(item.Author.Login, authorW)) +
				item.HeadRefName + "\n",
		)
	}

	return sb.String()
}

func runReviewCheckout(host reviewHost, number string) error {
	if _, err := strconv.Atoi(number); err != nil {
		return fmt.Errorf("expected a PR or MR number (without !), got %q", number)
	}

	cwd, err := os.Getwd()
	if err != nil {
		return err
	}

	root, err := config.FindRoot(cwd)
	if err != nil {
		return err
	}

	cfg, err := config.Load(root)
	if err != nil {
		return err
	}

	s, err := state.Load(root)
	if err != nil {
		return err
	}

	// Refuse before fetching: a fetch creates or moves a local branch that a
	// refused review would leave behind.
	if err := checkWorktreeLimit(cfg, len(s.Worktrees)); err != nil {
		return err
	}

	// Alias problems would otherwise surface in doCreate, after before.review ran.
	alias := reviewName
	if alias == "" {
		alias = fmt.Sprintf("pr-%s", number)
	}
	if err := validateAlias(alias); err != nil {
		return err
	}
	if s.AliasExists(alias) {
		return fmt.Errorf("alias %q already exists — use --name to choose a different one", alias)
	}

	out := reviewOut()
	fmt.Fprintf(out, "Fetching %s%s...\n", host.item, number)

	pr, err := host.view(number)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "  %s%d: %s\n", host.item, pr.Number, pr.Title)

	branch := reviewBranch(pr)

	// The worktree path and port do not exist yet, so only the alias and
	// branch are exposed.
	beforeEnv := []string{"GROVE_ALIAS=" + alias, "GROVE_BRANCH=" + branch}
	if !reviewNoHooks {
		if err := runEventHooks(cfg, config.HookBefore, config.EventReview, root, beforeEnv, pr.Number, out, false); err != nil {
			return err
		}
	}

	from := ""
	if pr.IsCrossRepository {
		refspec := fmt.Sprintf(host.forkRef+":%s", pr.Number, branch)
		if err := git.Fetch("origin", refspec); err != nil {
			return fmt.Errorf("fetching fork PR: %w", err)
		}
	} else {
		if err := git.Fetch("origin", pr.HeadRefName); err != nil {
			return fmt.Errorf("fetching branch: %w", err)
		}
		from = "origin/" + pr.HeadRefName
		if git.LocalBranchExists(branch) {
			if err := syncReviewBranch(branch, from); err != nil {
				return err
			}
		}
	}
	fmt.Fprintln(out, "  ✓ branch fetched")

	result, err := doCreate(root, cfg, &s, branch, alias, from, false, reviewJSON, reviewNoHooks, pr.Number)
	if err != nil {
		return err
	}

	if pr.IsCrossRepository {
		fmt.Fprintf(out, "  Note: fork %s%d checked out as local branch %q — push requires adding the fork as a remote\n", host.item, pr.Number, branch)
	}

	// The worktree exists and is tracked by now, so a failing hook is reported
	// after the result instead of rolling it back.
	var hookErr error
	if !reviewNoHooks {
		var hookDir string
		hookDir, hookErr = projectDir(root, result.Path)
		if hookErr == nil {
			hookErr = runEventHooks(cfg, config.HookAfter, config.EventReview, hookDir, groveEnv(cfg, alias, branch, result.Path, result.Port, result.Ports), pr.Number, out, false)
		}
	}
	if hookErr != nil {
		hookErr = fmt.Errorf("worktree %q was created and kept: %w", alias, hookErr)
	}

	if reviewJSON {
		if err := printJSON(struct {
			createResult
			PR       int    `json:"pr"`
			Fork     bool   `json:"fork"`
			Provider string `json:"provider"`
		}{result, pr.Number, pr.IsCrossRepository, host.name}); err != nil {
			return err
		}
	}
	return hookErr
}

// reviewOut keeps progress messages off stdout when --json owns it.
func reviewOut() io.Writer {
	if reviewJSON {
		return os.Stderr
	}
	return os.Stdout
}

// reviewBranch returns the local branch a PR is checked out into. Fork PRs get
// a dedicated pr-<number> branch: their head name (often "main") would
// otherwise collide with an unrelated local branch and the fetch would write
// into it.
func reviewBranch(pr prInfo) string {
	if pr.IsCrossRepository {
		return fmt.Sprintf("pr-%d", pr.Number)
	}
	return pr.HeadRefName
}

// syncReviewBranch fast-forwards an existing local PR branch to the freshly
// fetched remote head. A diverged or checked-out branch is kept as is, with a
// warning, so local commits are never discarded.
func syncReviewBranch(branch, remoteRef string) error {
	updated, err := git.FastForwardBranch(branch, remoteRef)
	if err != nil {
		return fmt.Errorf("updating local branch %q: %w", branch, err)
	}
	if updated {
		fmt.Fprintf(reviewOut(), "  ✓ fast-forwarded local branch %q to %s\n", branch, remoteRef)
		return nil
	}
	_, behind, err := git.AheadBehind(branch, remoteRef)
	if err != nil {
		return err
	}
	if behind > 0 {
		fmt.Fprintf(os.Stderr, "  warning: local branch %q is %d commit(s) behind %s and was not updated (diverged or checked out elsewhere)\n", branch, behind, remoteRef)
	}
	return nil
}
