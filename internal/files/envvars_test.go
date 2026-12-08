package files

import (
	"os"
	"path/filepath"
	"testing"
)

// copyWithVars copies src/name into a new directory with vars set and
// returns the copy's path.
func copyWithVars(t *testing.T, src, name string, vars map[string]string) string {
	t.Helper()
	dst := t.TempDir()
	if _, err := CopyEnvFiles(src, EnvDestination{Top: dst, Dir: dst, Vars: vars}, EnvFilter{}); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dst, name)
}

func TestCopyEnvFilesSetsVars(t *testing.T) {
	src := t.TempDir()
	content := "PORT=3000\nexport API_PORT = 1\nexport PORT=3000 # dev\nOTHER_PORT=9\nHOST=x\nPORTAL=1\nAPI_PORT=\"1 2\" # q\nexport PORT=1  \t\n"
	if err := os.WriteFile(filepath.Join(src, ".env"), []byte(content), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, ".env.crlf"), []byte("PORT=1\r\nHOST=x\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	vars := map[string]string{"PORT": "3456", "API_PORT": "3457"}
	path := copyWithVars(t, src, ".env", vars)

	got, _ := os.ReadFile(path)
	// "API_PORT = 1" has spaces around "=", which is not KEY=value, so it stays.
	want := "PORT=3456\nexport API_PORT = 1\nexport PORT=3456 # dev\nOTHER_PORT=9\nHOST=x\nPORTAL=1\nAPI_PORT=3457 # q\nexport PORT=3456  \t\n"
	if string(got) != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	gotCRLF, _ := os.ReadFile(filepath.Join(filepath.Dir(path), ".env.crlf"))
	if string(gotCRLF) != "PORT=3456\r\nHOST=x\r\n" {
		t.Fatalf("crlf file = %q", gotCRLF)
	}
	info, _ := os.Stat(path)
	if info.Mode().Perm() != 0o640 {
		t.Fatalf("mode = %v, want 0640", info.Mode().Perm())
	}
}

func TestCopyEnvFilesSetsVarsInReadOnlyFile(t *testing.T) {
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, ".env"), []byte("PORT=3000\n"), 0o444); err != nil {
		t.Fatal(err)
	}
	path := copyWithVars(t, src, ".env", map[string]string{"PORT": "3456"})
	got, _ := os.ReadFile(path)
	if string(got) != "PORT=3456\n" {
		t.Fatalf("file = %q", got)
	}
	info, _ := os.Stat(path)
	if info.Mode().Perm() != 0o444 {
		t.Fatalf("mode = %v, want 0444", info.Mode().Perm())
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Fatalf("temporary files left behind: %v", entries)
	}
}

func TestCopyEnvFilesLeavesFileWithoutVariable(t *testing.T) {
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, ".env"), []byte("HOST=x"), 0o600); err != nil {
		t.Fatal(err)
	}
	path := copyWithVars(t, src, ".env", map[string]string{"PORT": "1"})
	got, _ := os.ReadFile(path)
	if string(got) != "HOST=x" {
		t.Fatalf("file = %q, want unchanged", got)
	}
}
