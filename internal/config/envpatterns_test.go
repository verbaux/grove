package config

import (
	"strings"
	"testing"
)

func TestLoadEnvPatterns(t *testing.T) {
	cfg, err := loadJSON(t, `{"envInclude":[".dev.vars","config/*.key"],"envExclude":["fixtures"]}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.EnvInclude) != 2 || cfg.EnvInclude[1] != "config/*.key" || len(cfg.EnvExclude) != 1 {
		t.Fatalf("EnvInclude = %v, EnvExclude = %v", cfg.EnvInclude, cfg.EnvExclude)
	}
}

func TestLoadEnvPatternsRejectsInvalidPatterns(t *testing.T) {
	cases := map[string]struct {
		body string
		want string
	}{
		"empty":           {`{"envInclude":[""]}`, "envInclude \"\": pattern is empty"},
		"recursive":       {`{"envExclude":["apps/**/.env"]}`, "recursive ** is not supported"},
		"absolute":        {`{"envInclude":["/etc/passwd"]}`, "relative path inside the project"},
		"parent":          {`{"envExclude":["../other"]}`, "relative path inside the project"},
		"dot":             {`{"envExclude":["."]}`, "relative path inside the project"},
		"trailing slash":  {`{"envExclude":["apps/"]}`, `write the pattern as "apps"`},
		"leading dot":     {`{"envInclude":["./.dev.vars"]}`, `write the pattern as ".dev.vars"`},
		"malformed class": {`{"envExclude":["[abc"]}`, "syntax error in pattern"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := loadJSON(t, c.body)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("Load error = %v, want one containing %q", err, c.want)
			}
		})
	}
}

func TestSetupHashChangesOnlyWhenEnvPatternsAreSet(t *testing.T) {
	hash := func(c Config) string {
		h, err := SetupHash(c)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	base := Config{WorktreeDir: "../", Prefix: "p", Symlink: []string{"node_modules"}}
	// The value is the hash of base at commit f51f985, before these keys existed.
	const before = "sha256:632fa338c622b77131f91ad8059f436b9a01b45bf00925227a62e56449da85dc"
	if got := hash(base); got != before {
		t.Fatalf("SetupHash(base) = %s, want the earlier %s", got, before)
	}
	empty := base
	empty.EnvInclude, empty.EnvExclude = []string{}, []string{}
	if hash(empty) != before {
		t.Fatal("empty envInclude and envExclude must not change the setup hash")
	}
	include := base
	include.EnvInclude = []string{".dev.vars"}
	exclude := base
	exclude.EnvExclude = []string{".dev.vars"}
	if hash(include) == before || hash(exclude) == before || hash(include) == hash(exclude) {
		t.Fatal("envInclude and envExclude must each change the setup hash")
	}
}
