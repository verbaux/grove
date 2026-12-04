package files

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSetEnvVars(t *testing.T) {
	dir := t.TempDir()
	content := "PORT=3000\nexport API_PORT = 1\nexport PORT=3000 # dev\nOTHER_PORT=9\nHOST=x\nPORTAL=1\nAPI_PORT=\"1 2\" # q\nexport PORT=1  \t\n"
	path := filepath.Join(dir, ".env")
	if err := os.WriteFile(path, []byte(content), 0o640); err != nil {
		t.Fatal(err)
	}
	crlf := filepath.Join(dir, ".env.crlf")
	if err := os.WriteFile(crlf, []byte("PORT=1\r\nHOST=x\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	err := SetEnvVars(dir, []string{".env", ".env.crlf"}, map[string]string{"PORT": "3456", "API_PORT": "3457"})
	if err != nil {
		t.Fatal(err)
	}

	got, _ := os.ReadFile(path)
	// "API_PORT = 1" has spaces around "=", which is not KEY=value, so it stays.
	want := "PORT=3456\nexport API_PORT = 1\nexport PORT=3456 # dev\nOTHER_PORT=9\nHOST=x\nPORTAL=1\nAPI_PORT=3457 # q\nexport PORT=3456  \t\n"
	if string(got) != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	gotCRLF, _ := os.ReadFile(crlf)
	if string(gotCRLF) != "PORT=3456\r\nHOST=x\r\n" {
		t.Fatalf("crlf file = %q", gotCRLF)
	}
	info, _ := os.Stat(path)
	if info.Mode().Perm() != 0o640 {
		t.Fatalf("mode = %v, want 0640", info.Mode().Perm())
	}
}

func TestSetEnvVarsUpdatesReadOnlyFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".env")
	if err := os.WriteFile(path, []byte("PORT=3000\n"), 0o444); err != nil {
		t.Fatal(err)
	}
	if err := SetEnvVars(dir, []string{".env"}, map[string]string{"PORT": "3456"}); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	if string(got) != "PORT=3456\n" {
		t.Fatalf("file = %q", got)
	}
	info, _ := os.Stat(path)
	if info.Mode().Perm() != 0o444 {
		t.Fatalf("mode = %v, want 0444", info.Mode().Perm())
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatalf("temporary files left behind: %v", entries)
	}
}

func TestSetEnvVarsLeavesFileWithoutVariable(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".env")
	if err := os.WriteFile(path, []byte("HOST=x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := SetEnvVars(dir, []string{".env"}, map[string]string{"PORT": "1"}); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	if string(got) != "HOST=x" {
		t.Fatalf("file = %q, want unchanged", got)
	}
}
