package cmd

import (
	"bufio"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"github.com/verbaux/grove/internal/config"
	"github.com/verbaux/grove/internal/detect"
	"github.com/verbaux/grove/internal/templates"
)

var (
	initTemplate string
	initYes      bool
	initForce    bool
)

// askFunc asks one wizard question and returns the answer or the default.
type askFunc func(question, defaultVal string) (string, error)

// initAsk returns the wizard's question function. With yes, every question
// takes its default. Otherwise it fails when stdin ends before an answer, so a
// non-interactive run stops instead of silently accepting the defaults.
func initAsk(yes bool) askFunc {
	return func(question, defaultVal string) (string, error) {
		if yes {
			return defaultVal, nil
		}
		answer, err := promptWithError(question, defaultVal)
		if err != nil {
			return "", fmt.Errorf("no answer available on stdin: %w — rerun grove init --yes to accept the defaults, or grove init --template <name>", err)
		}
		return answer, nil
	}
}

func init() {
	rootCmd.AddCommand(initCmd)
	initCmd.Flags().StringVar(&initTemplate, "template", "", "Initialize from a saved template (skips interactive prompts)")
	initCmd.Flags().BoolVar(&initYes, "yes", false, "Skip the wizard: use the defaults and accept every detected suggestion")
	initCmd.Flags().BoolVarP(&initForce, "force", "f", false, "Overwrite an existing .groverc.json without prompting")
	_ = initCmd.RegisterFlagCompletionFunc("template", completeTemplates)
}

var initCmd = &cobra.Command{
	Use:   "init",
	Short: "Initialize grove in the current project",
	Long: `Interactive wizard that creates .groverc.json with your preferences.

Without a terminal, the wizard stops at the first question. Pass --yes to
accept the defaults and every detected suggestion, or --template <name> to
start from a saved template. Pass --force to overwrite an existing
.groverc.json without a prompt.`,
	RunE: runInit,
}

func runInit(cmd *cobra.Command, args []string) error {
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}

	if _, err := os.Stat(filepath.Join(cwd, config.FileName)); err == nil {
		if !initForce {
			fmt.Println(".groverc.json already exists in this directory.")
			ok, err := confirm("Overwrite? [y/N]", "with --force")
			if err != nil {
				return err
			}
			if !ok {
				fmt.Println("Aborted.")
				return nil
			}
		}
	}

	if initTemplate != "" {
		cfg, err := templates.Load(initTemplate)
		if err != nil {
			return err
		}
		if cfg.Prefix == "" {
			cfg.Prefix = filepath.Base(cwd)
		}
		cfg.Schema = config.SchemaURL(Version)
		if err := config.Save(cwd, cfg); err != nil {
			return err
		}
		fmt.Printf("Created .groverc.json from template %q\n", initTemplate)
		return nil
	}

	cfg, err := runInitWizard(cwd, initAsk(initYes))
	if err != nil {
		return err
	}

	if err := config.Save(cwd, cfg); err != nil {
		return err
	}

	fmt.Println()
	fmt.Println("Created .groverc.json")
	fmt.Println()
	fmt.Printf("  Prefix:       %s\n", cfg.Prefix)
	fmt.Printf("  Worktree dir: %s\n", cfg.WorktreeDir)
	if len(cfg.Symlink) > 0 {
		fmt.Printf("  Symlink:      %s\n", strings.Join(cfg.Symlink, ", "))
	}
	if len(cfg.CopyDirs) > 0 {
		fmt.Printf("  Copy dirs:    %s\n", strings.Join(cfg.CopyDirs, ", "))
	}
	if cfg.PortRange != nil {
		fmt.Printf("  Port range:   %d-%d\n", cfg.PortRange.Min, cfg.PortRange.Max)
	}
	if len(cfg.AfterCreate) > 0 {
		fmt.Printf("  After create: %s\n", strings.Join(cfg.AfterCreate.Strings(), ", "))
	}
	// The config is already written, so a missing answer here keeps the default.
	agentsAnswer := "y"
	if !initYes {
		agentsAnswer = prompt("Create AGENTS.md with AI coding agent instructions? [Y/n]", "y")
	}
	if strings.ToLower(agentsAnswer) != "n" {
		if err := writeAgentsMd(cwd); err != nil {
			fmt.Printf("  Warning: could not write AGENTS.md: %v\n", err)
		} else {
			fmt.Println("  Created AGENTS.md")
		}
	}

	fmt.Println()
	fmt.Println("Next: grove create <branch>")

	return nil
}

// runInitWizard asks the wizard questions and returns the resulting config.
func runInitWizard(cwd string, ask askFunc) (config.Config, error) {
	cfg := config.Default()

	defaultPrefix := filepath.Base(cwd)
	var err error
	if cfg.Prefix, err = ask(
		fmt.Sprintf("Prefix for worktree directories [%s]", defaultPrefix),
		defaultPrefix,
	); err != nil {
		return cfg, err
	}

	if cfg.WorktreeDir, err = ask(
		fmt.Sprintf("Where to place worktrees [%s]", cfg.WorktreeDir),
		cfg.WorktreeDir,
	); err != nil {
		return cfg, err
	}

	symlinkInput, err := ask(
		"Directories to symlink (comma-separated, leave empty for none; detected ones are offered below) []",
		"",
	)
	if err != nil {
		return cfg, err
	}
	cfg.Symlink = splitAndTrim(symlinkInput)

	copyDirsInput, err := ask(
		"Directories to copy as build cache (comma-separated, leave empty for none) []",
		"",
	)
	if err != nil {
		return cfg, err
	}
	cfg.CopyDirs = splitAndTrim(copyDirsInput)

	defaultRange := fmt.Sprintf("%d-%d", config.DefaultPortMin, config.DefaultPortMax)
	portRangeInput, err := ask(
		fmt.Sprintf("Port range for worktrees (format min-max) [%s]", defaultRange),
		defaultRange,
	)
	if err != nil {
		return cfg, err
	}
	if pr, err := parsePortRange(portRangeInput); err == nil {
		if pr.Min != config.DefaultPortMin || pr.Max != config.DefaultPortMax {
			cfg.PortRange = &pr
		}
	} else {
		fmt.Printf("  Warning: %v — using defaults\n", err)
	}

	afterCreateInput, err := ask("Command to run after creating worktree (leave empty for none) []", "")
	if err != nil {
		return cfg, err
	}
	if afterCreateInput != "" {
		cfg.AfterCreate = config.Commands(afterCreateInput)
	}

	if cfg, err = applyDetectPrompts(cwd, cfg, ask); err != nil {
		return cfg, err
	}
	cfg.Schema = config.SchemaURL(Version)
	return cfg, nil
}

func writeAgentsMd(dir string) error {
	path := filepath.Join(dir, "AGENTS.md")

	existing, err := os.ReadFile(path)
	if err == nil {
		if strings.Contains(string(existing), "## Grove") {
			return nil
		}
		return os.WriteFile(path, append(existing, []byte("\n"+groveAgentsSection)...), 0644)
	}

	return os.WriteFile(path, []byte("# AI Coding Agent Instructions\n\n"+groveAgentsSection), 0644)
}

// applyDetectPrompts scans the project for known frameworks and offers each
// suggestion the user has not already covered as a y/n prompt. Symlinks are
// offered first so that install hooks are routed against the symlinks the
// user has accepted by then.
func applyDetectPrompts(root string, cfg config.Config, ask askFunc) (config.Config, error) {
	headerShown := false
	for _, raw := range groupByKind(detect.Analyze(root)) {
		s := detect.Adapt(cfg.Symlink, []detect.Suggestion{raw})[0]
		if configCoversSuggestion(cfg, s) {
			continue
		}
		if !headerShown {
			fmt.Println()
			fmt.Println("Detected project conventions — accept any suggestions?")
			headerShown = true
		}
		question := fmt.Sprintf("  Add %s %q? (%s) [Y/n]", s.Kind, s.Value, s.Reason)
		answer, err := ask(question, "y")
		if err != nil {
			return cfg, err
		}
		if strings.ToLower(answer) == "n" {
			continue
		}
		switch s.Kind {
		case detect.KindSymlink:
			cfg.Symlink = append(cfg.Symlink, s.Value)
		case detect.KindCopyDir:
			cfg.CopyDirs = append(cfg.CopyDirs, s.Value)
		case detect.KindAfterCreate:
			cfg.AfterCreate = append(cfg.AfterCreate, config.HookCommand{Run: s.Value})
		case detect.KindAfterDetachedCreate:
			cfg.AfterDetachedCreate = append(cfg.AfterDetachedCreate, config.HookCommand{Run: s.Value})
		}
	}
	return cfg, nil
}

func configCoversSuggestion(cfg config.Config, s detect.Suggestion) bool {
	switch s.Kind {
	case detect.KindSymlink:
		return pathPatternsCover(cfg.Symlink, s.Value)
	case detect.KindCopyDir:
		return pathPatternsCover(cfg.CopyDirs, s.Value)
	case detect.KindAfterCreate:
		for _, c := range cfg.AfterCreate {
			if strings.Contains(c.Run, s.Value) {
				return true
			}
		}
		return false
	case detect.KindAfterDetachedCreate:
		for _, c := range cfg.AfterDetachedCreate {
			if strings.Contains(c.Run, s.Value) {
				return true
			}
		}
		return false
	}
	return false
}

// pathPatternsCover reports whether value equals a configured entry or is
// matched by a configured glob such as "packages/*/node_modules".
func pathPatternsCover(patterns []string, value string) bool {
	for _, p := range patterns {
		if p == value {
			return true
		}
		if config.HasGlobMeta(p) {
			if ok, err := path.Match(p, value); err == nil && ok {
				return true
			}
		}
	}
	return false
}

// prompt prints a question and reads one line from stdin.
// If the user presses Enter without typing, returns the default.
var reader *bufio.Reader

func prompt(question, defaultVal string) string {
	answer, _ := promptWithError(question, defaultVal)
	return answer
}

func promptWithError(question, defaultVal string) (string, error) {
	if reader == nil {
		reader = bufio.NewReader(os.Stdin)
	}

	fmt.Print(question + ": ")

	line, err := reader.ReadString('\n')
	line = strings.TrimSpace(line)

	if line == "" {
		return defaultVal, err
	}
	return line, nil
}

// confirm asks a yes/no question and reports whether the answer was y or Y.
// When stdin ends before an answer, it returns an error that names the flag
// that skips the question, so a non-interactive run fails instead of looking
// like a "no".
func confirm(question, skipFlag string) (bool, error) {
	answer, err := promptWithError(question, "n")
	if err != nil {
		return false, fmt.Errorf("confirmation unavailable: %w — rerun %s to continue without a prompt", err, skipFlag)
	}
	return answer == "y" || answer == "Y", nil
}

// parsePortRange parses "min-max" into a PortRange.
func parsePortRange(s string) (config.PortRange, error) {
	parts := strings.Split(s, "-")
	if len(parts) != 2 {
		return config.PortRange{}, fmt.Errorf("invalid port range %q, expected min-max", s)
	}
	minV, err1 := strconv.Atoi(strings.TrimSpace(parts[0]))
	maxV, err2 := strconv.Atoi(strings.TrimSpace(parts[1]))
	if err1 != nil || err2 != nil {
		return config.PortRange{}, fmt.Errorf("invalid port range %q", s)
	}
	pr := config.PortRange{Min: minV, Max: maxV}
	if !pr.Valid() {
		return config.PortRange{}, fmt.Errorf("invalid port range %q", s)
	}
	return pr, nil
}

// splitAndTrim splits a comma-separated string and trims whitespace from each part.
// "node_modules, .yarn" → ["node_modules", ".yarn"]
func splitAndTrim(s string) []string {
	parts := strings.Split(s, ",")
	result := []string{}
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			result = append(result, p)
		}
	}
	return result
}
