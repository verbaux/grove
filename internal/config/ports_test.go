package config

import (
	"slices"
	"strings"
	"testing"
)

func TestLoadPorts(t *testing.T) {
	cfg, err := loadJSON(t, `{"portEnv":["PORT"],"ports":{"db":[],"api":["API_PORT"]}}`)
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.PortNames(); !slices.Equal(got, []string{"api", "db"}) {
		t.Fatalf("PortNames = %v, want [api db]", got)
	}
	if got := PortEnvName("api"); got != "GROVE_PORT_API" {
		t.Fatalf("PortEnvName = %q", got)
	}
}

func TestLoadPortsRejectsInvalidConfig(t *testing.T) {
	cases := map[string]struct {
		body string
		want string
	}{
		"uppercase name":   {`{"ports":{"API":[]}}`, "lowercase"},
		"dash in name":     {`{"ports":{"web-api":[]}}`, "lowercase"},
		"reserved name":    {`{"ports":{"port":[]}}`, "reserved"},
		"same as portEnv":  {`{"portEnv":["PORT"],"ports":{"api":["PORT"]}}`, "portEnv and ports.api"},
		"two named ports":  {`{"ports":{"api":["X"],"db":["X"]}}`, "ports.api and ports.db"},
		"repeated in list": {`{"ports":{"api":["X","X"]}}`, "listed twice in ports.api"},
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

func TestSetupHashChangesOnlyWhenPortsAreSet(t *testing.T) {
	hash := func(c Config) string {
		h, err := SetupHash(c)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	base := Config{WorktreeDir: "../", Prefix: "p", PortEnv: []string{"PORT"}}
	empty := base
	empty.Ports = map[string][]string{}
	if hash(base) != hash(empty) {
		t.Fatal("an empty ports block must not change the setup hash")
	}
	nullVars := base
	nullVars.Ports = map[string][]string{"db": nil}
	emptyVars := base
	emptyVars.Ports = map[string][]string{"db": {}}
	if hash(nullVars) != hash(emptyVars) {
		t.Fatal("null and empty variable lists must hash the same")
	}
	if hash(base) == hash(emptyVars) {
		t.Fatal("a named port must change the setup hash")
	}
}
