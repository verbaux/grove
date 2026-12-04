package git

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestChangedFilesCoversCommittedStagedUnstagedAndUntracked(t *testing.T) {
	dir := setupTestRepo(t)
	gitIn(t, dir, "branch", "-M", "main")
	for _, name := range []string{"base.txt", "edit.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x\n"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	gitIn(t, dir, "add", ".")
	gitIn(t, dir, "commit", "-m", "base")
	gitIn(t, dir, "checkout", "-b", "feature")

	write := func(name string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("y\n"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write("committed.txt")
	gitIn(t, dir, "add", "committed.txt")
	gitIn(t, dir, "commit", "-m", "committed")
	write("staged.txt")
	gitIn(t, dir, "add", "staged.txt")
	write("edit.txt")
	write("untracked.txt")

	got, err := ChangedFiles(dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"committed.txt", "edit.txt", "staged.txt", "untracked.txt"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ChangedFiles = %v, want %v", got, want)
	}
}

func TestChangedFilesReportsBothSidesOfRenameAndKeepsSpaces(t *testing.T) {
	dir := setupTestRepo(t)
	gitIn(t, dir, "branch", "-M", "main")
	if err := os.WriteFile(filepath.Join(dir, "old.txt"), []byte("content\n"), 0644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "add", ".")
	gitIn(t, dir, "commit", "-m", "base")
	gitIn(t, dir, "checkout", "-b", "feature")
	gitIn(t, dir, "mv", "old.txt", "new.txt")
	if err := os.WriteFile(filepath.Join(dir, " spaced "), []byte("x\n"), 0644); err != nil {
		t.Fatal(err)
	}

	got, err := ChangedFiles(dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{" spaced ", "new.txt", "old.txt"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ChangedFiles = %q, want %q", got, want)
	}
}

func TestChangedFilesIgnoresChangesMadeOnlyOnBase(t *testing.T) {
	dir := setupTestRepo(t)
	gitIn(t, dir, "branch", "-M", "main")
	gitIn(t, dir, "checkout", "-b", "feature")
	gitIn(t, dir, "checkout", "main")
	if err := os.WriteFile(filepath.Join(dir, "main-only.txt"), []byte("z\n"), 0644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "add", ".")
	gitIn(t, dir, "commit", "-m", "main change")
	gitIn(t, dir, "checkout", "feature")

	got, err := ChangedFiles(dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("ChangedFiles = %v, want none", got)
	}
}
