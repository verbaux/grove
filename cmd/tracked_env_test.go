package cmd

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"github.com/verbaux/grove/internal/config"
	"github.com/verbaux/grove/internal/git"
	"github.com/verbaux/grove/internal/state"
)

func TestCreatePreservesTrackedEnvFiles(t *testing.T) {
	dir := setupIntegrationRepo(t, config.Config{
		WorktreeDir: "../",
		Prefix:      "tracked-env",
		PortEnv:     []string{"PORT"},
	})

	writeTestFile(t, filepath.Join(dir, "apps", "web", ".env.dev"), "BASE=1\n")
	gitInRepo(t, dir, "add", "apps/web/.env.dev")
	gitInRepo(t, dir, "commit", "-m", "add tracked env.dev")

	gitInRepo(t, dir, "checkout", "-b", "feature/x")
	writeTestFile(t, filepath.Join(dir, "apps", "web", ".env.dev"), "BASE=1\nFOO=bar\n")
	gitInRepo(t, dir, "add", "apps/web/.env.dev")
	gitInRepo(t, dir, "commit", "-m", "add FOO to env.dev")
	gitInRepo(t, dir, "checkout", "main")

	// Untracked .env should still be copied with PORT rewritten.
	writeTestFile(t, filepath.Join(dir, ".env"), "PORT=3000\nSECRET=abc\n")

	setCreateJSONFlags(t)
	out, err := captureStdout(t, func() error {
		return runCreate(createCmd, []string{"feature/x"})
	})
	if err != nil {
		t.Fatal(err)
	}
	res := decodeJSON[createResult](t, out)
	if !slices.Equal(res.CopiedEnv, []string{".env"}) {
		t.Fatalf("copiedEnv = %v, want [.env]", res.CopiedEnv)
	}

	gotTracked, err := os.ReadFile(filepath.Join(res.Path, "apps", "web", ".env.dev"))
	if err != nil {
		t.Fatal(err)
	}
	if string(gotTracked) != "BASE=1\nFOO=bar\n" {
		t.Fatalf("tracked apps/web/.env.dev = %q, want %q", gotTracked, "BASE=1\nFOO=bar\n")
	}

	status, err := git.Status(res.Path)
	if err != nil {
		t.Fatal(err)
	}
	// .env is untracked (not gitignored in this test repo), but apps/web/.env.dev must not be modified.
	if status != "1 untracked" {
		t.Fatalf("worktree git status = %q, want %q", status, "1 untracked")
	}

	gotEnv, err := os.ReadFile(filepath.Join(res.Path, ".env"))
	if err != nil {
		t.Fatal(err)
	}
	if want := "PORT=" + strconv.Itoa(res.Port) + "\nSECRET=abc\n"; string(gotEnv) != want {
		t.Fatalf("untracked .env = %q, want %q", gotEnv, want)
	}
}

func TestCreateAndSyncDoNotResurrectDeletedTrackedEnv(t *testing.T) {
	dir := setupIntegrationRepo(t, config.Config{
		WorktreeDir: "../",
		Prefix:      "deleted-env",
	})

	writeTestFile(t, filepath.Join(dir, ".env.old"), "OLD=1\n")
	gitInRepo(t, dir, "add", ".env.old")
	gitInRepo(t, dir, "commit", "-m", "track .env.old")

	gitInRepo(t, dir, "checkout", "-b", "feature/drop")
	gitInRepo(t, dir, "rm", ".env.old")
	gitInRepo(t, dir, "commit", "-m", "remove .env.old")
	gitInRepo(t, dir, "checkout", "main")

	entry := createSyncTestWorktree(t, dir, "drop", false)
	if _, err := os.Stat(filepath.Join(entry.Path, ".env.old")); !os.IsNotExist(err) {
		t.Fatalf("create resurrected deleted tracked .env.old: %v", err)
	}

	plan, syncRes := assertDryRunMatchesSync(t, dir, "drop", entry.Path, false)
	if len(plan.EnvToCopy) != 0 || len(syncRes.CopiedEnv) != 0 {
		t.Fatalf("sync planned/copied %v / %v, want none", plan.EnvToCopy, syncRes.CopiedEnv)
	}
	if _, err := os.Stat(filepath.Join(entry.Path, ".env.old")); !os.IsNotExist(err) {
		t.Fatalf("sync resurrected deleted tracked .env.old: %v", err)
	}
}

func TestCreateDoesNotOverwriteEnvTrackedOnlyOnTargetBranch(t *testing.T) {
	dir := setupIntegrationRepo(t, config.Config{
		WorktreeDir: "../",
		Prefix:      "target-tracked",
	})
	gitInRepo(t, dir, "checkout", "-b", "feature/tracked")
	writeTestFile(t, filepath.Join(dir, ".env.dev"), "FROM_BRANCH=1\n")
	gitInRepo(t, dir, "add", ".env.dev")
	gitInRepo(t, dir, "commit", "-m", "track .env.dev on branch")
	gitInRepo(t, dir, "checkout", "main")

	// Untracked copy in main worktree must not overwrite the branch's tracked file.
	writeTestFile(t, filepath.Join(dir, ".env.dev"), "FROM_MAIN=1\n")

	setCreateJSONFlags(t)
	out, err := captureStdout(t, func() error {
		return runCreate(createCmd, []string{"feature/tracked"})
	})
	if err != nil {
		t.Fatal(err)
	}
	res := decodeJSON[createResult](t, out)
	if len(res.CopiedEnv) != 0 {
		t.Fatalf("copiedEnv = %v, want empty", res.CopiedEnv)
	}
	got, err := os.ReadFile(filepath.Join(res.Path, ".env.dev"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "FROM_BRANCH=1\n" {
		t.Fatalf(".env.dev = %q, want FROM_BRANCH=1", got)
	}
	status, err := git.Status(res.Path)
	if err != nil {
		t.Fatal(err)
	}
	if status != "clean" {
		t.Fatalf("worktree git status = %q, want clean", status)
	}
}

func TestSyncDoesNotCopyOverUncommittedDeletedTargetTrackedEnv(t *testing.T) {
	dir := setupIntegrationRepo(t, config.Config{
		WorktreeDir: "../",
		Prefix:      "target-del",
	})

	gitInRepo(t, dir, "checkout", "-b", "feature/target-del")
	writeTestFile(t, filepath.Join(dir, ".env.dev"), "FROM_BRANCH=1\n")
	gitInRepo(t, dir, "add", ".env.dev")
	gitInRepo(t, dir, "commit", "-m", "track .env.dev on branch")
	gitInRepo(t, dir, "checkout", "main")

	// .env.dev is untracked in main, tracked only in feature/target-del.
	writeTestFile(t, filepath.Join(dir, ".env.dev"), "FROM_MAIN=1\n")

	entry := createSyncTestWorktree(t, dir, "target-del", false)
	// Delete the tracked file from the worktree working tree without committing.
	if err := os.Remove(filepath.Join(entry.Path, ".env.dev")); err != nil {
		t.Fatal(err)
	}

	plan, syncRes := assertDryRunMatchesSync(t, dir, "target-del", entry.Path, false)
	if len(plan.EnvToCopy) != 0 || len(syncRes.CopiedEnv) != 0 {
		t.Fatalf("sync planned/copied %v / %v, want none", plan.EnvToCopy, syncRes.CopiedEnv)
	}
	if _, err := os.Stat(filepath.Join(entry.Path, ".env.dev")); !os.IsNotExist(err) {
		t.Fatalf("sync copied main's untracked .env.dev over deleted tracked file: %v", err)
	}
}

func TestCreateInSubdirectoryPreservesTrackedEnvFiles(t *testing.T) {
	repo, project := setupSubdirProject(t, config.Config{
		WorktreeDir: "../../../",
		Prefix:      "subenv",
	})

	writeTestFile(t, filepath.Join(project, ".env.dev"), "BASE=1\n")
	gitInRepo(t, repo, "add", "apps/web/.env.dev")
	gitInRepo(t, repo, "commit", "-m", "track subdir .env.dev")

	gitInRepo(t, repo, "checkout", "-b", "feature/sub")
	writeTestFile(t, filepath.Join(project, ".env.dev"), "BASE=1\nSUB=2\n")
	gitInRepo(t, repo, "add", "apps/web/.env.dev")
	gitInRepo(t, repo, "commit", "-m", "update subdir .env.dev")
	gitInRepo(t, repo, "checkout", "main")

	writeTestFile(t, filepath.Join(project, ".env"), "LOCAL=1\n")

	setCreateJSONFlags(t)
	if _, err := captureStdout(t, func() error {
		return runCreate(createCmd, []string{"feature/sub"})
	}); err != nil {
		t.Fatal(err)
	}
	s, err := state.Load(project)
	if err != nil {
		t.Fatal(err)
	}
	entry := s.Worktrees["sub"]
	gotTracked, err := os.ReadFile(filepath.Join(entry.Path, "apps", "web", ".env.dev"))
	if err != nil {
		t.Fatal(err)
	}
	if string(gotTracked) != "BASE=1\nSUB=2\n" {
		t.Fatalf("subdir .env.dev = %q, want BASE=1\\nSUB=2\\n", gotTracked)
	}
	gotLocal, err := os.ReadFile(filepath.Join(entry.Path, "apps", "web", ".env"))
	if err != nil {
		t.Fatal(err)
	}
	if string(gotLocal) != "LOCAL=1\n" {
		t.Fatalf("subdir .env = %q, want LOCAL=1\\n", gotLocal)
	}
}
