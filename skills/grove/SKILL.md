---
name: grove
description: >-
  Use when project has .groverc.json, or user wants isolated branch for a
  feature/bugfix/PR review, or wants to switch branches without stashing.
  Triggers: "create a worktree", "review PR", "switch branch", "note a
  worktree", "grove", "isolated branch", "worktree".
---

# Grove — Git Worktree Manager

Use Grove to manage git worktrees instead of raw `git worktree` commands.

## Detection

Check for `.groverc.json` in repo root. If absent, fall back to raw `git worktree` (or suggest `grove init` to user).

Config fields:

| Field | Meaning |
|-------|---------|
| `worktreeDir` | Where to place worktrees (relative to repo root) |
| `prefix` | Prefix for worktree directory names |
| `symlink` | Root-relative file/dir paths or Go glob patterns to symlink from main (e.g. `node_modules`, `.husky/_`). Never `node_modules` in a JS workspace: workspace packages would resolve to main |
| `copyDirs` | Root-relative file/dir paths or Go glob patterns to copy as build cache (e.g. `.next`, `packages/*/dist`) |
| `copyDirsOnDetach` | Whether detached creates copy `copyDirs` (default `true`; set `false` when cached artifacts may be incompatible) |
| `envInclude` | Glob patterns for files copied in addition to `.env*` (e.g. `.dev.vars`, `config/master.key`). Relative to the `.groverc.json` directory; a pattern without `/` matches a name at any depth; no `**` |
| `envExclude` | Glob patterns for files or directories left out of the `.env*` copy (e.g. `.env.production`, `fixtures`). Wins over `envInclude`; files already in worktrees stay |
| `afterCreate` | Hook command — string OR array (fail-fast sequential) |
| `afterDetachedCreate` | Hook run before `afterCreate` when `--detach` is passed (string OR array) |
| `hooks` | `before`/`after` commands for `create`, `review`, `remove` (string or array; any command can be `{"run": ..., "dir": "packages/api"}` to run in a subdirectory), run alongside the keys below. Commands get `$GROVE_EVENT`; `review`, `create --pr`, and `remove` runs for a PR worktree also get `$GROVE_PR`. A failing `before` hook stops the command before any change; a failing `after.create` rolls back the worktree, a failing `after.review` keeps it. Sync and orphan cleanup run none |
| `beforeRemove` | Hook run before managed worktree removal; failure stops removal |
| `afterRemove` | Hook run after managed worktree removal and state update |
| `portRange` | `{min, max}` for per-worktree port assignment (default 3001–3999) |
| `ports` | Extra named ports per worktree, each mapped to `.env*` variables, such as `{"api": ["API_PORT"]}`; hooks and `exec` get `$GROVE_PORT_<NAME>` |
| `maxWorktrees` | Maximum managed worktrees (default: no limit). `create` and `review` fail with `limit reached` when the count in Grove state reaches or exceeds it, and `adopt` is not limited; remove or prune a worktree, or ask the user to raise it. Do not edit this value to get around the limit |
| `baseBranch` | Branch that `grove prune` checks merges against and `grove status` measures freshness against (default: the remote's default branch). Set it when PRs merge into another branch, such as `develop` |

Worktree path: `<worktreeDir>/<prefix>-<alias>/`. State in `.grove/state.json` (gitignored); mutating Grove commands coordinate concurrent updates through `.grove/state.lock`.

When `.groverc.json` is in a subdirectory, such as `apps/web`, the `.env*` copies, `symlink`, `copyDirs`, hooks, and `grove exec` use that subdirectory of the worktree. `$GROVE_PATH` is still the worktree's top. `create`, `sync`, and `exec` fail when the worktree has no such subdirectory; remove hooks then run in the worktree's top with a warning.

## Commands

### Create

```sh
grove create feature/my-branch              # alias: "my-branch"
grove create --pr 42                        # check out PR/MR #42 for development (full setup, no review hooks)
grove create feature/my-branch --name fix   # custom alias
grove create feature/my-branch --from main  # branch from main
grove create feature/my-branch --detach     # skip symlinks; runs afterDetachedCreate before afterCreate
grove create feature/my-branch --json       # machine-readable result
grove create feature/my-branch --no-hooks   # skip afterCreate, afterDetachedCreate, and create event hooks
```

Creates worktree, copies `.env*`, sets up symlinks, copies `copyDirs`, runs `afterCreate`. With `--pr <number>` (and optional `--provider`), fetches a GitHub PR or GitLab MR into a full development worktree without running `review` hooks and without marking it for `grove prune --reviews`. Detached creates skip `copyDirs` when `copyDirsOnDetach` is `false`. Rolls back `git worktree add` on setup failure and deletes the branch if create made it. A branch that exists only on a remote is checked out from it with upstream tracking.

`.env*` files that git tracks in the main checkout or in the worktree are never copied: the worktree keeps its committed version, `portEnv` does not change it, and a file the branch deleted is not restored. `.env*` copies are written only inside the worktree. When a symlink on the destination path leads outside the worktree, or the destination is a symlink to a missing file, `create` and `sync` fail with `unsafe .env destination`, and `create` rolls back.

`create` and `review` assign a port that is neither in Grove state nor detected as listening by one `lsof` scan (`netstat` fallback). If the scan fails, they warn on stderr and use Grove state only. If no port in the range is free, they fail before adding the worktree. `adopt` and `doctor --fix` don't scan listeners.

Use `--detach` when branch has different dependencies than main (e.g. major `package.json` bump) — produces a standalone worktree that won't share `node_modules` with main.

Hook env vars: `$GROVE_PORT`, `$GROVE_ALIAS`, `$GROVE_BRANCH`, `$GROVE_PATH`, and, when `composeProject` is `true`, `$COMPOSE_PROJECT_NAME` (`<prefix>-<alias>`, so `docker compose` stacks of different worktrees don't collide). `portEnv` in `.groverc.json` lists variables, such as `PORT`, that Grove sets to the assigned port in copied `.env*` files.

`ports` in `.groverc.json` names extra ports, such as `{"api": ["API_PORT"], "db": []}`. Each worktree gets them from `portRange`; hooks and `grove exec` see `$GROVE_PORT_API`, the listed variables are set in copied `.env*` files, and JSON output adds a `ports` object. A worktree created before a name was added has no port for it; `grove status --json` lists it in `missingPorts`. Recreate the worktree to get it.

### Switch

```sh
cd $(grove cd my-branch)   # by alias
cd $(grove cd 2)           # by index from grove list
```

Always pass an alias or index from a shell tool. Without one, `grove cd` opens an interactive picker; when stdin is not a terminal it exits with an error instead.

Prefer `grove exec` from a shell tool — `cd` alone has no effect across separate shell invocations:

```sh
grove exec my-branch -- git status                               # cwd = worktree, exit code passes through
grove exec my-branch -- sh -c 'npm run dev -- --port "$GROVE_PORT"'  # shell features need sh -c
```

The command gets `GROVE_PATH` and `GROVE_BRANCH`, plus `GROVE_ALIAS`, `GROVE_PORT`, and `GROVE_PORT_<NAME>` for managed worktrees, and `COMPOSE_PROJECT_NAME` when `composeProject` is `true`. When `.groverc.json` is in a subdirectory, such as `apps/web`, the command runs in that subdirectory of the worktree. Without `grove exec`, combine `cd` with the next command: `cd "$(grove cd my-branch)" && git status`.

### Review PR

```sh
grove review                    # list open PRs
grove review 42                 # checkout PR #42, alias: "pr-42" (skips afterCreate and create hooks by default)
grove review 42 --setup         # also run afterCreate and create event hooks
grove review 42 --name hotfix   # custom alias
grove review 42 --json          # create result plus "pr", "fork", and "provider"; progress goes to stderr
grove review --json             # open PRs as JSON
grove review 42 --no-hooks      # skip all hooks, including review and create hooks
```

Requires `gh` CLI for GitHub or `glab` CLI for GitLab. The host comes from the `origin` remote (a host name containing `gitlab` means GitLab); pass `--provider gitlab` for a self-hosted GitLab on another domain. For GitLab, the number is the merge request's `!` number, passed without the `!`. Fork PRs and MRs are checked out as local branch `pr-<N>`. By default, `grove review` skips `afterCreate` and the `create` event hooks so reviews stay fast and avoid running setup commands on untrusted PRs; pass `--setup` (or run `grove sync --hooks` later for `afterCreate`), or use `grove create --pr <N>` to develop on a PR.

### List

```sh
grove list            # human table (shows port, note, status)
grove list --json     # parse programmatically
grove list --plain    # aliases only
```

### Status

```sh
grove status          # daily read-only overview: dirty, drift, stale paths, symlinks, ports, orphans, freshness, upstream (none/gone/in sync/ahead/behind/detached/unknown, from the last fetch), notes
grove status <name>   # inspect one managed worktree by alias, branch, path, or list index
grove status --json   # machine-readable summary and rows
grove status --check-overlap  # print only files that several worktrees changed; exit 1 if any (for hooks)
```

Port collision checks and the orphan count cover the whole project even when you select one worktree. Status checks where configured symlinks point. Read the actual and expected paths below the table or in the JSON field `symlinkMismatches`.

```sh
grove why <name>      # explain one managed worktree: path, port, env vars, symlinks, copied dirs, hooks, config drift
grove why <name> --json
```

`why` is read-only and runs no hooks. Use it when the user asks why a worktree has a given port or path, or which hooks and env vars apply to it.

Use `grove status` for a quick project overview. Use `grove doctor` when you need a diagnostic checklist with error-level validation.

### Live processes

```sh
grove ps          # running/stopped/unassigned status for managed worktree ports
grove ps --json   # machine-readable source + worktree rows + listeners
```

`grove ps` is read-only. It scans TCP listeners once with `lsof`, falling back to `netstat`; the fallback may omit PID/process details. It never changes port assignments. At least one of those tools must be on `PATH`.

### Sync

```sh
grove sync my-branch          # apply current config setup to an existing managed worktree
grove sync 2                  # by list index
grove sync my-branch --hooks  # also run afterCreate hooks
grove sync my-branch --reattach # restore configured symlinks and attached behavior
grove sync my-branch --json   # machine-readable result
grove sync my-branch --reattach --dry-run # preview only; add --json for a plan marked "dryRun": true
```

Sync is conservative: it copies only missing `.env*` files, creates missing configured symlinks, copies `copyDirs` only when the destination is absent, and updates the stored config hash. For detached worktrees it keeps symlinks disabled and honors `copyDirsOnDetach`; pass `--reattach` to restore attached behavior. Real destination conflicts are preserved, and keep the worktree detached until resolved. It refuses unmanaged/orphan worktrees; run `grove adopt` first.

### Rename

```sh
grove rename my-branch better-name         # rename alias; move standard Grove path
grove rename 2 better-name                 # by list index
grove rename my-branch better-name --json  # machine-readable result
```

Only managed non-main worktrees can be renamed. Worktrees at custom/adopted paths stay in place. The existing branch, port, protection, note, creation time, and config hash are preserved. If saving Grove state fails after a directory move, Grove rolls the move back.

### Notes

```sh
grove note my-branch "waiting for API review"  # set or replace
grove note 2                                    # print the full note
grove note my-branch --clear                    # remove it
grove note my-branch --json                     # {alias, branch, path, note}; note omitted when unset
```

Notes are local metadata in `.grove/state.json`. They are limited to one line and 200 Unicode characters, appear in `grove list` / `grove status` and their JSON output, and survive `grove rename`. Only managed non-main worktrees can be annotated; adopt an orphan first.

### Adopt orphan

Worktree created via `git worktree add` directly shows as `?` in `grove list`.

```sh
grove adopt                  # auto-selects if only one; picker otherwise
grove adopt feature/legacy   # by branch
grove adopt feature/legacy --name legacy --json  # no prompts; prints {alias, branch, path, port}
```

### Detach

Run from inside a worktree — removes symlinks so worktree becomes independent. Do not run from main repo.

```sh
grove detach          # prompts per symlink whether to copy contents first
grove detach --copy   # copy all symlink targets before removing
```

When a copy fails or a link's target is missing, the link stays, the command exits non-zero, and the worktree is not marked detached.

### Doctor

```sh
grove doctor          # validates config, config drift, worktree paths, orphans, symlinks, port collisions, parallel edits, gh or glab CLI
grove doctor --json   # machine-readable diagnostics
grove doctor --fix    # repair safe, unambiguous issues, then diagnose again
```

Exits non-zero on errors. A zero exit code does not mean every symlink is correct, so read the warnings too. `misdirected symlink` means a configured link points to an existing target other than the one in the main worktree; the message shows the actual and expected paths, and `--fix` leaves the link in place. Detached worktrees are not checked for this. `cannot check symlink` means the target could not be read, for example because of a symlink loop. Run before manual git-worktree surgery. Also warns on config drift (tracked worktrees created with an older or unknown `.groverc.json` setup), stale `symlink` / `copyDirs` entries (target missing in main repo), and detected project conventions that the config does not yet cover (husky, package managers, direnv, mise, Python, Cargo, Gradle, Next.js, Turbo).

Without `--fix`, doctor is read-only. Repair mode runs without prompts: it revalidates and removes stale state entries, rewrites a tracked path to the path git reports when both name the same worktree and branch (older versions could store a symlinked spelling that made the worktree look like an orphan), repairs an existing broken configured symlink only when the main-worktree target exists, and adopts only orphans with a valid, free, unique branch-derived alias. It skips ambiguous cases, never deletes a worktree or runs hooks, and reruns diagnostics afterward. Combine `--fix --json` for a machine-readable `fixes` audit trail.

Use JSON output when another tool needs to parse diagnostics.

### Analyze

```sh
grove analyze                          # print suggested .groverc.json additions
grove analyze --clean                  # also list stale symlink/copyDir entries
grove analyze --apply                  # apply additions interactively
grove analyze --apply --clean --yes    # apply additions + remove stale, no prompt
grove analyze --apply --dry-run        # preview resulting config without writing
grove analyze --json                   # machine-readable output
```

Use when adopting Grove on an existing project or after the project gains/loses tooling (e.g. switched from `npm` to `pnpm`, removed `node_modules`, added husky, Docker Compose, Go modules, Bundler, Composer, CMake presets, git submodules, or Makefile setup). Suggestions already covered by the config are filtered out. Symlink suggestions only fire when the target actually exists in the main repo, so applying them never produces broken symlinks.

Install commands (`yarn install`, `pnpm install`, `uv sync`, `go mod download`, `bundle install`, `composer install`, `cargo fetch`, `./gradlew dependencies`, …) are auto-routed to `afterDetachedCreate` when the corresponding shared directory (`node_modules`, `.venv`, `vendor`, `vendor/bundle`, `target`, `.gradle`) is already in `cfg.symlink`, so they only run with `grove create --detach`. This prevents an install from mutating the main worktree's deps through the symlink.

In a JS workspace (`pnpm-workspace.yaml`, `package.json` `workspaces`, or `lerna.json`) the detector never suggests a `node_modules` symlink and keeps the install in `afterCreate`, and `grove doctor` warns about existing `node_modules` symlink entries. The submodule suggestion (`git submodule update --init --recursive`) makes `remove`, `clean`, and `prune` require `--force` for those worktrees; confirm with the user before applying it.

### Remove

```sh
grove remove my-branch          # checks uncommitted changes and submodule data
grove remove my-branch --force  # allow discarding changes or local-only submodule commits
grove remove my-branch --delete-branch  # delete the branch if merged; otherwise warn and keep it
grove remove my-branch --force --delete-branch  # force-delete the branch too
grove remove my-branch --include-protected  # remove protected worktree too
grove remove my-branch --json    # JSON result on stdout, progress on stderr; never prompts, so dirty worktrees need --force; orphan and branchDeleted appear only when true
```

With `--json`, the result is printed as soon as the worktree is removed, even when a later step such as `afterRemove` fails. A non-zero exit after a printed result does not mean the worktree still exists.

Resolves by alias → branch → path → orphan.

Initialized or retained submodule data always requires an explicit `--force`.
Confirm that losing possible local-only submodule commits is acceptable before using it.
`--delete-branch` safely deletes a merged local branch; use it with `--force` to delete an unmerged branch.

Managed removals run `beforeRemove` in the worktree before deletion and `afterRemove` from the project root after deletion/state update. Orphan cleanup does not run remove hooks.

### Protect

```sh
grove protect my-branch     # prevent accidental removal (--json for {alias, branch, path, protected})
grove unprotect my-branch   # allow normal clean/prune/remove again
```

Protected worktrees are skipped by `clean` and `prune`, and `remove` refuses them unless `--include-protected` is passed.

### Clean

```sh
grove clean --dry-run         # preview managed and orphan worktrees and skipped entries
grove clean --dry-run --json  # read the preview as JSON
grove clean          # removes ALL managed worktrees, offers to remove orphans
grove clean --yes    # no prompts; worktrees with changes are skipped unless --force is also set
grove clean --force  # allow discarding changes or local-only submodule commits
grove clean --include-protected  # include protected worktrees too
```

`--json` works only with `--dry-run`.

Confirming one dirty worktree does not force removal of clean worktrees with
initialized or retained submodule data.

### Prune

```sh
grove prune                         # remove merged managed worktrees, prompts first
grove prune --base develop          # check merges against another branch; overrides baseBranch from config
grove prune --yes                   # non-interactive removal of clean merged worktrees
grove prune --force                 # allow discarding changes or local-only submodule commits
grove prune --delete-branch         # delete removed worktrees' branches; --stale and --reviews keep unmerged branches without --force; merged mode keeps a branch that moved or is in use in another worktree
grove prune --dry-run --json        # machine-readable preview, removes nothing
grove prune --stale --dry-run       # preview worktrees with no origin branch AND no open PR
grove prune --reviews --dry-run     # preview every worktree created by grove review, merged or not
grove prune --include-protected     # include protected merged worktrees too
```

Use `--dry-run --json` when an agent or script needs to inspect prune candidates before asking the user to approve removal.

Prune skips a worktree whose checked-out branch differs from the branch in Grove state. The JSON output lists it in `skipped` with the reason.

`--stale` replaces the merge check: it reads live origin branches and open PRs in origin's GitHub repository, including fork PRs checked out as `pr-<number>`. Requires authenticated `gh` and network access; failed or incomplete checks abort before removal. Candidates may contain unpublished, unmerged work. Preview first and obtain approval for the listed removals. Existing protection and dirty-worktree checks apply. With `--stale --delete-branch`, unmerged branches are kept unless `--force` explicitly permits deletion.

`--reviews` replaces the merge check: it selects every worktree created by `grove review`, whether or not the PR is merged, without `gh` or network access. Worktrees created by `grove create` (including `grove create --pr` and `--name pr-<number>`) have `source: "create"` and are never selected. A worktree counts when `grove review` saved its PR number in state, or for legacy entries without `source` when its alias is `pr-<number>`; a worktree on the base branch is never selected. It cannot be combined with `--stale` or `--base`. Candidates may contain unmerged work. Preview first and obtain approval for the listed removals. Existing protection and dirty-worktree checks apply. With `--reviews --delete-branch`, unmerged branches are kept unless `--force` explicitly permits deletion.

## Rules

- NEVER use `git worktree add/remove` directly when Grove is available — bypasses state tracking.
- Without a terminal, `clean` and `prune` fail unless you pass `--yes`; `template save`, `template apply`, and `skill install`/`uninstall` need `--force`; `analyze --apply` needs `--yes`; `init` needs `--yes` or `--template <name>` (plus `--force` to overwrite `.groverc.json`); `adopt` with several orphans needs a branch or path. Do not add `--yes` or `--force` until the user has approved the change.
- Before running `grove clean`, show the user the `--dry-run` output with the intended flags and confirm the listed removals.
- Protected worktrees are intentional; do not pass `--include-protected` unless the user explicitly asks.
- `grove analyze --apply` and `--apply --clean` mutate `.groverc.json`; show the planned diff (use `--dry-run`) and confirm with the user before running without `--yes`.
- If `beforeRemove` or a `hooks.before.*` command fails, treat it as an intentional block and do not bypass it unless the user explicitly asks.
- When the user asks why hooks/builds/installs aren't running in a worktree, run `grove analyze` (or `grove doctor`) first — most setup gaps are surfaced as detector suggestions or stale-path warnings.
- Reference `$GROVE_PORT` in `afterCreate` / dev commands (assigned from `portRange`, starting at a hash of the alias; read the actual value instead of computing it).
- Renaming a worktree preserves its assigned port; do not assume the port is re-hashed from the new alias.
