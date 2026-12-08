package files

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func envFilterProject(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{
		".env",
		".env.production",
		".dev.vars",
		"apps/web/.env",
		"apps/web/.dev.vars",
		"apps/legacy/.env",
		"config/master.key",
		"config/other.key",
		"fixtures/.env",
		"node_modules/pkg/.dev.vars",
	} {
		touch(t, dir, name)
	}
	return dir
}

func TestFindEnvFilesAppliesIncludeAndExclude(t *testing.T) {
	dir := envFilterProject(t)
	filter := EnvFilter{
		Include: []string{".dev.vars", "config/master.key"},
		Exclude: []string{".env.production", "apps/legacy", "fixtures", "apps/web/.dev.vars"},
	}

	found, err := FindEnvFiles(dir, filter)
	if err != nil {
		t.Fatal(err)
	}
	got := make([]string, len(found))
	for i, f := range found {
		got[i] = filepath.ToSlash(f)
	}
	slices.Sort(got)
	// .dev.vars under node_modules stays out: built-in skips win over include.
	want := []string{".dev.vars", ".env", "apps/web/.env", "config/master.key"}
	if !slices.Equal(got, want) {
		t.Fatalf("FindEnvFiles = %v, want %v", got, want)
	}
}

func TestUnusedEnvPatterns(t *testing.T) {
	dir := envFilterProject(t)
	filter := EnvFilter{
		// config/master.key is excluded, so its include selects nothing.
		Include: []string{".dev.vars", "*.pem", "config/master.key"},
		Exclude: []string{"fixtures", "config/master.key", "tmp"},
	}

	include, exclude, err := UnusedEnvPatterns(dir, filter)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"*.pem", "config/master.key"}; !slices.Equal(include, want) {
		t.Errorf("unused include = %v, want %v", include, want)
	}
	if want := []string{"tmp"}; !slices.Equal(exclude, want) {
		t.Errorf("unused exclude = %v, want %v", exclude, want)
	}
}

func TestUnusedEnvPatternsCountsExcludedSkippedDirectories(t *testing.T) {
	dir := envFilterProject(t)
	touch(t, dir, "apps/web/dist/.env")

	_, exclude, err := UnusedEnvPatterns(dir, EnvFilter{Exclude: []string{"node_modules", "dist", "build"}})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"build"}; !slices.Equal(exclude, want) {
		t.Fatalf("unused exclude = %v, want %v", exclude, want)
	}
}

func TestCopyMissingEnvFilesUsesFilter(t *testing.T) {
	src := envFilterProject(t)
	dst := t.TempDir()
	filter := EnvFilter{Include: []string{"config/master.key"}, Exclude: []string{".env.production", "apps", "fixtures"}}

	copied, err := CopyMissingEnvFiles(src, EnvDestination{Top: dst, Dir: dst}, filter)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(copied)
	if want := []string{".env", filepath.Join("config", "master.key")}; !slices.Equal(copied, want) {
		t.Fatalf("copied = %v, want %v", copied, want)
	}
	if _, err := os.Stat(filepath.Join(dst, ".env.production")); !os.IsNotExist(err) {
		t.Fatalf("excluded .env.production was copied: %v", err)
	}
}
