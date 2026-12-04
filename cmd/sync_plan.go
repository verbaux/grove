package cmd

import (
	"fmt"
	"strings"

	"github.com/verbaux/grove/internal/config"
	"github.com/verbaux/grove/internal/files"
	"github.com/verbaux/grove/internal/state"
)

type syncChange struct {
	Current string `json:"current"`
	Planned string `json:"planned"`
	Changes bool   `json:"changes"`
}

func newSyncChange(current, planned string) syncChange {
	return syncChange{Current: current, Planned: planned, Changes: current != planned}
}

// syncPlan is the output of sync --dry-run. Its field names differ from
// syncResult so that a plan cannot be read as completed work.
type syncPlan struct {
	DryRun           bool           `json:"dryRun"`
	Alias            string         `json:"alias"`
	Branch           string         `json:"branch"`
	Path             string         `json:"path"`
	Mode             syncChange     `json:"mode"`
	ConfigHash       syncChange     `json:"configHash"`
	EnvToCopy        []string       `json:"envToCopy"`
	SymlinksToCreate []string       `json:"symlinksToCreate"`
	DirsToCopy       []string       `json:"dirsToCopy"`
	Conflicts        []syncConflict `json:"conflicts"`
	HooksToRun       []string       `json:"hooksToRun"`
}

func planSync(root string, cfg config.Config, alias string, entry state.WorktreeEntry, reattach, hooks bool) (syncPlan, error) {
	result, conflicts, err := applySyncFiles(root, cfg, alias, entry, true, reattach, files.NewPreview(entry.Path))
	if err != nil {
		return syncPlan{}, err
	}
	configHash, err := config.SetupHash(cfg)
	if err != nil {
		return syncPlan{}, err
	}
	hooksToRun := []string{}
	if hooks {
		hooksToRun = append(hooksToRun, cfg.AfterCreate.Strings()...)
	}
	return syncPlan{
		DryRun:           true,
		Alias:            alias,
		Branch:           entry.Branch,
		Path:             entry.Path,
		Mode:             newSyncChange(syncModeName(entry.Detached), syncModeName(result.Detached)),
		ConfigHash:       newSyncChange(entry.ConfigHash, configHash),
		EnvToCopy:        append([]string{}, result.CopiedEnv...),
		SymlinksToCreate: result.Symlinked,
		DirsToCopy:       result.CopiedDirs,
		Conflicts:        conflicts,
		HooksToRun:       hooksToRun,
	}, nil
}

func syncModeName(detached bool) string {
	if detached {
		return "detached"
	}
	return "attached"
}

func printSyncPlan(plan syncPlan) {
	fmt.Printf("Dry run: plan to sync %q. Nothing was changed.\n", plan.Alias)
	printSyncPlanList("copy env", plan.EnvToCopy)
	printSyncPlanList("create symlinks", plan.SymlinksToCreate)
	printSyncPlanList("copy dirs", plan.DirsToCopy)
	if len(plan.Conflicts) > 0 {
		fmt.Println("  conflicts (would be skipped):")
		for _, conflict := range plan.Conflicts {
			fmt.Printf("    %s %s: %s\n", conflict.Kind, terminalSafe(conflict.Path), conflict.Reason)
		}
	}
	if plan.Mode.Changes {
		fmt.Printf("  mode: would change from %s to %s\n", plan.Mode.Current, plan.Mode.Planned)
	} else {
		fmt.Printf("  mode: would stay %s\n", plan.Mode.Current)
	}
	if plan.ConfigHash.Changes {
		fmt.Println("  config hash: would be updated")
	} else {
		fmt.Println("  config hash: would stay unchanged")
	}
	if len(plan.HooksToRun) > 0 {
		fmt.Println("  would run hooks, in order:")
		for i, command := range plan.HooksToRun {
			fmt.Printf("    %d. %s\n", i+1, terminalSafe(command))
		}
	}
}

func printSyncPlanList(label string, values []string) {
	if len(values) == 0 {
		return
	}
	fmt.Printf("  would %s: %s\n", label, terminalSafe(strings.Join(values, ", ")))
}

func expansionConflicts(kind string, warnings []config.PathExpansionWarning) []syncConflict {
	conflicts := make([]syncConflict, 0, len(warnings))
	paths := expansionWarningValues(warnings)
	for i, warning := range warnings {
		conflicts = append(conflicts, syncConflict{Kind: kind, Path: paths[i], Reason: string(warning.Reason)})
	}
	return conflicts
}
