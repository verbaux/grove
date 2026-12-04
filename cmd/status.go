package cmd

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"
	"github.com/verbaux/grove/internal/config"
	"github.com/verbaux/grove/internal/git"
	"github.com/verbaux/grove/internal/state"
)

func init() {
	rootCmd.AddCommand(statusCmd)
	statusCmd.Flags().BoolVar(&statusJSON, "json", false, "Output status as JSON")
	statusCmd.Flags().BoolVar(&statusCheckOverlap, "check-overlap", false, "Print only parallel edits and exit non-zero when worktrees change the same files")
}

var statusJSON bool
var statusCheckOverlap bool

var statusCmd = &cobra.Command{
	Use:               "status [name-or-number]",
	Args:              cobra.MaximumNArgs(1),
	ValidArgsFunction: completeAliases,
	Short:             "Show worktree health and freshness",
	Long: `Show a read-only daily status view for managed worktrees.

Pass an alias, branch, path, or list index to inspect one managed worktree.
Port collision checks and the orphan count still use the whole project.

Includes dirty state, stale state paths, config drift, symlink health, port
assignment issues, orphan count, and branch freshness against baseBranch from
.groverc.json (the local default branch when it is unset). It also shows each
branch's upstream state (none, gone, in sync, ahead or behind), detached mode,
and local worktree notes. Upstream state comes from the last fetch; status
never contacts the remote.

Status also reports files that two or more worktrees changed relative to the
base branch, including uncommitted and untracked files.

With --check-overlap, status prints only those parallel edits (nothing when
there are none) and exits non-zero if any exist, so a hook can run it. It also
exits non-zero when the check cannot run, such as when the base branch is
unknown. With --json it prints the full status JSON instead.`,
	RunE: runStatus,
}

type statusSummary struct {
	Total          int `json:"total"`
	Dirty          int `json:"dirty"`
	Stale          int `json:"stale"`
	ConfigDrift    int `json:"configDrift"`
	SymlinkIssues  int `json:"symlinkIssues"`
	PortCollisions int `json:"portCollisions"`
	UpstreamGone   int `json:"upstreamGone"`
	Orphans        int `json:"orphans"`
}

type symlinkMismatch struct {
	Name     string `json:"name"`
	Actual   string `json:"actual"`
	Expected string `json:"expected"`
}

type statusRow struct {
	Alias  string         `json:"alias"`
	Branch string         `json:"branch"`
	Path   string         `json:"path"`
	Port   int            `json:"port,omitempty"`
	Ports  map[string]int `json:"ports,omitempty"`
	// MissingPorts names ports in the config's "ports" key that state does
	// not assign to this worktree.
	MissingPorts      []string          `json:"missingPorts,omitempty"`
	Protected         bool              `json:"protected,omitempty"`
	Detached          bool              `json:"detached,omitempty"`
	Note              string            `json:"note,omitempty"`
	WorktreeStatus    string            `json:"worktreeStatus"`
	ConfigStatus      string            `json:"configStatus"`
	SymlinkStatus     string            `json:"symlinkStatus"`
	SymlinkMismatches []symlinkMismatch `json:"symlinkMismatches,omitempty"`
	PortStatus        string            `json:"portStatus"`
	Freshness         string            `json:"freshness"`
	// Upstream is "none", "gone", "in sync", an ahead/behind summary,
	// "detached", or "unknown". It reflects the last fetch.
	Upstream string `json:"upstream"`
}

type statusJSONResult struct {
	Base      string           `json:"base"`
	Summary   statusSummary    `json:"summary"`
	Worktrees []statusRow      `json:"worktrees"`
	Orphans   []orphanWorktree `json:"orphans"`
	// ParallelEdits is omitted when no file is changed in more than one worktree.
	ParallelEdits []parallelEdit `json:"parallelEdits,omitempty"`
	// overlapSkipped lists parallel-edit checks that could not run. Only
	// --check-overlap reports them.
	overlapSkipped []string
}

func runStatus(cmd *cobra.Command, args []string) error {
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

	selected := ""
	if len(args) == 1 {
		wt, err := resolveWorktree(root, args[0])
		if err != nil {
			return err
		}
		if wt == nil || !wt.InState {
			return fmt.Errorf("no managed worktree matching %q", args[0])
		}
		if _, ok := s.Get(wt.Alias); !ok {
			return fmt.Errorf("worktree state changed; retry status")
		}
		selected = wt.Alias
	}
	result, err := buildStatus(root, cfg, s, selected)
	if err != nil {
		return err
	}

	if statusCheckOverlap {
		if !statusJSON {
			printParallelEdits(result.ParallelEdits)
		}
	} else if !statusJSON {
		printStatus(result)
	}
	if statusJSON {
		if err := printJSON(result); err != nil {
			return err
		}
	}
	if statusCheckOverlap && len(result.ParallelEdits) > 0 {
		return errors.New("parallel edits found")
	}
	if statusCheckOverlap && len(result.overlapSkipped) > 0 {
		return overlapSkippedError(result.overlapSkipped)
	}
	return nil
}

func buildStatus(root string, cfg config.Config, s state.State, selected string) (statusJSONResult, error) {
	symlinks, err := config.ExpandSymlink(root, cfg)
	if err != nil {
		return statusJSONResult{}, err
	}
	symlinkPaths := inspectionPaths(symlinks)
	prefix := ""
	if len(symlinkPaths) > 0 {
		if prefix, err = git.PathPrefix(root); err != nil {
			return statusJSONResult{}, err
		}
	}
	base := resolvedBaseBranch(cfg)
	orphans, err := findOrphans(s)
	if err != nil {
		return statusJSONResult{}, err
	}
	currentHash, err := config.SetupHash(cfg)
	if err != nil {
		return statusJSONResult{}, err
	}

	portCounts := make(map[int]int)
	for _, entry := range s.Worktrees {
		for _, p := range entry.AssignedPorts() {
			portCounts[p]++
		}
	}

	aliases := make([]string, 0, len(s.Worktrees))
	for alias := range s.Worktrees {
		if selected == "" || alias == selected {
			aliases = append(aliases, alias)
		}
	}
	sort.Strings(aliases)

	result := statusJSONResult{
		Base:      base,
		Summary:   statusSummary{Total: len(aliases), Orphans: len(orphans)},
		Worktrees: []statusRow{},
		Orphans:   orphans,
	}

	for _, alias := range aliases {
		entry := s.Worktrees[alias]
		row := statusRow{
			Alias:          alias,
			Branch:         entry.Branch,
			Path:           entry.Path,
			Port:           entry.Port,
			Ports:          entry.Ports,
			MissingPorts:   missingPorts(cfg, entry),
			Protected:      entry.Protected,
			Detached:       entry.Detached,
			Note:           entry.Note,
			WorktreeStatus: worktreeStatus(entry.Path),
			ConfigStatus:   configStatus(entry.ConfigHash, currentHash),
			SymlinkStatus:  "detached",
			PortStatus:     portStatus(entry, portCounts),
			Freshness:      freshnessStatus(entry.Branch, base),
			Upstream:       upstreamStatus(entry.Branch),
		}
		if !entry.Detached {
			row.SymlinkStatus, row.SymlinkMismatches = symlinkStatus(root, filepath.Join(entry.Path, prefix), symlinkPaths)
		}
		if isDirtyStatus(row.WorktreeStatus) {
			result.Summary.Dirty++
		}
		if row.WorktreeStatus == "stale" {
			result.Summary.Stale++
		}
		if row.ConfigStatus == "drift" || row.ConfigStatus == "unknown" {
			result.Summary.ConfigDrift++
		}
		if row.SymlinkStatus != "ok" && row.SymlinkStatus != "none" && row.SymlinkStatus != "unknown" && row.SymlinkStatus != "detached" {
			result.Summary.SymlinkIssues++
		}
		if strings.HasPrefix(row.PortStatus, "collision") {
			result.Summary.PortCollisions++
		}
		if row.Upstream == "gone" {
			result.Summary.UpstreamGone++
		}
		result.Worktrees = append(result.Worktrees, row)
	}
	result.ParallelEdits, result.overlapSkipped, err = findParallelEdits(root, cfg, s, selected)
	if err != nil {
		return statusJSONResult{}, err
	}

	return result, nil
}

func isDirtyStatus(status string) bool {
	return status != "clean" && status != "stale" && status != "unknown"
}

func worktreeStatus(path string) string {
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return "stale"
	}
	status, err := git.Status(path)
	if err != nil {
		return "unknown"
	}
	return status
}

func configStatus(storedHash, currentHash string) string {
	if storedHash == "" {
		return "unknown"
	}
	if storedHash != currentHash {
		return "drift"
	}
	return "ok"
}

func symlinkStatus(root, path string, symlinks []string) (string, []symlinkMismatch) {
	if len(symlinks) == 0 {
		return "none", nil
	}
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return "unknown", nil
	}

	var missing, local, broken int
	var mismatches []symlinkMismatch
	for _, name := range symlinks {
		link := filepath.Join(path, name)
		info, err := os.Lstat(link)
		if errors.Is(err, os.ErrNotExist) {
			missing++
			continue
		}
		if err != nil {
			broken++
			continue
		}
		if info.Mode()&os.ModeSymlink == 0 {
			local++
			continue
		}
		target, err := os.Readlink(link)
		if err != nil {
			broken++
			continue
		}
		target, actual, err := statSymlink(link, target)
		if err != nil {
			broken++
			continue
		}
		if mismatch := checkSymlinkDestination(root, name, target, actual); mismatch != nil {
			mismatches = append(mismatches, *mismatch)
		}
	}

	var parts []string
	if broken > 0 {
		parts = append(parts, fmt.Sprintf("%d broken", broken))
	}
	if missing > 0 {
		parts = append(parts, fmt.Sprintf("%d missing", missing))
	}
	if local > 0 {
		parts = append(parts, fmt.Sprintf("%d local", local))
	}
	if len(mismatches) > 0 {
		parts = append(parts, fmt.Sprintf("%d misdirected", len(mismatches)))
	}
	if len(parts) > 0 {
		return strings.Join(parts, ", "), mismatches
	}
	return "ok", nil
}

// statSymlink follows link as the OS does and returns the path to report. dest
// is the text of the link. filepath.Join drops ".." before the OS can follow an
// intermediate symlink, so the joined path can name a different file.
func statSymlink(link, dest string) (string, os.FileInfo, error) {
	target := dest
	if !filepath.IsAbs(target) {
		target = filepath.Join(filepath.Dir(link), target)
	}
	joined, joinedErr := os.Stat(target)
	actual, err := os.Stat(link)
	if err != nil {
		if joinedErr == nil {
			target = dest
		}
		return target, nil, err
	}
	throughLink := strings.HasPrefix(target+string(filepath.Separator), filepath.Clean(link)+string(filepath.Separator))
	if throughLink || joinedErr != nil || !os.SameFile(actual, joined) {
		target, err = filepath.EvalSymlinks(link)
		if err != nil {
			return dest, nil, err
		}
	}
	return target, actual, nil
}

// checkSymlinkDestination returns nil if actual and <root>/<name> are the same
// file. An unreadable <root>/<name> counts as a mismatch.
func checkSymlinkDestination(root, name, target string, actual os.FileInfo) *symlinkMismatch {
	expected := filepath.Join(root, name)
	want, err := os.Stat(expected)
	if err == nil && os.SameFile(actual, want) {
		return nil
	}
	return &symlinkMismatch{Name: name, Actual: target, Expected: expected}
}

// portStatus reports the first port of entry that another entry also holds,
// checking the primary port and then the named ports, or else the primary port.
func portStatus(entry state.WorktreeEntry, counts map[int]int) string {
	if entry.Port == 0 {
		return "missing"
	}
	for _, p := range entry.AssignedPorts() {
		if counts[p] > 1 {
			return fmt.Sprintf("collision on %d", p)
		}
	}
	return fmt.Sprintf("%d", entry.Port)
}

func missingPorts(cfg config.Config, entry state.WorktreeEntry) []string {
	var missing []string
	for _, name := range cfg.PortNames() {
		if _, ok := entry.Ports[name]; !ok {
			missing = append(missing, name)
		}
	}
	return missing
}

func freshnessStatus(branch, base string) string {
	if base == "" {
		return "unknown"
	}
	if branch == base {
		return "base"
	}
	if strings.HasPrefix(branch, "(") {
		return "detached"
	}
	ahead, behind, err := git.AheadBehind(branch, base)
	if err != nil {
		return "unknown"
	}
	switch {
	case ahead == 0 && behind == 0:
		return "up to date"
	case ahead == 0:
		return fmt.Sprintf("behind %d, no unique commits", behind)
	case behind == 0:
		return fmt.Sprintf("ahead %d", ahead)
	default:
		return fmt.Sprintf("ahead %d, behind %d", ahead, behind)
	}
}

func upstreamStatus(branch string) string {
	if strings.HasPrefix(branch, "(") {
		return "detached"
	}
	status, err := git.UpstreamStatus(branch)
	if err != nil {
		return "unknown"
	}
	return status
}

func printStatus(result statusJSONResult) {
	if result.Summary.Total == 0 {
		fmt.Println("No managed worktrees.")
		if result.Summary.Orphans > 0 {
			fmt.Printf("%d orphan worktree(s) found — run 'grove adopt' or 'grove doctor --fix'.\n", result.Summary.Orphans)
		}
		return
	}

	fmt.Printf("Base: %s\n", fallback(result.Base, "unknown"))
	fmt.Printf("Managed: %d  Dirty: %d  Stale: %d  Config drift: %d  Symlink issues: %d  Port collisions: %d  Upstream gone: %d  Orphans: %d\n\n",
		result.Summary.Total,
		result.Summary.Dirty,
		result.Summary.Stale,
		result.Summary.ConfigDrift,
		result.Summary.SymlinkIssues,
		result.Summary.PortCollisions,
		result.Summary.UpstreamGone,
		result.Summary.Orphans,
	)
	fmt.Println(renderStatusTable(result.Worktrees))
	var details []string
	for _, row := range result.Worktrees {
		for _, mismatch := range row.SymlinkMismatches {
			details = append(details, fmt.Sprintf("  %s: %s → %s (expected %s)", row.Alias, mismatch.Name, mismatch.Actual, mismatch.Expected))
		}
	}
	if len(details) > 0 {
		fmt.Println("Misdirected symlinks:")
		fmt.Println(strings.Join(details, "\n"))
	}
	var gone []string
	for _, row := range result.Worktrees {
		if row.Upstream == "gone" {
			gone = append(gone, row.Alias)
		}
	}
	if len(gone) > 0 {
		fmt.Printf("Upstream gone: %s — the remote branch was deleted at the last fetch. Check 'grove prune --dry-run' for merged branches, or 'grove prune --stale --dry-run' for branches deleted without a merge.\n", strings.Join(gone, ", "))
	}
	var unassigned []string
	for _, row := range result.Worktrees {
		if len(row.MissingPorts) > 0 {
			unassigned = append(unassigned, fmt.Sprintf("%s (%s)", row.Alias, strings.Join(row.MissingPorts, ", ")))
		}
	}
	if len(unassigned) > 0 {
		fmt.Printf("Unassigned ports: %s — the config added these ports after the worktree was created. Recreate the worktree to get them.\n", strings.Join(unassigned, "; "))
	}
	printParallelEdits(result.ParallelEdits)
}

func printParallelEdits(edits []parallelEdit) {
	if len(edits) == 0 {
		return
	}
	fmt.Println("Parallel edits:")
	for _, edit := range edits {
		fmt.Println("  " + parallelEditMessage(edit))
	}
}

func renderStatusTable(rows []statusRow) string {
	header := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("241"))
	nameStyle := lipgloss.NewStyle().Bold(true)
	dim := lipgloss.NewStyle().Foreground(lipgloss.Color("241"))

	cols := []string{"ALIAS", "BRANCH", "WORKTREE", "CONFIG", "SYMLINKS", "PORT", "FRESHNESS", "UPSTREAM", "NOTE"}
	widths := make([]int, len(cols))
	for i, col := range cols {
		widths[i] = len(col)
	}
	for _, r := range rows {
		values := statusValues(r)
		for i, v := range values {
			if lipgloss.Width(v) > widths[i] {
				widths[i] = lipgloss.Width(v)
			}
		}
	}
	pad := func(s string, w int) string {
		return s + strings.Repeat(" ", w-lipgloss.Width(s)+2)
	}

	var sb strings.Builder
	for i, col := range cols {
		sb.WriteString(header.Render(pad(col, widths[i])))
	}
	sb.WriteByte('\n')
	for _, r := range rows {
		values := statusValues(r)
		values[0] = nameStyle.Render(pad(values[0], widths[0]))
		for i, v := range values {
			if i == 0 {
				sb.WriteString(v)
				continue
			}
			rendered := pad(v, widths[i])
			if v == "ok" || v == "clean" || v == "none" {
				rendered = dim.Render(rendered)
			}
			sb.WriteString(rendered)
		}
		sb.WriteByte('\n')
	}
	return sb.String()
}

func statusValues(r statusRow) []string {
	alias := r.Alias
	if r.Protected {
		alias += " (protected)"
	}
	if r.Detached {
		alias += " (detached)"
	}
	return []string{
		alias,
		r.Branch,
		r.WorktreeStatus,
		r.ConfigStatus,
		r.SymlinkStatus,
		r.PortStatus,
		r.Freshness,
		r.Upstream,
		displayNote(r.Note),
	}
}

func fallback(s, value string) string {
	if s == "" {
		return value
	}
	return s
}
