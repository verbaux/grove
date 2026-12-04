package config

import (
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
	if got := cfg.HooksFor(HookBefore, EventCreate); len(got) != 1 || got[0] != "a" {
		t.Fatalf("before.create = %v", got)
	}
	if got := cfg.HooksFor(HookAfter, EventReview); len(got) != 2 || got[1] != "c" {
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
	withHook.Hooks = &Hooks{After: EventHooks{Create: HookCommands{"make"}}}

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
