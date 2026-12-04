package cmd

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/verbaux/grove/internal/config"
)

func TestWhyListsEventHooks(t *testing.T) {
	setupIntegrationRepo(t, config.Config{
		WorktreeDir: "../",
		Prefix:      "why",
		Symlink:     []string{},
		Hooks: &config.Hooks{
			Before: config.EventHooks{Create: config.HookCommands{"true"}},
			After:  config.EventHooks{Review: config.HookCommands{"true", "echo b"}},
		},
	})
	setCreateJSONFlags(t)
	if _, err := captureStdout(t, func() error { return runCreate(createCmd, []string{"feature/x"}) }); err != nil {
		t.Fatal(err)
	}

	whyJSON = true
	t.Cleanup(func() { whyJSON = false })
	out, err := captureStdout(t, func() error { return runWhy(whyCmd, []string{"x"}) })
	if err != nil {
		t.Fatal(err)
	}
	var got whyResult
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, out)
	}
	if len(got.EventHooks) != 2 || !slices.Equal(got.EventHooks["before.create"], []string{"true"}) || !slices.Equal(got.EventHooks["after.review"], []string{"true", "echo b"}) {
		t.Fatalf("eventHooks = %v", got.EventHooks)
	}

	whyJSON = false
	text, err := captureStdout(t, func() error { return runWhy(whyCmd, []string{"x"}) })
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "hooks.before.create:") || !strings.Contains(text, "hooks.after.review:") {
		t.Fatalf("text output lacks event hooks:\n%s", text)
	}
}
