package cmd

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"github.com/spf13/cobra"
	"github.com/verbaux/grove/internal/config"
	"github.com/verbaux/grove/internal/files"
	"github.com/verbaux/grove/internal/git"
	"github.com/verbaux/grove/internal/state"
)

// composeProjectName returns a Docker Compose project name unique to the
// worktree: "<prefix>-<alias>", lowercased, with characters Compose rejects
// replaced by hyphens.
func composeProjectName(prefix, alias string) string {
	name := strings.ToLower(alias)
	if prefix != "" {
		name = strings.ToLower(prefix) + "-" + name
	}
	name = strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			return r
		}
		return '-'
	}, name)
	return strings.TrimLeft(name, "-_")
}

// projectDir returns the directory in worktreePath that corresponds to root.
// When .groverc.json is in a subdirectory of the repository, configured
// paths, copied .env files, and hooks are relative to that subdirectory in
// every worktree, not to the worktree's top.
func projectDir(root, worktreePath string) (string, error) {
	prefix, err := git.PathPrefix(root)
	if err != nil {
		return "", fmt.Errorf("locate %s in the repository: %w", config.FileName, err)
	}
	return filepath.Join(worktreePath, prefix), nil
}

// requireProjectDir returns an error when dir, the result of projectDir for
// worktreePath, is not a directory in that worktree.
func requireProjectDir(worktreePath, dir string) error {
	info, err := os.Stat(dir)
	if err == nil && info.IsDir() {
		return nil
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	rel, err := filepath.Rel(worktreePath, dir)
	if err != nil {
		rel = dir
	}
	return fmt.Errorf("worktree %s has no %s, the directory that holds %s", worktreePath, rel, config.FileName)
}

// envFilter returns the envInclude and envExclude patterns of cfg.
func envFilter(cfg config.Config) files.EnvFilter {
	return files.EnvFilter{Include: cfg.EnvInclude, Exclude: cfg.EnvExclude}
}

// trackedEnvFiles returns the .env* candidates from root that git tracks in
// either root or the destination worktree at dstTop (under dstDir).
// It queries git at dstTop rather than dstDir so a symlinked subdirectory
// cannot redirect git outside the worktree.
func trackedEnvFiles(root, dstTop, dstDir string, filter files.EnvFilter) (map[string]bool, error) {
	rels, err := files.FindEnvFiles(root, filter)
	if err != nil || len(rels) == 0 {
		return nil, err
	}
	skip, err := git.TrackedFiles(root, rels)
	if err != nil {
		return nil, err
	}
	prefix, err := filepath.Rel(dstTop, dstDir)
	if err != nil || !filepath.IsLocal(prefix) {
		return skip, nil
	}
	dstPaths := rels
	if prefix != "." {
		dstPaths = make([]string, len(rels))
		for i, rel := range rels {
			dstPaths[i] = filepath.Join(prefix, rel)
		}
	}
	dstTracked, err := git.TrackedFiles(dstTop, dstPaths)
	if err != nil {
		return nil, err
	}
	if len(dstTracked) == 0 {
		return skip, nil
	}
	if skip == nil {
		skip = make(map[string]bool, len(dstTracked))
	}
	for i, dstPath := range dstPaths {
		if dstTracked[dstPath] {
			skip[rels[i]] = true
		}
	}
	return skip, nil
}

// portEnvValues maps each variable named in cfg.PortEnv to the port and each
// variable listed under a name in cfg.Ports to that named port. A named port
// missing from named, such as one added to the config after the worktree was
// created, sets nothing.
func portEnvValues(cfg config.Config, port int, named map[string]int) map[string]string {
	vars := make(map[string]string, len(cfg.PortEnv))
	for _, name := range cfg.PortEnv {
		vars[name] = strconv.Itoa(port)
	}
	for portName, envNames := range cfg.Ports {
		p, ok := named[portName]
		if !ok {
			continue
		}
		for _, name := range envNames {
			vars[name] = strconv.Itoa(p)
		}
	}
	return vars
}

// statePorts returns every port that state assigns to a worktree, named
// ports included.
func statePorts(s state.State) map[int]bool {
	used := make(map[int]bool)
	for _, entry := range s.Worktrees {
		for _, p := range entry.AssignedPorts() {
			used[p] = true
		}
	}
	return used
}

// portsText formats the primary port followed by the named ports, such as
// "3487, api 3488".
func portsText(port int, named map[string]int) string {
	parts := []string{strconv.Itoa(port)}
	for _, name := range slices.Sorted(maps.Keys(named)) {
		parts = append(parts, fmt.Sprintf("%s %d", name, named[name]))
	}
	return strings.Join(parts, ", ")
}

// groveEnv returns the variables that hooks and grove exec receive for a
// managed worktree: GROVE_PORT for the primary port and GROVE_PORT_<NAME> for
// each named port in named. COMPOSE_PROJECT_NAME is opt-in because a variable
// in the environment takes precedence over one in the project's .env file.
func groveEnv(cfg config.Config, alias, branch, path string, port int, named map[string]int) []string {
	env := []string{
		"GROVE_ALIAS=" + alias,
		"GROVE_BRANCH=" + branch,
		"GROVE_PATH=" + path,
		fmt.Sprintf("GROVE_PORT=%d", port),
	}
	for _, name := range slices.Sorted(maps.Keys(named)) {
		env = append(env, fmt.Sprintf("%s=%d", config.PortEnvName(name), named[name]))
	}
	if cfg.ComposeProject {
		env = append(env, "COMPOSE_PROJECT_NAME="+composeProjectName(cfg.Prefix, alias))
	}
	return env
}

type batchRemovalError struct {
	failures []error
}

func (e *batchRemovalError) Error() string {
	if len(e.failures) == 1 {
		return "1 worktree removal failed"
	}
	return fmt.Sprintf("%d worktree removals failed", len(e.failures))
}

func (e *batchRemovalError) Unwrap() []error {
	return e.failures
}

func newBatchRemovalError(failures []error) error {
	var flattened []error
	for _, failure := range failures {
		if nested, ok := failure.(*batchRemovalError); ok {
			flattened = append(flattened, nested.failures...)
			continue
		}
		flattened = append(flattened, failure)
	}
	if len(flattened) == 0 {
		return nil
	}
	return &batchRemovalError{failures: flattened}
}

func forceForRemoval(path, status string, explicitForce, dirtyConfirmed bool) (bool, error) {
	if explicitForce {
		return true, nil
	}
	if status == "clean" || !dirtyConfirmed {
		return false, nil
	}
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return false, nil
	}
	if err := ensureNoBlockingSubmodules(path); err != nil {
		return false, err
	}
	return true, nil
}

// hasUncommittedWork reports whether a worktreeStatus result may hold work
// that removal would discard. "unknown" counts, because git could not prove
// the worktree clean. A "stale" worktree no longer exists on disk.
func hasUncommittedWork(status string) bool {
	return status != "clean" && status != "stale"
}

func ensureNoBlockingSubmodules(path string) error {
	hasSubmodules, err := git.HasSubmodulesBlockingRemoval(path)
	if err != nil {
		if errors.Is(err, git.ErrSubmoduleSafetyUnknown) {
			return err
		}
		return fmt.Errorf("check submodule removal safety: %w", err)
	}
	if hasSubmodules {
		return git.ErrSubmoduleForceRequired
	}
	return nil
}

// isNumericAlias returns true if the alias is purely numeric (e.g. "3", "42").
// Numeric-only aliases are reserved for index-based access in `grove cd`.
func isNumericAlias(alias string) bool {
	_, err := strconv.Atoi(alias)
	return err == nil
}

// validateAlias checks that an alias is valid for use as a worktree name.
func validateAlias(alias string) error {
	if alias == "" {
		return fmt.Errorf("alias cannot be empty")
	}
	if strings.TrimSpace(alias) != alias {
		return fmt.Errorf("alias %q cannot have leading or trailing whitespace", alias)
	}
	if alias == "." || alias == ".." {
		return fmt.Errorf("alias %q is not allowed", alias)
	}
	if strings.ContainsAny(alias, `/\`) {
		return fmt.Errorf("alias %q cannot contain path separators", alias)
	}
	if strings.IndexFunc(alias, unicode.IsControl) >= 0 {
		return fmt.Errorf("alias %q cannot contain control characters", alias)
	}
	if isNumericAlias(alias) {
		return fmt.Errorf("alias %q is not allowed — numeric-only names are reserved for index-based access (grove cd 3)", alias)
	}
	return nil
}

func resolvedBaseBranch(cfg config.Config) string {
	if cfg.BaseBranch != "" {
		return cfg.BaseBranch
	}
	return git.DefaultBranch()
}

// updateManagedState applies a mutation to the latest on-disk state and, after
// a successful save, refreshes the caller's snapshot. Callers can perform slow
// setup work before this short transaction without overwriting other commands.
func updateManagedState(root string, snapshot *state.State, mutate func(*state.State) error) error {
	var updated state.State
	if err := state.Update(root, func(latest *state.State) error {
		if err := mutate(latest); err != nil {
			return err
		}
		updated = *latest
		return nil
	}); err != nil {
		return err
	}
	if snapshot != nil {
		*snapshot = updated
	}
	return nil
}

// worktreeRow holds display info for a single worktree in the list.
type worktreeRow struct {
	Index     int
	Name      string
	Branch    string
	Path      string
	Port      int
	Ports     map[string]int
	Protected bool
	Detached  bool
	Note      string
	Status    string
	IsMain    bool
}

// buildWorktreeRows builds an ordered list of worktree rows.
// The order matches `git worktree list` so that numbering is stable
// and consistent between `grove list` and `grove cd`.
func buildWorktreeRows(root string) ([]worktreeRow, error) {
	worktrees, err := git.ListWorktrees()
	if err != nil {
		return nil, err
	}

	s, err := state.Load(root)
	if err != nil {
		return nil, err
	}

	pathToAlias := make(map[string]string)
	pathToPort := make(map[string]int)
	pathToPorts := make(map[string]map[string]int)
	pathToProtected := make(map[string]bool)
	pathToDetached := make(map[string]bool)
	pathToNote := make(map[string]string)
	for alias, entry := range s.Worktrees {
		pathToAlias[entry.Path] = alias
		pathToPort[entry.Path] = entry.Port
		pathToPorts[entry.Path] = entry.Ports
		pathToProtected[entry.Path] = entry.Protected
		pathToDetached[entry.Path] = entry.Detached
		pathToNote[entry.Path] = entry.Note
	}

	statuses := make([]string, len(worktrees))
	workerCount := min(len(worktrees), 8)
	worktreeIndexes := make(chan int)
	var workers sync.WaitGroup
	// Cap concurrent git processes so large lists don't spawn unbounded subprocesses.
	for range workerCount {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for i := range worktreeIndexes {
				status, err := git.Status(worktrees[i].Path)
				if err != nil {
					status = "unknown"
				}
				statuses[i] = status
			}
		}()
	}
	for i := range worktrees {
		worktreeIndexes <- i
	}
	close(worktreeIndexes)
	workers.Wait()

	rows := make([]worktreeRow, 0, len(worktrees))
	for i, wt := range worktrees {
		name := pathToAlias[wt.Path]
		if name == "" {
			if wt.IsMain {
				name = "main"
			} else {
				name = "?"
			}
		}

		rows = append(rows, worktreeRow{
			Index:     i + 1,
			Name:      name,
			Branch:    wt.Branch,
			Path:      wt.Path,
			Port:      pathToPort[wt.Path],
			Ports:     pathToPorts[wt.Path],
			Protected: pathToProtected[wt.Path],
			Detached:  pathToDetached[wt.Path],
			Note:      pathToNote[wt.Path],
			Status:    statuses[i],
			IsMain:    wt.IsMain,
		})
	}

	return rows, nil
}

func displayNote(note string) string {
	if note == "" {
		return "-"
	}
	return terminalSafe(note)
}

// terminalSafe replaces control characters in values originating outside the
// current command invocation before they are rendered in a terminal.
func terminalSafe(value string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return '?'
		}
		return r
	}, value)
}

func completeAliases(_ *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	cwd, err := os.Getwd()
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	root, err := config.FindRoot(cwd)
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	s, err := state.Load(root)
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}

	aliases := make([]string, 0, len(s.Worktrees))
	for alias := range s.Worktrees {
		aliases = append(aliases, alias)
	}
	return aliases, cobra.ShellCompDirectiveNoFileComp
}

func completeOrphans(_ *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	cwd, err := os.Getwd()
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	root, err := config.FindRoot(cwd)
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	s, err := state.Load(root)
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	orphans, err := findOrphans(s)
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}

	branches := make([]string, 0, len(orphans))
	for _, o := range orphans {
		branches = append(branches, o.Branch)
	}
	return branches, cobra.ShellCompDirectiveNoFileComp
}

type orphanWorktree struct {
	Path   string
	Branch string
}

// findOrphans returns worktrees that git knows about but Grove doesn't track.
func findOrphans(s state.State) ([]orphanWorktree, error) {
	worktrees, err := git.ListWorktrees()
	if err != nil {
		return nil, err
	}

	tracked := make(map[string]bool)
	for _, entry := range s.Worktrees {
		tracked[entry.Path] = true
	}

	var orphans []orphanWorktree
	for _, wt := range worktrees {
		if wt.IsMain {
			continue
		}
		if !tracked[wt.Path] {
			orphans = append(orphans, orphanWorktree{Path: wt.Path, Branch: wt.Branch})
		}
	}
	return orphans, nil
}

type resolvedWorktree struct {
	Alias     string
	Path      string
	Branch    string
	Protected bool
	InState   bool
	IsMain    bool
}

// resolveWorktree resolves a worktree reference to a worktree. query may be an
// alias, an index from `grove list`, a branch name, a path, or empty for the
// interactive picker. A nil result with nil error means nothing matched (or the
// picker was cancelled).
func resolveWorktree(root, query string) (*resolvedWorktree, error) {
	s, err := state.Load(root)
	if err != nil {
		return nil, err
	}

	// Empty: interactive picker.
	if query == "" {
		path, err := pickWorktree(root)
		if err != nil {
			return nil, err
		}
		if path == "" {
			return nil, nil // cancelled
		}
		return resolveByPath(path, s)
	}

	// Numeric: index from `grove list`. Numeric aliases are reserved, so this
	// is unambiguous.
	if idx, err := strconv.Atoi(query); err == nil {
		rows, err := buildWorktreeRows(root)
		if err != nil {
			return nil, err
		}
		if idx < 1 || idx > len(rows) {
			return nil, fmt.Errorf("index %d out of range — run 'grove list' to see available worktrees (1–%d)", idx, len(rows))
		}
		return rowToResolved(rows[idx-1], s), nil
	}

	// 1. Alias
	if entry, ok := s.Get(query); ok {
		return &resolvedWorktree{
			Alias: query, Path: entry.Path, Branch: entry.Branch, Protected: entry.Protected, InState: true,
		}, nil
	}

	// 2. Branch name in state
	for alias, entry := range s.Worktrees {
		if entry.Branch == query {
			return &resolvedWorktree{
				Alias: alias, Path: entry.Path, Branch: entry.Branch, Protected: entry.Protected, InState: true,
			}, nil
		}
	}

	// 3. Path in state
	queryPath := normalizeWorktreePath(query)
	for alias, entry := range s.Worktrees {
		if normalizeWorktreePath(entry.Path) == queryPath {
			return &resolvedWorktree{
				Alias: alias, Path: entry.Path, Branch: entry.Branch, Protected: entry.Protected, InState: true,
			}, nil
		}
	}

	// 4. Orphan worktree (git knows, grove doesn't)
	worktrees, err := git.ListWorktrees()
	if err != nil {
		return nil, err
	}
	for _, wt := range worktrees {
		if wt.IsMain {
			continue
		}
		if wt.Branch == query || normalizeWorktreePath(wt.Path) == queryPath {
			return &resolvedWorktree{
				Path: wt.Path, Branch: wt.Branch, InState: false,
			}, nil
		}
	}

	return nil, nil
}

func normalizeWorktreePath(path string) string {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return filepath.Clean(path)
	}
	return resolveExistingAncestor(filepath.Clean(absPath))
}

// rowToResolved builds a resolvedWorktree from a list row, marking state membership.
func rowToResolved(r worktreeRow, s state.State) *resolvedWorktree {
	res := &resolvedWorktree{Path: r.Path, Branch: r.Branch, Protected: r.Protected, IsMain: r.IsMain}
	for alias, entry := range s.Worktrees {
		if entry.Path == r.Path {
			res.Alias, res.InState = alias, true
			break
		}
	}
	return res
}

// resolveByPath maps a worktree path (e.g. from the picker) to a resolvedWorktree.
func resolveByPath(path string, s state.State) (*resolvedWorktree, error) {
	for alias, entry := range s.Worktrees {
		if entry.Path == path {
			return &resolvedWorktree{Alias: alias, Path: entry.Path, Branch: entry.Branch, Protected: entry.Protected, InState: true}, nil
		}
	}
	worktrees, err := git.ListWorktrees()
	if err != nil {
		return nil, err
	}
	for _, wt := range worktrees {
		if wt.Path == path {
			return &resolvedWorktree{Path: wt.Path, Branch: wt.Branch, IsMain: wt.IsMain}, nil
		}
	}
	return nil, fmt.Errorf("worktree not found at %s", path)
}
