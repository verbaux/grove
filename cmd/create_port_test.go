package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/verbaux/grove/internal/config"
	"github.com/verbaux/grove/internal/ports"
	"github.com/verbaux/grove/internal/state"
)

// stubTool puts a shell script named name first on PATH.
func stubTool(t *testing.T, dir, name, script string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func prependPath(t *testing.T, dir string) {
	t.Helper()
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func setCreateJSONFlags(t *testing.T) {
	t.Helper()
	createName, createFrom, createDetach, createJSON = "", "", false, true
	t.Cleanup(func() { createJSON = false })
}

func TestCreateSkipsListeningPort(t *testing.T) {
	const min, max = 4000, 4009
	preferred := ports.ForAlias("busy-port", min, max)
	want := min + (preferred-min+1)%(max-min+1)

	dir := setupIntegrationRepo(t, config.Config{
		WorktreeDir: "wts",
		Prefix:      "p",
		PortRange:   &config.PortRange{Min: min, Max: max},
		AfterCreate: config.Commands(`echo "$GROVE_PORT" > hook-port`),
	})
	bin := t.TempDir()
	calls := filepath.Join(bin, "calls")
	stubTool(t, bin, "lsof", fmt.Sprintf("echo call >> '%s'\nprintf 'p123\\ncnode\\nn*:%d\\n'", calls, preferred))
	prependPath(t, bin)
	setCreateJSONFlags(t)

	out, err := captureStdout(t, func() error {
		return runCreate(createCmd, []string{"feature/busy-port"})
	})
	if err != nil {
		t.Fatal(err)
	}
	var result createResult
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, out)
	}
	hook, err := os.ReadFile(filepath.Join(result.Path, "hook-port"))
	if err != nil {
		t.Fatal(err)
	}
	s, err := state.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if result.Port != want || strings.TrimSpace(string(hook)) != strconv.Itoa(want) || s.Worktrees["busy-port"].Port != want {
		t.Fatalf("want port %d: json=%d hook=%q state=%d", want, result.Port, hook, s.Worktrees["busy-port"].Port)
	}
	log, err := os.ReadFile(calls)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(string(log), "call"); got != 1 {
		t.Fatalf("lsof ran %d times, want 1", got)
	}
}

func TestCreateContinuesWhenListenerScanFails(t *testing.T) {
	dir := setupIntegrationRepo(t, config.Config{WorktreeDir: "wts", Prefix: "p"})
	bin := t.TempDir()
	stubTool(t, bin, "lsof", "exit 2")
	stubTool(t, bin, "netstat", "exit 2")
	prependPath(t, bin)
	setCreateJSONFlags(t)

	var out string
	stderr, err := captureStderr(t, func() error {
		var runErr error
		out, runErr = captureStdout(t, func() error {
			return runCreate(createCmd, []string{"feature/scan-fails"})
		})
		return runErr
	})
	if err != nil {
		t.Fatal(err)
	}
	var result createResult
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatalf("stdout is not valid JSON: %v\n%s", err, out)
	}
	if !strings.Contains(stderr, "warning: cannot inspect listening ports") {
		t.Fatalf("stderr = %q", stderr)
	}
	s, err := state.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if result.Port == 0 || s.Worktrees["scan-fails"].Port != result.Port {
		t.Fatalf("json port %d, state port %d", result.Port, s.Worktrees["scan-fails"].Port)
	}
}

func TestCreateKeepsStatePortsTaken(t *testing.T) {
	const min, max = 4000, 4009
	preferred := ports.ForAlias("state-port", min, max)
	next := func(p int) int { return min + (p-min+1)%(max-min+1) }

	tests := []struct {
		name  string
		lsof  string
		netst string
		want  int
	}{
		{name: "scan fails", lsof: "exit 2", netst: "exit 2", want: next(preferred)},
		{
			name:  "next port listens",
			lsof:  fmt.Sprintf("printf 'p1\\ncnode\\nn*:%d\\n'", next(preferred)),
			netst: "exit 2",
			want:  next(next(preferred)),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := setupIntegrationRepo(t, config.Config{
				WorktreeDir: "wts",
				Prefix:      "p",
				PortRange:   &config.PortRange{Min: min, Max: max},
			})
			if err := state.Save(dir, state.State{Worktrees: map[string]state.WorktreeEntry{
				"other": {Branch: "feature/other", Path: filepath.Join(dir, "other"), Port: preferred},
			}}); err != nil {
				t.Fatal(err)
			}
			bin := t.TempDir()
			stubTool(t, bin, "lsof", tt.lsof)
			stubTool(t, bin, "netstat", tt.netst)
			prependPath(t, bin)
			setCreateJSONFlags(t)

			var out string
			if _, err := captureStderr(t, func() error {
				var runErr error
				out, runErr = captureStdout(t, func() error {
					return runCreate(createCmd, []string{"feature/state-port"})
				})
				return runErr
			}); err != nil {
				t.Fatal(err)
			}
			var result createResult
			if err := json.Unmarshal([]byte(out), &result); err != nil {
				t.Fatalf("invalid JSON: %v\n%s", err, out)
			}
			if result.Port != tt.want {
				t.Fatalf("port = %d, want %d", result.Port, tt.want)
			}
		})
	}
}

func TestCreateFailsBeforeWorktreeAddWhenAllPortsListen(t *testing.T) {
	dir := setupIntegrationRepo(t, config.Config{
		WorktreeDir: "wts",
		Prefix:      "p",
		PortRange:   &config.PortRange{Min: 4000, Max: 4001},
	})
	bin := t.TempDir()
	stubTool(t, bin, "lsof", "printf 'p1\\ncnode\\nn*:4000\\nn*:4001\\n'")
	prependPath(t, bin)
	setCreateJSONFlags(t)

	err := runCreate(createCmd, []string{"feature/no-ports"})
	if err == nil || !strings.Contains(err.Error(), "no free ports") {
		t.Fatalf("error = %v", err)
	}
	// git worktree add creates wts, and rollback leaves it behind.
	if _, err := os.Stat(filepath.Join(dir, "wts")); !os.IsNotExist(err) {
		t.Fatalf("worktreeDir exists or stat failed: %v", err)
	}
	if branchExistsIn(t, dir, "feature/no-ports") {
		t.Fatal("branch was created")
	}
}
