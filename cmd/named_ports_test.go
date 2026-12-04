package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/verbaux/grove/internal/config"
	"github.com/verbaux/grove/internal/git"
	"github.com/verbaux/grove/internal/ports"
	"github.com/verbaux/grove/internal/processes"
	"github.com/verbaux/grove/internal/state"
)

func namedPortsConfig() config.Config {
	return config.Config{
		WorktreeDir: "wts",
		Prefix:      "p",
		Symlink:     []string{},
		PortRange:   &config.PortRange{Min: 4000, Max: 4099},
		PortEnv:     []string{"PORT"},
		Ports:       map[string][]string{"api": {"API_PORT"}, "db": {}},
		AfterCreate: config.Commands(`echo "$GROVE_PORT $GROVE_PORT_API $GROVE_PORT_DB" > hook-ports`),
	}
}

func TestCreateAssignsNamedPorts(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir := setupIntegrationRepo(t, namedPortsConfig())
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("PORT=1\nAPI_PORT=2\nOTHER=3\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	apiHash := ports.ForAlias("np/api", 4000, 4099)
	dbHash := ports.ForAlias("np/db", 4000, 4099)
	// Another worktree holds the db hash port as a named port.
	if err := state.Save(dir, state.State{Worktrees: map[string]state.WorktreeEntry{
		"other": {Branch: "feature/other", Path: filepath.Join(dir, "other"), Port: 4099, Ports: map[string]int{"x": dbHash}},
	}}); err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	stubTool(t, bin, "lsof", fmt.Sprintf("printf 'p1\\ncnode\\nn*:%d\\n'", apiHash))
	prependPath(t, bin)
	setCreateJSONFlags(t)

	out, err := captureStdout(t, func() error { return runCreate(createCmd, []string{"feature/np"}) })
	if err != nil {
		t.Fatal(err)
	}
	var result createResult
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, out)
	}
	api, db := result.Ports["api"], result.Ports["db"]
	if api == 0 || db == 0 || api == apiHash || db == dbHash || api == db || api == result.Port || db == result.Port {
		t.Fatalf("ports: primary %d, named %v; api hash %d listens, db hash %d is in state", result.Port, result.Ports, apiHash, dbHash)
	}

	s, err := state.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Worktrees["np"].Ports; got["api"] != api || got["db"] != db || len(got) != 2 {
		t.Fatalf("state ports = %v, want %v", got, result.Ports)
	}
	hook, err := os.ReadFile(filepath.Join(result.Path, "hook-ports"))
	if err != nil {
		t.Fatal(err)
	}
	if want := fmt.Sprintf("%d %d %d", result.Port, api, db); strings.TrimSpace(string(hook)) != want {
		t.Fatalf("hook env = %q, want %q", hook, want)
	}
	env, err := os.ReadFile(filepath.Join(result.Path, ".env"))
	if err != nil {
		t.Fatal(err)
	}
	if want := fmt.Sprintf("PORT=%d\nAPI_PORT=%d\nOTHER=3\n", result.Port, api); string(env) != want {
		t.Fatalf(".env = %q, want %q", env, want)
	}
}

func TestCreateRollsBackWhenNamedPortsDoNotFit(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	cfg := namedPortsConfig()
	cfg.PortRange = &config.PortRange{Min: 4000, Max: 4001}
	dir := setupIntegrationRepo(t, cfg)
	bin := t.TempDir()
	stubTool(t, bin, "lsof", "printf ''")
	prependPath(t, bin)
	setCreateJSONFlags(t)

	err := runCreate(createCmd, []string{"feature/full"})
	if err == nil || !strings.Contains(err.Error(), "no free ports") {
		t.Fatalf("error = %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "wts")); !os.IsNotExist(err) {
		t.Fatalf("worktreeDir exists or stat failed: %v", err)
	}
	if branchExistsIn(t, dir, "feature/full") {
		t.Fatal("branch was created")
	}
	if s, _ := state.Load(dir); len(s.Worktrees) != 0 {
		t.Fatalf("state = %v, want empty", s.Worktrees)
	}
}

func TestExecTargetSetsNamedPortsAndDropsInheritedOnes(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	cfg := namedPortsConfig()
	cfg.AfterCreate = nil
	dir := setupIntegrationRepo(t, cfg)
	bin := t.TempDir()
	stubTool(t, bin, "lsof", "printf ''")
	prependPath(t, bin)
	createName, createFrom, createDetach, createJSON = "", "", false, false
	if _, err := captureStdout(t, func() error { return runCreate(createCmd, []string{"feature/ex"}) }); err != nil {
		t.Fatal(err)
	}
	s, err := state.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	entry := s.Worktrees["ex"]
	t.Setenv("GROVE_PORT_API", "1")
	t.Setenv("GROVE_PORT_STALE", "2")

	_, env, err := execTarget(dir, "ex")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"GROVE_ALIAS=ex",
		"GROVE_BRANCH=feature/ex",
		"GROVE_PATH=" + entry.Path,
		fmt.Sprintf("GROVE_PORT=%d", entry.Port),
		fmt.Sprintf("GROVE_PORT_API=%d", entry.Ports["api"]),
		fmt.Sprintf("GROVE_PORT_DB=%d", entry.Ports["db"]),
	}
	if got := groveVars(env); !slices.Equal(got, want) {
		t.Fatalf("GROVE_* env = %v, want %v", got, want)
	}
}

func TestSyncSetsNamedPortInCopiedEnv(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	cfg := namedPortsConfig()
	cfg.AfterCreate = nil
	dir := setupIntegrationRepo(t, cfg)
	bin := t.TempDir()
	stubTool(t, bin, "lsof", "printf ''")
	prependPath(t, bin)
	createName, createFrom, createDetach, createJSON = "", "", false, false
	if _, err := captureStdout(t, func() error { return runCreate(createCmd, []string{"feature/sy"}) }); err != nil {
		t.Fatal(err)
	}
	s, err := state.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	entry := s.Worktrees["sy"]
	if err := os.WriteFile(filepath.Join(dir, ".env.local"), []byte("API_PORT=2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	syncHooks, syncJSON, syncReattach = false, false, false
	if _, err := captureStdout(t, func() error { return runSync(syncCmd, []string{"sy"}) }); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(entry.Path, ".env.local"))
	if err != nil {
		t.Fatal(err)
	}
	if want := fmt.Sprintf("API_PORT=%d\n", entry.Ports["api"]); string(got) != want {
		t.Fatalf(".env.local = %q, want %q", got, want)
	}
}

func TestAdoptAllocatesNamedPorts(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := setupIntegrationRepo(t, baseConfig())
	cfg := baseConfig()
	cfg.Ports = map[string][]string{"api": nil}
	parent, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(parent, "adopted")
	if _, err := git.AddWorktree(path, "feature/adopted", ""); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = git.RemoveWorktree(path, true) })

	port, named, err := adoptWorktree(root, cfg, orphanWorktree{Path: path, Branch: "feature/adopted"}, "adopted")
	if err != nil {
		t.Fatal(err)
	}
	if named["api"] == 0 || named["api"] == port {
		t.Fatalf("port %d, named %v", port, named)
	}
	s, err := state.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Worktrees["adopted"].Ports["api"]; got != named["api"] {
		t.Fatalf("state api port = %d, want %d", got, named["api"])
	}
}

func TestPortCollisionChecksIncludeNamedPorts(t *testing.T) {
	s := state.State{Worktrees: map[string]state.WorktreeEntry{
		"a": {Branch: "a", Path: "/a", Port: 4000, Ports: map[string]int{"api": 4005}},
		"b": {Branch: "b", Path: "/b", Port: 4005},
		"c": {Branch: "c", Path: "/c", Port: 4010},
	}}
	diags := diagPortCollisions(s)
	if len(diags) != 1 || diags[0].Level != levelError || !strings.Contains(diags[0].Message, "port collision on 4005: [a b]") {
		t.Fatalf("diagnostics = %+v", diags)
	}

	counts := map[int]int{}
	for _, entry := range s.Worktrees {
		for _, p := range entry.AssignedPorts() {
			counts[p]++
		}
	}
	if got := portStatus(s.Worktrees["a"], counts); got != "collision on 4005" {
		t.Fatalf("portStatus(a) = %q", got)
	}
	if got := portStatus(s.Worktrees["c"], counts); got != "4010" {
		t.Fatalf("portStatus(c) = %q", got)
	}
}

func TestMissingNamedPortsAreReported(t *testing.T) {
	cfg := config.Config{Ports: map[string][]string{"api": nil, "db": nil}}
	s := state.State{Worktrees: map[string]state.WorktreeEntry{
		"old": {Branch: "o", Path: "/o", Port: 4000},
		"new": {Branch: "n", Path: "/n", Port: 4001, Ports: map[string]int{"api": 4002, "db": 4003}},
	}}
	diags := diagMissingPorts(cfg, s)
	if len(diags) != 1 || diags[0].Level != levelWarn || !strings.Contains(diags[0].Message, `"old" has no port for api, db`) {
		t.Fatalf("diagnostics = %+v", diags)
	}

	info := whyPortInfo(cfg, "old", 4000, nil)
	if len(info.Named) != 2 || info.Named[0].Name != "api" || info.Named[0].Source != "unassigned" || info.Named[0].Value != 0 {
		t.Fatalf("why named ports = %+v", info.Named)
	}
	if info.Named[0].RemovedFromConfig {
		t.Fatal("a configured port is marked as removed from config")
	}
	info = whyPortInfo(config.Config{}, "new", 4001, map[string]int{"api": ports.ForAlias("new/api", 3001, 3999)})
	if len(info.Named) != 1 || info.Named[0].Source != "hash" || !info.Named[0].RemovedFromConfig {
		t.Fatalf("why named ports = %+v", info.Named)
	}
	if got := describeWhyNamedPort(info.Named[0], "new", info); !strings.Contains(got, "removed from config") {
		t.Fatalf("why text = %q", got)
	}
}

func TestBuildPSReportsNamedPorts(t *testing.T) {
	s := state.State{Worktrees: map[string]state.WorktreeEntry{
		"auth": {Branch: "feature/auth", Path: "/tmp/auth", Port: 3487, Ports: map[string]int{"db": 3489, "api": 3488}},
	}}
	snapshot := processes.Snapshot{Source: "lsof", Listeners: map[int][]processes.Listener{3488: {{PID: 7, Command: "api"}}}}

	result := buildPS(s, snapshot)
	row := result.Worktrees[0]
	if row.Status != "stopped" || len(row.Ports) != 2 {
		t.Fatalf("row = %+v", row)
	}
	if row.Ports[0].Name != "api" || row.Ports[0].Status != "running" || row.Ports[0].Listeners[0].PID != 7 {
		t.Fatalf("api = %+v", row.Ports[0])
	}
	if row.Ports[1].Name != "db" || row.Ports[1].Status != "stopped" {
		t.Fatalf("db = %+v", row.Ports[1])
	}
	table := renderPSTable(result.Worktrees)
	if !strings.Contains(table, "3488/api") || !strings.Contains(table, "3489/db") {
		t.Fatalf("table does not list named ports:\n%s", table)
	}
}

func TestNamedPortsInJSONOutputAndRemoveHooks(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	hookOut := filepath.Join(t.TempDir(), "before-remove-api")
	cfg := namedPortsConfig()
	cfg.AfterCreate = nil
	cfg.BeforeRemove = config.Commands(fmt.Sprintf(`echo "$GROVE_PORT_API" > '%s'`, hookOut))
	dir := setupIntegrationRepo(t, cfg)
	bin := t.TempDir()
	stubTool(t, bin, "lsof", "printf ''")
	prependPath(t, bin)
	if _, err := captureStdout(t, func() error { return createWithFlags(t, "feature/js", "js") }); err != nil {
		t.Fatal(err)
	}
	s, err := state.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	named := s.Worktrees["js"].Ports
	wantPorts := map[string]any{"api": float64(named["api"]), "db": float64(named["db"])}
	// An entry from before the ports key existed.
	if err := state.Update(dir, func(latest *state.State) error {
		return latest.Add("old", "feature/old", filepath.Join(dir, "old"), 4099)
	}); err != nil {
		t.Fatal(err)
	}

	if err := listCmd.Flags().Set("json", "true"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listCmd.Flags().Set("json", "false") })
	out, err := captureStdout(t, func() error { return runList(listCmd, nil) })
	if err != nil {
		t.Fatal(err)
	}
	listed := 0
	var rows []map[string]any
	if err := json.Unmarshal([]byte(out), &rows); err != nil {
		t.Fatalf("list JSON: %v\n%s", err, out)
	}
	for _, row := range rows {
		got, has := row["ports"]
		switch row["name"] {
		case "js":
			listed++
			if !reflect.DeepEqual(got, wantPorts) {
				t.Fatalf("list js ports = %v, want %v", got, wantPorts)
			}
		default:
			if has {
				t.Fatalf("list row %v has ports", row)
			}
		}
	}

	if listed != 1 {
		t.Fatalf("list JSON has %d js rows, want 1:\n%s", listed, out)
	}

	statusJSON = true
	t.Cleanup(func() { statusJSON = false })
	out, _, err = runJSON(t, func() error { return runStatus(statusCmd, nil) })
	if err != nil {
		t.Fatal(err)
	}
	var status struct {
		Worktrees []map[string]any `json:"worktrees"`
	}
	if err := json.Unmarshal([]byte(out), &status); err != nil {
		t.Fatalf("status JSON: %v\n%s", err, out)
	}
	seen := 0
	for _, row := range status.Worktrees {
		switch row["alias"] {
		case "js":
			seen++
			if !reflect.DeepEqual(row["ports"], wantPorts) || row["missingPorts"] != nil {
				t.Fatalf("status js = %v", row)
			}
		case "old":
			seen++
			if row["ports"] != nil || !reflect.DeepEqual(row["missingPorts"], []any{"api", "db"}) {
				t.Fatalf("status old = %v", row)
			}
		}
	}

	if seen != 2 {
		t.Fatalf("status JSON has %d of the js and old rows, want 2:\n%s", seen, out)
	}

	renameJSON = true
	t.Cleanup(func() { renameJSON = false })
	out, err = captureStdout(t, func() error { return runRename(renameCmd, []string{"js", "js2"}) })
	if err != nil {
		t.Fatal(err)
	}
	if m := decodeObject(t, out); !reflect.DeepEqual(m["ports"], wantPorts) {
		t.Fatalf("rename JSON = %v", m)
	}

	setRemoveFlags(t, true, false, false)
	out, _, err = runJSON(t, func() error { return runRemove(removeCmd, []string{"js2"}) })
	if err != nil {
		t.Fatal(err)
	}
	if m := decodeObject(t, out); !reflect.DeepEqual(m["ports"], wantPorts) {
		t.Fatalf("remove JSON = %v", m)
	}
	hook, err := os.ReadFile(hookOut)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(hook)); got != fmt.Sprint(named["api"]) {
		t.Fatalf("beforeRemove GROVE_PORT_API = %q, want %d", got, named["api"])
	}
}
