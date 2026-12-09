package files

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

// ErrUnsafeEnvDestination indicates that a copied file cannot be written
// safely: a symlink on its path leads outside the worktree, or a symlink at
// its destination points to a missing file.
var ErrUnsafeEnvDestination = errors.New("unsafe .env destination")

// EnvDestination is where copied .env files go.
type EnvDestination struct {
	// Top is the top of the worktree. No copy is written outside it, also
	// when a symlink in the path is replaced during the copy.
	Top string
	// Dir is the directory at or below Top that matches the source directory.
	Dir string
	// Vars maps variable names to the values that each copy gets, with the
	// rules of envVarRewriter.
	Vars map[string]string
	// Skip lists relative paths (from srcDir) that must not be copied,
	// such as files tracked by git.
	Skip map[string]bool
}

// writeEnvData writes a copy's content; tests replace it to fail a write.
var writeEnvData = func(f *os.File, data []byte) error {
	_, err := f.Write(data)
	return err
}

// CopyEnvFiles copies the files FindEnvFiles selects from srcDir to dst,
// preserving the directory structure and replacing existing files.
func CopyEnvFiles(srcDir string, dst EnvDestination, filter EnvFilter) ([]string, error) {
	return copyEnvFiles(srcDir, dst, filter, true)
}

// CopyMissingEnvFiles copies the files FindEnvFiles selects that do not
// already exist in dst. Existing destination files are left untouched, also
// when one appears during the copy.
func CopyMissingEnvFiles(srcDir string, dst EnvDestination, filter EnvFilter) ([]string, error) {
	return copyEnvFiles(srcDir, dst, filter, false)
}

// copyEnvFiles writes each copy completely to a temporary file next to its
// destination, then publishes it under its name in one step. A failed copy
// leaves no file at the destination, so a later run copies it again.
func copyEnvFiles(srcDir string, dst EnvDestination, filter EnvFilter, replace bool) ([]string, error) {
	rels, err := FindEnvFiles(srcDir, filter)
	if err != nil || len(rels) == 0 {
		return nil, err
	}
	prefix, err := envDestPrefix(dst)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(dst.Top)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	rewrite := envVarRewriter(dst.Vars)

	var copied []string
	for _, rel := range rels {
		if dst.Skip[rel] {
			continue
		}
		name := filepath.Join(prefix, rel)
		full := filepath.Join(dst.Top, name)
		if !replace {
			if found, err := Exists(full); err != nil {
				return copied, err
			} else if found {
				continue
			}
		}
		if err := ensureWithinRoot(dst.Top, full); err != nil {
			return copied, err
		}
		written, err := writeEnvCopy(root, filepath.Join(srcDir, rel), name, rewrite, replace)
		if err != nil {
			return copied, fmt.Errorf("copy %s: %w", rel, err)
		}
		if written {
			copied = append(copied, rel)
		}
	}
	return copied, nil
}

// envDestPrefix returns dst.Dir relative to dst.Top.
func envDestPrefix(dst EnvDestination) (string, error) {
	prefix, err := filepath.Rel(dst.Top, dst.Dir)
	if err != nil || !filepath.IsLocal(prefix) {
		return "", fmt.Errorf("%w: %s is not inside %s", ErrUnsafeEnvDestination, dst.Dir, dst.Top)
	}
	return prefix, nil
}

// writeEnvCopy writes src, changed by rewrite, to name under root. It returns
// false when replace is false and name already exists.
func writeEnvCopy(root *os.Root, src, name string, rewrite func([]byte) []byte, replace bool) (bool, error) {
	data, perm, err := readEnvSource(src)
	if err != nil {
		return false, err
	}
	data = rewrite(data)
	if err := mkdirAllIn(root, filepath.Dir(name)); err != nil {
		return false, err
	}
	// Every later call names one entry of this directory, so a symlink
	// swapped into a parent path cannot redirect the write.
	dir, err := root.Open(filepath.Dir(name))
	if err != nil {
		return false, err
	}
	defer dir.Close()
	dirfd := int(dir.Fd())
	base := filepath.Base(name)

	tmpName, err := writeTempIn(dirfd, data, perm)
	if err != nil {
		return false, err
	}
	defer unix.Unlinkat(dirfd, tmpName, 0)
	if replace {
		if err := unix.Renameat(dirfd, tmpName, dirfd, base); err != nil {
			return false, fmt.Errorf("publish %s: %w", name, err)
		}
		return true, nil
	}
	// A hard link fails instead of replacing a file that appeared meanwhile.
	if err := unix.Linkat(dirfd, tmpName, dirfd, base, 0); err != nil {
		if errors.Is(err, unix.EEXIST) {
			return false, nil
		}
		return false, fmt.Errorf("publish %s: %w", name, err)
	}
	return true, nil
}

// writeTempIn writes data to a new file in the directory dirfd with the
// permission bits perm and returns the file's name. On error it leaves no file.
func writeTempIn(dirfd int, data []byte, perm fs.FileMode) (string, error) {
	var fd int
	var tmpName string
	for attempt := 0; ; attempt++ {
		suffix := make([]byte, 8)
		if _, err := rand.Read(suffix); err != nil {
			return "", err
		}
		tmpName = ".grove-env-" + hex.EncodeToString(suffix)
		var err error
		fd, err = unix.Openat(dirfd, tmpName, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, uint32(perm))
		if err == nil {
			break
		}
		if !errors.Is(err, unix.EEXIST) || attempt == 9 {
			return "", err
		}
	}
	f := os.NewFile(uintptr(fd), tmpName)
	err := writeEnvData(f, data)
	if err == nil {
		// Chmod covers the umask.
		err = f.Chmod(perm)
	}
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = unix.Unlinkat(dirfd, tmpName, 0)
		return "", err
	}
	return tmpName, nil
}

// readEnvSource returns the content and permission bits of src.
func readEnvSource(src string) ([]byte, fs.FileMode, error) {
	in, err := os.Open(src)
	if err != nil {
		return nil, 0, err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return nil, 0, err
	}
	data, err := io.ReadAll(in)
	return data, info.Mode().Perm(), err
}

// mkdirAllIn creates the directory rel and its missing parents under root.
func mkdirAllIn(root *os.Root, rel string) error {
	if rel == "." {
		return nil
	}
	current := ""
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		current = filepath.Join(current, part)
		if err := root.Mkdir(current, 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
			return err
		}
	}
	return nil
}

// ensureWithinRoot returns ErrUnsafeEnvDestination when dst, a path under
// root, leads outside root through a symlink. The deepest existing parent
// decides where missing parents are created. A symlink at dst must resolve to
// an existing file inside root. It gives a clear error before the copy; the
// writes themselves are confined by os.Root and directory descriptors.
func ensureWithinRoot(root, dst string) error {
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return err
	}
	parent := filepath.Dir(dst)
	for {
		if _, err := os.Lstat(parent); err == nil {
			break
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		parent = filepath.Dir(parent)
	}
	resolvedParent, err := filepath.EvalSymlinks(parent)
	if err != nil {
		return fmt.Errorf("%w: %s: %w", ErrUnsafeEnvDestination, dst, err)
	}
	if !isWithin(resolvedRoot, resolvedParent) {
		return fmt.Errorf("%w: %s leads outside the worktree through a symlink", ErrUnsafeEnvDestination, dst)
	}
	info, err := os.Lstat(dst)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink == 0 {
		return nil
	}
	target, err := filepath.EvalSymlinks(dst)
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%w: %s is a symlink to a missing file", ErrUnsafeEnvDestination, dst)
	}
	if err != nil {
		return fmt.Errorf("%w: %s: %w", ErrUnsafeEnvDestination, dst, err)
	}
	if !isWithin(resolvedRoot, target) {
		return fmt.Errorf("%w: %s leads outside the worktree through a symlink", ErrUnsafeEnvDestination, dst)
	}
	return nil
}

// isWithin reports whether path is root or a path below it. Both are clean
// absolute paths.
func isWithin(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
