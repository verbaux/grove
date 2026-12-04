package cmd

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/verbaux/grove/internal/config"
	"github.com/verbaux/grove/internal/state"
	"github.com/verbaux/grove/internal/templates"
)

func noInput(t *testing.T) {
	t.Helper()
	reader = bufio.NewReader(strings.NewReader(""))
	t.Cleanup(func() { reader = nil })
}

func setCleanFlags(t *testing.T, yes, force bool) {
	t.Helper()
	cleanYes, cleanForce, cleanDryRun, cleanJSON, cleanIncludeProtected = yes, force, false, false, false
	t.Cleanup(func() { cleanYes, cleanForce = false, false })
}

func addOrphan(t *testing.T, repo, branch string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), branch)
	gitInRepo(t, repo, "worktree", "add", "-b", branch, path)
	return path
}

func TestCleanYesRemovesManagedWithoutPrompting(t *testing.T) {
	dir := setupIntegrationRepo(t, baseConfig())
	for _, name := range []string{"a", "b"} {
		if err := createWithFlags(t, "feature/"+name, name); err != nil {
			t.Fatal(err)
		}
	}
	noInput(t)
	setCleanFlags(t, true, false)

	if _, err := captureStdout(t, func() error { return runClean(cleanCmd, nil) }); err != nil {
		t.Fatal(err)
	}
	if s, _ := state.Load(dir); len(s.Worktrees) != 0 {
		t.Fatalf("state has %d entries, want 0", len(s.Worktrees))
	}
}

func TestCleanYesSkipsDirtyUnlessForced(t *testing.T) {
	dir := setupIntegrationRepo(t, baseConfig())
	for _, name := range []string{"tidy", "dirty"} {
		if err := createWithFlags(t, "feature/"+name, name); err != nil {
			t.Fatal(err)
		}
	}
	s, _ := state.Load(dir)
	if err := os.WriteFile(filepath.Join(s.Worktrees["dirty"].Path, "wip.txt"), []byte("wip\n"), 0644); err != nil {
		t.Fatal(err)
	}
	noInput(t)
	setCleanFlags(t, true, false)

	if _, err := captureStdout(t, func() error { return runClean(cleanCmd, nil) }); err != nil {
		t.Fatal(err)
	}
	s, _ = state.Load(dir)
	if _, ok := s.Get("tidy"); ok {
		t.Fatal("clean worktree was not removed")
	}
	if _, ok := s.Get("dirty"); !ok {
		t.Fatal("dirty worktree was removed without --force")
	}

	setCleanFlags(t, true, true)
	if _, err := captureStdout(t, func() error { return runClean(cleanCmd, nil) }); err != nil {
		t.Fatal(err)
	}
	if s, _ = state.Load(dir); len(s.Worktrees) != 0 {
		t.Fatalf("state has %d entries after --yes --force, want 0", len(s.Worktrees))
	}
}

func TestCleanWithoutInputFailsInsteadOfAborting(t *testing.T) {
	dir := setupIntegrationRepo(t, baseConfig())
	if err := createWithFlags(t, "feature/a", "a"); err != nil {
		t.Fatal(err)
	}
	noInput(t)
	setCleanFlags(t, false, false)

	_, err := captureStdout(t, func() error { return runClean(cleanCmd, nil) })
	if err == nil || !strings.Contains(err.Error(), "confirmation unavailable") || !strings.Contains(err.Error(), "--yes") {
		t.Fatalf("err = %v, want confirmation error naming --yes", err)
	}
	if s, _ := state.Load(dir); len(s.Worktrees) != 1 {
		t.Fatalf("worktree was removed: %d entries", len(s.Worktrees))
	}
}

func TestCleanAnsweringNoStillAbortsSuccessfully(t *testing.T) {
	dir := setupIntegrationRepo(t, baseConfig())
	if err := createWithFlags(t, "feature/a", "a"); err != nil {
		t.Fatal(err)
	}
	reader = bufio.NewReader(strings.NewReader("n\n"))
	t.Cleanup(func() { reader = nil })
	setCleanFlags(t, false, false)

	out, err := captureStdout(t, func() error { return runClean(cleanCmd, nil) })
	if err != nil || !strings.Contains(out, "Aborted.") {
		t.Fatalf("err=%v out=%q, want Aborted. and no error", err, out)
	}
	if s, _ := state.Load(dir); len(s.Worktrees) != 1 {
		t.Fatalf("worktree was removed: %d entries", len(s.Worktrees))
	}
}

func TestCleanOrphansYesAndWithoutInput(t *testing.T) {
	repo := setupIntegrationRepo(t, baseConfig())
	tidy := addOrphan(t, repo, "orphan-tidy")
	dirty := addOrphan(t, repo, "orphan-dirty")
	if err := os.WriteFile(filepath.Join(dirty, "wip.txt"), []byte("wip\n"), 0644); err != nil {
		t.Fatal(err)
	}

	noInput(t)
	setCleanFlags(t, false, false)
	if _, err := captureStdout(t, func() error { return runClean(cleanCmd, nil) }); err == nil || !strings.Contains(err.Error(), "--yes") {
		t.Fatalf("err = %v, want confirmation error for orphans", err)
	}
	if _, statErr := os.Stat(tidy); statErr != nil {
		t.Fatalf("orphan removed without confirmation: %v", statErr)
	}

	setCleanFlags(t, true, false)
	if _, err := captureStdout(t, func() error { return runClean(cleanCmd, nil) }); err != nil {
		t.Fatal(err)
	}
	if _, statErr := os.Stat(tidy); !os.IsNotExist(statErr) {
		t.Fatalf("clean orphan still exists: %v", statErr)
	}
	if _, statErr := os.Stat(dirty); statErr != nil {
		t.Fatalf("dirty orphan removed without --force: %v", statErr)
	}
}

func TestPruneWithoutInputFailsInsteadOfAborting(t *testing.T) {
	repo, paths := setupReviewPrune(t, map[string]int{"pr-5": 5}, "pr-5")
	pruneDryRun, pruneJSON = false, false
	noInput(t)

	_, err := captureStdout(t, func() error { return runPrune(pruneCmd, nil) })
	if err == nil || !strings.Contains(err.Error(), "confirmation unavailable") || !strings.Contains(err.Error(), "--yes") {
		t.Fatalf("err = %v, want confirmation error naming --yes", err)
	}
	if _, statErr := os.Stat(paths["pr-5"]); statErr != nil {
		t.Fatalf("worktree removed without confirmation: %v", statErr)
	}
	if s, _ := state.Load(repo); len(s.Worktrees) != 1 {
		t.Fatalf("state has %d entries, want 1", len(s.Worktrees))
	}
}

func TestTemplateSaveOverwriteNeedsForceWithoutInput(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	setupIntegrationRepo(t, baseConfig())
	if _, err := captureStdout(t, func() error { return runTemplateSave(templateSaveCmd, []string{"t1"}) }); err != nil {
		t.Fatal(err)
	}
	noInput(t)

	_, err := captureStdout(t, func() error { return runTemplateSave(templateSaveCmd, []string{"t1"}) })
	if err == nil || !strings.Contains(err.Error(), "--force") {
		t.Fatalf("err = %v, want confirmation error naming --force", err)
	}

	if err := templateSaveCmd.Flags().Set("force", "true"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = templateSaveCmd.Flags().Set("force", "false") })
	if _, err := captureStdout(t, func() error { return runTemplateSave(templateSaveCmd, []string{"t1"}) }); err != nil {
		t.Fatalf("--force overwrite failed: %v", err)
	}
}

func TestAdoptWithSeveralOrphansAndNoInputFails(t *testing.T) {
	repo := setupIntegrationRepo(t, baseConfig())
	addOrphan(t, repo, "orphan-one")
	addOrphan(t, repo, "orphan-two")
	noInput(t)

	_, err := captureStdout(t, func() error { return runAdopt(adoptCmd, nil) })
	if err == nil || !strings.Contains(err.Error(), "grove adopt <branch-or-path>") {
		t.Fatalf("err = %v, want guidance to pass a branch or path", err)
	}
	if s, _ := state.Load(repo); len(s.Worktrees) != 0 {
		t.Fatalf("an orphan was adopted: %d entries", len(s.Worktrees))
	}
}

func answers(t *testing.T, input string) {
	t.Helper()
	reader = bufio.NewReader(strings.NewReader(input))
	t.Cleanup(func() { reader = nil })
}

func setInitFlags(t *testing.T, yes, force bool) {
	t.Helper()
	initYes, initForce, initTemplate = yes, force, ""
	t.Cleanup(func() { initYes, initForce, initTemplate = false, false, "" })
}

func setCmdFlag(t *testing.T, cmd *cobra.Command, name, value string) {
	t.Helper()
	if err := cmd.Flags().Set(name, value); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Flags().Set(name, cmd.Flags().Lookup(name).DefValue) })
}

func inEmptyDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	orig, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(orig) })
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	return dir
}

func mustRead(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func wantConfirmationError(t *testing.T, err error, flag string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), "confirmation unavailable") || !strings.Contains(err.Error(), flag) {
		t.Fatalf("err = %v, want confirmation error naming %s", err, flag)
	}
}

func TestTemplateApplyOverwrite(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir := setupIntegrationRepo(t, baseConfig())
	if err := templates.Save("tpl", config.Config{WorktreeDir: "../", Prefix: "from-template"}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, config.FileName)
	before := mustRead(t, path)
	apply := func() (string, error) {
		return captureStdout(t, func() error { return runTemplateApply(templateApplyCmd, []string{"tpl"}) })
	}

	noInput(t)
	_, err := apply()
	wantConfirmationError(t, err, "--force")
	if mustRead(t, path) != before {
		t.Fatal(".groverc.json changed without confirmation")
	}

	answers(t, "n\n")
	out, err := apply()
	if err != nil || !strings.Contains(out, "Aborted.") {
		t.Fatalf("err=%v out=%q, want Aborted. and no error", err, out)
	}
	if mustRead(t, path) != before {
		t.Fatal(".groverc.json changed after answering n")
	}

	noInput(t)
	setCmdFlag(t, templateApplyCmd, "force", "true")
	if _, err := apply(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(mustRead(t, path), "from-template") {
		t.Fatal("--force did not apply the template")
	}
}

func TestSkillInstallOverwriteConfirmation(t *testing.T) {
	tmp := t.TempDir()
	resetSkillFlags(t)
	SkillContent = "new"
	t.Cleanup(func() { SkillContent = "" })
	skillDirFlag = tmp
	target := filepath.Join(tmp, "grove", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}

	noInput(t)
	wantConfirmationError(t, runSkillInstall(nil, nil), "--force")
	if mustRead(t, target) != "old" {
		t.Fatal("skill overwritten without confirmation")
	}

	answers(t, "n\n")
	if err := runSkillInstall(nil, nil); err != nil {
		t.Fatalf("answering n returned %v, want nil", err)
	}
	if mustRead(t, target) != "old" {
		t.Fatal("skill overwritten after answering n")
	}

	noInput(t)
	skillForceFlag = true
	if err := runSkillInstall(nil, nil); err != nil {
		t.Fatal(err)
	}
	if mustRead(t, target) != "new" {
		t.Fatal("--force did not overwrite the skill")
	}
}

func TestSkillUninstallConfirmation(t *testing.T) {
	tmp := t.TempDir()
	resetSkillFlags(t)
	skillDirFlag = tmp
	groveDir := filepath.Join(tmp, "grove")
	if err := os.MkdirAll(groveDir, 0o755); err != nil {
		t.Fatal(err)
	}

	noInput(t)
	wantConfirmationError(t, runSkillUninstall(nil, nil), "--force")
	if _, err := os.Stat(groveDir); err != nil {
		t.Fatalf("skill removed without confirmation: %v", err)
	}

	answers(t, "n\n")
	if err := runSkillUninstall(nil, nil); err != nil {
		t.Fatalf("answering n returned %v, want nil", err)
	}
	if _, err := os.Stat(groveDir); err != nil {
		t.Fatalf("skill removed after answering n: %v", err)
	}

	noInput(t)
	skillForceFlag = true
	if err := runSkillUninstall(nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(groveDir); !os.IsNotExist(err) {
		t.Fatalf("--force did not remove the skill: %v", err)
	}
}

func TestAnalyzeApplyConfirmation(t *testing.T) {
	dir := setupIntegrationRepo(t, baseConfig())
	for name, content := range map[string]string{"package.json": "{}", "pnpm-lock.yaml": ""} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "node_modules"), 0755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, config.FileName)
	before := mustRead(t, path)
	analyzeApply, analyzeDryRun, analyzeJSON, analyzeClean = true, false, false, false
	t.Cleanup(func() { analyzeApply, analyzeYes = false, false })
	run := func() (string, error) {
		return captureStdout(t, func() error { return runAnalyze(analyzeCmd, nil) })
	}

	noInput(t)
	analyzeYes = false
	_, err := run()
	wantConfirmationError(t, err, "--yes")
	if mustRead(t, path) != before {
		t.Fatal(".groverc.json changed without confirmation")
	}

	answers(t, "n\n")
	out, err := run()
	if err != nil || !strings.Contains(out, "aborted") {
		t.Fatalf("err=%v out=%q, want aborted and no error", err, out)
	}
	if mustRead(t, path) != before {
		t.Fatal(".groverc.json changed after answering n")
	}

	noInput(t)
	analyzeYes = true
	if _, err := run(); err != nil {
		t.Fatal(err)
	}
	if mustRead(t, path) == before {
		t.Fatal("--yes did not apply the suggestions")
	}
}

func TestInitWithoutInputFailsWithoutWriting(t *testing.T) {
	dir := inEmptyDir(t)
	noInput(t)
	setInitFlags(t, false, false)

	_, err := captureStdout(t, func() error { return runInit(initCmd, nil) })
	if err == nil || !strings.Contains(err.Error(), "--yes") || !strings.Contains(err.Error(), "--template <name>") {
		t.Fatalf("err = %v, want error naming --yes and --template <name>", err)
	}
	if _, statErr := os.Stat(filepath.Join(dir, config.FileName)); !os.IsNotExist(statErr) {
		t.Fatalf(".groverc.json was created without answers: %v", statErr)
	}
}

func TestInitYesCreatesConfigAndAgentsFile(t *testing.T) {
	dir := inEmptyDir(t)
	noInput(t)
	setInitFlags(t, true, false)

	if _, err := captureStdout(t, func() error { return runInit(initCmd, nil) }); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Prefix != filepath.Base(dir) {
		t.Fatalf("prefix = %q, want %q", cfg.Prefix, filepath.Base(dir))
	}
	if !strings.Contains(mustRead(t, filepath.Join(dir, "AGENTS.md")), "## Grove") {
		t.Fatal("AGENTS.md has no Grove section")
	}
}

func TestInitEmptyAnswersKeepDefaults(t *testing.T) {
	dir := inEmptyDir(t)
	answers(t, strings.Repeat("\n", 7))
	setInitFlags(t, false, false)

	if _, err := captureStdout(t, func() error { return runInit(initCmd, nil) }); err != nil {
		t.Fatal(err)
	}
	if cfg, err := config.Load(dir); err != nil || cfg.Prefix != filepath.Base(dir) {
		t.Fatalf("cfg=%+v err=%v, want default prefix", cfg, err)
	}
}

func TestInitOverwriteConfirmation(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := templates.Save("tpl", config.Config{WorktreeDir: "../", Prefix: "from-template"}); err != nil {
		t.Fatal(err)
	}
	dir := setupIntegrationRepo(t, baseConfig())
	path := filepath.Join(dir, config.FileName)
	before := mustRead(t, path)
	run := func(template string) (string, error) {
		initTemplate = template
		return captureStdout(t, func() error { return runInit(initCmd, nil) })
	}

	for _, template := range []string{"", "tpl"} {
		setInitFlags(t, true, false)
		noInput(t)
		_, err := run(template)
		wantConfirmationError(t, err, "--force")

		setInitFlags(t, true, false)
		answers(t, "n\n")
		out, err := run(template)
		if err != nil || !strings.Contains(out, "Aborted.") {
			t.Fatalf("template %q: err=%v out=%q, want Aborted. and no error", template, err, out)
		}
		if mustRead(t, path) != before {
			t.Fatalf("template %q: .groverc.json changed without confirmation", template)
		}
	}

	setInitFlags(t, false, true)
	noInput(t)
	if _, err := run("tpl"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(mustRead(t, path), "from-template") {
		t.Fatal("--force --template did not overwrite .groverc.json")
	}
}

func TestTemplateListJSON(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	setCmdFlag(t, templateListCmd, "json", "true")
	type listOut struct {
		Dir       string   `json:"dir"`
		Templates []string `json:"templates"`
	}
	list := func() (string, listOut) {
		out, err := captureStdout(t, func() error { return runTemplateList(templateListCmd, nil) })
		if err != nil {
			t.Fatal(err)
		}
		var got listOut
		if err := json.Unmarshal([]byte(out), &got); err != nil {
			t.Fatalf("output is not JSON: %v\n%s", err, out)
		}
		return out, got
	}

	out, got := list()
	if !strings.Contains(out, `"templates": []`) || got.Dir == "" {
		t.Fatalf("empty list output = %s, want an empty array and a dir", out)
	}

	for _, name := range []string{"a", "b"} {
		if err := templates.Save(name, config.Config{WorktreeDir: "../"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, got = list(); !reflect.DeepEqual(got.Templates, []string{"a", "b"}) {
		t.Fatalf("templates = %v, want [a b]", got.Templates)
	}
}

func TestTemplateShowAcceptsJSONFlag(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := templates.Save("a", config.Config{WorktreeDir: "../", Prefix: "p"}); err != nil {
		t.Fatal(err)
	}
	setCmdFlag(t, templateShowCmd, "json", "true")

	out, err := captureStdout(t, func() error { return runTemplateShow(templateShowCmd, []string{"a"}) })
	if err != nil {
		t.Fatal(err)
	}
	var got config.Config
	if err := json.Unmarshal([]byte(out), &got); err != nil || got.Prefix != "p" {
		t.Fatalf("out=%s err=%v, want the template as JSON", out, err)
	}
}

func TestSkillPathJSON(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	resetSkillFlags(t)
	setCmdFlag(t, skillPathCmd, "json", "true")
	installed := filepath.Join(home, ".claude", "skills", "grove", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(installed), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(installed, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, ".agents"), 0o755); err != nil {
		t.Fatal(err)
	}

	out, err := captureStdout(t, func() error { return runSkillPath(skillPathCmd, nil) })
	if err != nil {
		t.Fatal(err)
	}
	var got []struct{ Target, Path, Status string }
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("output is not JSON: %v\n%s", err, out)
	}
	want := []struct{ Target, Path, Status string }{
		{"claude", installed, "installed"},
		{"codex", filepath.Join(home, ".agents", "skills", "grove", "SKILL.md"), "detected"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}

	if err := os.RemoveAll(filepath.Join(home, ".agents")); err != nil {
		t.Fatal(err)
	}
	out, err = captureStdout(t, func() error { return runSkillPath(skillPathCmd, nil) })
	if err != nil || !strings.Contains(out, `"status": "not-installed"`) {
		t.Fatalf("err=%v out=%s, want a not-installed entry", err, out)
	}
}
