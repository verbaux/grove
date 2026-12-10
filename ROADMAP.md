# Roadmap

Planned direction for Grove. Horizons are priority buckets, not hard dates — items move as needs change. Some items within sections carry ordering dependencies, noted inline. Contributions and suggestions welcome.

## Current status

Latest published tag: `v0.20.0`, which adds `grove create --pr` and makes `grove review` skip `afterCreate` and the `create` event hooks unless `--setup` is passed. `v0.19.1` was a fix release: `.env*` copies skip files that git tracks. `v0.19.0` added `--no-hooks` to `grove create` and `grove review`. `v0.18.0` added event hooks, named ports, `.env` include and exclude patterns, GitLab merge requests in `grove review`, `grove why`, and guardrails for agents: a worktree limit, parallel-edit warnings, and non-interactive failures.

## Recently shipped

- **PR worktrees for development.** `grove create --pr <number>` checks out a GitHub PR or GitLab MR with the full `create` setup and hooks, and `grove prune --reviews` never selects it. `grove review` stays lightweight: it skips `afterCreate` and the `create` event hooks unless `--setup` is passed. Both commands reopen an existing fork branch without discarding local commits.
- **Setup without hooks.** `grove create --no-hooks` and `grove review --no-hooks` create a worktree without running `afterCreate`, `afterDetachedCreate`, or the `create` and `review` event hooks. Port, `.env*` copies, symlinks, `copyDirs`, and rollback work as usual.
- **`grove review` for GitLab.** `grove review` checks out GitLab merge requests through `glab`, including MRs from forks. The code host comes from the `origin` remote, and `--provider` overrides it for self-hosted GitLab on another domain. `grove doctor` checks the matching CLI.
- **`.env` include/exclude.** `envInclude` and `envExclude` in `.groverc.json` add files to the `.env*` copy or leave files and directories out. Create, review, sync, and its dry run share the rules; `grove why` lists the patterns and `grove doctor` warns about patterns that match nothing.
- **Multiple ports per worktree.** `ports` in `.groverc.json` names extra ports, such as `api` and `db`, that each worktree gets from `portRange`, skipping ports in state and listening ports like the primary port. Hooks and `grove exec` get `GROVE_PORT_<NAME>`, each name can set `.env*` variables, and `list`, `status`, `ps`, `why`, and `doctor` show the ports and check them for collisions. Skipping listening ports at create time had already shipped.
- **Non-interactive audit.** Without a terminal, `template apply`, `skill install`, `skill uninstall`, and `analyze --apply` fail with a hint naming `--force` or `--yes` instead of doing nothing. `grove init` gets `--yes` (defaults plus every detected suggestion) and `--force` (overwrite `.groverc.json`) and stops at the first question when it has no answers. `template list`, `template show`, and `skill path` accept `--json`.
- **Monorepo awareness.** A `.groverc.json` in a subdirectory such as `apps/web` now maps to the same subdirectory of each worktree: `.env*` copies, `portEnv`, `symlink`, `copyDirs`, hooks, `grove exec`, and the checks in `status` and `doctor` use it. Any hook command can be an object with `run` and `dir`, so a command runs in one package, such as `packages/api`. JS workspaces already got a per-worktree install instead of `node_modules` symlinks.
- **Upstream state in status.** `grove status` shows whether each branch has no upstream, is in sync, is ahead or behind it, or lost it because the remote branch was deleted (`gone`), and counts `gone` branches in `upstreamGone`. Behind-base and no-unique-commits hints were already in the freshness column. The data comes from the last fetch; status never contacts the remote.
- **JSON for mutating commands.** `remove`, `adopt`, `protect`, `unprotect`, and `note` accept `--json`, and `adopt` accepts `--name`. In JSON mode `remove` and `adopt` never prompt, and `remove` keeps progress and hook output off stdout.
- **Non-interactive cleanup.** `grove clean --yes` skips the prompts, skipping worktrees with uncommitted changes unless `--force` is also set. Without a terminal, `clean`, `prune`, `template save` (new `--force`), and `adopt` fail with a hint instead of reporting success after doing nothing.
- **Event hooks.** A `hooks` block in `.groverc.json` with `before` and `after` maps for `create`, `review`, and `remove`. A `before` failure stops the command before any change; a failing `after.create` rolls back, a failing `after.review` keeps the worktree. Every hook gets `GROVE_EVENT`, review runs also get `GROVE_PR`, and the older hook keys keep working.
- **Worktree limit.** `maxWorktrees` in `.groverc.json` makes `grove create` and `grove review` stop at a set number of managed worktrees, so an agent cannot create them without bound. `grove adopt` is not limited.
- **Parallel-edit warning.** `grove status` and `grove doctor` report files that two or more worktrees changed relative to the base branch, including uncommitted and untracked files. `grove status --check-overlap` prints only the overlaps and exits non-zero, so a hook can run it. `status --json` adds `parallelEdits`.
- **`grove why <name>`.** Read-only explanation of how a managed worktree's path, port, env vars, symlinks, copied directories, and hooks were derived. Supports `--json`.
- **Port in `.env` and Compose isolation.** `portEnv` in `.groverc.json` sets variables such as `PORT` to the assigned port in copied `.env*` files. With `composeProject`, hooks and `grove exec` get `COMPOSE_PROJECT_NAME=<prefix>-<alias>`, so Compose stacks of different worktrees stay apart.

- **Sync preview.** `grove sync <name> --dry-run` shows planned changes and conflicts without changing anything or running hooks.
- **Listening-port check.** `grove create` and `grove review` skip TCP ports that are already listening.
- **Accurate symlink checks.** `grove doctor` reports misdirected symlinks, and `doctor`, `doctor --fix`, and `status` resolve targets as the OS does.

- **Cleanup preview.** `grove clean --dry-run --json` lists managed and orphan worktrees and explains when removal requires `--force`.
- **Per-worktree status.** `grove status <name>` inspects one managed worktree. Misdirected symlinks include their actual and expected targets in text and JSON.

- **Review-worktree cleanup.** `grove prune --reviews` selects every worktree created by `grove review`, merged or not, without `gh` or network access. `grove review` saves the PR number in state, so a custom `--name` still qualifies; unmerged branches are kept unless `--force` is set.
- **Configurable base branch.** `baseBranch` in `.groverc.json` sets the branch that `grove prune` checks merges against and `grove status` measures freshness against, such as `develop`; `grove prune --base` still overrides it.
- **Stale-worktree cleanup.** `grove prune --stale` selects worktrees with neither a live origin branch nor an open PR in origin's GitHub repository. Requires authenticated `gh` and network access. Preview with `--dry-run`: unpublished, unmerged work can qualify, and failed remote checks abort removal.
- **Workspace-safe detection.** `grove analyze` and `grove init` no longer symlink `node_modules` in pnpm, npm, yarn, bun, or Lerna workspaces, where workspace packages would resolve to the main checkout; `grove doctor` warns about existing entries, and glob entries count as covering matching suggestions.
- **Submodules and CMake.** `.gitmodules` yields a submodule init that runs before other setup, and `CMakePresets.json` yields `cmake --preset` for an unconditional configure preset.
- **Agent-friendly commands.** `grove exec` runs a command in a worktree with `GROVE_*` variables set, `grove review --json` adds machine-readable PR checkout, the picker exits with a hint when there is no terminal, and the AGENTS.md section from `grove init` lists the current commands.
- **Path and init fixes.** New worktrees behind symlinked paths are tracked instead of showing as orphans, `grove doctor --fix` rewrites such paths saved earlier, and `grove init` no longer pre-fills `node_modules` for non-Node projects.
- **Bug-fix sweep.** Install suggestions no longer target symlinked dependencies, stale worktrees no longer block `clean` and `prune`, `adopt` and `detach` resolve paths reliably, port ranges stay within 65535, and shell `gcd` helpers stay put on cancel.
- **Branch cleanup on removal.** `grove remove --delete-branch` safely deletes merged branches (`--force` for unmerged); `grove prune --delete-branch` deletes branches of the merged worktrees it removes.
- **Correct worktree setup.** `copyDirs` handle symlinks, copies keep file permissions, remote-only branches are checked out with upstream tracking, and failed creates delete the branch they made.
- **Safer PR review.** Fork PRs use a dedicated `pr-<number>` branch, existing same-repo PR branches are fast-forwarded, and the PR list renders non-ASCII and untrusted titles safely.
- **Faster, non-blocking maintenance.** `grove list` checks status in parallel, removals no longer hold the state lock, and worktree paths match however they are spelled.
- **Glob-based setup paths.** `symlink` and `copyDirs` accept root-relative Go glob patterns with deterministic expansion, deduplication, and actionable warnings.
- **Persistent detached setup.** `copyDirsOnDetach` controls build-cache reuse, detached mode is visible in list/status/JSON, and `grove sync --reattach` restores sharing only after local destination conflicts are resolved.
- **Reliable removal batches.** `remove`, `clean`, and `prune` retain per-target diagnostics, aggregate failures without duplicate output, and report partial orphan-cleanup success.
- **Safe submodule removal.** `remove`, `clean`, and `prune` require explicit `--force` before discarding initialized or retained submodule data, and confirmation for one dirty worktree no longer forces clean neighbors.
- **`grove remove` by index.** `grove remove 2` now matches `grove cd` and `grove open`; removing the main worktree index is explicitly refused.
- **Safer `grove prune`.** Prune no longer treats unstarted or behind branches as merged. It still detects merge commits plus squash/rebase merges by content.
- **`grove prune`.** Removes managed worktrees whose branch is already merged into the local base branch. Flags: `--base`, `--yes`, and `--force`.
- **`grove analyze`.** Scans for framework signals and suggests `.groverc.json` additions. Supports `--apply`, `--dry-run`, `--yes`, `--clean`, and `--json`.
- **Detached worktree setup.** `grove create --detach` skips symlinks, and `afterDetachedCreate` runs before `afterCreate` for per-worktree dependency installs.
- **Project convention detector.** `grove init` offers detected conventions as prompts; `grove doctor` warns about missing suggestions and stale configured paths.
- **`grove open` and `grove shell-init`.** Worktree opening now resolves aliases/indexes/picker selections, and shell integration prints completion plus a `gcd` helper for common shells.
- **JSON schema for `.groverc.json`.** `grove init` writes a version-pinned `$schema` URL; dev builds fall back to `main`.
- **Machine-readable output.** Added stable JSON to `grove doctor --json`, `grove create --json`, and `grove prune --dry-run --json`.
- **Lifecycle hooks: `beforeRemove` / `afterRemove`.** Remove-time hooks now run for managed worktrees removed by `grove remove`, `grove clean`, and `grove prune`.
- **`grove protect` / protected worktrees.** Protected worktrees are skipped by `grove clean` and `grove prune`, and refused by `grove remove` unless `--include-protected` is passed.
- **Detector expansion.** Added conservative suggestions for Docker Compose, Vite, Remix, SvelteKit, Go modules, Ruby/Bundler, PHP/Composer, and explicit `Makefile` `setup` targets.
- **Config drift detection.** `grove create` records the setup hash for `.groverc.json`; `grove doctor` warns when tracked worktrees were created with an older or unknown config setup.
- **`grove status`.** Read-only daily status view covering dirty worktrees, stale paths, config drift, symlink issues, port collisions, orphans, and branch freshness.
- **`grove sync`.** Updates an existing managed worktree for the current `.groverc.json` setup: missing env files, symlinks, new `copyDirs`, optional `afterCreate` hooks, and refreshed config hash.
- **`grove rename`.** Renames a tracked worktree alias while preserving its port and metadata. Standard Grove paths move with rollback on state-save failure; adopted/custom paths stay in place.
- **`grove ps`.** Shows which assigned worktree ports have live TCP listeners, including PID/process details from `lsof`, a `netstat` fallback, and stable JSON output. It does not change port assignments.
- **Concurrent-safe local state.** Mutating commands serialize `.grove/state.json` transactions through an advisory `.grove/state.lock`, reread the latest state before changing it, and preserve unrelated updates from parallel Grove processes.
- **`grove doctor --fix`.** Explicit, non-interactive repair mode removes revalidated stale state entries, repairs broken configured symlinks when the canonical target exists, and adopts only orphans with a valid, available, unique default alias. It never deletes worktrees and reruns diagnostics afterward.
- **Per-worktree notes.** `grove note` stores short local context for managed worktrees, preserves it across rename, and exposes it in human and JSON list/status output.
- **Release-coupled site version.** A successful GoReleaser job calls the reusable site deploy with the release tag, which stamps both the HTML fallback and CSS cache-buster.

## Later

- **`grove review` for Bitbucket.** Support Bitbucket pull requests.
- **`grove prune --stale` for GitLab.** Check open merge requests through `glab`.
- **TUI dashboard.** Interactive worktree list showing status, port, and inline actions. (Reads the named ports in state and `grove ps --json` for live port status.)

## Maybe / research

- Auto-update the embedded agent skill when `grove` itself is upgraded. (Land this before an MCP server — the update mechanism is shared infrastructure.)
- MCP server for Grove, alongside the existing agent skill. (Builds on the same install/update plumbing as auto-update skill.)
- TTL / auto-expiry for stale worktrees.
- Register `groverc.schema.json` with [SchemaStore](https://www.schemastore.org/) so editors validate `.groverc.json` with no `$schema` line. External PR; depends on a stable hosted schema URL (ideally a tagged release rather than `main`).
- Inter-worktree coordination / sync. Research area: broadcasting state changes (e.g. port assignments, config drift) across active worktrees so long-lived worktrees don't diverge silently.
