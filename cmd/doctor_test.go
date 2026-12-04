package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/verbaux/grove/internal/config"
	"github.com/verbaux/grove/internal/git"
	"github.com/verbaux/grove/internal/state"
)

func TestDoctorJSON(t *testing.T) {
	setupIntegrationRepo(t, config.Config{})
	doctorJSON = true
	t.Cleanup(func() { doctorJSON = false })

	out, err := captureStdout(t, func() error {
		return runDoctor(doctorCmd, nil)
	})
	if err != nil {
		t.Fatal(err)
	}

	var result struct {
		OK          bool `json:"ok"`
		Diagnostics []struct {
			Level   string `json:"level"`
			Message string `json:"message"`
		} `json:"diagnostics"`
	}
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatalf("doctor --json output is not valid JSON: %v\n%s", err, out)
	}
	if !result.OK {
		t.Fatalf("expected doctor JSON ok=true, got %+v", result)
	}
	if len(result.Diagnostics) == 0 {
		t.Fatal("expected diagnostics in JSON output")
	}
	if result.Diagnostics[0].Level == "" || result.Diagnostics[0].Message == "" {
		t.Fatalf("expected level and message in first diagnostic, got %+v", result.Diagnostics[0])
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal([]byte(out), &raw); err != nil {
		t.Fatal(err)
	}
	if _, ok := raw["fixes"]; ok {
		t.Fatalf("read-only doctor JSON unexpectedly contains fixes: %s", out)
	}
}

func TestDoctorFixRemovesStaleStateAndReportsJSON(t *testing.T) {
	root := setupIntegrationRepo(t, config.Config{})
	s := state.State{Worktrees: map[string]state.WorktreeEntry{
		"stale": {
			Branch:  "feature/stale",
			Path:    filepath.Join(root, "missing-worktree"),
			Port:    3123,
			Created: time.Now(),
		},
	}}
	if err := state.Save(root, s); err != nil {
		t.Fatal(err)
	}

	doctorJSON = true
	doctorFixMode = true
	t.Cleanup(func() {
		doctorJSON = false
		doctorFixMode = false
	})

	out, err := captureStdout(t, func() error {
		return runDoctor(doctorCmd, nil)
	})
	if err != nil {
		t.Fatal(err)
	}

	var result doctorJSONResult
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatalf("doctor --fix --json output is not valid JSON: %v\n%s", err, out)
	}
	if !result.OK {
		t.Fatalf("result = %+v", result)
	}
	if len(result.Fixes) != 1 {
		t.Fatalf("fixes = %+v, want one stale-state fix", result.Fixes)
	}
	fix := result.Fixes[0]
	if fix.Action != "remove-stale-state" || fix.Target != "stale" || fix.Status != "fixed" {
		t.Fatalf("fix = %+v", fix)
	}
	for _, diag := range result.Diagnostics {
		if strings.Contains(diag.Message, "stale state") {
			t.Fatalf("post-fix diagnostics still contain stale error: %+v", result.Diagnostics)
		}
	}

	loaded, err := state.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := loaded.Get("stale"); ok {
		t.Fatal("stale state entry was not removed")
	}
}

func TestDoctorWithoutFixLeavesStaleState(t *testing.T) {
	root := setupIntegrationRepo(t, config.Config{})
	s := state.State{Worktrees: map[string]state.WorktreeEntry{
		"stale": {Branch: "feature/stale", Path: filepath.Join(root, "missing-worktree")},
	}}
	if err := state.Save(root, s); err != nil {
		t.Fatal(err)
	}

	doctorJSON = true
	doctorFixMode = false
	t.Cleanup(func() { doctorJSON = false })
	if _, err := captureStdout(t, func() error { return runDoctor(doctorCmd, nil) }); err == nil {
		t.Fatal("doctor without --fix should still report stale state as an error")
	}

	loaded, err := state.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := loaded.Get("stale"); !ok {
		t.Fatal("read-only doctor removed stale state")
	}
}

func TestDoctorFixRepairsBrokenSymlink(t *testing.T) {
	root := setupIntegrationRepo(t, config.Config{Symlink: []string{"node_modules"}})
	canonical := filepath.Join(root, "node_modules")
	if err := os.Mkdir(canonical, 0755); err != nil {
		t.Fatal(err)
	}
	worktree := t.TempDir()
	link := filepath.Join(worktree, "node_modules")
	if err := os.Symlink(filepath.Join(worktree, "missing-target"), link); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	hash, err := config.SetupHash(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := state.Save(root, state.State{Worktrees: map[string]state.WorktreeEntry{
		"auth": {Branch: "feature/auth", Path: worktree, ConfigHash: hash, Created: time.Now()},
	}}); err != nil {
		t.Fatal(err)
	}

	doctorJSON = true
	doctorFixMode = true
	t.Cleanup(func() {
		doctorJSON = false
		doctorFixMode = false
	})
	out, err := captureStdout(t, func() error { return runDoctor(doctorCmd, nil) })
	if err != nil {
		t.Fatal(err)
	}

	var result doctorJSONResult
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatalf("doctor output is not JSON: %v\n%s", err, out)
	}
	if len(result.Fixes) != 1 {
		t.Fatalf("fixes = %+v, want one symlink repair", result.Fixes)
	}
	fix := result.Fixes[0]
	if fix.Action != "repair-symlink" || fix.Target != link || fix.Status != "fixed" {
		t.Fatalf("fix = %+v", fix)
	}
	for _, diag := range result.Diagnostics {
		if strings.Contains(diag.Message, "broken symlink") {
			t.Fatalf("post-fix diagnostics still contain broken symlink: %+v", result.Diagnostics)
		}
	}
	target, err := os.Readlink(link)
	if err != nil {
		t.Fatal(err)
	}
	if target != canonical {
		t.Fatalf("repaired target = %q, want %q", target, canonical)
	}
}

func TestDoctorFixSkipsBrokenSymlinkWithoutCanonicalTarget(t *testing.T) {
	root := setupIntegrationRepo(t, config.Config{Symlink: []string{"node_modules"}})
	worktree := t.TempDir()
	link := filepath.Join(worktree, "node_modules")
	originalTarget := filepath.Join(worktree, "missing-target")
	if err := os.Symlink(originalTarget, link); err != nil {
		t.Fatal(err)
	}
	if err := state.Save(root, state.State{Worktrees: map[string]state.WorktreeEntry{
		"auth": {Branch: "feature/auth", Path: worktree, Created: time.Now()},
	}}); err != nil {
		t.Fatal(err)
	}

	doctorJSON = true
	doctorFixMode = true
	t.Cleanup(func() {
		doctorJSON = false
		doctorFixMode = false
	})
	out, runErr := captureStdout(t, func() error { return runDoctor(doctorCmd, nil) })
	if runErr == nil {
		t.Fatal("unrepairable broken symlink should keep doctor exit non-zero")
	}

	var result doctorJSONResult
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatalf("doctor output is not JSON: %v\n%s", err, out)
	}
	if len(result.Fixes) != 1 || result.Fixes[0].Action != "repair-symlink" || result.Fixes[0].Status != "skipped" {
		t.Fatalf("fixes = %+v", result.Fixes)
	}
	target, err := os.Readlink(link)
	if err != nil {
		t.Fatal(err)
	}
	if target != originalTarget {
		t.Fatalf("unrepairable link changed to %q", target)
	}
}

func TestDoctorFixAdoptsUnambiguousOrphan(t *testing.T) {
	root := setupIntegrationRepo(t, baseConfig())
	orphanRoot, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	orphanPath := filepath.Join(orphanRoot, "orphan")
	if _, err := git.AddWorktree(orphanPath, "feature/orphan", ""); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = git.RemoveWorktree(orphanPath, true) })

	doctorJSON = true
	doctorFixMode = true
	t.Cleanup(func() {
		doctorJSON = false
		doctorFixMode = false
	})
	out, err := captureStdout(t, func() error { return runDoctor(doctorCmd, nil) })
	if err != nil {
		t.Fatal(err)
	}

	var result doctorJSONResult
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatalf("doctor output is not JSON: %v\n%s", err, out)
	}
	if len(result.Fixes) != 1 {
		t.Fatalf("fixes = %+v, want one orphan adoption", result.Fixes)
	}
	fix := result.Fixes[0]
	if fix.Action != "adopt-orphan" || fix.Target != orphanPath || fix.Status != "fixed" {
		t.Fatalf("fix = %+v", fix)
	}
	for _, diag := range result.Diagnostics {
		if diag.Level != levelOK && strings.Contains(diag.Message, "orphan worktree") {
			t.Fatalf("post-fix diagnostics still contain orphan: %+v", result.Diagnostics)
		}
	}
	loaded, err := state.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	entry, ok := loaded.Get("orphan")
	if !ok || entry.Path != orphanPath || entry.Branch != "feature/orphan" || entry.Port == 0 {
		t.Fatalf("adopted entry = %+v", entry)
	}
}

func TestDoctorFixSkipsAmbiguousOrphanAliases(t *testing.T) {
	root := setupIntegrationRepo(t, baseConfig())
	firstRoot, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	secondRoot, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	firstPath := filepath.Join(firstRoot, "feature-auth")
	secondPath := filepath.Join(secondRoot, "fix-auth")
	if _, err := git.AddWorktree(firstPath, "feature/auth", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := git.AddWorktree(secondPath, "fix/auth", ""); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = git.RemoveWorktree(firstPath, true)
		_ = git.RemoveWorktree(secondPath, true)
	})

	doctorJSON = true
	doctorFixMode = true
	t.Cleanup(func() {
		doctorJSON = false
		doctorFixMode = false
	})
	out, err := captureStdout(t, func() error { return runDoctor(doctorCmd, nil) })
	if err != nil {
		t.Fatal(err)
	}

	var result doctorJSONResult
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatalf("doctor output is not JSON: %v\n%s", err, out)
	}
	if len(result.Fixes) != 2 {
		t.Fatalf("fixes = %+v, want two skipped adoptions", result.Fixes)
	}
	for _, fix := range result.Fixes {
		if fix.Action != "adopt-orphan" || fix.Status != "skipped" || !strings.Contains(fix.Message, "ambiguous") {
			t.Fatalf("fix = %+v", fix)
		}
	}
	loaded, err := state.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Worktrees) != 0 {
		t.Fatalf("ambiguous orphans were adopted: %+v", loaded.Worktrees)
	}
	orphanWarnings := 0
	for _, diag := range result.Diagnostics {
		if strings.Contains(diag.Message, "orphan worktree") {
			orphanWarnings++
		}
	}
	if orphanWarnings != 2 {
		t.Fatalf("orphan warnings = %d, want 2: %+v", orphanWarnings, result.Diagnostics)
	}
}

func TestDoctorFixDoesNotReadoptPrunableStaleWorktree(t *testing.T) {
	root := setupIntegrationRepo(t, baseConfig())
	parent, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(parent, "stale-prunable")
	if _, err := git.AddWorktree(path, "feature/stale-prunable", ""); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = git.PruneWorktrees() })
	if err := state.Save(root, state.State{Worktrees: map[string]state.WorktreeEntry{
		"stale-prunable": {Branch: "feature/stale-prunable", Path: path},
	}}); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(path); err != nil {
		t.Fatal(err)
	}

	doctorJSON = true
	doctorFixMode = true
	t.Cleanup(func() {
		doctorJSON = false
		doctorFixMode = false
	})
	out, err := captureStdout(t, func() error { return runDoctor(doctorCmd, nil) })
	if err != nil {
		t.Fatal(err)
	}

	var result doctorJSONResult
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatalf("doctor output is not JSON: %v\n%s", err, out)
	}
	if len(result.Fixes) != 2 {
		t.Fatalf("fixes = %+v, want stale removal and skipped orphan adoption", result.Fixes)
	}
	if result.Fixes[0].Action != "remove-stale-state" || result.Fixes[0].Status != "fixed" {
		t.Fatalf("stale fix = %+v", result.Fixes[0])
	}
	if result.Fixes[1].Action != "adopt-orphan" || result.Fixes[1].Status != "skipped" {
		t.Fatalf("orphan fix = %+v", result.Fixes[1])
	}
	loaded, err := state.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Worktrees) != 0 {
		t.Fatalf("prunable stale worktree was re-adopted: %+v", loaded.Worktrees)
	}
}

func TestDoctorFixRewritesSymlinkedStatePath(t *testing.T) {
	root := setupIntegrationRepo(t, baseConfig())
	parent, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(parent, "wt")
	if _, err := git.AddWorktree(path, "feature/linked", ""); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(parent, link); err != nil {
		t.Fatal(err)
	}
	// State written before the symlink fix stored the unresolved path.
	if err := state.Save(root, state.State{Worktrees: map[string]state.WorktreeEntry{
		"linked": {Branch: "feature/linked", Path: filepath.Join(link, "wt"), Port: 3005},
	}}); err != nil {
		t.Fatal(err)
	}

	doctorJSON = true
	t.Cleanup(func() {
		doctorJSON = false
		doctorFixMode = false
	})
	out, _ := captureStdout(t, func() error { return runDoctor(doctorCmd, nil) })
	var before doctorJSONResult
	if err := json.Unmarshal([]byte(out), &before); err != nil {
		t.Fatalf("doctor output is not JSON: %v\n%s", err, out)
	}
	var mismatch, orphan bool
	for _, d := range before.Diagnostics {
		mismatch = mismatch || strings.Contains(d.Message, "state path for \"linked\"")
		orphan = orphan || strings.Contains(d.Message, "orphan worktree")
	}
	if !mismatch || orphan {
		t.Fatalf("want path mismatch warning and no orphan warning, got %+v", before.Diagnostics)
	}

	doctorFixMode = true
	out, err = captureStdout(t, func() error { return runDoctor(doctorCmd, nil) })
	if err != nil {
		t.Fatal(err)
	}
	var result doctorJSONResult
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatalf("doctor output is not JSON: %v\n%s", err, out)
	}
	if len(result.Fixes) != 1 || result.Fixes[0].Action != "repair-state-path" || result.Fixes[0].Status != "fixed" {
		t.Fatalf("fixes = %+v, want one fixed repair-state-path", result.Fixes)
	}
	loaded, err := state.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if got := loaded.Worktrees["linked"]; got.Path != path || got.Port != 3005 {
		t.Fatalf("entry after fix = %+v, want path %s and port kept", got, path)
	}
}

func TestNonCanonicalStatePathsSkipsAmbiguousEntries(t *testing.T) {
	parent, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a", "b", "c", "d"} {
		if err := os.Mkdir(filepath.Join(parent, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(parent, link); err != nil {
		t.Fatal(err)
	}
	worktrees := []git.Worktree{
		{Path: filepath.Join(parent, "a"), Branch: "feature/a"},
		{Path: filepath.Join(parent, "b"), Branch: "feature/b"},
		{Path: filepath.Join(parent, "c"), Branch: "feature/c"},
		{Path: filepath.Join(parent, "d"), Branch: "feature/d"},
	}
	s := state.State{Worktrees: map[string]state.WorktreeEntry{
		"ok":      {Branch: "feature/a", Path: filepath.Join(link, "a")},
		"wrong":   {Branch: "feature/other", Path: filepath.Join(link, "c")},
		"dup-one": {Branch: "feature/b", Path: filepath.Join(link, "b")},
		"dup-two": {Branch: "feature/b", Path: filepath.Join(link, ".", "b") + "/"},
		"owner":   {Branch: "feature/d", Path: filepath.Join(parent, "d")},
		"shadow":  {Branch: "feature/d", Path: filepath.Join(link, "d")},
	}}

	got := nonCanonicalStatePaths(s, worktrees)
	want := map[string]string{"ok": filepath.Join(parent, "a")}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("repairs = %v, want %v", got, want)
	}
}

func TestDiagStatePathsAllExist(t *testing.T) {
	dir := t.TempDir()
	s := state.State{Worktrees: map[string]state.WorktreeEntry{
		"a": {Branch: "feature/a", Path: dir, Port: 3001, Created: time.Now()},
	}}
	diags := diagStatePaths(s)
	if len(diags) != 1 || diags[0].Level != levelOK {
		t.Errorf("expected single ok diag, got %v", diags)
	}
}

func TestDiagStatePathsMissing(t *testing.T) {
	s := state.State{Worktrees: map[string]state.WorktreeEntry{
		"a": {Branch: "x", Path: "/nonexistent/path/definitely/missing", Port: 3001, Created: time.Now()},
	}}
	diags := diagStatePaths(s)
	hasError := false
	for _, d := range diags {
		if d.Level == levelError {
			hasError = true
		}
	}
	if !hasError {
		t.Errorf("expected error diag for missing path, got %v", diags)
	}
}

func TestDiagStatePathsEmpty(t *testing.T) {
	s := state.State{Worktrees: map[string]state.WorktreeEntry{}}
	diags := diagStatePaths(s)
	if len(diags) != 1 || diags[0].Level != levelOK {
		t.Errorf("expected single ok diag for empty state, got %v", diags)
	}
}

func TestDiagOrphansNone(t *testing.T) {
	s := state.State{Worktrees: map[string]state.WorktreeEntry{
		"a": {Branch: "a", Path: "/tmp/a"},
	}}
	wts := []git.Worktree{
		{Path: "/tmp/main", IsMain: true, Branch: "main"},
		{Path: "/tmp/a", Branch: "a"},
	}
	diags := diagOrphans(s, wts)
	if len(diags) != 1 || diags[0].Level != levelOK {
		t.Errorf("expected single ok, got %v", diags)
	}
}

func TestDiagOrphansDetected(t *testing.T) {
	s := state.State{Worktrees: map[string]state.WorktreeEntry{}}
	wts := []git.Worktree{
		{Path: "/tmp/main", IsMain: true, Branch: "main"},
		{Path: "/tmp/orphan", Branch: "feature/orphan"},
	}
	diags := diagOrphans(s, wts)
	hasWarn := false
	for _, d := range diags {
		if d.Level == levelWarn {
			hasWarn = true
		}
	}
	if !hasWarn {
		t.Errorf("expected warn for orphan, got %v", diags)
	}
}

func TestDiagPortCollisions(t *testing.T) {
	s := state.State{Worktrees: map[string]state.WorktreeEntry{
		"a": {Path: "/tmp/a", Port: 3001},
		"b": {Path: "/tmp/b", Port: 3001},
	}}
	diags := diagPortCollisions(s)
	hasError := false
	for _, d := range diags {
		if d.Level == levelError {
			hasError = true
		}
	}
	if !hasError {
		t.Errorf("expected error for port collision, got %v", diags)
	}
}

func TestDiagPortCollisionsNone(t *testing.T) {
	s := state.State{Worktrees: map[string]state.WorktreeEntry{
		"a": {Path: "/tmp/a", Port: 3001},
		"b": {Path: "/tmp/b", Port: 3002},
	}}
	diags := diagPortCollisions(s)
	if len(diags) != 1 || diags[0].Level != levelOK {
		t.Errorf("expected single ok, got %v", diags)
	}
}

func TestDiagConfigRangeInvalid(t *testing.T) {
	cfg := config.Config{PortRange: &config.PortRange{Min: 5000, Max: 4000}}
	diags := diagConfigRange(cfg)
	if len(diags) != 1 || diags[0].Level != levelError {
		t.Errorf("expected error for invalid range, got %v", diags)
	}
}

func TestDiagConfigRangeAboveMaxPort(t *testing.T) {
	cfg := config.Config{PortRange: &config.PortRange{Min: 60000, Max: 70000}}
	diags := diagConfigRange(cfg)
	if len(diags) != 1 || diags[0].Level != levelError {
		t.Errorf("expected error for range above 65535, got %v", diags)
	}
}

func TestDiagConfigRangeValid(t *testing.T) {
	cfg := config.Config{PortRange: &config.PortRange{Min: 3001, Max: 3999}}
	diags := diagConfigRange(cfg)
	if len(diags) != 0 {
		t.Errorf("expected no diags for valid range, got %v", diags)
	}
}

func TestDiagConfigDriftDetectsChangedConfig(t *testing.T) {
	oldCfg := config.Config{Symlink: []string{"node_modules"}}
	oldHash, err := config.SetupHash(oldCfg)
	if err != nil {
		t.Fatal(err)
	}
	s := state.State{Worktrees: map[string]state.WorktreeEntry{
		"a": {Path: "/tmp/a", Branch: "feature/a", ConfigHash: oldHash},
	}}
	newCfg := config.Config{Symlink: []string{"node_modules", ".husky/_"}}

	diags := diagConfigDrift(newCfg, s)
	if len(diags) != 1 || diags[0].Level != levelWarn || !containsAll(diags[0].Message, "config drift", "a") {
		t.Fatalf("expected config drift warning, got %+v", diags)
	}
}

func TestDiagConfigDriftWarnsWhenHashMissing(t *testing.T) {
	s := state.State{Worktrees: map[string]state.WorktreeEntry{
		"a": {Path: "/tmp/a", Branch: "feature/a"},
	}}
	diags := diagConfigDrift(config.Config{}, s)
	if len(diags) != 1 || diags[0].Level != levelWarn || !containsAll(diags[0].Message, "unknown config version", "a") {
		t.Fatalf("expected missing config hash warning, got %+v", diags)
	}
}

func TestDiagConfigDriftOKWhenHashesMatch(t *testing.T) {
	cfg := config.Config{Symlink: []string{"node_modules"}}
	hash, err := config.SetupHash(cfg)
	if err != nil {
		t.Fatal(err)
	}
	s := state.State{Worktrees: map[string]state.WorktreeEntry{
		"a": {Path: "/tmp/a", Branch: "feature/a", ConfigHash: hash},
		"b": {Path: "/tmp/b", Branch: "feature/b", ConfigHash: hash},
	}}
	diags := diagConfigDrift(cfg, s)
	if len(diags) != 1 || diags[0].Level != levelOK {
		t.Fatalf("expected config drift ok, got %+v", diags)
	}
}

func TestDiagSymlinksBroken(t *testing.T) {
	wtDir := t.TempDir()
	link := filepath.Join(wtDir, "node_modules")
	if err := os.Symlink("/nonexistent/target/missing", link); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{Symlink: []string{"node_modules"}}
	s := state.State{Worktrees: map[string]state.WorktreeEntry{
		"a": {Path: wtDir, Branch: "a"},
	}}
	diags := diagSymlinks(t.TempDir(), "", cfg.Symlink, s)
	hasError := false
	for _, d := range diags {
		if d.Level == levelError {
			hasError = true
		}
	}
	if !hasError {
		t.Errorf("expected error for broken symlink, got %v", diags)
	}
}

func TestDiagConfigPathsWarnsOnMissingSymlink(t *testing.T) {
	root := t.TempDir()
	cfg := config.Config{Symlink: []string{"node_modules", ".husky/_"}}

	_, diags := expandDoctorPaths(root, cfg)
	if len(diags) != 2 {
		t.Errorf("expected 2 warnings for missing targets, got %+v", diags)
	}
	for _, d := range diags {
		if d.Level != levelWarn {
			t.Errorf("expected warn, got %v", d)
		}
	}
	if !containsAll(diags[0].Message, filepath.Join(root, "node_modules"), "symlinks to it will break") {
		t.Fatalf("literal symlink warning lost target and consequence: %q", diags[0].Message)
	}
}

func TestDiagConfigPathsSilentWhenTargetsExist(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "node_modules"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, ".husky", "_"), 0755); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{Symlink: []string{"node_modules", ".husky/_"}}

	_, diags := expandDoctorPaths(root, cfg)
	if len(diags) != 0 {
		t.Errorf("expected no warnings when targets exist, got %+v", diags)
	}
}

func TestDiagConfigPathsWarnsOnMissingCopyDir(t *testing.T) {
	root := t.TempDir()
	cfg := config.Config{CopyDirs: []string{".next/cache"}}

	_, diags := expandDoctorPaths(root, cfg)
	if len(diags) != 1 || diags[0].Level != levelWarn {
		t.Errorf("expected 1 warn for missing copyDir, got %+v", diags)
	}
}

func TestDiagConfigPathsExpandsGlobsAndWarnsForFileMatches(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "packages", "good", "dist"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "packages", "bad"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "packages", "bad", "dist"), []byte("file"), 0644); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{CopyDirs: []string{"packages/*/dist"}}

	_, diags := expandDoctorPaths(root, cfg)
	if len(diags) != 1 || diags[0].Level != levelWarn || !containsAll(diags[0].Message, "packages/bad/dist", "not a directory") {
		t.Fatalf("expected file-match warning only, got %+v", diags)
	}
}

func TestDiagSuggestionsWarnsOnMissing(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "package.json"), []byte("{}"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "pnpm-lock.yaml"), []byte(""), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "node_modules"), 0755); err != nil {
		t.Fatal(err)
	}

	cfg := config.Config{}
	diags := diagSuggestions(root, cfg)

	wantSymlink, wantAfter := false, false
	for _, d := range diags {
		if d.Level != levelWarn {
			t.Errorf("expected warn level, got %v", d)
		}
		if filepath.Base("node_modules") != "node_modules" {
			continue
		}
		if containsAll(d.Message, "symlink", "node_modules") {
			wantSymlink = true
		}
		if containsAll(d.Message, "afterDetachedCreate", "pnpm install") {
			wantAfter = true
		}
	}
	if !wantSymlink {
		t.Errorf("expected node_modules symlink suggestion, got %+v", diags)
	}
	if !wantAfter {
		t.Errorf("expected pnpm install routed to afterDetachedCreate alongside the suggested symlink, got %+v", diags)
	}
}

func TestDiagSuggestionsSilentWhenSatisfied(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "package.json"), []byte("{}"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "pnpm-lock.yaml"), []byte(""), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "node_modules"), 0755); err != nil {
		t.Fatal(err)
	}

	cfg := config.Config{
		Symlink:             []string{"node_modules"},
		AfterDetachedCreate: config.HookCommands{"pnpm install"},
	}
	diags := diagSuggestions(root, cfg)
	if len(diags) != 0 {
		t.Errorf("expected no suggestions when config satisfies them (install routed to afterDetachedCreate because node_modules is symlinked), got %+v", diags)
	}
}

func containsAll(s string, parts ...string) bool {
	for _, p := range parts {
		if !strings.Contains(s, p) {
			return false
		}
	}
	return true
}

func TestDiagSymlinksHealthy(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "node_modules")
	if err := os.Mkdir(target, 0755); err != nil {
		t.Fatal(err)
	}
	wtDir := t.TempDir()
	link := filepath.Join(wtDir, "node_modules")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{Symlink: []string{"node_modules"}}
	s := state.State{Worktrees: map[string]state.WorktreeEntry{
		"a": {Path: wtDir, Branch: "a"},
	}}
	diags := diagSymlinks(root, "", cfg.Symlink, s)
	if len(diags) != 1 || diags[0].Level != levelOK {
		t.Errorf("expected single ok, got %v", diags)
	}
}

func TestDoctorDiagnosticsAreSortedByAlias(t *testing.T) {
	aliases := []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j"}
	s := state.State{Worktrees: map[string]state.WorktreeEntry{}}
	for i, alias := range aliases {
		port := 3001
		if i%2 == 1 {
			port = 3002
		}
		s.Worktrees[alias] = state.WorktreeEntry{Path: filepath.Join(t.TempDir(), "missing"), Port: port}
	}

	var stale []string
	for _, d := range diagStatePaths(s) {
		stale = append(stale, d.Message)
	}
	for i, alias := range aliases {
		if i >= len(stale) || !strings.Contains(stale[i], fmt.Sprintf("%q", alias)) {
			t.Fatalf("stale diagnostics not sorted by alias: %v", stale)
		}
	}

	var collisions []string
	for _, d := range diagPortCollisions(s) {
		collisions = append(collisions, d.Message)
	}
	want := []string{
		"port collision on 3001: [a c e g i]",
		"port collision on 3002: [b d f h j]",
	}
	if !reflect.DeepEqual(collisions, want) {
		t.Errorf("collisions = %v, want %v", collisions, want)
	}
}

func TestDiagWorkspaceNodeModulesWarnsOnSharedNodeModules(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "pnpm-workspace.yaml"), []byte("packages:\n  - packages/*\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{Symlink: []string{"node_modules", "packages/web-ui/node_modules", "packages/*/node_modules/", ".husky/_"}}

	diags := diagWorkspaceNodeModules(root, cfg)
	if len(diags) != 3 {
		t.Fatalf("expected 3 warnings, got %+v", diags)
	}
	for _, d := range diags {
		if d.Level != levelWarn || !strings.Contains(d.Message, "main checkout") {
			t.Errorf("unexpected diagnostic %+v", d)
		}
	}
}

func TestDiagWorkspaceNodeModulesQuietOutsideWorkspace(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "package.json"), []byte(`{"name":"app"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{Symlink: []string{"node_modules"}}
	if diags := diagWorkspaceNodeModules(root, cfg); len(diags) != 0 {
		t.Errorf("expected no warnings for a single package, got %+v", diags)
	}
}

func TestDoctorChecksSymlinkDestination(t *testing.T) {
	for _, tc := range []struct {
		name                          string
		wrong, detached, jsonOut, fix bool
	}{
		{name: "wrong text", wrong: true},
		{name: "wrong json", wrong: true, jsonOut: true},
		{name: "wrong fix text", wrong: true, fix: true},
		{name: "wrong fix json", wrong: true, fix: true, jsonOut: true},
		{name: "relative healthy"},
		{name: "detached", wrong: true, detached: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := baseConfig()
			cfg.Symlink = []string{"deps"}
			root := setupIntegrationRepo(t, cfg)
			expected := filepath.Join(root, "deps")
			if err := os.Mkdir(expected, 0755); err != nil {
				t.Fatal(err)
			}
			path := createManagedRemoveTestWorktree(t, root, "auth", "feature/auth", false)
			link := filepath.Join(path, "deps")
			target := t.TempDir()
			if !tc.wrong {
				var err error
				if target, err = filepath.Rel(path, expected); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Remove(link); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, link); err != nil {
				t.Fatal(err)
			}
			if tc.detached {
				if err := state.Update(root, func(s *state.State) error {
					entry := s.Worktrees["auth"]
					entry.Detached = true
					s.Worktrees["auth"] = entry
					return nil
				}); err != nil {
					t.Fatal(err)
				}
			}
			doctorJSON, doctorFixMode = tc.jsonOut, tc.fix
			t.Cleanup(func() { doctorJSON, doctorFixMode = false, false })

			out, err := captureStdout(t, func() error { return runDoctor(doctorCmd, nil) })
			if err != nil {
				t.Fatalf("runDoctor: %v\n%s", err, out)
			}

			message := fmt.Sprintf("misdirected symlink: %s → %s (expected %s)", link, target, expected)
			wantWarning := tc.wrong && !tc.detached
			if tc.jsonOut {
				var result doctorJSONResult
				if err := json.Unmarshal([]byte(out), &result); err != nil {
					t.Fatalf("invalid JSON: %v\n%s", err, out)
				}
				found := false
				for _, d := range result.Diagnostics {
					found = found || (d.Level == levelWarn && d.Message == message)
				}
				if !result.OK || found != wantWarning || len(result.Fixes) != 0 {
					t.Fatalf("unexpected result: %s", out)
				}
			} else {
				if strings.Contains(out, "⚠ "+message) != wantWarning {
					t.Fatalf("warning presence, want %v:\n%s", wantWarning, out)
				}
				if strings.Contains(out, "repair-symlink") {
					t.Fatalf("unexpected repair:\n%s", out)
				}
			}
			if strings.Contains(out, "all healthy") == wantWarning {
				t.Fatalf("healthy summary, want %v:\n%s", !wantWarning, out)
			}
			if got, err := os.Readlink(link); err != nil || got != target {
				t.Fatalf("link = %q, %v; want %q", got, err, target)
			}
		})
	}
}

func TestSymlinkChecksFollowLinkAsOSDoes(t *testing.T) {
	for _, tc := range []struct {
		name, dest, hop string // hop is the target of the intermediate link "x/hop"
		status          string
		level           diagLevel
		message         string
	}{
		// Cleaning the path as text gives <root>/deps, but the OS opens other/root/deps.
		{name: "wrong target behind dotdot", dest: "hop/../../root/deps", hop: "other/a/b",
			status: "1 misdirected", level: levelWarn, message: "misdirected symlink"},
		// Cleaning the path as text gives a missing path, but the OS opens <root>/deps.
		{name: "correct target behind dotdot", dest: "x/hop/../deps", hop: "root/sub",
			status: "ok", level: levelOK, message: "all healthy"},
		// Cleaning the path as text gives the path of the link itself.
		{name: "joined path is the link", dest: "x/hop/../../deps", hop: "other/a/b",
			status: "1 misdirected", level: levelWarn, message: "misdirected symlink"},
		{name: "self loop", dest: "deps",
			status: "1 broken", level: levelWarn, message: "cannot check symlink"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			root, wt := filepath.Join(base, "root"), filepath.Join(base, "wt")
			for _, dir := range []string{"root/deps", "root/sub", "other/a/b", "other/root/deps", "other/deps", "wt/x"} {
				if err := os.MkdirAll(filepath.Join(base, dir), 0755); err != nil {
					t.Fatal(err)
				}
			}
			if tc.hop != "" {
				hop := filepath.Join(wt, "hop")
				if strings.HasPrefix(tc.dest, "x/") {
					hop = filepath.Join(wt, "x", "hop")
				}
				if err := os.Symlink(filepath.Join(base, tc.hop), hop); err != nil {
					t.Fatal(err)
				}
			}
			link := filepath.Join(wt, "deps")
			if err := os.Symlink(tc.dest, link); err != nil {
				t.Fatal(err)
			}

			status, mismatches := symlinkStatus(root, wt, []string{"deps"})
			if status != tc.status {
				t.Errorf("status = %q, want %q", status, tc.status)
			}
			diags := diagSymlinks(root, "", []string{"deps"}, state.State{Worktrees: map[string]state.WorktreeEntry{
				"a": {Path: wt, Branch: "a"},
			}})
			if len(diags) != 1 || diags[0].Level != tc.level || !strings.Contains(diags[0].Message, tc.message) {
				t.Fatalf("diagnostics = %+v, want one %s %q", diags, tc.level, tc.message)
			}
			if tc.status == "1 misdirected" {
				actual := filepath.Join(base, "other", "root", "deps")
				if tc.name == "joined path is the link" {
					actual = filepath.Join(base, "other", "deps")
				}
				if len(mismatches) != 1 || mismatches[0].Actual != actual || !strings.Contains(diags[0].Message, "→ "+actual+" (") {
					t.Fatalf("actual target missing: %+v, %+v", mismatches, diags)
				}
			}
		})
	}
}

func TestDoctorFixKeepsReachableLinkBehindDotdot(t *testing.T) {
	root := setupIntegrationRepo(t, config.Config{Symlink: []string{"deps"}})
	base := t.TempDir()
	worktree := filepath.Join(base, "wt")
	for _, dir := range []string{filepath.Join(root, "deps"), filepath.Join(base, "other", "a", "b"), filepath.Join(base, "other", "nolex"), filepath.Join(worktree, "x")} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(base, "other", "a", "b"), filepath.Join(worktree, "x", "hop")); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(worktree, "deps")
	dest := "x/hop/../../nolex"
	if err := os.Symlink(dest, link); err != nil {
		t.Fatal(err)
	}
	if err := state.Save(root, state.State{Worktrees: map[string]state.WorktreeEntry{
		"auth": {Branch: "feature/auth", Path: worktree, Created: time.Now()},
	}}); err != nil {
		t.Fatal(err)
	}

	doctorJSON, doctorFixMode = true, true
	t.Cleanup(func() { doctorJSON, doctorFixMode = false, false })
	out, err := captureStdout(t, func() error { return runDoctor(doctorCmd, nil) })
	if err != nil {
		t.Fatalf("runDoctor: %v\n%s", err, out)
	}
	var result doctorJSONResult
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, out)
	}
	if len(result.Fixes) != 0 || !strings.Contains(out, "misdirected symlink") {
		t.Fatalf("expected a warning and no fixes: %s", out)
	}
	if got, err := os.Readlink(link); err != nil || got != dest {
		t.Fatalf("link = %q, %v; want %q", got, err, dest)
	}
}
