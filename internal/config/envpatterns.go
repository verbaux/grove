package config

import (
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"strings"
)

// validateEnvPatterns checks envInclude and envExclude. A pattern uses
// path.Match syntax with forward slashes and is relative to the directory of
// .groverc.json. A pattern without a slash matches a name at any depth, so
// recursive ** is rejected rather than read as a single *.
func (c Config) validateEnvPatterns() error {
	for _, field := range []struct {
		name     string
		patterns []string
	}{{"envInclude", c.EnvInclude}, {"envExclude", c.EnvExclude}} {
		for _, pattern := range field.patterns {
			if err := validateEnvPattern(pattern); err != nil {
				return fmt.Errorf(".groverc.json: %s %q: %w", field.name, pattern, err)
			}
		}
	}
	return nil
}

func validateEnvPattern(pattern string) error {
	switch {
	case pattern == "":
		return errors.New("pattern is empty")
	case strings.Contains(pattern, "**"):
		return errors.New("recursive ** is not supported; a pattern without / matches a name at any depth")
	case pattern == "." || !filepath.IsLocal(filepath.FromSlash(pattern)):
		return errors.New("pattern must be a relative path inside the project, without ..")
	case path.Clean(pattern) != pattern:
		return fmt.Errorf("write the pattern as %q", path.Clean(pattern))
	}
	if _, err := path.Match(pattern, ""); err != nil {
		return err
	}
	return nil
}
