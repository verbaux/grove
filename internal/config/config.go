package config

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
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

// HookCommands is a list of shell commands run by lifecycle hooks.
// JSON accepts either a single string or an array.
type HookCommands []string

func (h *HookCommands) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		if s == "" {
			*h = nil
		} else {
			*h = HookCommands{s}
		}
		return nil
	}
	var arr []string
	if err := json.Unmarshal(data, &arr); err != nil {
		return errors.New("hook command must be a string or array of strings")
	}
	*h = HookCommands(arr)
	return nil
}

func (h HookCommands) MarshalJSON() ([]byte, error) {
	if len(h) == 0 {
		return []byte(`""`), nil
	}
	if len(h) == 1 {
		return json.Marshal(h[0])
	}
	return json.Marshal([]string(h))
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
	ComposeProject      bool         `json:"composeProject,omitempty"`
	Editor              string       `json:"editor,omitempty"`
	BaseBranch          string       `json:"baseBranch,omitempty"`
	// MaxWorktrees caps the managed worktrees that create and review make.
	// Zero means no limit.
	MaxWorktrees int `json:"maxWorktrees,omitempty"`
	// Hooks run before and after create, review, and remove. They run in
	// addition to the afterCreate, beforeRemove, and similar keys above.
	Hooks *Hooks `json:"hooks,omitempty"`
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
	WorktreeDir          string   `json:"worktreeDir"`
	Prefix               string   `json:"prefix"`
	Symlink              []string `json:"symlink"`
	CopyDirs             []string `json:"copyDirs"`
	SkipCopyDirsOnDetach bool     `json:"skipCopyDirsOnDetach,omitempty"`
	AfterCreate          []string `json:"afterCreate"`
	AfterDetachedCreate  []string `json:"afterDetachedCreate"`
	BeforeRemove         []string `json:"beforeRemove"`
	AfterRemove          []string `json:"afterRemove"`
	PortMin              int      `json:"portMin"`
	PortEnv              []string `json:"portEnv,omitempty"`
	ComposeProject       bool     `json:"composeProject,omitempty"`
	PortMax              int      `json:"portMax"`
	Hooks                *Hooks   `json:"hooks,omitempty"`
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
		AfterCreate:          copyStringSlice([]string(c.AfterCreate)),
		AfterDetachedCreate:  copyStringSlice([]string(c.AfterDetachedCreate)),
		BeforeRemove:         copyStringSlice([]string(c.BeforeRemove)),
		AfterRemove:          copyStringSlice([]string(c.AfterRemove)),
		PortEnv:              copyStringSlice(c.PortEnv),
		ComposeProject:       c.ComposeProject,
		PortMin:              minPort,
		PortMax:              maxPort,
		Hooks:                normalizedHooks(c.Hooks),
	}
	data, err := json.Marshal(fp)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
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

	return cfg, nil
}

// FindRoot walks up from dir until it finds a directory containing .groverc.json.
// Like how git finds .git — you can run grove commands from any subdirectory.
func FindRoot(dir string) (string, error) {
	current := dir
	for {
		if _, err := os.Stat(filepath.Join(current, FileName)); err == nil {
			return current, nil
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

func findRootViaGit(dir string) (string, error) {
	cmd := exec.Command("git", "rev-parse", "--git-common-dir")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}

	gitDir := strings.TrimSpace(string(out))
	if !filepath.IsAbs(gitDir) {
		gitDir = filepath.Join(dir, gitDir)
	}
	root := filepath.Dir(gitDir)

	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}

	if _, err := os.Stat(filepath.Join(root, FileName)); err != nil {
		return "", err
	}
	return root, nil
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
