package cmd

import (
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/verbaux/grove/internal/config"
	"github.com/verbaux/grove/internal/git"
	"github.com/verbaux/grove/internal/state"
)

// parallelEdit lists files that two or more managed worktrees have changed
// relative to the base branch.
type parallelEdit struct {
	Files     []string `json:"files"`
	Worktrees []string `json:"worktrees"`
}

// findParallelEdits groups files changed in more than one managed worktree by
// the set of worktrees that changed them. Base and detached worktrees are not
// compared. Paths that Grove creates itself (symlink and copyDirs entries) are
// ignored. A non-empty selected keeps only groups that include it.
//
// skipped describes checks that could not run: an unknown base branch or a
// worktree whose changes git could not list. Callers decide whether that matters.
func findParallelEdits(root string, cfg config.Config, s state.State, selected string) (edits []parallelEdit, skipped []string, err error) {
	base := resolvedBaseBranch(cfg)
	if base == "" {
		return nil, []string{"base branch is unknown"}, nil
	}
	ignored, err := groveCreatedPaths(root, cfg)
	if err != nil {
		return nil, nil, err
	}

	owners := make(map[string][]string)
	for _, alias := range slices.Sorted(maps.Keys(s.Worktrees)) {
		entry := s.Worktrees[alias]
		if entry.Detached || entry.Branch == base || strings.HasPrefix(entry.Branch, "(") {
			continue
		}
		files, err := git.ChangedFiles(entry.Path, base)
		if err != nil {
			skipped = append(skipped, fmt.Sprintf("%s: %v", alias, err))
			continue
		}
		for _, file := range files {
			if !isUnderAny(file, ignored) {
				owners[file] = append(owners[file], alias)
			}
		}
	}

	groups := make(map[string]*parallelEdit)
	for _, file := range slices.Sorted(maps.Keys(owners)) {
		aliases := owners[file]
		if len(aliases) < 2 || (selected != "" && !slices.Contains(aliases, selected)) {
			continue
		}
		key := strings.Join(aliases, "\x00")
		if groups[key] == nil {
			groups[key] = &parallelEdit{Worktrees: aliases}
		}
		groups[key].Files = append(groups[key].Files, file)
	}
	for _, key := range slices.Sorted(maps.Keys(groups)) {
		edits = append(edits, *groups[key])
	}
	return edits, skipped, nil
}

func groveCreatedPaths(root string, cfg config.Config) ([]string, error) {
	symlinks, err := config.ExpandSymlink(root, cfg)
	if err != nil {
		return nil, err
	}
	copyDirs, err := config.ExpandCopyDirs(root, cfg)
	if err != nil {
		return nil, err
	}
	paths := append(inspectionPaths(symlinks), inspectionPaths(copyDirs)...)
	if len(paths) == 0 {
		return nil, nil
	}
	// git reports changed files relative to the top of the worktree.
	prefix, err := git.PathPrefix(root)
	if err != nil {
		return nil, err
	}
	for i, p := range paths {
		paths[i] = filepath.Join(prefix, p)
	}
	return paths, nil
}

// isUnderAny reports whether file equals one of paths or lies inside it.
func isUnderAny(file string, paths []string) bool {
	for _, p := range paths {
		p = strings.TrimSuffix(filepath.ToSlash(p), "/")
		if file == p || strings.HasPrefix(file, p+"/") {
			return true
		}
	}
	return false
}

func parallelEditMessage(edit parallelEdit) string {
	return fmt.Sprintf("%s change the same files: %s", strings.Join(edit.Worktrees, ", "), strings.Join(edit.Files, ", "))
}

func overlapSkippedError(skipped []string) error {
	return errors.New("could not check parallel edits: " + strings.Join(skipped, "; "))
}
