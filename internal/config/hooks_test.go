package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func loadJSON(t *testing.T, body string) (Config, error) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
	return Load(dir)
}

func TestLoadHooksAcceptsStringOrArray(t *testing.T) {
	cfg, err := loadJSON(t, `{"hooks":{"before":{"create":"a"},"after":{"review":["b","c"],"remove":"d"}}}`)
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.HooksFor(HookBefore, EventCreate); len(got) != 1 || got[0].Run != "a" {
		t.Fatalf("before.create = %v", got)
	}
	if got := cfg.HooksFor(HookAfter, EventReview); len(got) != 2 || got[1].Run != "c" {
		t.Fatalf("after.review = %v", got)
	}
	if got := cfg.HooksFor(HookAfter, EventCreate); len(got) != 0 {
		t.Fatalf("after.create = %v, want none", got)
	}
}

func TestLoadHooksRejectsUnknownPhaseAndEvent(t *testing.T) {
	for name, body := range map[string]string{
		"phase": `{"hooks":{"befor":{"create":"a"}}}`,
		"event": `{"hooks":{"before":{"creat":"a"}}}`,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := loadJSON(t, body)
			if err == nil || !strings.Contains(err.Error(), "unknown field") {
				t.Fatalf("err = %v, want unknown field error", err)
			}
		})
	}
}

func TestSetupHashChangesOnlyWhenHooksAreSet(t *testing.T) {
	base := Config{WorktreeDir: "../", Prefix: "p"}
	empty := base
	empty.Hooks = &Hooks{}
	withHook := base
	withHook.Hooks = &Hooks{After: EventHooks{Create: Commands("make")}}

	hash := func(c Config) string {
		h, err := SetupHash(c)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	if hash(base) != hash(empty) {
		t.Fatal("an empty hooks block must not change the setup hash")
	}
	if hash(base) == hash(withHook) {
		t.Fatal("a configured hook must change the setup hash")
	}
}

func TestLoadHookCommandObjects(t *testing.T) {
	cfg, err := loadJSON(t, `{"afterCreate":["a",{"run":"b","dir":"packages/api"}],"hooks":{"after":{"create":{"run":"c","dir":"web"}}}}`)
	if err != nil {
		t.Fatal(err)
	}
	want := HookCommands{{Run: "a"}, {Run: "b", Dir: "packages/api"}}
	if len(cfg.AfterCreate) != 2 || cfg.AfterCreate[0] != want[0] || cfg.AfterCreate[1] != want[1] {
		t.Fatalf("afterCreate = %+v, want %+v", cfg.AfterCreate, want)
	}
	if got := cfg.HooksFor(HookAfter, EventCreate); len(got) != 1 || got[0] != (HookCommand{Run: "c", Dir: "web"}) {
		t.Fatalf("after.create = %+v", got)
	}
}

func TestLoadRejectsInvalidHookCommandObjects(t *testing.T) {
	for _, body := range []string{
		`{"afterCreate":{"run":"a","dir":"../other"}}`,
		`{"afterCreate":{"run":"a","dir":"/tmp"}}`,
		`{"hooks":{"before":{"remove":[{"run":"a","dir":".."}]}}}`,
		`{"afterCreate":{"run":""}}`,
		`{"afterCreate":{"run":"a","cwd":"x"}}`,
		`{"afterCreate":["a",""]}`,
		`{"hooks":{"after":{"create":["a",null]}}}`,
	} {
		if _, err := loadJSON(t, body); err == nil {
			t.Errorf("Load(%s) succeeded, want an error", body)
		}
	}
}

func TestHookCommandsMarshalPlainCommandsAsStrings(t *testing.T) {
	for _, tc := range []struct {
		in   HookCommands
		want string
	}{
		{Commands("a"), `"a"`},
		{Commands("a", "b"), `["a","b"]`},
		{HookCommands{{Run: "a", Dir: "web"}}, `{"run":"a","dir":"web"}`},
	} {
		got, err := json.Marshal(tc.in)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != tc.want {
			t.Errorf("Marshal(%+v) = %s, want %s", tc.in, got, tc.want)
		}
	}
}

func TestSetupHashKeepsValueForPlainCommands(t *testing.T) {
	cfg := Config{WorktreeDir: "../", Prefix: "p", AfterCreate: Commands("a", "b"), BeforeRemove: Commands("r"),
		Hooks: &Hooks{After: EventHooks{Review: Commands("x"), Create: Commands("y", "z")}}}
	// Worktrees created before hook commands had a dir store this hash.
	const before = "sha256:53895009a9c0a8b19cea18c50a14a4a96de0b02b56b5783c0ab95d463079e676"
	if got, err := SetupHash(cfg); err != nil || got != before {
		t.Fatalf("SetupHash = %s, %v; want %s", got, err, before)
	}
	cfg.AfterCreate[0].Dir = "web"
	if got, _ := SetupHash(cfg); got == before {
		t.Fatal("SetupHash ignores dir")
	}
}
