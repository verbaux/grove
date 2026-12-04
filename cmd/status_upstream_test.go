package cmd

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestStatusReportsUpstreamState(t *testing.T) {
	repo := setupIntegrationRepo(t, baseConfig())
	for _, name := range []string{"local", "pushed", "merged"} {
		if err := createWithFlags(t, "feature/"+name, name); err != nil {
			t.Fatal(err)
		}
	}
	bare := filepath.Join(t.TempDir(), "remote.git")
	gitInRepo(t, repo, "init", "--bare", bare)
	gitInRepo(t, repo, "remote", "add", "origin", bare)
	gitInRepo(t, repo, "push", "-u", "origin", "feature/pushed", "feature/merged")
	gitInRepo(t, repo, "push", "origin", "--delete", "feature/merged")
	gitInRepo(t, repo, "fetch", "--prune")

	statusJSON = true
	t.Cleanup(func() { statusJSON = false })
	out, err := captureStdout(t, func() error { return runStatus(statusCmd, nil) })
	if err != nil {
		t.Fatal(err)
	}
	var result statusJSONResult
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, row := range result.Worktrees {
		got[row.Alias] = row.Upstream
	}
	want := map[string]string{"local": "none", "pushed": "in sync", "merged": "gone"}
	for alias, upstream := range want {
		if got[alias] != upstream {
			t.Fatalf("upstream[%s] = %q, want %q (all: %v)", alias, got[alias], upstream, got)
		}
	}
	if result.Summary.UpstreamGone != 1 {
		t.Fatalf("summary.upstreamGone = %d, want 1", result.Summary.UpstreamGone)
	}

	statusJSON = false
	text, err := captureStdout(t, func() error { return runStatus(statusCmd, nil) })
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "UPSTREAM") || !strings.Contains(text, "Upstream gone: merged") || !strings.Contains(text, "grove prune --dry-run") {
		t.Fatalf("human output lacks the upstream column or hint:\n%s", text)
	}
}
