package files

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// SetEnvVars rewrites the value of each variable in vars on its existing
// KEY=value lines in the files rels, relative to dir. A variable that a file
// does not define is not added. A leading "export ", a trailing " # comment",
// trailing spaces, and Windows line endings are kept. A line whose value contains unquoted
// whitespace is left unchanged.
func SetEnvVars(dir string, rels []string, vars map[string]string) error {
	if len(vars) == 0 {
		return nil
	}
	patterns := make(map[string]*regexp.Regexp, len(vars))
	for name := range vars {
		patterns[name] = regexp.MustCompile("^(\\s*(?:export\\s+)?" + regexp.QuoteMeta(name) + "=)(?:\"[^\"]*\"|'[^']*'|[^\\s#\\r]*)(\\s+#[^\\r]*)?([ \\t]*)(\\r?)$")
	}
	for _, rel := range rels {
		path := filepath.Join(dir, rel)
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		lines := strings.Split(string(data), "\n")
		changed := false
		for i, line := range lines {
			for name, value := range vars {
				if updated := patterns[name].ReplaceAllString(line, "${1}"+value+"${2}${3}${4}"); updated != line {
					lines[i] = updated
					changed = true
					break
				}
			}
		}
		if !changed {
			continue
		}
		if err := replaceFile(path, []byte(strings.Join(lines, "\n"))); err != nil {
			return err
		}
	}
	return nil
}

// replaceFile swaps in a new file with the old content's permission bits. It
// writes a temporary file and renames it, so a read-only file (0444) still
// updates: the rename needs write access to the directory, not the file.
func replaceFile(path string, data []byte) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".grove-env-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(info.Mode().Perm()); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
