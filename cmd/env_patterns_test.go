package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/verbaux/grove/internal/config"
)

func setEnvPatternsTestHome(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
}

func TestCreateAndSyncApplyEnvPatterns(t *testing.T) {
	setEnvPatternsTestHome(t)
	cfg := config.Config{
		WorktreeDir: "../",
		Prefix:      "envpat",
		PortEnv:     []string{"PORT"},
		EnvInclude:  []string{".dev.vars"},
		EnvExclude:  []string{".env.production", "fixtures"},
	}
	dir := setupIntegrationRepo(t, cfg)
	writeTestFile(t, filepath.Join(dir, ".env"), "PORT=1\n")
	writeTestFile(t, filepath.Join(dir, ".env.production"), "SECRET=1\n")
	writeTestFile(t, filepath.Join(dir, ".dev.vars"), "PORT=1\n")
	writeTestFile(t, filepath.Join(dir, "fixtures", ".env"), "FIXTURE=1\n")
	writeTestFile(t, filepath.Join(dir, "config", "master.key"), "key\n")

	entry := createSyncTestWorktree(t, dir, "envpat", false)

	devVars, err := os.ReadFile(filepath.Join(entry.Path, ".dev.vars"))
	if err != nil {
		t.Fatalf("included .dev.vars was not copied: %v", err)
	}
	if want := fmt.Sprintf("PORT=%d\n", entry.Port); string(devVars) != want {
		t.Fatalf(".dev.vars = %q, want %q", devVars, want)
	}
	for _, rel := range []string{".env.production", filepath.Join("fixtures", ".env"), filepath.Join("config", "master.key")} {
		if _, err := os.Stat(filepath.Join(entry.Path, rel)); !os.IsNotExist(err) {
			t.Fatalf("%s should not be copied on create: %v", rel, err)
		}
	}

	cfg.EnvInclude = []string{"config/master.key"}
	cfg.EnvExclude = []string{".env.production", ".dev.vars"}
	if err := config.Save(dir, cfg); err != nil {
		t.Fatal(err)
	}

	plan, _ := assertDryRunMatchesSync(t, dir, "envpat", entry.Path, false)
	want := []string{filepath.Join("config", "master.key"), filepath.Join("fixtures", ".env")}
	if !slices.Equal(plan.EnvToCopy, want) || !plan.ConfigHash.Changes {
		t.Fatalf("plan env = %v, hash change = %v; want %v and a hash change", plan.EnvToCopy, plan.ConfigHash.Changes, want)
	}
	if _, err := os.Stat(filepath.Join(entry.Path, ".dev.vars")); err != nil {
		t.Fatalf("sync removed the now excluded .dev.vars: %v", err)
	}
}

func TestWhyAndDoctorReportEnvPatterns(t *testing.T) {
	setEnvPatternsTestHome(t)
	setupIntegrationRepo(t, config.Config{
		WorktreeDir: "../",
		Prefix:      "envwhy",
		EnvInclude:  []string{"*.pem"},
		EnvExclude:  []string{"fixtures"},
	})
	setCreateJSONFlags(t)
	if _, err := captureStdout(t, func() error { return runCreate(createCmd, []string{"feature/envwhy"}) }); err != nil {
		t.Fatal(err)
	}

	whyJSON = true
	t.Cleanup(func() { whyJSON = false })
	out, err := captureStdout(t, func() error { return runWhy(whyCmd, []string{"envwhy"}) })
	if err != nil {
		t.Fatal(err)
	}
	got := decodeJSON[whyResult](t, out)
	if got.EnvFiles == nil || !slices.Equal(got.EnvFiles.Include, []string{"*.pem"}) || !slices.Equal(got.EnvFiles.Exclude, []string{"fixtures"}) {
		t.Fatalf("envFiles = %+v, want include [*.pem] and exclude [fixtures]", got.EnvFiles)
	}

	doctorJSON = true
	t.Cleanup(func() { doctorJSON = false })
	out, err = captureStdout(t, func() error { return runDoctor(doctorCmd, nil) })
	if err != nil {
		t.Fatal(err)
	}
	result := decodeJSON[doctorJSONResult](t, out)
	for _, want := range []string{
		`envInclude pattern "*.pem" selects no file in main repo`,
		`envExclude pattern "fixtures" matches nothing in main repo`,
	} {
		if !slices.Contains(result.Diagnostics, diagnostic{levelWarn, want}) {
			t.Errorf("doctor diagnostics lack warning %q: %+v", want, result.Diagnostics)
		}
	}
}
