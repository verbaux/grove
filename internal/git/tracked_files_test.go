package git

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestTrackedFiles(t *testing.T) {
	dir := setupTestRepo(t)
	write := func(rel, content string) {
		t.Helper()
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	write(".gitignore", ".env.ignored\n")
	write("apps/web/.env.dev", "A=1\n")
	write(".env[1]", "B=1\n")
	write(".env spaced", "C=1\n")
	gitIn(t, dir, "add", ".gitignore", "apps/web/.env.dev", ".env[1]", ".env spaced")
	gitIn(t, dir, "commit", "-m", "track env files")

	write(".env", "UNTRACKED=1\n")
	write(".env.ignored", "IGNORED=1\n")
	write("apps/web/.env.local", "LOCAL=1\n")

	got, err := TrackedFiles(dir, []string{
		".env",
		".env.ignored",
		filepath.Join("apps", "web", ".env.dev"),
		filepath.Join("apps", "web", ".env.local"),
		".env[1]",
		".env spaced",
		"missing/.env",
	})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{
		filepath.Join("apps", "web", ".env.dev"): true,
		".env[1]":                                true,
		".env spaced":                            true,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("TrackedFiles = %v, want %v", got, want)
	}

	// Subdirectory queries return paths relative to that subdirectory.
	subGot, err := TrackedFiles(filepath.Join(dir, "apps", "web"), []string{".env.dev", ".env.local"})
	if err != nil {
		t.Fatal(err)
	}
	subWant := map[string]bool{".env.dev": true}
	if !reflect.DeepEqual(subGot, subWant) {
		t.Fatalf("TrackedFiles(subdir) = %v, want %v", subGot, subWant)
	}

	empty, err := TrackedFiles(dir, nil)
	if err != nil || len(empty) != 0 {
		t.Fatalf("TrackedFiles(nil) = %v, %v; want empty, nil", empty, err)
	}
}
