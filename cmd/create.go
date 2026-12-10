package cmd

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/verbaux/grove/internal/config"
	"github.com/verbaux/grove/internal/files"
	"github.com/verbaux/grove/internal/git"
	"github.com/verbaux/grove/internal/ports"
	"github.com/verbaux/grove/internal/processes"
	"github.com/verbaux/grove/internal/state"
)

var (
	createName     string
	createFrom     string
	createDetach   bool
	createJSON     bool
	createNoHooks  bool
	createPR       string
	createProvider string
)

func init() {
	rootCmd.AddCommand(createCmd)
	createCmd.Flags().StringVar(&createName, "name", "", "alias for the worktree (default: last segment of branch name)")
	createCmd.Flags().StringVar(&createFrom, "from", "", "base branch or commit to create the new branch from")
	createCmd.Flags().BoolVar(&createDetach, "detach", false, "create worktree without symlinks (runs afterDetachedCreate before afterCreate)")
	createCmd.Flags().BoolVar(&createJSON, "json", false, "print created worktree details as JSON")
	createCmd.Flags().BoolVar(&createNoHooks, "no-hooks", false, "skip afterCreate, afterDetachedCreate, and the create event hooks")
	createCmd.Flags().StringVar(&createPR, "pr", "", "check out a pull or merge request number (without !) into a new worktree")
	createCmd.Flags().StringVar(&createProvider, "provider", "", "code host for --pr: github or gitlab (default: detected from the origin remote)")
}

type createResult struct {
	Alias  string `json:"alias"`
	Branch string `json:"branch"`
	Path   string `json:"path"`
	Port   int    `json:"port"`
	// Ports holds the extra named ports; omitted when the config has none.
	Ports           map[string]int `json:"ports,omitempty"`
	Detached        bool           `json:"detached"`
	CopiedEnv       []string       `json:"copiedEnv"`
	Symlinked       []string       `json:"symlinked"`
	SkippedSymlinks []string       `json:"skippedSymlinks"`
	CopiedDirs      []string       `json:"copiedDirs"`
	SkippedCopyDirs []string       `json:"skippedCopyDirs"`
	PR              int            `json:"pr,omitempty"`
	Fork            bool           `json:"fork,omitempty"`
	Provider        string         `json:"provider,omitempty"`
}

var createCmd = &cobra.Command{
	Use:   "create [branch]",
	Short: "Create a new worktree for a branch or pull request",
	Long: `Create a new git worktree for a branch (or a pull/merge request with --pr)
and set it up automatically.

Grove will:
  - Assign a port, and one for each name in "ports", that is not in Grove
    state or detected as listening (if the listener scan fails, warn and use
    Grove state only)
  - Create the worktree with git worktree add
  - Copy untracked .env* files found in the project (git-tracked files are
    left untouched and are not modified by portEnv)
  - Create symlinks for configured directories (e.g. node_modules)
  - Run the afterCreate command if configured

With --pr <number>, Grove fetches the GitHub pull request or GitLab merge
request (via gh or glab) and sets it up as a full development worktree: it
runs afterCreate and the create event hooks (with GROVE_PR set), skips
review event hooks, and is not selected by grove prune --reviews.

With --detach, symlinks are skipped. If afterDetachedCreate is configured,
its commands run before afterCreate (useful for installing dependencies
locally instead of relying on symlinked node_modules).

With --no-hooks, no hook runs: afterCreate, afterDetachedCreate,
hooks.before.create, and hooks.after.create are skipped.

The branch will be created if it doesn't already exist.`,
	Args: cobra.MaximumNArgs(1),
	RunE: runCreate,
}

func createOut() io.Writer {
	if createJSON {
		return os.Stderr
	}
	return os.Stdout
}

func runCreate(cmd *cobra.Command, args []string) error {
	if createPR != "" {
		if len(args) > 0 {
			return fmt.Errorf("--pr cannot be combined with a branch argument")
		}
		if createFrom != "" {
			return fmt.Errorf("--pr cannot be combined with --from")
		}
		return runCreateFromPR(createPR)
	}
	if createProvider != "" {
		return fmt.Errorf("--provider can only be used with --pr")
	}
	if len(args) == 0 {
		return fmt.Errorf("requires a branch argument or --pr <number>")
	}

	branch := args[0]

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

	alias := createName
	if alias == "" {
		alias = branchAlias(branch)
	}

	result, err := doCreate(root, cfg, &s, createOptions{
		Branch:          branch,
		Alias:           alias,
		From:            createFrom,
		Detach:          createDetach,
		Quiet:           createJSON,
		SkipCreateHooks: createNoHooks,
		SkipNotice:      noHooksNotice(createNoHooks),
		Source:          state.SourceCreate,
	})
	if err != nil {
		return err
	}
	if createJSON {
		return printJSON(result)
	}
	return nil
}

func runCreateFromPR(number string) error {
	if _, err := parsePRNumber(number); err != nil {
		return err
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

	host, err := resolveReviewHost(cwd, createProvider)
	if err != nil {
		return err
	}

	// Refuse before calling the code-host CLI or fetching a branch.
	if err := checkWorktreeLimit(cfg, len(s.Worktrees)); err != nil {
		return err
	}
	if createName != "" {
		if err := validateAlias(createName); err != nil {
			return err
		}
		if s.AliasExists(createName) {
			return fmt.Errorf("alias %q already exists — use --name to choose a different one", createName)
		}
	}

	if err := host.require(); err != nil {
		return err
	}

	out := createOut()
	fmt.Fprintf(out, "Fetching %s%s...\n", host.item, number)

	pr, err := host.view(number)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "  %s%d: %s\n", host.item, pr.Number, pr.Title)

	branch := reviewBranch(pr)
	alias := createName
	if alias == "" {
		alias = branchAlias(branch)
	}
	if err := validateAlias(alias); err != nil {
		return err
	}
	if s.AliasExists(alias) {
		return fmt.Errorf("alias %q already exists — use --name to choose a different one", alias)
	}

	from, createdBranch, err := fetchPRBranch(host, pr, branch, out)
	if err != nil {
		return err
	}

	result, err := doCreate(root, cfg, &s, createOptions{
		Branch:          branch,
		Alias:           alias,
		From:            from,
		Detach:          createDetach,
		Quiet:           createJSON,
		SkipCreateHooks: createNoHooks,
		SkipNotice:      noHooksNotice(createNoHooks),
		PR:              pr.Number,
		Source:          state.SourceCreate,
		CreatedBranch:   createdBranch,
	})
	if err != nil {
		return err
	}
	result.PR = pr.Number
	result.Fork = pr.IsCrossRepository
	result.Provider = host.name

	if pr.IsCrossRepository {
		fmt.Fprintf(out, "  Note: fork %s%d checked out as local branch %q — push requires adding the fork as a remote\n", host.item, pr.Number, branch)
	}
	if createJSON {
		return printJSON(result)
	}
	return nil
}

func noHooksNotice(noHooks bool) string {
	if noHooks {
		return "  ⚠ skipping hooks (--no-hooks)"
	}
	return ""
}

// checkWorktreeLimit refuses a new worktree when count managed worktrees
// already reach maxWorktrees. It runs before setup and again on fresh state.
func checkWorktreeLimit(cfg config.Config, count int) error {
	if cfg.MaxWorktrees == 0 || count < cfg.MaxWorktrees {
		return nil
	}
	return fmt.Errorf("limit reached: %d of %d managed worktrees — remove one (grove clean, grove prune) or raise maxWorktrees in .groverc.json", count, cfg.MaxWorktrees)
}

// createOptions configures doCreate for grove create and grove review.
type createOptions struct {
	Branch          string
	Alias           string
	From            string
	Detach          bool
	Quiet           bool
	SkipCreateHooks bool
	SkipNotice      string
	PR              int
	Source          string
	// CreatedBranch reports that the caller created Branch before calling
	// doCreate (e.g., fetching a new fork PR branch), so rollback deletes it
	// on any failure.
	CreatedBranch bool
}

// doCreate is the shared worktree creation logic used by both `grove create` and `grove review`.
// When opts.Detach is true, symlinks are skipped and afterDetachedCreate runs before afterCreate.
// When opts.SkipCreateHooks is true, afterCreate, afterDetachedCreate, and the create event hooks are skipped.
// A positive opts.PR is saved in state; opts.Source records whether create or review created the entry.
func doCreate(root string, cfg config.Config, s *state.State, opts createOptions) (createResult, error) {
	branch := opts.Branch
	alias := opts.Alias
	from := opts.From
	detach := opts.Detach
	quiet := opts.Quiet
	skipHooks := opts.SkipCreateHooks
	pr := opts.PR

	result := createResult{
		Alias:           alias,
		Branch:          branch,
		Detached:        detach,
		CopiedEnv:       []string{},
		Symlinked:       []string{},
		SkippedSymlinks: []string{},
		CopiedDirs:      []string{},
		SkippedCopyDirs: []string{},
	}

	worktreePath := ""
	worktreeCreated := false
	branchCreated := opts.CreatedBranch
	var setupErr error
	defer func() {
		if setupErr == nil {
			return
		}
		if worktreeCreated {
			if !quiet {
				fmt.Printf("  rolling back: removing worktree at %s\n", worktreePath)
			}
			if rbErr := git.RemoveWorktree(worktreePath, true); rbErr != nil {
				fmt.Fprintf(os.Stderr, "  warning: rollback failed, manual cleanup needed: %v\n", rbErr)
				return
			}
		}
		if branchCreated {
			if rbErr := git.DeleteBranch(branch, true); rbErr != nil {
				fmt.Fprintf(os.Stderr, "  warning: could not delete branch %q created by this run: %v\n", branch, rbErr)
			}
		}
	}()

	if err := validateAlias(alias); err != nil {
		setupErr = err
		return result, setupErr
	}

	if s.AliasExists(alias) {
		setupErr = fmt.Errorf("alias %q already exists — use --name to choose a different one", alias)
		return result, setupErr
	}
	if err := checkWorktreeLimit(cfg, len(s.Worktrees)); err != nil {
		setupErr = err
		return result, setupErr
	}

	var err error
	worktreePath, err = configuredWorktreePath(root, cfg, alias)
	if err != nil {
		setupErr = err
		return result, setupErr
	}
	result.Path = worktreePath

	portMin, portMax := cfg.ResolvedPortRange()
	used := statePorts(*s)
	snapshot, err := processes.FindListeners()
	if err != nil {
		fmt.Fprintf(os.Stderr, "  warning: %v; choosing a port from Grove state only\n", err)
	}
	for p := range snapshot.Listeners {
		used[p] = true
	}
	port, named, err := ports.AllocateSet(alias, cfg.PortNames(), portMin, portMax, used)
	if err != nil {
		setupErr = fmt.Errorf("port allocation: %w", err)
		return result, setupErr
	}
	result.Port = port
	result.Ports = named

	symlinks, err := config.ExpandSymlink(root, cfg)
	if err != nil {
		setupErr = err
		return result, setupErr
	}
	setupDir, err := projectDir(root, worktreePath)
	if err != nil {
		setupErr = err
		return result, setupErr
	}
	copyDirs := config.PathExpansion{}
	copyDirsEnabled := cfg.ShouldCopyDirs(detach)
	if copyDirsEnabled {
		copyDirs, err = config.ExpandCopyDirs(root, cfg)
		if err != nil {
			setupErr = err
			return result, setupErr
		}
	}
	symlinkWarnings := actionableExpansionWarnings(symlinks.Warnings)
	if detach {
		// No symlinks are created, so problems expanding them do not apply.
		symlinkWarnings = nil
	}
	copyDirWarnings := actionableExpansionWarnings(copyDirs.Warnings)
	result.SkippedSymlinks = expansionWarningValues(symlinkWarnings)
	result.SkippedCopyDirs = expansionWarningValues(copyDirWarnings)

	if !quiet {
		fmt.Printf("Creating worktree for branch %q at %s\n", branch, worktreePath)
		printExpansionWarnings("symlink", symlinkWarnings)
		printExpansionWarnings("copyDir", copyDirWarnings)
	}

	hookEnv := groveEnv(cfg, alias, branch, worktreePath, port, named)
	hookStdout := io.Writer(os.Stdout)
	if quiet {
		hookStdout = os.Stderr
	}

	if skipHooks {
		if opts.SkipNotice != "" {
			fmt.Fprintln(hookStdout, opts.SkipNotice)
		}
	} else if err := runEventHooks(cfg, config.HookBefore, config.EventCreate, root, hookEnv, pr, hookStdout, quiet); err != nil {
		setupErr = err
		return result, setupErr
	}

	addedBranch, err := git.AddWorktree(worktreePath, branch, from)
	if err != nil {
		setupErr = err
		return result, setupErr
	}
	worktreeCreated = true
	branchCreated = branchCreated || addedBranch
	if !quiet {
		fmt.Println("  ✓ git worktree created")
	}

	if err := requireProjectDir(worktreePath, setupDir); err != nil {
		setupErr = err
		return result, setupErr
	}
	filter := envFilter(cfg)
	skipEnv, err := trackedEnvFiles(root, worktreePath, setupDir, filter)
	if err != nil {
		setupErr = err
		return result, setupErr
	}
	envDst := files.EnvDestination{Top: worktreePath, Dir: setupDir, Vars: portEnvValues(cfg, port, named), Skip: skipEnv}
	copied, err := files.CopyMissingEnvFiles(root, envDst, filter)
	if err != nil {
		setupErr = err
		return result, setupErr
	}
	if copied != nil {
		result.CopiedEnv = copied
	}
	if len(copied) > 0 && !quiet {
		fmt.Printf("  ✓ copied %d .env file(s)\n", len(copied))
	}

	if detach {
		if len(symlinks.Paths) > 0 && !quiet {
			fmt.Printf("  ⚠ skipping %d symlink(s) (--detach)\n", len(symlinks.Paths))
		}
		if !copyDirsEnabled && len(cfg.CopyDirs) > 0 && !quiet {
			fmt.Println("  ⚠ skipping configured copyDirs (--detach, copyDirsOnDetach=false)")
		}
	} else {
		var symlinked []string
		for _, name := range symlinks.Paths {
			created, err := files.Symlink(root, setupDir, name)
			if err != nil {
				if errors.Is(err, files.ErrSymlinkDestinationConflict) {
					result.SkippedSymlinks = append(result.SkippedSymlinks, name)
					fmt.Fprintf(os.Stderr, "  warning: skipping symlink %s: %v\n", name, err)
					continue
				}
				setupErr = fmt.Errorf("symlink %s: %w", name, err)
				return result, setupErr
			}
			if created {
				symlinked = append(symlinked, name)
			}
		}
		if symlinked != nil {
			result.Symlinked = symlinked
		}
		if len(symlinked) > 0 && !quiet {
			fmt.Printf("  ✓ symlinked %s\n", strings.Join(symlinked, ", "))
		}
	}

	var copiedDirs []string
	for _, name := range copyDirs.Paths {
		src := filepath.Join(root, name)
		dst := filepath.Join(setupDir, name)
		copied, err := files.CopyDir(src, dst)
		if err != nil {
			setupErr = fmt.Errorf("copy %s: %w", name, err)
			return result, setupErr
		}
		if copied {
			copiedDirs = append(copiedDirs, name)
		}
	}
	if copiedDirs != nil {
		result.CopiedDirs = copiedDirs
	}
	if len(copiedDirs) > 0 && !quiet {
		fmt.Printf("  ✓ copied %s\n", strings.Join(copiedDirs, ", "))
	}

	if detach && !skipHooks {
		for i, command := range cfg.AfterDetachedCreate {
			if !quiet {
				fmt.Printf("  running afterDetachedCreate [%d/%d]: %s\n", i+1, len(cfg.AfterDetachedCreate), command)
			}
			if err := runShellIO(command.Run, filepath.Join(setupDir, command.Dir), hookEnv, hookStdout, os.Stderr); err != nil {
				setupErr = fmt.Errorf("afterDetachedCreate command %d failed: %w", i+1, err)
				return result, setupErr
			}
		}
		if len(cfg.AfterDetachedCreate) > 0 && !quiet {
			fmt.Println("  ✓ afterDetachedCreate done")
		}
	}

	if !skipHooks {
		for i, command := range cfg.AfterCreate {
			if !quiet {
				fmt.Printf("  running [%d/%d]: %s\n", i+1, len(cfg.AfterCreate), command)
			}
			if err := runShellIO(command.Run, filepath.Join(setupDir, command.Dir), hookEnv, hookStdout, os.Stderr); err != nil {
				setupErr = fmt.Errorf("afterCreate command %d failed: %w", i+1, err)
				return result, setupErr
			}
		}
		if len(cfg.AfterCreate) > 0 && !quiet {
			fmt.Println("  ✓ afterCreate done")
		}

		if err := runEventHooks(cfg, config.HookAfter, config.EventCreate, setupDir, hookEnv, pr, hookStdout, quiet); err != nil {
			setupErr = err
			return result, setupErr
		}
	}

	configHash, err := config.SetupHash(cfg)
	if err != nil {
		setupErr = fmt.Errorf("config hash: %w", err)
		return result, setupErr
	}
	if err := updateManagedState(root, s, func(latest *state.State) error {
		if latest.AliasExists(alias) {
			return fmt.Errorf("alias %q was created by another Grove process", alias)
		}
		if err := checkWorktreeLimit(cfg, len(latest.Worktrees)); err != nil {
			return err
		}
		mine := state.WorktreeEntry{Port: port, Ports: named}.AssignedPorts()
		for otherAlias, entry := range latest.Worktrees {
			for _, taken := range entry.AssignedPorts() {
				if slices.Contains(mine, taken) {
					return fmt.Errorf("port %d was assigned to worktree %q by another Grove process — retry create", taken, otherAlias)
				}
			}
		}
		if err := latest.AddWithConfigHash(alias, branch, worktreePath, port, configHash, detach); err != nil {
			return err
		}
		if len(named) > 0 {
			if err := latest.SetPorts(alias, named); err != nil {
				return err
			}
		}
		if pr > 0 {
			if err := latest.SetPR(alias, pr); err != nil {
				return err
			}
		}
		if opts.Source != "" {
			if err := latest.SetSource(alias, opts.Source); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		setupErr = err
		return result, setupErr
	}

	if !quiet {
		fmt.Println()
		fmt.Printf("Worktree %q ready (port %s).\n", alias, portsText(port, named))
		fmt.Printf("  cd $(grove cd %s)\n", alias)
	}

	return result, nil
}

// configuredWorktreePath returns the canonical path Grove derives for an alias.
func configuredWorktreePath(root string, cfg config.Config, alias string) (string, error) {
	name := alias
	if cfg.Prefix != "" {
		name = cfg.Prefix + "-" + alias
	}
	path, err := filepath.Abs(filepath.Join(root, cfg.WorktreeDir, name))
	if err != nil {
		return "", err
	}
	return resolveExistingAncestor(path), nil
}

// resolveExistingAncestor resolves symlinks in the deepest existing ancestor of
// an absolute path, so not-yet-created paths match what git reports later.
// grove doctor --fix rewrites entries saved before this resolution existed.
func resolveExistingAncestor(path string) string {
	rest := ""
	for dir := path; ; dir = filepath.Dir(dir) {
		if resolved, err := filepath.EvalSymlinks(dir); err == nil {
			return filepath.Join(resolved, rest)
		}
		if filepath.Dir(dir) == dir {
			return path
		}
		rest = filepath.Join(filepath.Base(dir), rest)
	}
}

// branchAlias returns the last segment of a branch name.
// "feature/auth" → "auth", "fix/some/deep" → "deep", "main" → "main"
func branchAlias(branch string) string {
	parts := strings.Split(branch, "/")
	return parts[len(parts)-1]
}

// runShellIO runs a command string in the given directory.
// Uses "sh -c" so the string can include pipes, env vars, etc.
// extraEnv is appended to os.Environ so callers can expose additional variables.
func runShellIO(command, dir string, extraEnv []string, stdout, stderr io.Writer) error {
	cmd := exec.Command("sh", "-c", command)
	cmd.Dir = dir
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	if len(extraEnv) > 0 {
		cmd.Env = append(os.Environ(), extraEnv...)
	}
	return cmd.Run()
}
