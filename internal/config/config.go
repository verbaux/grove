package config

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
)

const FileName = ".groverc.json"

const schemaURLFmt = "https://raw.githubusercontent.com/verbaux/grove/%s/groverc.schema.json"

var releaseTag = regexp.MustCompile(`^v\d+\.\d+\.\d+$`)

// SchemaURL returns the JSON schema location for .groverc.json, written by
// grove init as the "$schema" field so editors offer validation and
// autocomplete. Release builds (vX.Y.Z) pin to that tag so the schema matches
// the binary; dev builds fall back to main.
func SchemaURL(version string) string {
	ref := "main"
	if releaseTag.MatchString(version) {
		ref = version
	}
	return fmt.Sprintf(schemaURLFmt, ref)
}

// PortRange defines the allowed port allocation range.
type PortRange struct {
	Min int `json:"min"`
	Max int `json:"max"`
}

// HookCommand is one shell command of a hook. JSON accepts a string or an
// object with "run" and an optional "dir".
type HookCommand struct {
	Run string `json:"run"`
	// Dir is where the command runs, relative to the directory the hook
	// uses when Dir is empty.
	Dir string `json:"dir,omitempty"`
}

// String returns Run, followed by Dir when it is set.
func (c HookCommand) String() string {
	if c.Dir == "" {
		return c.Run
	}
	return c.Run + " (in " + c.Dir + ")"
}

func (c *HookCommand) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		*c = HookCommand{Run: s}
		return nil
	}
	type plain HookCommand
	var p plain
	if err := decodeStrict(data, &p); err != nil {
		return errors.New(`hook command must be a string or an object with "run" and optional "dir"`)
	}
	if p.Run == "" {
		return errors.New(`hook command object needs a non-empty "run"`)
	}
	*c = HookCommand(p)
	return nil
}

// MarshalJSON writes a command without Dir as a plain string, so configs
// and setup hashes stay as they were before Dir existed.
func (c HookCommand) MarshalJSON() ([]byte, error) {
	if c.Dir == "" {
		return json.Marshal(c.Run)
	}
	type plain HookCommand
	return json.Marshal(plain(c))
}

// HookCommands is a list of shell commands run by lifecycle hooks.
// JSON accepts a single command or an array of them.
type HookCommands []HookCommand

// Commands returns hook commands that run in the hook's default directory.
func Commands(runs ...string) HookCommands {
	out := make(HookCommands, len(runs))
	for i, r := range runs {
		out[i] = HookCommand{Run: r}
	}
	return out
}

// Strings returns each command as String formats it.
func (h HookCommands) Strings() []string {
	out := make([]string, 0, len(h))
	for _, c := range h {
		out = append(out, c.String())
	}
	return out
}

func (h *HookCommands) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err == nil && s == "" {
		*h = nil
		return nil
	}
	if trimmed := bytes.TrimSpace(data); len(trimmed) > 0 && trimmed[0] == '[' {
		var arr []HookCommand
		if err := json.Unmarshal(data, &arr); err != nil {
			return err
		}
		for _, c := range arr {
			if c.Run == "" {
				return errors.New("hook command array must not contain an empty command")
			}
		}
		*h = HookCommands(arr)
		return nil
	}
	var one HookCommand
	if err := json.Unmarshal(data, &one); err != nil {
		return err
	}
	*h = HookCommands{one}
	return nil
}

func (h HookCommands) MarshalJSON() ([]byte, error) {
	if len(h) == 0 {
		return []byte(`""`), nil
	}
	if len(h) == 1 {
		return json.Marshal(h[0])
	}
	return json.Marshal([]HookCommand(h))
}

// validateHookDirs rejects a Dir that is absolute or contains "..". The
// check is lexical: a symlink in Dir is followed when the command runs.
func (c Config) validateHookDirs() error {
	lists := map[string]HookCommands{
		"afterCreate":         c.AfterCreate,
		"afterDetachedCreate": c.AfterDetachedCreate,
		"beforeRemove":        c.BeforeRemove,
		"afterRemove":         c.AfterRemove,
	}
	for _, phase := range []string{HookBefore, HookAfter} {
		for _, event := range []string{EventCreate, EventReview, EventRemove} {
			lists["hooks."+phase+"."+event] = c.HooksFor(phase, event)
		}
	}
	for _, key := range slices.Sorted(maps.Keys(lists)) {
		for _, cmd := range lists[key] {
			if cmd.Dir != "" && !filepath.IsLocal(cmd.Dir) {
				return fmt.Errorf(".groverc.json: %s: dir %q must be a relative path without \"..\"", key, cmd.Dir)
			}
		}
	}
	return nil
}

// Config maps directly to .groverc.json.
type Config struct {
	Schema              string       `json:"$schema,omitempty"`
	WorktreeDir         string       `json:"worktreeDir"`
	Prefix              string       `json:"prefix"`
	Symlink             []string     `json:"symlink"`
	CopyDirs            []string     `json:"copyDirs,omitempty"`
	CopyDirsOnDetach    *bool        `json:"copyDirsOnDetach,omitempty"`
	AfterCreate         HookCommands `json:"afterCreate"`
	AfterDetachedCreate HookCommands `json:"afterDetachedCreate,omitempty"`
	BeforeRemove        HookCommands `json:"beforeRemove,omitempty"`
	AfterRemove         HookCommands `json:"afterRemove,omitempty"`
	PortRange           *PortRange   `json:"portRange,omitempty"`
	PortEnv             []string     `json:"portEnv,omitempty"`
	// Ports names extra ports that each worktree gets from portRange. Each
	// value lists the variables that Grove sets to that port in copied
	// .env* files, as portEnv does for the primary port.
	Ports          map[string][]string `json:"ports,omitempty"`
	ComposeProject bool                `json:"composeProject,omitempty"`
	Editor         string              `json:"editor,omitempty"`
	BaseBranch     string              `json:"baseBranch,omitempty"`
	// MaxWorktrees caps the managed worktrees that create and review make.
	// Zero means no limit.
	MaxWorktrees int `json:"maxWorktrees,omitempty"`
	// Hooks run before and after create, review, and remove. They run in
	// addition to the afterCreate, beforeRemove, and similar keys above.
	Hooks *Hooks `json:"hooks,omitempty"`
	// EnvInclude and EnvExclude adjust the .env* walk. validateEnvPatterns
	// describes the pattern syntax.
	EnvInclude []string `json:"envInclude,omitempty"`
	EnvExclude []string `json:"envExclude,omitempty"`
}

// PathExpansionWarningReason describes why a configured path was skipped.
type PathExpansionWarningReason string

const (
	PathPatternUnmatched  PathExpansionWarningReason = "pattern matched no directories"
	PathMatchNotDirectory PathExpansionWarningReason = "match is not a directory"
	PathMatchMissing      PathExpansionWarningReason = "match disappeared during expansion"
	PathMatchIsRoot       PathExpansionWarningReason = "match resolves to the project root"
)

// PathExpansionWarning describes a non-fatal path expansion problem.
type PathExpansionWarning struct {
	Pattern string
	Path    string
	Reason  PathExpansionWarningReason
}

// PathExpansion contains sorted, deduplicated paths and non-fatal warnings.
type PathExpansion struct {
	Paths    []string
	Warnings []PathExpansionWarning
}

// ExpandSymlink expands configured symlink patterns relative to root without
// modifying the raw patterns stored in Config.
func ExpandSymlink(root string, cfg Config) (PathExpansion, error) {
	return expandPaths(root, cfg.Symlink)
}

// ExpandCopyDirs expands configured copyDirs patterns relative to root without
// modifying the raw patterns stored in Config.
func ExpandCopyDirs(root string, cfg Config) (PathExpansion, error) {
	return expandPaths(root, cfg.CopyDirs)
}

// HasGlobMeta reports whether pattern contains an unescaped glob metacharacter.
func HasGlobMeta(pattern string) bool {
	escaped := false
	for _, r := range pattern {
		if escaped {
			escaped = false
			continue
		}
		if r == '\\' {
			escaped = true
			continue
		}
		if r == '*' || r == '?' || r == '[' {
			return true
		}
	}
	return false
}

func expandPaths(root string, patterns []string) (PathExpansion, error) {
	result := PathExpansion{}
	seen := make(map[string]bool)
	for _, pattern := range patterns {
		if pattern == "" {
			continue
		}
		matches, err := fs.Glob(os.DirFS(root), pattern)
		if err != nil {
			return PathExpansion{}, fmt.Errorf("invalid glob pattern %q: %w", pattern, err)
		}
		if len(matches) == 0 {
			result.Warnings = append(result.Warnings, PathExpansionWarning{
				Pattern: pattern,
				Reason:  PathPatternUnmatched,
			})
			continue
		}
		patternHasMeta := HasGlobMeta(pattern)
		for _, match := range matches {
			if match == "." {
				result.Warnings = append(result.Warnings, PathExpansionWarning{
					Pattern: pattern,
					Path:    match,
					Reason:  PathMatchIsRoot,
				})
				continue
			}
			rel := filepath.FromSlash(match)
			info, err := os.Stat(filepath.Join(root, rel))
			if errors.Is(err, os.ErrNotExist) {
				result.Warnings = append(result.Warnings, PathExpansionWarning{
					Pattern: pattern,
					Path:    rel,
					Reason:  PathMatchMissing,
				})
				continue
			}
			if err != nil {
				return PathExpansion{}, err
			}
			if !info.IsDir() && patternHasMeta {
				result.Warnings = append(result.Warnings, PathExpansionWarning{
					Pattern: pattern,
					Path:    rel,
					Reason:  PathMatchNotDirectory,
				})
				continue
			}
			if !seen[rel] {
				seen[rel] = true
				result.Paths = append(result.Paths, rel)
			}
		}
	}
	sort.Strings(result.Paths)
	return result, nil
}

type setupFingerprint struct {
	WorktreeDir          string        `json:"worktreeDir"`
	Prefix               string        `json:"prefix"`
	Symlink              []string      `json:"symlink"`
	CopyDirs             []string      `json:"copyDirs"`
	SkipCopyDirsOnDetach bool          `json:"skipCopyDirsOnDetach,omitempty"`
	AfterCreate          []HookCommand `json:"afterCreate"`
	AfterDetachedCreate  []HookCommand `json:"afterDetachedCreate"`
	BeforeRemove         []HookCommand `json:"beforeRemove"`
	AfterRemove          []HookCommand `json:"afterRemove"`
	PortMin              int           `json:"portMin"`
	PortEnv              []string      `json:"portEnv,omitempty"`
	ComposeProject       bool          `json:"composeProject,omitempty"`
	PortMax              int           `json:"portMax"`
	// Ports is omitted when empty so configs without extra ports keep their hash.
	Ports map[string][]string `json:"ports,omitempty"`
	Hooks *Hooks              `json:"hooks,omitempty"`
	// EnvInclude and EnvExclude are omitted when empty, so configs without
	// them keep their hash.
	EnvInclude []string `json:"envInclude,omitempty"`
	EnvExclude []string `json:"envExclude,omitempty"`
}

// DefaultPortMin, DefaultPortMax — fallback range when cfg.PortRange is nil.
const (
	DefaultPortMin = 3001
	DefaultPortMax = 3999
)

// MaxPort is the highest valid TCP port.
const MaxPort = 65535

// Valid reports whether the range is non-empty and within TCP port numbers.
func (r PortRange) Valid() bool {
	return r.Min > 0 && r.Max >= r.Min && r.Max <= MaxPort
}

// ResolvedPortRange returns the configured range, or defaults when it is
// missing or invalid.
func (c Config) ResolvedPortRange() (int, int) {
	if c.PortRange != nil && c.PortRange.Valid() {
		return c.PortRange.Min, c.PortRange.Max
	}
	return DefaultPortMin, DefaultPortMax
}

// ShouldCopyDirs reports whether copyDirs apply to the requested setup mode.
func (c Config) ShouldCopyDirs(detach bool) bool {
	return !detach || c.CopyDirsOnDetach == nil || *c.CopyDirsOnDetach
}

// SetupHash returns a stable hash of the config fields that affect worktree
// setup. Non-setup metadata like $schema and editor is intentionally ignored.
func SetupHash(c Config) (string, error) {
	minPort, maxPort := c.ResolvedPortRange()
	fp := setupFingerprint{
		WorktreeDir:          c.WorktreeDir,
		Prefix:               c.Prefix,
		Symlink:              copyStringSlice(c.Symlink),
		CopyDirs:             copyStringSlice(c.CopyDirs),
		SkipCopyDirsOnDetach: !c.ShouldCopyDirs(true),
		AfterCreate:          copyHookCommands(c.AfterCreate),
		AfterDetachedCreate:  copyHookCommands(c.AfterDetachedCreate),
		BeforeRemove:         copyHookCommands(c.BeforeRemove),
		AfterRemove:          copyHookCommands(c.AfterRemove),
		PortEnv:              copyStringSlice(c.PortEnv),
		ComposeProject:       c.ComposeProject,
		PortMin:              minPort,
		PortMax:              maxPort,
		Ports:                normalizedPorts(c.Ports),
		Hooks:                normalizedHooks(c.Hooks),
		EnvInclude:           c.EnvInclude,
		EnvExclude:           c.EnvExclude,
	}
	data, err := json.Marshal(fp)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

// copyHookCommands returns an empty, non-nil slice for no commands, so the
// hash input matches the one from before HookCommand existed.
func copyHookCommands(in HookCommands) []HookCommand {
	return append([]HookCommand{}, in...)
}

// normalizedPorts returns nil for no ports and replaces null variable lists
// with empty ones, so equivalent configs hash the same.
func normalizedPorts(in map[string][]string) map[string][]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string][]string, len(in))
	for name, vars := range in {
		out[name] = copyStringSlice(vars)
	}
	return out
}

func copyStringSlice(in []string) []string {
	if len(in) == 0 {
		return []string{}
	}
	out := make([]string, len(in))
	copy(out, in)
	return out
}

// Default returns a config with sensible defaults.
// Prefix is empty here — grove init will set it to the current folder name.
func Default() Config {
	return Config{
		WorktreeDir: "../",
		Prefix:      "",
		Symlink:     []string{},
	}
}

// Load reads .groverc.json from dir.
func Load(dir string) (Config, error) {
	path := filepath.Join(dir, FileName)

	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Config{}, errors.New("no .groverc.json found — run 'grove init' first")
		}
		return Config{}, err
	}

	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Config{}, errors.New(".groverc.json is not valid JSON: " + err.Error())
	}
	// Reject instead of treating a negative cap as "no limit": the setting exists to stop runaway creation.
	if cfg.MaxWorktrees < 0 {
		return Config{}, fmt.Errorf(".groverc.json: maxWorktrees must be 0 or greater, got %d", cfg.MaxWorktrees)
	}
	if err := cfg.validateHookDirs(); err != nil {
		return Config{}, err
	}
	if err := cfg.validatePorts(); err != nil {
		return Config{}, err
	}
	if err := cfg.validateEnvPatterns(); err != nil {
		return Config{}, err
	}

	return cfg, nil
}

// FindRoot walks up from dir until it finds a directory containing .groverc.json.
// Like how git finds .git — you can run grove commands from any subdirectory.
func FindRoot(dir string) (string, error) {
	current := dir
	for {
		if _, err := os.Stat(filepath.Join(current, FileName)); err == nil {
			return mainCheckoutRoot(current), nil
		}

		parent := filepath.Dir(current)
		if parent == current {
			break
		}
		current = parent
	}

	// Fallback: if we're inside a git worktree, the main repo root
	// may be a sibling directory rather than a parent. Ask git for
	// the common .git dir and check if its parent has .groverc.json.
	if root, err := findRootViaGit(dir); err == nil {
		return root, nil
	}

	return "", errors.New("no .groverc.json found — run 'grove init' first")
}

// findRootViaGit looks for .groverc.json in the main checkout, from the
// directory that matches dir up to the main checkout's top.
func findRootViaGit(dir string) (string, error) {
	loc, err := locateInGit(dir)
	if err != nil {
		return "", err
	}
	if loc.mainTop == "" {
		return "", errors.New("repository has no main checkout")
	}
	for rel := loc.prefix; ; rel = filepath.Dir(rel) {
		candidate := filepath.Join(loc.mainTop, rel)
		if _, err := os.Stat(filepath.Join(candidate, FileName)); err == nil {
			return filepath.EvalSymlinks(candidate)
		}
		if rel == "." {
			return "", os.ErrNotExist
		}
	}
}

// mainCheckoutRoot maps dir, a directory that holds .groverc.json, to the same
// directory in the main checkout when dir is in a linked worktree and the main
// checkout has .groverc.json there too. A tracked .groverc.json exists in every
// worktree, but Grove state is kept only next to the main checkout's copy.
// Otherwise it returns dir.
func mainCheckoutRoot(dir string) string {
	loc, err := locateInGit(dir)
	if err != nil || !loc.linked || loc.mainTop == "" {
		return dir
	}
	candidate := filepath.Join(loc.mainTop, loc.prefix)
	if _, err := os.Stat(filepath.Join(candidate, FileName)); err != nil {
		return dir
	}
	if resolved, err := filepath.EvalSymlinks(candidate); err == nil {
		return resolved
	}
	return candidate
}

// gitLocation describes where a directory sits in a git repository.
type gitLocation struct {
	// mainTop is the top of the main checkout, or "" for a bare repository.
	mainTop string
	// prefix is the directory's path relative to the top of its worktree, or
	// "." at the top.
	prefix string
	// linked is true in a linked worktree.
	linked bool
}

func locateInGit(dir string) (gitLocation, error) {
	cmd := exec.Command("git", "rev-parse", "--git-dir", "--git-common-dir", "--show-prefix")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return gitLocation{}, err
	}
	lines := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	if len(lines) != 3 {
		return gitLocation{}, fmt.Errorf("unexpected git rev-parse output %q", out)
	}
	abs := func(p string) string {
		if !filepath.IsAbs(p) {
			p = filepath.Join(dir, p)
		}
		if resolved, err := filepath.EvalSymlinks(p); err == nil {
			return resolved
		}
		return filepath.Clean(p)
	}
	gitDir, commonDir := abs(lines[0]), abs(lines[1])
	loc := gitLocation{
		prefix: filepath.Clean(filepath.FromSlash(lines[2])),
		linked: gitDir != commonDir,
	}
	// A non-bare repository keeps its common directory at <main checkout>/.git.
	if filepath.Base(commonDir) == ".git" {
		loc.mainTop = filepath.Dir(commonDir)
	}
	return loc, nil
}

// Save writes config to .groverc.json in dir.
// 0644 = owner can read/write, everyone else can read.
func Save(dir string, cfg Config) error {
	path := filepath.Join(dir, FileName)

	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}

	data = append(data, '\n')

	return os.WriteFile(path, data, 0644)
}
