package git

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

var ErrSubmoduleForceRequired = errors.New("worktree contains initialized or retained submodule data — rerun with --force to confirm removal of local-only submodule commits")
var ErrSubmoduleSafetyUnknown = errors.New("could not verify submodule removal safety — rerun with --force only if discarding possible local-only submodule data is acceptable")
var ErrSubmoduleMoveUnsupported = errors.New("cannot move worktree with initialized or retained submodule data; deinitialize its submodules before moving it")
var ErrBranchNotMerged = errors.New("branch is not fully merged")
var ErrBranchMoved = errors.New("branch moved")
var ErrBranchCheckedOut = errors.New("branch is checked out in a worktree")
var ErrBranchConfigRemains = errors.New("branch deleted, but its config section remains")

// run executes a git command and returns its stdout.
// All git operations go through this — one place to debug if something breaks.
func run(args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %s: %s", strings.Join(args, " "), strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}

// runStdout keeps successful stderr diagnostics out of machine-readable output.
func runStdout(args ...string) (string, error) {
	out, err := runStdoutRaw(args...)
	return strings.TrimSpace(out), err
}

// runStdoutRaw is runStdout without trimming, for NUL-separated output where
// leading and trailing spaces belong to file names.
func runStdoutRaw(args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	out, err := cmd.Output()
	if err != nil {
		detail := err.Error()
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			if stderr := strings.TrimSpace(string(exitErr.Stderr)); stderr != "" {
				detail = stderr
			}
		}
		return "", fmt.Errorf("git %s: %s", strings.Join(args, " "), detail)
	}
	return string(out), nil
}

// Worktree holds info about a single worktree from `git worktree list`.
type Worktree struct {
	Path   string
	Branch string
	IsMain bool
}

// AddWorktree creates a new worktree. If the local branch doesn't exist, it
// creates it: from `from` when given, otherwise from a same-named
// remote-tracking branch (with upstream set), otherwise from current HEAD.
// createdBranch reports whether a new local branch was created, so callers can
// delete it when rolling back.
func AddWorktree(path, branch, from string) (createdBranch bool, err error) {
	// Make path absolute so git doesn't get confused by relative paths
	absPath, err := filepath.Abs(path)
	if err != nil {
		return false, err
	}

	if branchExists(branch) {
		_, err = run("worktree", "add", absPath, branch)
		return false, err
	}
	if from != "" {
		_, err = run("worktree", "add", "-b", branch, absPath, from)
		return err == nil, err
	}
	remoteRef, err := remoteTrackingBranch(branch)
	if err != nil {
		return false, err
	}
	if remoteRef != "" {
		_, err = run("worktree", "add", "--track", "-b", branch, absPath, remoteRef)
	} else {
		_, err = run("worktree", "add", "-b", branch, absPath)
	}
	return err == nil, err
}

// remoteTrackingBranch returns "<remote>/<branch>" when a remote-tracking ref
// with that exact branch name exists, preferring origin. It returns "" when
// none exists and an error when several non-origin remotes match.
func remoteTrackingBranch(branch string) (string, error) {
	out, err := run("remote")
	if err != nil || out == "" {
		return "", nil
	}
	var matches []string
	for _, remote := range strings.Split(out, "\n") {
		ref := remote + "/" + branch
		if _, err := run("rev-parse", "--verify", "--quiet", "refs/remotes/"+ref); err != nil {
			continue
		}
		if remote == "origin" {
			return ref, nil
		}
		matches = append(matches, ref)
	}
	switch len(matches) {
	case 0:
		return "", nil
	case 1:
		return matches[0], nil
	}
	return "", fmt.Errorf("branch %q exists on several remotes (%s) — pass --from <remote>/%s", branch, strings.Join(matches, ", "), branch)
}

// LocalBranchExists reports whether refs/heads/<branch> exists.
func LocalBranchExists(branch string) bool {
	return branchExists(branch)
}

// FastForwardBranch moves a local branch to target when that is a pure
// fast-forward. It reports false without error when the branch is already at
// target, ahead of it, or has diverged, so local commits are never discarded.
// A branch checked out in any worktree is left alone: moving its ref would
// desynchronize that worktree's files from HEAD.
func FastForwardBranch(branch, target string) (bool, error) {
	worktrees, err := ListWorktrees()
	if err != nil {
		return false, err
	}
	for _, wt := range worktrees {
		if wt.Branch == branch {
			return false, nil
		}
	}

	ref := "refs/heads/" + branch
	current, err := run("rev-parse", "--verify", ref)
	if err != nil {
		return false, err
	}
	targetSHA, err := run("rev-parse", "--verify", target+"^{commit}")
	if err != nil {
		return false, err
	}
	if current == targetSHA {
		return false, nil
	}
	if _, err := run("merge-base", "--is-ancestor", current, targetSHA); err != nil {
		return false, nil
	}
	// update-ref with the old value is a compare-and-swap; it refuses if the
	// branch moved in the meantime.
	if _, err := run("update-ref", "-m", "grove: fast-forward to "+target, ref, targetSHA, current); err != nil {
		return false, err
	}
	return true, nil
}

// DeleteBranch deletes a local branch, forcing deletion when force is true.
func DeleteBranch(branch string, force bool) error {
	flag := "-d"
	if force {
		flag = "-D"
	}
	_, err := run("branch", flag, branch)
	if !force && err != nil && strings.Contains(err.Error(), "not fully merged") {
		return fmt.Errorf("%w: %v", ErrBranchNotMerged, err)
	}
	return err
}

// DeleteBranchAt deletes a local branch only while it points at commit and no
// worktree has it checked out, or is rebasing or bisecting it. It returns
// ErrBranchMoved or ErrBranchCheckedOut and keeps the branch otherwise.
// git update-ref does not check worktrees the way git branch -d does, so this
// function checks them.
func DeleteBranchAt(branch, commit string) error {
	worktrees, err := ListWorktrees()
	if err != nil {
		return err
	}
	for _, wt := range worktrees {
		if wt.Branch == branch {
			return fmt.Errorf("%w: %s", ErrBranchCheckedOut, wt.Path)
		}
	}
	if gitDir, err := gitDirBusyWithBranch(branch); err != nil {
		return err
	} else if gitDir != "" {
		return fmt.Errorf("%w: a rebase or bisect of it is in progress (%s)", ErrBranchCheckedOut, gitDir)
	}
	ref := "refs/heads/" + branch
	current, err := run("rev-parse", "--verify", ref)
	if err != nil {
		return err
	}
	if current != commit {
		return fmt.Errorf("%w: %s is at %s, expected %s", ErrBranchMoved, branch, current, commit)
	}
	// The old value makes the deletion a compare-and-swap.
	if _, err := run("update-ref", "-d", ref, commit); err != nil {
		if now, revErr := run("rev-parse", "--verify", ref); revErr == nil && now != commit {
			return fmt.Errorf("%w: %s is at %s, expected %s", ErrBranchMoved, branch, now, commit)
		}
		return err
	}
	// git branch -d also drops the branch's config section.
	if _, err := run("config", "--remove-section", "branch."+branch); err != nil && !strings.Contains(err.Error(), "no such section") {
		return fmt.Errorf("%w: %s: %w", ErrBranchConfigRemains, branch, err)
	}
	return nil
}

// gitDirBusyWithBranch returns the git directory of a worktree that is
// rebasing or bisecting branch, or "". During a rebase stopped by a conflict
// the worktree's HEAD is detached, so ListWorktrees does not name the branch.
// It reads the same state files that git branch -d checks.
func gitDirBusyWithBranch(branch string) (string, error) {
	commonDir, err := run("rev-parse", "--git-common-dir")
	if err != nil {
		return "", err
	}
	if commonDir, err = filepath.Abs(commonDir); err != nil {
		return "", err
	}
	gitDirs := []string{commonDir}
	// ReadDir, not Glob: the path can contain glob metacharacters.
	entries, err := os.ReadDir(filepath.Join(commonDir, "worktrees"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	for _, entry := range entries {
		if entry.IsDir() {
			gitDirs = append(gitDirs, filepath.Join(commonDir, "worktrees", entry.Name()))
		}
	}
	for _, gitDir := range gitDirs {
		for _, state := range []struct{ file, want string }{
			{filepath.Join("rebase-merge", "head-name"), "refs/heads/" + branch},
			{filepath.Join("rebase-apply", "head-name"), "refs/heads/" + branch},
			{"BISECT_START", branch},
		} {
			data, err := os.ReadFile(filepath.Join(gitDir, state.file))
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return "", err
			}
			if strings.TrimSpace(string(data)) == state.want {
				return gitDir, nil
			}
		}
	}
	return "", nil
}

// BranchCommit returns the commit that the local branch points to.
func BranchCommit(branch string) (string, error) {
	return run("rev-parse", "--verify", "refs/heads/"+branch+"^{commit}")
}

// CurrentBranch returns the branch checked out in the worktree at path, or ""
// when its HEAD is detached.
func CurrentBranch(path string) (string, error) {
	out, err := run("-C", path, "rev-parse", "--symbolic-full-name", "HEAD")
	if err != nil {
		return "", err
	}
	branch, ok := strings.CutPrefix(out, "refs/heads/")
	if !ok {
		return "", nil
	}
	return branch, nil
}

// RemoveWorktree removes a worktree by path.
// Pass force=true to remove even if there are uncommitted changes.
func RemoveWorktree(path string, force bool) error {
	if force {
		return runRemoveWorktree(path, true)
	}

	err := runRemoveWorktree(path, false)
	if err == nil || !isSubmoduleWorktreeOperationError(err) {
		return err
	}
	return ErrSubmoduleForceRequired
}

func runRemoveWorktree(path string, force bool) error {
	args := []string{"worktree", "remove"}
	if force {
		args = append(args, "--force")
	}
	_, err := run(append(args, path)...)
	return err
}

func isSubmoduleWorktreeOperationError(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "containing submodules") &&
		strings.Contains(message, "cannot be moved or removed")
}

// HasSubmodulesBlockingRemoval reports whether Git retains submodule data that
// requires an explicit forced worktree removal. Callers must check the error
// before the boolean because ErrSubmoduleSafetyUnknown returns false.
func HasSubmodulesBlockingRemoval(path string) (bool, error) {
	gitDir, err := run("-C", path, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return false, err
	}
	if info, statErr := os.Stat(filepath.Join(gitDir, "modules")); statErr == nil {
		if info.IsDir() {
			return true, nil
		}
	} else if !os.IsNotExist(statErr) {
		return false, statErr
	}

	out, err := run("-C", path, "submodule", "status", "--recursive")
	if err != nil {
		return false, fmt.Errorf("%w: %w", ErrSubmoduleSafetyUnknown, err)
	}
	// run applies TrimSpace to the complete output, removing the leading space
	// from its first status line. Only the '-' prefix is significant here.
	for _, line := range strings.Split(out, "\n") {
		if line != "" && line[0] != '-' {
			return true, nil
		}
	}
	return false, nil
}

// MoveWorktree relocates a linked worktree and updates git's worktree metadata.
func MoveWorktree(oldPath, newPath string) error {
	_, err := run("worktree", "move", oldPath, newPath)
	if isSubmoduleWorktreeOperationError(err) {
		return fmt.Errorf("%w: %w", ErrSubmoduleMoveUnsupported, err)
	}
	return err
}

// PruneWorktrees cleans up stale worktree references.
func PruneWorktrees() error {
	_, err := run("worktree", "prune")
	return err
}

// ListWorktrees parses output of `git worktree list` into structured data.
// The first entry is always the main worktree.
func ListWorktrees() ([]Worktree, error) {
	// --porcelain gives machine-readable output, one key-value pair per line,
	// worktrees separated by blank lines.
	out, err := run("worktree", "list", "--porcelain")
	if err != nil {
		return nil, err
	}

	var worktrees []Worktree
	var current Worktree
	var currentHead string
	var detached bool

	for _, line := range strings.Split(out, "\n") {
		switch {
		case strings.HasPrefix(line, "worktree "):
			current.Path = strings.TrimPrefix(line, "worktree ")
		case strings.HasPrefix(line, "HEAD "):
			currentHead = strings.TrimPrefix(line, "HEAD ")
		case strings.HasPrefix(line, "branch refs/heads/"):
			current.Branch = strings.TrimPrefix(line, "branch refs/heads/")
		case line == "detached":
			detached = true
		case line == "":
			// Blank line = end of one worktree entry
			if current.Path != "" {
				if detached && current.Branch == "" {
					// Show short commit hash so the user knows where they are
					if len(currentHead) >= 7 {
						current.Branch = "(detached " + currentHead[:7] + ")"
					} else {
						current.Branch = "(detached)"
					}
				}
				worktrees = append(worktrees, current)
			}
			current = Worktree{}
			currentHead = ""
			detached = false
		}
	}
	// Last entry (no trailing blank line)
	if current.Path != "" {
		if detached && current.Branch == "" {
			if len(currentHead) >= 7 {
				current.Branch = "(detached " + currentHead[:7] + ")"
			} else {
				current.Branch = "(detached)"
			}
		}
		worktrees = append(worktrees, current)
	}

	// First worktree in git's output is always the main one
	if len(worktrees) > 0 {
		worktrees[0].IsMain = true
	}

	return worktrees, nil
}

// Status returns a short status summary for a worktree path.
// Returns "clean" or a breakdown like "2 staged, 1 modified, 3 untracked".
func Status(worktreePath string) (string, error) {
	cmd := exec.Command("git", "-C", worktreePath, "status", "--porcelain")
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git status in %s: %w", worktreePath, err)
	}

	// git status --porcelain: each line starts with two status chars XY.
	// X = staging area, Y = working tree.
	// "??" = untracked file.
	// We split on newlines and skip empty lines — do NOT TrimSpace on the whole
	// output, as leading spaces in lines like " M file.txt" are meaningful status chars.
	var staged, modified, untracked int
	for _, line := range strings.Split(string(out), "\n") {
		if len(line) < 2 {
			continue
		}
		x, y := line[0], line[1]
		if x == '?' && y == '?' {
			untracked++
			continue
		}
		if x != ' ' {
			staged++
		}
		if y != ' ' {
			modified++
		}
	}

	if staged == 0 && modified == 0 && untracked == 0 {
		return "clean", nil
	}

	var parts []string
	if staged > 0 {
		parts = append(parts, fmt.Sprintf("%d staged", staged))
	}
	if modified > 0 {
		parts = append(parts, fmt.Sprintf("%d modified", modified))
	}
	if untracked > 0 {
		parts = append(parts, fmt.Sprintf("%d untracked", untracked))
	}
	return strings.Join(parts, ", "), nil
}

// ChangedFiles returns the paths that the worktree at path changed relative to
// the merge base with base: committed, staged, unstaged, and untracked files.
func ChangedFiles(path, base string) ([]string, error) {
	mergeBase, err := runStdout("-C", path, "merge-base", base, "HEAD")
	if err != nil {
		return nil, err
	}
	// --no-renames reports both sides of a rename, so a rename in one worktree
	// still overlaps with edits to the old path in another.
	tracked, err := runStdoutRaw("-C", path, "diff", "--name-only", "--no-renames", "-z", mergeBase)
	if err != nil {
		return nil, err
	}
	untracked, err := runStdoutRaw("-C", path, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool)
	var files []string
	for _, list := range []string{tracked, untracked} {
		for _, name := range strings.Split(list, "\x00") {
			if name != "" && !seen[name] {
				seen[name] = true
				files = append(files, name)
			}
		}
	}
	sort.Strings(files)
	return files, nil
}

// UpstreamStatus describes how branch relates to its upstream, using the
// remote-tracking data from the last fetch. It never contacts the remote.
// The result is "none" when the branch has no upstream, "gone" when the
// upstream branch no longer exists, "in sync", or a git ahead/behind summary
// such as "ahead 2, behind 1".
func UpstreamStatus(branch string) (string, error) {
	out, err := runStdoutRaw("for-each-ref", "--format=%(refname)%09%(upstream:short)%09%(upstream:track,nobracket)", "refs/heads/"+branch)
	if err != nil {
		return "", err
	}
	// The pattern also matches refs nested under branch. Git does not allow such
	// a ref next to branch itself, so this is a guard, not a case that occurs.
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Split(line, "\t")
		if len(fields) != 3 || fields[0] != "refs/heads/"+branch {
			continue
		}
		switch {
		case fields[1] == "":
			return "none", nil
		case fields[2] == "":
			return "in sync", nil
		default:
			return fields[2], nil
		}
	}
	return "", fmt.Errorf("branch %q not found", branch)
}

// Fetch fetches a refspec from a remote.
func Fetch(remote, refspec string) error {
	_, err := run("fetch", remote, refspec)
	return err
}

// OriginHeads reads the live origin branch names without changing local refs.
// The URL is returned so GitHub checks can target that exact repository.
func OriginHeads(root string) (string, map[string]bool, error) {
	remoteURL, err := runStdout("-C", root, "remote", "get-url", "origin")
	if err != nil {
		return "", nil, err
	}
	out, err := runStdout("-C", root, "ls-remote", "--heads", "origin")
	if err != nil {
		return "", nil, err
	}
	heads := make(map[string]bool)
	if out != "" {
		for _, line := range strings.Split(out, "\n") {
			fields := strings.Fields(line)
			if len(fields) != 2 || !strings.HasPrefix(fields[1], "refs/heads/") {
				return "", nil, fmt.Errorf("unexpected origin branch response")
			}
			heads[strings.TrimPrefix(fields[1], "refs/heads/")] = true
		}
	}
	return remoteURL, heads, nil
}

// RemoteURL returns the configured URL of remote in the repository at dir.
func RemoteURL(dir, remote string) (string, error) {
	return runStdout("-C", dir, "remote", "get-url", remote)
}

// PathPrefix returns the path of dir relative to the top of its working
// tree, in the OS path format. It is empty when dir is the top.
func PathPrefix(dir string) (string, error) {
	out, err := runStdout("-C", dir, "rev-parse", "--show-prefix")
	if err != nil {
		return "", err
	}
	return filepath.FromSlash(strings.TrimSuffix(out, "/")), nil
}

// TrackedFiles reports which of paths (relative to dir) are tracked by git
// in the working tree at dir.
func TrackedFiles(dir string, paths []string) (map[string]bool, error) {
	if len(paths) == 0 {
		return nil, nil
	}
	args := make([]string, 0, len(paths)+6)
	args = append(args, "-C", dir, "--literal-pathspecs", "ls-files", "-z", "--")
	for _, p := range paths {
		args = append(args, filepath.ToSlash(p))
	}
	out, err := runStdoutRaw(args...)
	if err != nil {
		return nil, err
	}
	tracked := make(map[string]bool)
	for _, name := range strings.Split(out, "\x00") {
		if name != "" {
			tracked[filepath.FromSlash(name)] = true
		}
	}
	return tracked, nil
}

// DefaultBranch returns the repository's default branch (e.g. "main").
// Prefers the remote's HEAD (origin/HEAD); falls back to the main worktree's
// branch. Returns "" if neither can be determined.
func DefaultBranch() string {
	if out, err := run("symbolic-ref", "--short", "refs/remotes/origin/HEAD"); err == nil {
		return strings.TrimPrefix(out, "origin/")
	}
	worktrees, err := ListWorktrees()
	if err == nil && len(worktrees) > 0 {
		return worktrees[0].Branch
	}
	return ""
}

// AheadBehind returns how many commits branch is ahead of and behind base.
func AheadBehind(branch, base string) (int, int, error) {
	if branch == "" || base == "" || strings.HasPrefix(branch, "(") {
		return 0, 0, nil
	}
	out, err := run("rev-list", "--left-right", "--count", base+"..."+branch)
	if err != nil {
		return 0, 0, err
	}
	parts := strings.Fields(out)
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("unexpected rev-list output: %q", out)
	}
	behind, err := strconv.Atoi(parts[0])
	if err != nil {
		return 0, 0, fmt.Errorf("parse behind count: %w", err)
	}
	ahead, err := strconv.Atoi(parts[1])
	if err != nil {
		return 0, 0, fmt.Errorf("parse ahead count: %w", err)
	}
	return ahead, behind, nil
}

// IsMerged reports whether branch has already been merged into base.
// It detects merge-commit merges (branch tip sits off base's first-parent
// trunk) and squash/rebase merges (branch's cumulative diff already lives in
// base, but the tip is not an ancestor). A branch with no commits beyond base —
// unstarted, behind, or absorbed by a plain fast-forward — is NOT reported as
// merged, so freshly created worktrees aren't pruned.
func IsMerged(branch, base string) (bool, error) {
	if branch == "" || base == "" {
		return false, nil
	}

	// Commits on branch that base doesn't already contain.
	ahead, err := run("rev-list", "--count", base+".."+branch)
	if err != nil {
		// Unknown ref / unrelated histories — not merged.
		return false, nil
	}

	if ahead == "0" {
		// Branch tip is contained in base. It was merged via a merge commit
		// only if the tip sits off base's first-parent trunk; a tip on the
		// trunk just means the branch is unstarted or behind base.
		tip, err := run("rev-parse", branch)
		if err != nil {
			return false, nil
		}
		trunk, err := run("rev-list", "--first-parent", base)
		if err != nil {
			return false, nil
		}
		for _, sha := range strings.Split(trunk, "\n") {
			if sha == tip {
				return false, nil
			}
		}
		return true, nil
	}

	// Branch has unique commits. It's merged only if all of that work already
	// lives in base. Synthesize a commit holding branch's tree on top of the
	// merge-base, then ask `git cherry` whether base already contains an
	// equivalent patch. The synthetic commit is dangling and never referenced;
	// git gc reclaims it.
	mergeBase, err := run("merge-base", base, branch)
	if err != nil {
		return false, nil
	}
	tree, err := run("rev-parse", branch+"^{tree}")
	if err != nil {
		return false, err
	}
	synthetic, err := run("commit-tree", tree, "-p", mergeBase, "-m", "grove-prune-check")
	if err != nil {
		return false, err
	}
	cherry, err := run("cherry", base, synthetic)
	if err != nil {
		return false, nil
	}
	cherry = strings.TrimSpace(cherry)
	if cherry == "" {
		// Nothing diverged from base — the ancestor check above already covers
		// true merges, so an empty diff here means no unique work to compare.
		return false, nil
	}
	// Each line is "- <sha>" (patch present in base) or "+ <sha>" (absent).
	// Fully merged means every line is "-".
	for _, line := range strings.Split(cherry, "\n") {
		if !strings.HasPrefix(line, "-") {
			return false, nil
		}
	}
	return true, nil
}

func branchExists(branch string) bool {
	_, err := run("rev-parse", "--verify", "refs/heads/"+branch)
	return err == nil
}
