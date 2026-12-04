package cmd

import (
	"fmt"
	"maps"
	"os"
	"slices"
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
	// Named lists the named ports from the config's "ports" key and from
	// state, sorted by name. It is omitted when there are none.
	Named []whyNamedPort `json:"named,omitempty"`
}

type whyNamedPort struct {
	Name  string `json:"name"`
	Value int    `json:"value,omitempty"`
	// Hash is the port that alias + "/" + name hashes to in the current range.
	Hash int `json:"hashPort"`
	// Source is "hash", "probed", "outside-range", or "unassigned". A port
	// added to the config after the worktree was created is "unassigned".
	Source string   `json:"source"`
	Env    []string `json:"env,omitempty"`
	// RemovedFromConfig marks a port that state still assigns but the
	// config's "ports" key no longer names. Grove keeps treating it as taken.
	RemovedFromConfig bool `json:"removedFromConfig,omitempty"`
}

type whyHooks struct {
	AfterDetachedCreate []string `json:"afterDetachedCreate,omitempty"`
	AfterCreate         []string `json:"afterCreate"`
	BeforeRemove        []string `json:"beforeRemove"`
	AfterRemove         []string `json:"afterRemove"`
}

// whyEnvFiles holds the envInclude and envExclude patterns.
type whyEnvFiles struct {
	Include []string `json:"include,omitempty"`
	Exclude []string `json:"exclude,omitempty"`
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
	// EnvFiles is nil when neither envInclude nor envExclude is set.
	EnvFiles *whyEnvFiles `json:"envFiles,omitempty"`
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
		AfterCreate:  cfg.AfterCreate.Strings(),
		BeforeRemove: cfg.BeforeRemove.Strings(),
		AfterRemove:  cfg.AfterRemove.Strings(),
	}
	if entry.Detached {
		hooks.AfterDetachedCreate = cfg.AfterDetachedCreate.Strings()
	}
	eventHooks := map[string][]string{}
	for _, key := range whyEventHookKeys() {
		phase, event, _ := strings.Cut(key, ".")
		if commands := cfg.HooksFor(phase, event); len(commands) > 0 {
			eventHooks[key] = commands.Strings()
		}
	}
	var envFiles *whyEnvFiles
	if len(cfg.EnvInclude) > 0 || len(cfg.EnvExclude) > 0 {
		envFiles = &whyEnvFiles{Include: cfg.EnvInclude, Exclude: cfg.EnvExclude}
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
		Port:         whyPortInfo(cfg, alias, entry.Port, entry.Ports),
		Env:          groveEnv(cfg, alias, entry.Branch, entry.Path, entry.Port, entry.Ports),
		Symlinks:     symlinks,
		CopyDirs:     copyDirs,
		EnvFiles:     envFiles,
		Hooks:        hooks,
		EventHooks:   eventHooks,
		ConfigStatus: configStatus(entry.ConfigHash, currentHash),
	}, nil
}

func whyPortInfo(cfg config.Config, alias string, port int, named map[string]int) whyPort {
	min, max := cfg.ResolvedPortRange()
	info := whyPort{Value: port, Min: min, Max: max, Hash: ports.ForAlias(alias, min, max), PortEnv: cfg.PortEnv}
	info.Source = whyPortSource(port, info.Hash, min, max)
	names := slices.Sorted(maps.Keys(named))
	for _, name := range cfg.PortNames() {
		if _, ok := named[name]; !ok {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	for _, name := range names {
		n := whyNamedPort{Name: name, Value: named[name], Hash: ports.ForAlias(alias+"/"+name, min, max), Env: cfg.Ports[name]}
		n.Source = whyPortSource(n.Value, n.Hash, min, max)
		_, configured := cfg.Ports[name]
		n.RemovedFromConfig = !configured
		info.Named = append(info.Named, n)
	}
	return info
}

func whyPortSource(port, hash, min, max int) string {
	switch {
	case port == 0:
		return "unassigned"
	case port < min || port > max:
		return "outside-range"
	case port == hash:
		return "hash"
	default:
		return "probed"
	}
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
	for _, n := range r.Port.Named {
		fmt.Printf("  Port %s: %s\n", terminalSafe(n.Name), describeWhyNamedPort(n, r.Alias, r.Port))
		if len(n.Env) > 0 {
			fmt.Printf("           set in copied .env* files: %s\n", terminalSafe(strings.Join(n.Env, ", ")))
		}
	}
	fmt.Println("  Env for hooks and exec:")
	for _, kv := range r.Env {
		fmt.Printf("           %s\n", terminalSafe(kv))
	}
	printWhyList("Symlinks", r.Symlinks, whySymlinkNone(r.Detached))
	printWhyList("Copied", r.CopyDirs, "none configured")
	if r.EnvFiles != nil {
		printWhyList("envInclude", r.EnvFiles.Include, "")
		printWhyList("envExclude", r.EnvFiles.Exclude, "")
	}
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

func describeWhyNamedPort(n whyNamedPort, alias string, primary whyPort) string {
	text := describeWhyNamedPortSource(n, alias, primary)
	if n.RemovedFromConfig {
		text += "; removed from config, still reserved in state until the worktree is removed"
	}
	return text
}

func describeWhyNamedPortSource(n whyNamedPort, alias string, primary whyPort) string {
	key := alias + "/" + n.Name
	switch n.Source {
	case "unassigned":
		return "none assigned (added to the config after the worktree was created; recreate the worktree to get it)"
	case "outside-range":
		return fmt.Sprintf("%d, outside the current portRange %d-%d", n.Value, primary.Min, primary.Max)
	case "hash":
		return fmt.Sprintf("%d, the hash of %q in %d-%d", n.Value, key, primary.Min, primary.Max)
	default:
		return fmt.Sprintf("%d; the hash of %q gives %d in %d-%d, so that port was probably taken when this one was assigned", n.Value, key, n.Hash, primary.Min, primary.Max)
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
