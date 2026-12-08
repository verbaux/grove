package files

import (
	"regexp"
	"strings"
)

// envVarRewriter returns a function that sets the value of each variable in
// vars on its existing KEY=value lines. A variable that the content does not
// define is not added. A leading "export ", a trailing " # comment", trailing
// spaces, and Windows line endings are kept. A line whose value contains
// unquoted whitespace is left unchanged.
func envVarRewriter(vars map[string]string) func([]byte) []byte {
	if len(vars) == 0 {
		return func(data []byte) []byte { return data }
	}
	patterns := make(map[string]*regexp.Regexp, len(vars))
	for name := range vars {
		patterns[name] = regexp.MustCompile("^(\\s*(?:export\\s+)?" + regexp.QuoteMeta(name) + "=)(?:\"[^\"]*\"|'[^']*'|[^\\s#\\r]*)(\\s+#[^\\r]*)?([ \\t]*)(\\r?)$")
	}
	return func(data []byte) []byte {
		lines := strings.Split(string(data), "\n")
		for i, line := range lines {
			for name, value := range vars {
				if updated := patterns[name].ReplaceAllString(line, "${1}"+value+"${2}${3}${4}"); updated != line {
					lines[i] = updated
					break
				}
			}
		}
		return []byte(strings.Join(lines, "\n"))
	}
}
