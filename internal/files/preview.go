package files

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// view is the filesystem that setup decisions read.
type view interface {
	stat(path string) (fs.FileMode, error)
	lstat(path string) (fs.FileMode, error)
}

type diskView struct{}

func (diskView) stat(path string) (fs.FileMode, error)  { return fileMode(os.Stat(path)) }
func (diskView) lstat(path string) (fs.FileMode, error) { return fileMode(os.Lstat(path)) }

func fileMode(info os.FileInfo, err error) (fs.FileMode, error) {
	if err != nil {
		return 0, err
	}
	return info.Mode(), nil
}

func exists(v view, path string) (bool, error) {
	if _, err := v.stat(path); err == nil {
		return true, nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	return false, nil
}

func needsSymlink(v view, src, dst, name string) (bool, error) {
	if mode, err := v.lstat(dst); err == nil {
		// dst exists — only ok if it's already a symlink (idempotent)
		if mode&os.ModeSymlink != 0 {
			return false, nil
		}
		return false, SymlinkConflictError{Name: name}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}

	// src doesn't exist — skip silently (e.g. node_modules not yet installed)
	return exists(v, src)
}

// plannedPath is a file, link, or directory as a previewed setup sees it.
type plannedPath struct {
	mode fs.FileMode
	// source is the link target, or the disk path that a copy mirrors. It is
	// empty for a parent directory that would be created.
	source string
}

// Preview answers the same questions as the setup functions of this package
// without writing. It remembers what each step would create, because a later
// step can depend on it. For example, copying apps/web/.env creates apps/web,
// which then conflicts with a configured apps/web symlink.
type Preview struct {
	// planned is keyed by paths that contain no links, so that two routes to
	// one destination share an entry.
	planned  map[string]plannedPath
	foldCase bool
}

// NewPreview returns a Preview of setup in the existing directory dstDir.
func NewPreview(dstDir string) *Preview {
	return &Preview{planned: map[string]plannedPath{}, foldCase: ignoresCase(dstDir)}
}

// ignoresCase reports whether the file system of path finds it by a name that
// differs only in case. It assumes ASCII case folding.
func ignoresCase(path string) bool {
	info, err := os.Lstat(path)
	if err != nil {
		return false
	}
	for ; path != filepath.Dir(path); path = filepath.Dir(path) {
		name := filepath.Base(path)
		swapped := strings.ToUpper(name)
		if swapped == name {
			swapped = strings.ToLower(name)
		}
		if swapped != name {
			other, err := os.Lstat(filepath.Join(filepath.Dir(path), swapped))
			return err == nil && os.SameFile(info, other)
		}
		if info, err = os.Lstat(filepath.Dir(path)); err != nil {
			return false
		}
	}
	return false
}

func (p *Preview) key(path string) string {
	if p.foldCase {
		return strings.ToLower(path)
	}
	return path
}

func (p *Preview) stat(path string) (fs.FileMode, error) {
	_, node, err := p.resolve(path, true)
	return node.mode, err
}

func (p *Preview) lstat(path string) (fs.FileMode, error) {
	_, node, err := p.resolve(path, false)
	return node.mode, err
}

// maxLinks bounds link resolution, so that a link cycle returns an error.
const maxLinks = 40

// missingPathError reports where path resolution stopped at a missing name.
type missingPathError struct {
	// path has no links. It is where a write would create the missing name.
	path string
	// last is true if only the final name is missing.
	last bool
}

func (e *missingPathError) Error() string { return e.path + ": " + fs.ErrNotExist.Error() }

func (e *missingPathError) Unwrap() error { return syscall.ENOENT }

// resolve walks the absolute path one name at a time through links on disk and
// planned links. It returns the path without links and what is there. The
// final name is followed only if follow is true.
func (p *Preview) resolve(path string, follow bool) (string, plannedPath, error) {
	current := string(filepath.Separator)
	node := plannedPath{mode: fs.ModeDir}
	// parents holds the node of each directory above current.
	parents := map[string]plannedPath{current: node}
	names := splitPath(path)
	for links := 0; len(names) > 0; {
		name := names[0]
		names = names[1:]
		if !node.mode.IsDir() {
			return "", plannedPath{}, &fs.PathError{Op: "stat", Path: path, Err: syscall.ENOTDIR}
		}
		if name == ".." {
			current = filepath.Dir(current)
			node = parents[current]
			continue
		}
		next := filepath.Join(current, name)
		child, err := p.child(node, next, name)
		if errors.Is(err, fs.ErrNotExist) {
			return "", plannedPath{}, &missingPathError{path: next, last: len(names) == 0}
		}
		if err != nil {
			return "", plannedPath{}, err
		}
		if child.mode&fs.ModeSymlink != 0 && (follow || len(names) > 0) {
			if links++; links > maxLinks {
				return "", plannedPath{}, &fs.PathError{Op: "stat", Path: path, Err: syscall.ELOOP}
			}
			if filepath.IsAbs(child.source) {
				current = string(filepath.Separator)
				node = parents[current]
			}
			// Do not clean the target: ".." applies after links are followed.
			names = append(splitPath(child.source), names...)
			continue
		}
		current, node = next, child
		parents[current] = node
	}
	return current, node, nil
}

func splitPath(path string) []string {
	return strings.FieldsFunc(path, func(r rune) bool { return r == filepath.Separator })
}

// child describes name inside parent, where path is their joined path.
func (p *Preview) child(parent plannedPath, path, name string) (plannedPath, error) {
	if node, ok := p.planned[p.key(path)]; ok {
		return node, nil
	}
	// A planned copy holds what its source holds. A relative link inside it
	// resolves from the copy, as it does after a real copy.
	mirrored := parent.source != ""
	if mirrored {
		path = filepath.Join(parent.source, name)
	}
	info, err := os.Lstat(path)
	if err != nil {
		return plannedPath{}, err
	}
	node := plannedPath{mode: info.Mode()}
	switch {
	case info.Mode()&fs.ModeSymlink != 0:
		node.source, err = os.Readlink(path)
	case mirrored && info.IsDir():
		node.source = path
	case mirrored && !info.Mode().IsRegular():
		// CopyDir skips sockets, FIFOs and devices.
		err = fs.ErrNotExist
	}
	return node, err
}

// mkdirAll plans the directories that os.MkdirAll would create and returns the
// path of dir without links. It does not predict permission or space errors.
func (p *Preview) mkdirAll(dir string) (string, error) {
	resolved, node, err := p.resolve(dir, true)
	if err == nil {
		if !node.mode.IsDir() {
			return "", &fs.PathError{Op: "mkdir", Path: dir, Err: syscall.ENOTDIR}
		}
		return resolved, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	if _, err := p.lstat(dir); err == nil {
		return "", &fs.PathError{Op: "mkdir", Path: dir, Err: fs.ErrExist}
	}
	parent, err := p.mkdirAll(filepath.Dir(dir))
	if err != nil {
		return "", err
	}
	resolved = filepath.Join(parent, filepath.Base(dir))
	p.planned[p.key(resolved)] = plannedPath{mode: fs.ModeDir}
	return resolved, nil
}

// copyFile plans what copyFile would do and returns the errors that the
// existing paths would cause.
func (p *Preview) copyFile(src, dst string) error {
	if _, err := p.mkdirAll(filepath.Dir(dst)); err != nil {
		return err
	}
	_, source, err := p.resolve(src, true)
	if err != nil {
		return fmt.Errorf("open %s: %w", src, err)
	}
	if source.mode.IsDir() {
		return &fs.PathError{Op: "read", Path: src, Err: syscall.EISDIR}
	}
	// A write follows a link at dst. It can create the target of a broken link
	// only if the target's parent exists.
	target, _, err := p.resolve(dst, true)
	var missing *missingPathError
	if errors.As(err, &missing) && missing.last {
		target, err = missing.path, nil
	}
	if err != nil {
		return fmt.Errorf("open %s: %w", dst, err)
	}
	p.planned[p.key(target)] = plannedPath{}
	return nil
}

// CopyMissingEnvFiles returns the files CopyMissingEnvFiles would copy. It
// refuses an unsafe destination with the same error, and only reads the disk.
func (p *Preview) CopyMissingEnvFiles(srcDir string, dst EnvDestination, filter EnvFilter) ([]string, error) {
	if _, err := envDestPrefix(dst); err != nil {
		return nil, err
	}
	return missingEnvFiles(p, srcDir, dst.Dir, filter, dst.Skip, func(src, to string) error {
		if err := ensureWithinRoot(dst.Top, to); err != nil {
			return err
		}
		return p.copyFile(src, to)
	})
}

// Symlink reports whether Symlink would create a link.
func (p *Preview) Symlink(srcDir, dstDir, name string) (bool, error) {
	src := filepath.Join(srcDir, name)
	dst := filepath.Join(dstDir, name)
	needed, err := needsSymlink(p, src, dst, name)
	if err != nil || !needed {
		return false, err
	}
	parent, err := p.mkdirAll(filepath.Dir(dst))
	if err != nil {
		return false, err
	}
	p.planned[p.key(filepath.Join(parent, filepath.Base(dst)))] = plannedPath{mode: fs.ModeSymlink, source: src}
	return true, nil
}

// Exists reports whether path would exist at this point of the setup.
func (p *Preview) Exists(path string) (bool, error) {
	return exists(p, path)
}

// CopyDir reports whether CopyDir would copy src to dst.
func (p *Preview) CopyDir(src, dst string) (bool, error) {
	resolvedSrc, source, err := p.resolve(src, true)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !source.mode.IsDir() {
		return true, p.copyFile(src, dst)
	}
	resolved, err := p.mkdirAll(dst)
	if err != nil {
		return false, err
	}
	p.planned[p.key(resolved)] = plannedPath{mode: fs.ModeDir, source: resolvedSrc}
	return true, nil
}
