package cmd

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/verbaux/grove/internal/config"
	"github.com/verbaux/grove/internal/ports"
	"github.com/verbaux/grove/internal/state"
)

var whyJSON bool

func init() {
	rootCmd.AddCommand(whyCmd)
	whyCmd.Flags().BoolVar(&whyJSON, "json", false, "Output the explanation as JSON")
}

var whyCmd = &cobra.Command{
	Use:               "why <name-or-number>",
	Args:              cobra.ExactArgs(1),
	ValidArgsFunction: completeAliases,
	Short:             "Explain how a worktree's path, port, and setup were derived",
	Long: `Explain how Grove derived the path, port, environment variables, symlinks,
copied directories, and hooks of one managed worktree.

The explanation combines the worktree's entry in .grove/state.json with the
current .groverc.json. The command is read-only: it changes no files or state
and runs no hooks. It accepts an alias, branch, path, or list index.`,
	RunE: runWhy,
}

type whyPort struct {
	Value int `json:"value,omitempty"`
	Min   int `json:"rangeMin"`
	Max   int `json:"rangeMax"`
	// Hash is the port the alias hashes to in the current range.
	Hash int `json:"hashPort"`
	// Source is "hash", "probed", "outside-range", or "unassigned".
	Source  string   `json:"source"`
	PortEnv []string `json:"portEnv,omitempty"`
}

type whyHooks struct {
	AfterDetachedCreate []string `json:"afterDetachedCreate,omitempty"`
	AfterCreate         []string `json:"afterCreate"`
	BeforeRemove        []string `json:"beforeRemove"`
	AfterRemove         []string `json:"afterRemove"`
}

type whyResult struct {
	Alias        string    `json:"alias"`
	Branch       string    `json:"branch"`
	Path         string    `json:"path"`
	StandardPath string    `json:"standardPath"`
	PathSource   string    `json:"pathSource"`
	Created      time.Time `json:"created"`
	Protected    bool      `json:"protected,omitempty"`
	Detached     bool      `json:"detached,omitempty"`
	Note         string    `json:"note,omitempty"`
	PR           int       `json:"pr,omitempty"`
	Port         whyPort   `json:"port"`
	Env          []string  `json:"env"`
	Symlinks     []string  `json:"symlinks"`
	CopyDirs     []string  `json:"copyDirs"`
	Hooks        whyHooks  `json:"hooks"`
	// EventHooks maps "<phase>.<event>", such as "before.create", to the
	// commands the hooks block configures. It is omitted when none are set.
	EventHooks   map[string][]string `json:"eventHooks,omitempty"`
	ConfigStatus string              `json:"configStatus"`
}

func runWhy(cmd *cobra.Command, args []string) error {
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
	resolved, err := resolveWorktree(root, args[0])
	if err != nil {
		return err
	}
	if resolved == nil || !resolved.InState {
		return fmt.Errorf("no managed worktree matching %q — run 'grove list' to see available worktrees", args[0])
	}
	s, err := state.Load(root)
	if err != nil {
		return err
	}
	entry, ok := s.Get(resolved.Alias)
	if !ok {
		return fmt.Errorf("worktree state changed; retry why")
	}
	result, err := buildWhy(root, cfg, resolved.Alias, entry)
	if err != nil {
		return err
	}
	if whyJSON {
		return printJSON(result)
	}
	printWhy(result, cfg)
	return nil
}

func buildWhy(root string, cfg config.Config, alias string, entry state.WorktreeEntry) (whyResult, error) {
	standard, err := configuredWorktreePath(root, cfg, alias)
	if err != nil {
		return whyResult{}, err
	}
	pathSource := "custom"
	if entry.Path == standard {
		pathSource = "standard"
	}
	currentHash, err := config.SetupHash(cfg)
	if err != nil {
		return whyResult{}, err
	}

	symlinks := []string{}
	if !entry.Detached {
		expanded, err := config.ExpandSymlink(root, cfg)
		if err != nil {
			return whyResult{}, err
		}
		symlinks = append(symlinks, expanded.Paths...)
	}
	copyDirs := []string{}
	if cfg.ShouldCopyDirs(entry.Detached) {
		expanded, err := config.ExpandCopyDirs(root, cfg)
		if err != nil {
			return whyResult{}, err
		}
		copyDirs = append(copyDirs, expanded.Paths...)
	}

	hooks := whyHooks{
		AfterCreate:  append([]string{}, cfg.AfterCreate...),
		BeforeRemove: append([]string{}, cfg.BeforeRemove...),
		AfterRemove:  append([]string{}, cfg.AfterRemove...),
	}
	if entry.Detached {
		hooks.AfterDetachedCreate = append([]string{}, cfg.AfterDetachedCreate...)
	}
	eventHooks := map[string][]string{}
	for _, key := range whyEventHookKeys() {
		phase, event, _ := strings.Cut(key, ".")
		if commands := cfg.HooksFor(phase, event); len(commands) > 0 {
			eventHooks[key] = append([]string{}, commands...)
		}
	}
	return whyResult{
		Alias:        alias,
		Branch:       entry.Branch,
		Path:         entry.Path,
		StandardPath: standard,
		PathSource:   pathSource,
		Created:      entry.Created,
		Protected:    entry.Protected,
		Detached:     entry.Detached,
		Note:         entry.Note,
		PR:           entry.PR,
		Port:         whyPortInfo(cfg, alias, entry.Port),
		Env:          groveEnv(cfg, alias, entry.Branch, entry.Path, entry.Port),
		Symlinks:     symlinks,
		CopyDirs:     copyDirs,
		Hooks:        hooks,
		EventHooks:   eventHooks,
		ConfigStatus: configStatus(entry.ConfigHash, currentHash),
	}, nil
}

func whyPortInfo(cfg config.Config, alias string, port int) whyPort {
	min, max := cfg.ResolvedPortRange()
	info := whyPort{Value: port, Min: min, Max: max, Hash: ports.ForAlias(alias, min, max), PortEnv: cfg.PortEnv}
	switch {
	case port == 0:
		info.Source = "unassigned"
	case port < min || port > max:
		info.Source = "outside-range"
	case port == info.Hash:
		info.Source = "hash"
	default:
		info.Source = "probed"
	}
	return info
}

func printWhy(r whyResult, cfg config.Config) {
	fmt.Printf("%s  %s\n", r.Alias, terminalSafe(r.Branch))
	fmt.Printf("  Path:    %s\n", terminalSafe(r.Path))
	if r.PathSource == "standard" {
		fmt.Printf("           standard: worktreeDir %q + prefix %q + alias\n", cfg.WorktreeDir, cfg.Prefix)
	} else {
		fmt.Printf("           custom (adopted or moved); the standard path would be %s\n", terminalSafe(r.StandardPath))
	}
	fmt.Printf("  Port:    %s\n", describeWhyPort(r.Port, r.Alias))
	if len(r.Port.PortEnv) > 0 {
		fmt.Printf("           set in copied .env* files: %s\n", terminalSafe(strings.Join(r.Port.PortEnv, ", ")))
	}
	fmt.Println("  Env for hooks and exec:")
	for _, kv := range r.Env {
		fmt.Printf("           %s\n", terminalSafe(kv))
	}
	printWhyList("Symlinks", r.Symlinks, whySymlinkNone(r.Detached))
	printWhyList("Copied", r.CopyDirs, "none configured")
	printWhyList("afterDetachedCreate", r.Hooks.AfterDetachedCreate, "")
	printWhyList("afterCreate", r.Hooks.AfterCreate, "none")
	printWhyList("beforeRemove", r.Hooks.BeforeRemove, "none")
	printWhyList("afterRemove", r.Hooks.AfterRemove, "none")
	for _, key := range whyEventHookKeys() {
		printWhyList("hooks."+key, r.EventHooks[key], "")
	}
	fmt.Printf("  Config:  %s\n", r.ConfigStatus)
	fmt.Printf("  State:   created %s", r.Created.Format(time.RFC3339))
	for _, flag := range []struct {
		on   bool
		text string
	}{{r.Protected, "protected"}, {r.Detached, "detached"}} {
		if flag.on {
			fmt.Printf(", %s", flag.text)
		}
	}
	if r.PR != 0 {
		fmt.Printf(", PR #%d", r.PR)
	}
	fmt.Println()
	if r.Note != "" {
		fmt.Printf("  Note:    %s\n", terminalSafe(r.Note))
	}
}

func describeWhyPort(p whyPort, alias string) string {
	switch p.Source {
	case "unassigned":
		return "none assigned"
	case "outside-range":
		return fmt.Sprintf("%d, outside the current portRange %d-%d (saved before the range changed, or adopted)", p.Value, p.Min, p.Max)
	case "hash":
		return fmt.Sprintf("%d, the hash of %q in %d-%d", p.Value, alias, p.Min, p.Max)
	default:
		return fmt.Sprintf("%d; the hash of %q gives %d in %d-%d, so that port was probably taken when this one was assigned", p.Value, alias, p.Hash, p.Min, p.Max)
	}
}

func whySymlinkNone(detached bool) string {
	if detached {
		return "none (detached)"
	}
	return "none configured"
}

// whyEventHookKeys lists the hooks block entries in the order they run.
func whyEventHookKeys() []string {
	var keys []string
	for _, phase := range []string{config.HookBefore, config.HookAfter} {
		for _, event := range []string{config.EventCreate, config.EventReview, config.EventRemove} {
			keys = append(keys, phase+"."+event)
		}
	}
	return keys
}

// printWhyList prints a labeled list. An empty list prints none, or nothing
// when none is empty.
func printWhyList(label string, items []string, none string) {
	if len(items) == 0 {
		if none != "" {
			fmt.Printf("  %-8s %s\n", label+":", none)
		}
		return
	}
	fmt.Printf("  %s:\n", label)
	for _, item := range items {
		fmt.Printf("           %s\n", terminalSafe(item))
	}
}
