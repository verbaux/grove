package cmd

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/verbaux/grove/internal/config"
	"github.com/verbaux/grove/internal/state"
)

func TestComposeProjectName(t *testing.T) {
	cases := []struct{ prefix, alias, want string }{
		{"myapp", "auth", "myapp-auth"},
		{"MyApp", "Feat_X", "myapp-feat_x"},
		{"my.app", "pr-12", "my-app-pr-12"},
		{"", "auth", "auth"},
		{".hidden", "x", "hidden-x"},
	}
	for _, c := range cases {
		if got := composeProjectName(c.prefix, c.alias); got != c.want {
			t.Errorf("composeProjectName(%q, %q) = %q, want %q", c.prefix, c.alias, got, c.want)
		}
	}
}

func TestCreateSetsComposeProjectAndPortEnv(t *testing.T) {
	dir := setupIntegrationRepo(t, config.Config{
		WorktreeDir:    "wts",
		Prefix:         "Shop",
		PortEnv:        []string{"PORT"},
		ComposeProject: true,
		AfterCreate:    []string{`echo "$COMPOSE_PROJECT_NAME" > hook-compose`},
	})
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("PORT=3000\nHOST=x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	setCreateJSONFlags(t)
	out, err := captureStdout(t, func() error {
		return runCreate(createCmd, []string{"feature/cart"})
	})
	if err != nil {
		t.Fatal(err)
	}
	s, err := state.Load(dir)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	entry := s.Worktrees["cart"]

	hook, err := os.ReadFile(filepath.Join(entry.Path, "hook-compose"))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(hook)); got != "shop-cart" {
		t.Fatalf("COMPOSE_PROJECT_NAME in hook = %q, want shop-cart", got)
	}
	env, err := os.ReadFile(filepath.Join(entry.Path, ".env"))
	if err != nil {
		t.Fatal(err)
	}
	if want := "PORT=" + strconv.Itoa(entry.Port) + "\nHOST=x\n"; string(env) != want {
		t.Fatalf(".env = %q, want %q", env, want)
	}
	main, _ := os.ReadFile(filepath.Join(dir, ".env"))
	if string(main) != "PORT=3000\nHOST=x\n" {
		t.Fatalf("main .env changed: %q", main)
	}

	t.Setenv("COMPOSE_PROJECT_NAME", "inherited")
	_, execEnv, err := execTarget(dir, "cart")
	if err != nil {
		t.Fatal(err)
	}
	if got := envValues(execEnv, "COMPOSE_PROJECT_NAME"); !slices.Equal(got, []string{"shop-cart"}) {
		t.Fatalf("exec COMPOSE_PROJECT_NAME = %v, want [shop-cart]", got)
	}
	_, mainEnv, err := execTarget(dir, "1")
	if err != nil {
		t.Fatal(err)
	}
	if got := envValues(mainEnv, "COMPOSE_PROJECT_NAME"); !slices.Equal(got, []string{"inherited"}) {
		t.Fatalf("main worktree COMPOSE_PROJECT_NAME = %v, want [inherited]", got)
	}

	// An unreadable config must not stop exec.
	if err := os.WriteFile(filepath.Join(dir, config.FileName), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, brokenEnv, err := execTarget(dir, "cart")
	if err != nil {
		t.Fatalf("exec with broken config: %v", err)
	}
	if got := envValues(brokenEnv, "GROVE_ALIAS"); !slices.Equal(got, []string{"cart"}) {
		t.Fatalf("GROVE_ALIAS = %v, want [cart]", got)
	}
	if got := envValues(brokenEnv, "COMPOSE_PROJECT_NAME"); !slices.Equal(got, []string{"inherited"}) {
		t.Fatalf("COMPOSE_PROJECT_NAME with broken config = %v, want [inherited]", got)
	}
}

func TestExecLeavesInheritedComposeProjectWithoutOptIn(t *testing.T) {
	dir := setupIntegrationRepo(t, config.Config{WorktreeDir: "../", Prefix: "ex", Symlink: []string{}})
	createName, createFrom, createDetach, createJSON = "", "", false, false
	if err := runCreate(createCmd, []string{"feature/plain"}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMPOSE_PROJECT_NAME", "mine")
	_, env, err := execTarget(dir, "plain")
	if err != nil {
		t.Fatal(err)
	}
	if got := envValues(env, "COMPOSE_PROJECT_NAME"); !slices.Equal(got, []string{"mine"}) {
		t.Fatalf("COMPOSE_PROJECT_NAME = %v, want [mine]", got)
	}
}

func TestCreateRollsBackWhenSettingEnvPortFails(t *testing.T) {
	dir := setupIntegrationRepo(t, config.Config{
		WorktreeDir: "../",
		Prefix:      "testproject",
		Symlink:     []string{},
		PortEnv:     []string{"PORT"},
	})
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("PORT=3000\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	orig := setEnvVars
	setEnvVars = func(string, []string, map[string]string) error { return errors.New("boom") }
	t.Cleanup(func() { setEnvVars = orig })
	createName, createFrom, createDetach, createJSON = "", "", false, false

	if err := runCreate(createCmd, []string{"feature/env-fail"}); err == nil {
		t.Fatal("expected runCreate to fail when setting the port fails")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "testproject-env-fail")); !os.IsNotExist(err) {
		t.Errorf("worktree directory still exists after rollback, stat err: %v", err)
	}
	s, err := state.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if s.AliasExists("env-fail") {
		t.Error("alias still present in state.json after rollback")
	}
	if branchExistsIn(t, dir, "feature/env-fail") {
		t.Error("branch created by create still exists after rollback")
	}
}

func TestSyncSetsPortInCopiedEnvOnly(t *testing.T) {
	dir := setupIntegrationRepo(t, config.Config{WorktreeDir: "../", Prefix: "sp", Symlink: []string{}})
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("PORT=3000\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	createName, createFrom, createDetach, createJSON = "", "", false, false
	if err := runCreate(createCmd, []string{"feature/sp"}); err != nil {
		t.Fatal(err)
	}
	s, err := state.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	entry := s.Worktrees["sp"]
	// Drop the copy and add a second env file, then enable portEnv.
	if err := os.Remove(filepath.Join(entry.Path, ".env")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".env.local"), []byte("PORT=3000\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(entry.Path, ".env.local"), []byte("PORT=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := config.Save(dir, config.Config{WorktreeDir: "../", Prefix: "sp", Symlink: []string{}, PortEnv: []string{"PORT"}}); err != nil {
		t.Fatal(err)
	}
	syncHooks, syncJSON, syncReattach = false, false, false
	if _, err := captureStdout(t, func() error { return runSync(syncCmd, []string{"sp"}) }); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(entry.Path, ".env")); string(got) != "PORT="+strconv.Itoa(entry.Port)+"\n" {
		t.Fatalf("copied .env = %q", got)
	}
	if got, _ := os.ReadFile(filepath.Join(entry.Path, ".env.local")); string(got) != "PORT=1\n" {
		t.Fatalf("existing .env.local = %q, want unchanged", got)
	}
}

func TestSetCopiedEnvPortRemovesCopiesOnFailure(t *testing.T) {
	wt := t.TempDir()
	if err := os.WriteFile(filepath.Join(wt, ".env"), []byte("PORT=3000\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{PortEnv: []string{"PORT"}}
	entry := state.WorktreeEntry{Path: wt, Port: 4000}

	// The second file is missing, so the rewrite fails after the first succeeds.
	if err := setCopiedEnvPort(cfg, entry, []string{".env", ".env.missing"}); err == nil {
		t.Fatal("expected an error")
	}
	if _, err := os.Stat(filepath.Join(wt, ".env")); !os.IsNotExist(err) {
		t.Fatalf(".env should be removed so the next sync copies it again, stat err: %v", err)
	}
}

func TestReviewAndRemoveHooksGetComposeProject(t *testing.T) {
	dir := setupIntegrationRepo(t, config.Config{
		WorktreeDir:    "../",
		Prefix:         "Rv",
		Symlink:        []string{},
		ComposeProject: true,
		BeforeRemove:   config.HookCommands{`echo "$COMPOSE_PROJECT_NAME" > "$(dirname "$GROVE_PATH")/before-compose.txt"`},
		AfterRemove:    config.HookCommands{`echo "$COMPOSE_PROJECT_NAME" > "$GROVE_PATH.after-compose.txt"`},
	})
	if out, err := exec.Command("git", "-C", dir, "branch", "feature/pr").CombinedOutput(); err != nil {
		t.Fatalf("git branch: %s", out)
	}
	if out, err := exec.Command("git", "-C", dir, "remote", "add", "origin", dir).CombinedOutput(); err != nil {
		t.Fatalf("git remote: %s", out)
	}
	bin := t.TempDir()
	stubTool(t, bin, "gh", `echo '{"headRefName":"feature/pr","number":7,"title":"T","isCrossRepository":false}'`)
	prependPath(t, bin)
	reviewName, reviewJSON = "", true
	t.Cleanup(func() { reviewJSON = false })
	if _, err := captureStdout(t, func() error { return runReviewCheckout("7") }); err != nil {
		t.Fatal(err)
	}
	s, err := state.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	entry := s.Worktrees["pr-7"]

	removeForce = false
	if err := runRemove(removeCmd, []string{"pr-7"}); err != nil {
		t.Fatal(err)
	}
	for name, path := range map[string]string{
		"beforeRemove": filepath.Join(filepath.Dir(entry.Path), "before-compose.txt"),
		"afterRemove":  entry.Path + ".after-compose.txt",
	} {
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if strings.TrimSpace(string(got)) != "rv-pr-7" {
			t.Fatalf("%s COMPOSE_PROJECT_NAME = %q, want rv-pr-7", name, got)
		}
	}
}

func envValues(env []string, name string) []string {
	var out []string
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, name+"="); ok {
			out = append(out, v)
		}
	}
	return out
}
