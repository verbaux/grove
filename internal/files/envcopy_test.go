package files

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// replaceWriteEnvData swaps writeEnvData for the test.
func replaceWriteEnvData(t *testing.T, fn func(f *os.File, data []byte) error) {
	t.Helper()
	orig := writeEnvData
	writeEnvData = fn
	t.Cleanup(func() { writeEnvData = orig })
}

func assertNoTempFiles(t *testing.T, dir string) {
	t.Helper()
	leftovers, err := filepath.Glob(filepath.Join(dir, ".grove-env-*"))
	if err != nil || len(leftovers) != 0 {
		t.Fatalf("temporary files left behind: %v %v", leftovers, err)
	}
}

func TestCopyMissingEnvFilesLeavesNoPartialCopyOnWriteFailure(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	content := "PORT=1234\n" + strings.Repeat("#", 8192) + "\n"
	if err := os.WriteFile(filepath.Join(src, ".env"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	target := EnvDestination{Top: dst, Dir: dst, Vars: map[string]string{"PORT": "3711"}}
	// A file size limit of 4096 bytes: the first 4096 bytes land, then EFBIG.
	replaceWriteEnvData(t, func(f *os.File, data []byte) error {
		if _, err := f.Write(data[:4096]); err != nil {
			return err
		}
		return syscall.EFBIG
	})

	if _, err := CopyMissingEnvFiles(src, target, EnvFilter{}); !errors.Is(err, syscall.EFBIG) {
		t.Fatalf("CopyMissingEnvFiles error = %v, want EFBIG", err)
	}
	if _, err := os.Lstat(filepath.Join(dst, ".env")); !os.IsNotExist(err) {
		t.Fatalf("partial copy left at the destination: %v", err)
	}
	assertNoTempFiles(t, dst)

	writeEnvData = func(f *os.File, data []byte) error {
		_, err := f.Write(data)
		return err
	}
	copied, err := CopyMissingEnvFiles(src, target, EnvFilter{})
	if err != nil || len(copied) != 1 {
		t.Fatalf("retry copied %v, err %v", copied, err)
	}
	got, err := os.ReadFile(filepath.Join(dst, ".env"))
	if err != nil {
		t.Fatal(err)
	}
	if want := strings.Replace(content, "PORT=1234", "PORT=3711", 1); string(got) != want {
		t.Fatalf("retry wrote %d bytes starting %q, want %d bytes with PORT=3711", len(got), got[:12], len(want))
	}
}

func TestCopyMissingEnvFilesKeepsFileCreatedDuringCopy(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(src, ".env"), []byte("PORT=3000\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	userFile := filepath.Join(dst, ".env")
	replaceWriteEnvData(t, func(f *os.File, data []byte) error {
		if err := os.WriteFile(userFile, []byte("PORT=4242\n"), 0o600); err != nil {
			return err
		}
		_, err := f.Write(data)
		return err
	})

	copied, err := CopyMissingEnvFiles(src, EnvDestination{Top: dst, Dir: dst}, EnvFilter{})
	if err != nil || len(copied) != 0 {
		t.Fatalf("copied %v, err %v; want nothing copied", copied, err)
	}
	if got, _ := os.ReadFile(userFile); string(got) != "PORT=4242\n" {
		t.Fatalf("user file = %q, want it kept", got)
	}
	assertNoTempFiles(t, dst)
}

func TestCopyEnvFilesRefusesProjectDirLinkedOutOfWorktree(t *testing.T) {
	src, wt, outside := t.TempDir(), t.TempDir(), t.TempDir()
	touch(t, src, ".env")
	if err := os.Mkdir(filepath.Join(outside, "web"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(wt, "apps")); err != nil {
		t.Fatal(err)
	}

	dst := EnvDestination{Top: wt, Dir: filepath.Join(wt, "apps", "web")}
	if _, err := CopyEnvFiles(src, dst, EnvFilter{}); !errors.Is(err, ErrUnsafeEnvDestination) {
		t.Fatalf("CopyEnvFiles error = %v, want ErrUnsafeEnvDestination", err)
	}
	if _, err := os.Stat(filepath.Join(outside, "web", ".env")); !os.IsNotExist(err) {
		t.Fatalf("file written outside the worktree: %v", err)
	}
}

func TestCopyEnvFilesStaysInWorktreeWhenParentIsSwappedForLink(t *testing.T) {
	src, wt, outside := t.TempDir(), t.TempDir(), t.TempDir()
	touch(t, src, "sub/.env")
	sub := filepath.Join(wt, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	moved := filepath.Join(wt, "moved")
	// After the checks pass, sub becomes a link out of the worktree.
	replaceWriteEnvData(t, func(f *os.File, data []byte) error {
		if err := os.Rename(sub, moved); err != nil {
			return err
		}
		if err := os.Symlink(outside, sub); err != nil {
			return err
		}
		_, err := f.Write(data)
		return err
	})

	if _, err := CopyEnvFiles(src, EnvDestination{Top: wt, Dir: wt}, EnvFilter{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(outside, ".env")); !os.IsNotExist(err) {
		t.Fatalf("swapped link redirected the write outside the worktree: %v", err)
	}
	if _, err := os.Stat(filepath.Join(moved, ".env")); err != nil {
		t.Fatalf("copy did not land in the directory that was checked: %v", err)
	}
}

func TestCopyEnvFilesRefusesEnvLinkedToFileOutsideWorktree(t *testing.T) {
	src, dst, outside := t.TempDir(), t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(src, ".env"), []byte("PORT=1234\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	outsideFile := filepath.Join(outside, "real.env")
	if err := os.WriteFile(outsideFile, []byte("KEEP=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideFile, filepath.Join(dst, ".env")); err != nil {
		t.Fatal(err)
	}

	_, err := CopyEnvFiles(src, EnvDestination{Top: dst, Dir: dst}, EnvFilter{})
	if !errors.Is(err, ErrUnsafeEnvDestination) {
		t.Fatalf("CopyEnvFiles error = %v, want ErrUnsafeEnvDestination", err)
	}
	if got, err := os.ReadFile(outsideFile); err != nil || string(got) != "KEEP=1\n" {
		t.Fatalf("file outside the worktree = %q, %v; want it unchanged", got, err)
	}
	if fi, err := os.Lstat(filepath.Join(dst, ".env")); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("destination link was replaced: %v", err)
	}
}

func TestCopyEnvFilesSkipsSpecifiedPaths(t *testing.T) {
	src := t.TempDir()
	touch(t, src, ".env")
	touch(t, src, "apps/web/.env.dev")
	skip := map[string]bool{filepath.Join("apps", "web", ".env.dev"): true}

	// CopyMissingEnvFiles and Preview.CopyMissingEnvFiles must skip a path
	// even when it does not exist in dst yet.
	missingDst := t.TempDir()
	missingTarget := EnvDestination{Top: missingDst, Dir: missingDst, Skip: skip}

	previewCopied, err := NewPreview(missingDst).CopyMissingEnvFiles(src, missingTarget, EnvFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(previewCopied) != 1 || previewCopied[0] != ".env" {
		t.Fatalf("Preview.CopyMissingEnvFiles = %v, want [.env]", previewCopied)
	}

	copied, err := CopyMissingEnvFiles(src, missingTarget, EnvFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(copied) != 1 || copied[0] != ".env" {
		t.Fatalf("CopyMissingEnvFiles = %v, want [.env]", copied)
	}
	if _, err := os.Stat(filepath.Join(missingDst, "apps", "web", ".env.dev")); !os.IsNotExist(err) {
		t.Fatalf("skipped file should not exist in missingDst: %v", err)
	}

	// CopyEnvFiles (replace=true) must not overwrite an existing skipped file.
	replaceDst := t.TempDir()
	if err := os.MkdirAll(filepath.Join(replaceDst, "apps", "web"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(replaceDst, "apps", "web", ".env.dev"), []byte("BRANCH=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	copied, err = CopyEnvFiles(src, EnvDestination{Top: replaceDst, Dir: replaceDst, Skip: skip}, EnvFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(copied) != 1 || copied[0] != ".env" {
		t.Fatalf("CopyEnvFiles = %v, want [.env]", copied)
	}
	got, err := os.ReadFile(filepath.Join(replaceDst, "apps", "web", ".env.dev"))
	if err != nil || string(got) != "BRANCH=1\n" {
		t.Fatalf("skipped file = %q, %v; want BRANCH=1", got, err)
	}
}
