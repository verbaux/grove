# Changelog

## [Unreleased]

## [0.20.0] — 2026-12-10

### Added

- `grove create --pr <number>` (with optional `--provider`) checks out a GitHub PR or GitLab MR as a full development worktree: runs `afterCreate` and `create` event hooks (with `GROVE_PR`), skips `review` hooks, and is ignored by `grove prune --reviews`
- `grove review --setup` opts in to running `afterCreate` and the `create` event hooks alongside `review` hooks

### Changed

- `grove review` now skips `afterCreate`, `hooks.before.create`, and `hooks.after.create` by default so reviews stay fast and avoid running setup commands on untrusted PRs; pass `--setup` (or run `grove sync --hooks` later for `afterCreate`) to run them

### Fixed

- `grove review` and `grove create --pr` now reopen an existing fork branch `pr-<number>` with local commits without failing on non-fast-forward fetch (fast-forwarding when possible, otherwise keeping local commits with a warning)
- `grove prune --reviews` no longer selects new worktrees created by `grove create` with a `pr-<number>` alias

## [0.19.1] — 2026-12-09

### Fixed

- `grove create`, `grove review`, and `grove sync` no longer overwrite, rewrite with `portEnv`, or restore `.env*` files that git tracks in the main checkout or in the worktree

## [0.19.0] — 2026-12-09

### Added

- `grove create --no-hooks` and `grove review --no-hooks` create a worktree without running `afterCreate`, `afterDetachedCreate`, or the `create` and `review` event hooks

## [0.18.2] — 2026-12-09

### Changed

- The skill that `grove skill install` writes describes more edge cases: a `.groverc.json` in a subdirectory, the `unsafe .env destination` error, worktrees that `grove prune` skips after a branch switch, `grove remove --json` output when a later step fails, `grove clean --json` without `--dry-run`, and `grove adopt` ignoring `maxWorktrees`

## [0.18.1] — 2026-12-08

### Fixed

- `grove prune --delete-branch` without `--stale` or `--reviews` deletes a branch only while it still points at the commit that the merge check found merged. It keeps a branch that moved after the check, or that another worktree has checked out, is rebasing, or is bisecting, and warns. `grove prune` skips a worktree whose checked-out branch no longer matches Grove state, for example after `git switch`
- `grove create`, `grove review`, and `grove sync` no longer write `.env*` copies outside the worktree through a symlink in the destination path. They fail with an error instead, and `grove sync --dry-run` reports the same error
- A failed `.env*` copy leaves no partial file, so a retried `grove sync` sets `portEnv` and `ports` variables in every copied file. `grove sync` never replaces a file that appears in the worktree during the copy
- In a linked worktree with a tracked `.groverc.json`, commands use the Grove state of the main checkout, also when the config is in a subdirectory
- `grove detach --copy` keeps a symlink, exits with an error, and does not mark the worktree detached when a copy fails or the link's target is missing. It also handles configured links whose target is gone from the main checkout

## [0.18.0] — 2026-12-04

### Added

- `grove why <name>` explains how a managed worktree's path, port, env vars, symlinks, copied directories, and hooks were derived, and whether its config has drifted. It is read-only, runs no hooks, and supports `--json`
- `portEnv` in `.groverc.json` lists variables, such as `PORT`, that `grove create`, `grove review`, and `grove sync` set to the assigned port in the `.env*` files they copy. Only existing lines change, a trailing `# comment` is kept, and the main worktree's files are never edited
- `composeProject` in `.groverc.json` makes hooks and `grove exec` set `COMPOSE_PROJECT_NAME=<prefix>-<alias>` for managed worktrees, so `docker compose` stacks of different worktrees don't share containers, networks, or volumes. Off by default, because the variable overrides one in a `.env` file; `grove rename` changes the name
- `hooks` in `.groverc.json` runs commands `before` and `after` `create`, `review`, and `remove`, in addition to `afterCreate`, `beforeRemove`, and the other hook keys. Every command gets `GROVE_EVENT`. Review runs, and remove runs for a worktree created by `grove review`, also get `GROVE_PR`. A failing `before` command stops the command before any change; a failing `after.create` rolls the worktree back, and a failing `after.review` keeps it. An unknown phase or event name is a config error
- Any hook command can be an object `{"run": "...", "dir": "packages/api"}` that runs in a subdirectory. `dir` must be a relative path without `..`. Commands without `dir` keep their setup hash
- `ports` in `.groverc.json` names extra ports per worktree, such as `{"api": ["API_PORT"]}`. Each worktree gets them from `portRange`, skipping taken and listening ports. Hooks and `grove exec` get `GROVE_PORT_<NAME>`, the listed variables are set in copied `.env*` files, and `list`, `status`, `ps`, `why`, and `doctor` show and check them. Worktrees created before a name was added get no port for it; `status` reports it in `missingPorts`
- `envInclude` and `envExclude` in `.groverc.json` add files to the `.env*` copy, such as `.dev.vars`, or leave files and directories out. `grove why` lists the patterns, and `grove doctor` warns about patterns that match nothing
- `maxWorktrees` in `.groverc.json` makes `grove create` and `grove review` refuse a new worktree once Grove state holds that many. `grove adopt` is not limited
- `grove review` checks out GitLab merge requests through `glab`, including merge requests from forks. The code host comes from the `origin` remote; `--provider gitlab` covers a self-hosted GitLab on another domain. `review --json` adds `provider`, and `grove doctor` checks the CLI of the detected host
- `grove status` and `grove doctor` report files that two or more worktrees changed relative to the base branch, including uncommitted and untracked files. `grove status --check-overlap` prints only those files and exits non-zero when any exist, so a hook can run it
- `grove status` shows each branch's upstream state (`none`, `gone`, `in sync`, or ahead/behind) from the last fetch, and counts `gone` branches in `upstreamGone`
- `--json` on `grove remove`, `grove adopt`, `grove protect`, `grove unprotect`, and `grove note`. In JSON mode, `remove` and `adopt` never prompt. `grove adopt --name` sets the alias without a prompt
- `grove clean --yes` skips the prompts. Worktrees with uncommitted changes are skipped unless `--force` is also set
- `grove init --yes` accepts the defaults and every detected suggestion, and `grove init --force` overwrites `.groverc.json` without a prompt. `grove template save --force` overwrites a template. `template list`, `template show`, and `skill path` accept `--json`

### Changed

- Without a terminal, `clean`, `prune`, `template save`, `template apply`, `skill install`, `skill uninstall`, and `analyze --apply` fail with an error that names the flag that skips the question. Before, they printed `Aborted.` and exited with 0. `grove init` stops at its first question, and `grove adopt` with several orphans fails and asks for a branch or path
- A hook command list that contains an empty string, such as `["npm install", ""]`, now fails to load
- `grove review` checks the alias and `maxWorktrees` before it fetches the branch

### Fixed

- When `.groverc.json` is in a subdirectory of the repository, such as `apps/web`, Grove copies `.env*` files, creates `symlink` and `copyDirs` entries, and runs hooks and `grove exec` in the same subdirectory of each worktree instead of its top. `status` and `doctor` check symlinks there too. `create`, `sync`, and `exec` fail when a branch lacks that subdirectory

## [0.17.0] — 2026-12-01

### Added

- `grove sync <name> --dry-run` previews a sync: files to copy, symlinks to create, conflicts with reasons, mode and config hash changes, and, with `--hooks`, the commands in order. It changes nothing and runs no hooks. Supports `--reattach` and `--json`; the JSON plan is marked with `"dryRun": true`

### Changed

- `grove create` and `grove review` skip TCP ports that are already listening, in addition to ports in Grove state. They scan once with `lsof` (`netstat` fallback). If the scan fails, they warn on stderr and use Grove state only. As a result, the same alias can get a different port depending on what is listening

### Fixed

- `grove doctor` warns when a configured symlink points to an existing target other than the one in the main worktree, instead of reporting it as healthy. It shows the actual and expected targets, `--fix` leaves the link in place, and detached worktrees are not checked for this
- `grove doctor`, `grove doctor --fix`, and `grove status` resolve symlink targets as the OS does. A relative target with `..` after an intermediate symlink is no longer misread, and `--fix` no longer replaces such a link when its target exists
- `grove doctor` warns when it cannot check a symlink target, for example because of a symlink loop, instead of reporting it as healthy

## [0.16.0] — 2026-12-01

### Added

- `grove status <name>` shows one managed worktree by alias, branch, path, or list index. Port collision checks and the orphan count still cover the whole project
- `grove clean --dry-run` previews managed and orphan worktrees and marks those that require `--force` because they contain initialized or retained submodule data. Use `--dry-run --json` for a machine-readable preview
- `grove status` counts misdirected symlinks and lists their actual and expected targets below the table. JSON includes a `symlinkMismatches` array on affected worktrees

## [0.15.0] — 2026-11-11

### Added

- `baseBranch` in `.groverc.json` sets the branch that `grove prune` checks merges against and `grove status` measures freshness against, for projects whose PRs merge into a branch other than the remote's default, such as `develop`. `grove prune --base` still overrides it
- `grove prune --reviews` selects every managed worktree created by `grove review`, whether or not its PR is merged, without `gh` or network access. `grove review` now saves the PR number in state, so worktrees created with `--name` qualify; worktrees from earlier versions qualify when their alias is `pr-<number>`. Cannot be combined with `--stale` or `--base`. With `--reviews --delete-branch`, unmerged local branches are kept unless `--force` is set

## [0.14.0] — 2026-11-10

### Added

- `grove prune --stale` selects managed worktrees with neither a live branch on origin nor an open PR in origin's GitHub repository, including fork PRs checked out with `grove review`. Requires authenticated `gh` and network access; failed or incomplete checks abort before deletion. Preview with `--dry-run` or `--dry-run --json`, since unpublished, unmerged local work can qualify. With `--stale --delete-branch`, unmerged local branches are kept unless `--force` is set

## [0.13.0] — 2026-11-02

### Added

- `grove analyze` and `grove init` suggest `git submodule update --init --recursive` when `.gitmodules` declares submodules, listed before other `afterCreate` suggestions so later setup sees the submodule sources. The reason notes that initialized submodules make `remove`, `clean`, and `prune` require `--force`
- `grove analyze` and `grove init` suggest `cmake --preset <name>` for a committed `CMakePresets.json`, picking `default` or the first visible configure preset without a `condition`
- `grove doctor` warns about `node_modules` entries in `symlink` in a JS workspace

### Fixed

- `grove analyze` and `grove init` no longer suggest a `node_modules` symlink in a JS workspace (`pnpm-workspace.yaml`, `package.json` `workspaces`, or `lerna.json`), and keep the package manager install in `afterCreate`. Workspace packages are linked with relative symlinks, so a shared `node_modules` resolved them to the main checkout and hid the branch's changes
- A glob entry in `symlink` or `copyDirs`, such as `packages/*/node_modules`, now counts as covering matching suggestions, so `grove analyze` and `grove doctor` stop re-suggesting those paths
- The README listed `["node_modules"]` as the `symlink` default; it has been `[]` since 0.12.0

## [0.12.0] — 2026-10-30

### Added

- `grove exec <name|index> -- <command>` runs a command in a worktree with `GROVE_PATH`, `GROVE_BRANCH`, `GROVE_ALIAS`, and `GROVE_PORT` set, passing its exit code through; useful for scripts and AI agents whose shell calls don't keep `cd`
- `grove review --json` prints open PRs as JSON; `grove review <number> --json` prints the created worktree (same fields as `grove create --json`) plus `pr` and `fork`, with progress on stderr

### Changed

- `grove init` no longer pre-fills `node_modules` as a symlink; it is offered through project detection only when `package.json` and `node_modules` exist, so non-Node projects (Go, Python, Rust) start without it. The schema default for `symlink` is now empty to match
- The AGENTS.md section written by `grove init` covers the current commands: JSON output modes, `status`, `sync`, `ps`, `doctor`, `prune --dry-run`, remove hooks, and per-worktree ports

### Fixed

- The first worktree created in a not-yet-existing `worktreeDir` behind a symlinked path (such as macOS `/tmp` or `/var`) is now tracked instead of showing up as an orphan `?`. `grove doctor` warns about worktrees already saved that way, and `grove doctor --fix` rewrites their state path to the one git reports
- `grove cd` and `grove open` without arguments exit with a hint to pass an alias or index when stdin is not a terminal, instead of failing to open `/dev/tty` or waiting for input

## [0.11.1] — 2026-10-28

### Fixed

- `grove analyze`, `grove doctor`, and `grove init` now route an install suggestion to `afterDetachedCreate` when its symlink (such as `node_modules`) is suggested or accepted in the same run, so applying both no longer runs the install inside the main worktree's `node_modules`
- `grove clean` and `grove prune` no longer treat a managed worktree whose directory is gone as having uncommitted changes; `prune --yes` now cleans its state entry instead of skipping it
- `.env*` files are copied again when the project root itself is named like a skipped directory, such as `build` or `dist`
- Port ranges above 65535 are invalid: `grove init` rejects them, `grove doctor` reports them, and worktree creation falls back to the default range
- `grove adopt <path>` matches relative paths, trailing slashes, and symlinked parents, and `grove adopt <query>` exits non-zero when nothing matches
- `grove detach` works from dot-directories inside a worktree, such as `.github`
- The `gcd` helper from `grove shell-init fish` and `powershell` stays put when the picker is cancelled or `grove cd` fails; in fish it used to jump to `$HOME`
- Makefile detection reads `GNUmakefile`, `makefile`, and `Makefile` in GNU make's order and ignores `setup:=`-style variable assignments
- `grove create --detach` no longer reports symlink pattern warnings for symlinks it never creates
- `grove template list` and template completion no longer offer file names that the other template commands reject, such as `foo.bak.json`
- The worktree picker and `grove ps` align columns by display width, so colors and wide or non-ASCII names no longer shift them
- `grove doctor` prints diagnostics in a stable order

## [0.11.0] — 2026-10-20

### Added

- `grove remove --delete-branch` deletes the worktree's local branch after removal with `git branch -d`; unmerged branches are kept with a `git branch -D` hint, and `--force` force-deletes them. `grove prune --delete-branch` force-deletes branches of the merged worktrees it removes, and its dry run lists them. The default branch is never deleted

### Changed

- `grove review` now checks out fork PRs into a dedicated local branch `pr-<number>` instead of the fork's head branch name, so a fork PR from `main` can no longer fetch into your local `main`
- `grove list` and index lookups such as `grove cd 3` check worktree status with up to 8 parallel `git status` calls, which makes them several times faster with many worktrees
- `grove remove`, `prune`, and `clean` no longer hold the state lock while git deletes a worktree, so other Grove commands are not blocked or timed out by large removals. Protection is rechecked right before deletion, and a state entry that changed concurrently is kept with `grove doctor` guidance

### Fixed

- `copyDirs` no longer fails on symlinks: links inside copied directories are recreated as links, and a symlinked `copyDirs` entry is copied by content
- Copied `.env*` files and `copyDirs` files now keep their source permissions instead of becoming `0644`, so secrets stay private and executables stay executable
- `grove create` for a branch that exists only on a remote now creates it from the remote branch with upstream tracking instead of starting a fresh branch from HEAD
- `grove create` rollback now deletes the branch when the failed run created it, so a retry does not silently reuse it and ignore `--from`
- `.env*` copying skips other git worktrees nested under the project, so a `worktreeDir` inside the root no longer copies their env files into new worktrees
- `grove review` fast-forwards an existing local branch of a same-repo PR to the fetched head instead of checking out a stale copy; diverged branches are kept with a warning
- `grove review` PR list now measures and truncates columns by display width, so non-ASCII titles stay aligned and valid UTF-8, and sanitizes PR titles, authors, and branch names before printing them
- Commands that take a worktree reference (`remove`, `cd`, `open`, `note`, `protect`, `rename`, …) now match paths however they are spelled: relative (`../myapp-auth`), with a trailing slash, `.` from the worktree root, or through a symlinked parent such as macOS `/tmp`

## [0.10.0] — 2026-08-10

### Added

- `symlink` and `copyDirs` now accept root-relative Go glob patterns, with deterministic deduplication, warnings for unusable matches, and unchanged support for literal file and directory entries
- `copyDirsOnDetach` can disable build-artifact copying for detached worktrees while preserving the existing copy-by-default behavior; detached mode is visible in list/status/sync output, preserved by sync, and reversibly cleared by `grove sync --reattach` only after symlink conflicts are resolved

### Fixed

- `grove remove` now confirms dirty managed worktrees consistently, returns a non-zero error with `--force` guidance when confirmation input is unavailable, and preserves underlying submodule-safety diagnostics
- `grove clean` and `grove prune` now aggregate per-worktree removal failures without duplicate or lost diagnostics, continue safe batch removals after individual failures, and report successful orphan removals during partial failure

## [0.9.1] — 2026-08-09

### Fixed

- Worktree removal now explains when initialized Git submodules require an explicit `--force`, instead of returning Git's raw submodule error
- `grove clean` and `grove prune` now apply confirmation-derived force per worktree, so one dirty worktree cannot force removal of clean neighbors

### Changed

- Release automation now invokes the reusable site deploy after GoReleaser succeeds and passes the tag used for the HTML fallback and CSS cache-buster

## [0.9.0] — 2026-07-13

### Added

- Config drift detection: `grove create` now records the setup hash for `.groverc.json`, and `grove doctor` warns when tracked worktrees were created with an older or unknown config setup
- `grove status` for a read-only daily overview of managed worktrees: dirty state, stale paths, config drift, symlink issues, port collisions, orphan count, and branch freshness
- `grove sync` to bring an existing managed worktree up to the current `.groverc.json` setup by applying missing env files, symlinks, copy dirs, and optionally `afterCreate` hooks
- `grove rename <name-or-number> <new-alias>` to rename managed worktrees while preserving their branch, port, protection, note, creation time, and config hash; standard Grove paths move with rollback on state-save failure, while custom paths stay in place
- `grove ps` for a read-only live view of TCP listeners on managed worktree ports, with PID/process details from `lsof`, a portable `netstat` fallback, and stable `--json` output
- `grove doctor --fix` for non-interactive repair of revalidated stale state entries, broken configured symlinks with an existing canonical target, and orphan worktrees whose default alias is valid, available, and unambiguous; repair mode never removes worktrees and reports a machine-readable `fixes` audit trail with `--json`
- `grove note <name-or-number> [text]` for short local worktree notes that appear in `grove list`, `grove status`, and their JSON output, survive rename, and can be removed with `--clear`

### Changed

- Mutating commands now coordinate `.grove/state.json` updates with an inter-process lock and fresh read-modify-write transactions, preventing parallel Grove processes from silently overwriting one another's state changes

## [0.8.0] — 2026-07-09

### Added

- `grove doctor --json`, `grove create --json`, and `grove prune --dry-run --json` for scripts and agents that need stable machine-readable output
- `beforeRemove` and `afterRemove` config hooks for managed worktrees removed by `grove remove`, `grove clean`, or `grove prune`
- `grove protect` and `grove unprotect`; protected worktrees are skipped by `clean`/`prune` and require `--include-protected` for explicit removal
- Detector coverage for Docker Compose, Vite, Remix, SvelteKit, Go modules, Ruby/Bundler, PHP/Composer, and explicit `Makefile` `setup` targets

## [0.7.2] — 2026-05-26

### Fixed

- `grove remove` now accepts an index number from `grove list` (e.g. `grove remove 2`), matching `grove cd` and `grove open` which already did — previously only an alias, branch, or path worked. Removing the main worktree (index 1) is now explicitly refused instead of producing a raw git error

## [0.7.1] — 2026-05-25

### Fixed

- `grove prune` no longer flags worktrees whose branch has no commits beyond the base branch (unstarted or behind) as merged — these were incorrectly offered for removal. A branch contained in base is now treated as merged only when its tip sits off base's first-parent trunk (a real merge commit); squash and rebase merges are still detected by content

## [0.7.0] — 2026-05-25

### Added

- `grove prune` — remove worktrees whose branch is already merged into the base branch (auto-detected, or `--base <branch>`); detects regular and squash merges; `--yes` skips the prompt, `--force` removes worktrees with uncommitted changes

## [0.6.1] — 2026-05-24

### Changed

- The `$schema` URL written by `grove init` is now pinned to the grove version that wrote it (dev builds fall back to `main`), so config validation matches the binary

## [0.6.0] — 2026-05-24

### Added

- `grove open [name]` — open a worktree in your editor; resolves by alias/index/picker, then launches `$EDITOR`/`$VISUAL` (or the `editor` config field / `--editor` flag) in the worktree directory
- `grove shell-init [shell]` — print shell integration (tab completion + a `gcd` helper) for bash/zsh/fish/powershell to `eval` from a startup file
- `grove analyze` — scan the project for framework signals and suggest `.groverc.json` additions; `--apply`, `--clean`, `--dry-run`, `--yes`, `--json`
- `grove create --detach` and the `afterDetachedCreate` config hook — create a fully independent worktree (no symlinks), running install commands locally instead of mutating the main tree
- Project convention detector — recognizes husky, package managers, direnv, mise, Python, Cargo, Gradle, Next.js, Turbo; offered as prompts in `grove init` and surfaced by `grove doctor`
- Symlink-aware install routing — install suggestions for an already-symlinked dir route to `afterDetachedCreate` so shared dependencies aren't mutated
- Embedded agent skill and `grove skill install|uninstall|path` for Claude / Codex / Gemini
- JSON schema for `.groverc.json` (`groverc.schema.json`); `grove init` writes a `$schema` reference so editors get autocomplete and validation
- `editor` config field for `grove open`

### Changed

- `grove doctor` now warns on stale `symlink`/`copyDirs` paths and missing detector suggestions

## [0.1.0] – [0.5.0]

Released. See the [git tags](https://github.com/verbaux/grove/tags) and [GitHub Releases](https://github.com/verbaux/grove/releases) for per-version details.
