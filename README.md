# Grove

Git worktree manager that handles the setup work so you don't have to.

`git worktree add` is fast. The friction is everything after: copying `.env` files, symlinking `node_modules`, running install scripts. Grove automates all of that.

```
$ grove create feature/auth
Creating worktree for branch "feature/auth" at /home/dev/myapp-auth
  ✓ git worktree created
  ✓ copied 2 .env file(s)
  ✓ symlinked node_modules
  ✓ afterCreate done

Worktree "auth" ready (port 3487).
  cd $(grove cd auth)
```

## Why worktrees?

With `git worktree` you can have multiple branches checked out simultaneously in separate directories. No stashing, no context switching — just `cd` to a different folder and you're on a different branch, with a completely separate working directory.

The problem: every new worktree needs `.env` files copied over, `node_modules` set up, sometimes a build step run. Do this manually a few times and you'll stop using worktrees.

Grove does the setup automatically.

## Installation

### From source

```sh
git clone https://github.com/verbaux/grove
cd grove
go install .
```

Requires Go 1.24+.

### Homebrew

```sh
brew tap verbaux/tap
brew install grove
```

## Quick start

```sh
# 1. Run once in your project root
grove init

# 2. Create a worktree for a branch
grove create feature/auth

# 3. Switch to it
cd $(grove cd auth)

# 4. See all active worktrees
grove list

# 5. Done with the branch? Remove it
grove remove auth
```

## Commands

### `grove init`

Interactive wizard that creates `.groverc.json` in the project root.

```
$ grove init
Prefix for worktree directories [myapp]:
Where to place worktrees [../]:
Directories to symlink (comma-separated, leave empty for none; detected ones are offered below) []:
Directories to copy as build cache (comma-separated, leave empty for none) []:
Port range for worktrees (format min-max) [3001-3999]:
Command to run after creating worktree (leave empty for none) []:

Detected project conventions — accept any suggestions?
  Add symlink "node_modules"? (package.json + existing node_modules; symlink to skip reinstall per worktree) [Y/n]:
  Add afterDetachedCreate "npm install"? (package-lock.json present; ...) [Y/n]:

Created .groverc.json

  Prefix:       myapp
  Worktree dir: ../
  Symlink:      node_modules
Create AGENTS.md with AI coding agent instructions? [Y/n]:

Next: grove create <branch>
```

| Flag | Effect |
|---|---|
| `--yes` | Skip the wizard. Use the defaults (prefix is the directory name), accept every detected suggestion, and create `AGENTS.md`. |
| `--template <name>` | Start from a saved template and skip the wizard. |
| `--force`, `-f` | Overwrite an existing `.groverc.json` without asking. |

Without a terminal, `grove init` stops at the first question and names `--yes` and `--template <name>`. If `.groverc.json` already exists, it asks before overwriting (also with `--template`) and fails without a terminal unless you pass `--force`. Answering `n` at a prompt prints `Aborted.` and exits 0.

Nothing is symlinked by default: `node_modules` is offered only when `package.json` and an installed `node_modules` exist, so Go, Python, or Rust projects don't get a dangling symlink entry.

---

### `grove create [branch]`

Creates a worktree for a branch (or a pull/merge request with `--pr`) and sets it up automatically:

1. Runs `git worktree add`
2. Copies `.env*` files that git does not track (recursively, preserving directory structure)
3. Creates symlinks for configured directories
4. Copies build cache directories (`copyDirs`) for a warm start
5. Runs `afterCreate` command if set
6. Saves an alias for easy reference

Before step 1, Grove assigns a port that is neither in Grove state nor detected as listening. If no port in the range is free, the command fails without creating the worktree. See [Per-worktree ports](#per-worktree-ports).

If the branch doesn't exist locally but exists on a remote (`origin` preferred), it's created from that remote branch with upstream tracking. Otherwise it's created from current HEAD. If setup fails, Grove removes the worktree and deletes the branch when this run created it.

**Flags:**

| Flag              | Description                                          |
| ----------------- | ---------------------------------------------------- |
| `--pr <number>`   | Check out a GitHub PR or GitLab MR (without `!`) for development (runs `create` hooks, skips `review` hooks, ignored by `prune --reviews`) |
| `--provider <host>` | Code host for `--pr`: `github` or `gitlab` (default: detected from `origin`) |
| `--name <alias>`  | Custom alias (default: last segment of branch name)  |
| `--from <branch>` | Create the new branch from this base instead of HEAD |
| `--detach`        | Skip symlinks; run `afterDetachedCreate` before `afterCreate` |
| `--json`          | Print created worktree details as JSON (`--pr` adds `pr`, `fork`, `provider`) |
| `--no-hooks`      | Skip `afterCreate`, `afterDetachedCreate`, and the `create` event hooks |

After `--no-hooks`, Grove state looks the same as after a full setup, and `grove why`, `grove status`, and `grove doctor` do not report the skipped hooks. `grove sync --hooks` runs only `afterCreate`; to run `afterDetachedCreate` or an event hook later, call it yourself with `grove exec`. `grove exec` does not set `GROVE_EVENT` or `GROVE_PR`, so a hook that reads them needs them set by hand.

**Examples:**

```sh
# feature/auth → alias "auth", worktree at ../myapp-auth
grove create feature/auth

# Custom alias
grove create feature/payment-redesign --name payments

# Branch from a specific base
grove create feature/auth --from main

# Standalone worktree without symlinks (e.g. branch has different deps)
grove create feature/big-deps-bump --detach

# Check out your own PR #42 to address review comments (full setup, no review hooks)
grove create --pr 42

# Machine-readable result for scripts and agents
grove create feature/auth --json
```

If setup fails after the worktree is created, Grove rolls back the `git worktree add` so you're not left with an orphaned directory.

---

### `grove list`

Shows all active worktrees with their status.

```
NAME       BRANCH              PATH                          PORT   NOTE                     STATUS
main       main                /home/dev/myapp               -      -                        ✓ clean
auth       feature/auth        /home/dev/myapp-auth          3487   waiting for API review   3 modified
payments   feature/payments    /home/dev/myapp-payments      3214   keep through launch      detached, protected, ✓ clean
```

**Flags:**

| Flag      | Description                                  |
| --------- | -------------------------------------------- |
| `--json`  | Output as JSON array, including optional `note` and `detached` fields |
| `--plain` | Print only worktree aliases, one per line    |

---

### `grove status [name-or-number]`

Shows a read-only daily overview of managed worktrees. Use it when you want a broader picture than `grove list` without running the full diagnostic checklist from `grove doctor`.

Checks:
- dirty worktree summary
- stale paths in `.grove/state.json`
- config drift against the current `.groverc.json` setup
- symlink health, with counts in the SYMLINKS column and actual and expected targets below the table for misdirected links. JSON includes these details in each affected worktree’s `symlinkMismatches` array
- port assignment collisions
- orphan worktree count
- branch freshness against `baseBranch` from `.groverc.json`, or the local default branch when it is unset
- upstream state in the UPSTREAM column and the `upstream` JSON field: `none` (no upstream), `in sync`, `ahead N`, `behind N`, `ahead N, behind M`, or `gone` (the remote branch was deleted, usually after a merge). Detached worktrees show `detached`, and `unknown` means git could not report the state. The summary counts `gone` as `upstreamGone`. The state comes from the last `git fetch`; `grove status` never contacts the remote, so run `git fetch --prune` first for current data
- parallel edits: files that two or more worktrees changed relative to the base branch, including uncommitted and untracked files. Detached worktrees and paths that Grove creates from `symlink` and `copyDirs` are skipped. JSON lists them in `parallelEdits`, which is omitted when there are none. `grove doctor` reports the same overlaps as warnings
- detached mode

```sh
grove status

# Inspect one managed worktree by alias, branch, path, or list index.
# Port collisions and the orphan count still use the whole project.
grove status auth

# Machine-readable summary and rows
grove status --json

# For hooks: print only parallel edits (nothing when there are none)
# and exit non-zero if any exist, or if the check cannot run
# (for example, the base branch is unknown). With --json, it prints
# the full status JSON.
grove status --check-overlap
```

```
Base: main
Managed: 2  Dirty: 1  Stale: 0  Config drift: 1  Symlink issues: 1  Port collisions: 0  Orphans: 0

ALIAS     BRANCH          WORKTREE       CONFIG  SYMLINKS    PORT  FRESHNESS                    NOTE
auth      feature/auth    1 modified     ok      ok          3487  ahead 2                      waiting for API review
payments  feature/pay     clean          drift   1 missing   3214  behind 3, no unique commits   keep through launch
```

---

### `grove why <name-or-number>`

Explains how Grove derived the path, port, environment variables, symlinks, copied directories, and hooks of one managed worktree. It reads the worktree's entry in `.grove/state.json` and the current `.groverc.json`. It is read-only: it changes no files or state and runs no hooks. It accepts an alias, branch, path, or list index, and refuses orphans and the main worktree. `--json` prints the same data as JSON.

```
$ grove why auth
auth  feature/auth
  Path:    /work/myapp-auth
           standard: worktreeDir "../" + prefix "myapp" + alias
  Port:    3487, the hash of "auth" in 3001-3999
           set in copied .env* files: PORT
  Env for hooks and exec:
           GROVE_ALIAS=auth
           GROVE_BRANCH=feature/auth
           GROVE_PATH=/work/myapp-auth
           GROVE_PORT=3487
  Symlinks:
           node_modules
  Copied:  none configured
  afterCreate:
           npm install
  beforeRemove: none
  afterRemove: none
  Config:  ok
  State:   created 2026-12-04T10:00:00Z
```

The port line says whether the saved port is the hash of the alias, a different port (the hash port was probably taken), or outside the current `portRange`. When `envInclude` or `envExclude` is set, `grove why` lists the patterns after `Copied`, and `--json` adds them as `envFiles` with `include` and `exclude`. `Config` shows `ok`, `drift` when the `.groverc.json` setup changed since the worktree was created, or `unknown` when the worktree was created before Grove recorded the setup hash.

### `grove ps`

Shows whether managed worktree ports currently have a local TCP listener.

```sh
grove ps
grove ps --json
```

```
Listener source: lsof

ALIAS     BRANCH          PORT  STATUS   PID    PROCESS
auth      feature/auth    3487  running  42117  node
payments  feature/pay     3214  stopped  -      -
```

Grove scans listeners once with `lsof`, falling back to `netstat`. The fallback can report `running` without PID/process details. Worktrees without an assigned port appear as `unassigned`. The command is read-only and never changes port assignments or state.

At least one of `lsof` or `netstat` must be available on `PATH`.

---

### `grove sync <name>`

Bring an existing managed worktree up to the current `.groverc.json` setup. This is useful after adding new `symlink`, `copyDirs`, or `afterCreate` entries to the config.

By default, sync is conservative:
- copies only missing `.env*` files, leaving existing worktree env files untouched
- creates missing configured symlinks
- copies configured `copyDirs` only when the destination is absent
- updates the worktree's stored config hash
- skips hooks unless explicitly requested

For detached worktrees, sync continues to skip symlinks and honors `copyDirsOnDetach`. Missing `.env*` files and the config hash are still synchronized.

```sh
grove sync auth
grove sync 2

# Run afterCreate hooks after syncing files
grove sync auth --hooks

# Restore configured symlinks and normal copyDirs behavior
grove sync auth --reattach

# Machine-readable result
grove sync auth --json

# Preview a reattach without changing anything
grove sync auth --reattach --dry-run
```

`--dry-run` prints what `grove sync` would do with the same flags: missing `.env*` files to copy, symlinks to create, directories to copy, conflicts with their paths and reasons, and whether the worktree mode and stored config hash would change. With `--hooks`, it lists the `afterCreate` commands in order. It does not change files, symlinks, or `.grove/state.json`, and it does not run hooks.

For example, if a detached worktree has its own `node_modules` directory and lacks `.env.local`:

```console
$ grove sync api --reattach --dry-run
Dry run: plan to sync "api". Nothing was changed.
  would copy env: .env.local
  conflicts (would be skipped):
    symlink node_modules: destination already exists and is not a symlink
  mode: would stay detached
  config hash: would stay unchanged
```

With `--json`, the output is a plan marked with `"dryRun": true`. It has the fields `alias`, `branch`, `path`, `mode`, `configHash`, `envToCopy`, `symlinksToCreate`, `dirsToCopy`, `conflicts`, and `hooksToRun`.

The plan applies while the worktree, the main checkout, the config, and the state stay the same. It assumes that hooks succeed and does not predict what they change. The preview fails when existing paths would make the sync fail, for example when a file blocks a parent directory or an `.env*` source is a broken symlink, or an `.env*` destination is a symlink that leads outside the worktree or to a missing file. It does not predict all errors, such as missing permissions or a full disk.

`grove sync` only works on Grove-managed worktrees. Adopt orphan worktrees first with `grove adopt`.

---

### `grove cd <name>`

Prints the path to a worktree so you can `cd` into it. Supports tab completion for aliases.

```sh
cd $(grove cd auth)
```

Without arguments, opens an interactive fuzzy picker:

```sh
cd $(grove cd)
```

When stdin is not a terminal (scripts, AI agents), `grove cd` and `grove open` without arguments exit with an error instead of waiting for input.

Also accepts an index number from `grove list`:

```sh
cd $(grove cd 3)
```

The easiest way is `grove shell-init` (see [Shell integration](#shell-integration)), which defines a `gcd` helper for you. Then just: `gcd auth` or `gcd` for the picker.

Or add the function by hand:

```sh
# ~/.zshrc or ~/.bashrc
gcd() { cd "$(grove cd "$1")"; }
```

---

### `grove open [name]`

Open a worktree in your editor. Resolves the worktree by alias or index (or shows the interactive picker with no argument), then launches your editor in that directory.

```sh
grove open auth
grove open 3
grove open          # picker
```

The editor is chosen in this order:

1. `--editor` flag
2. `editor` field in `.groverc.json`
3. `$VISUAL`
4. `$EDITOR`

```sh
# Override for one invocation
grove open auth --editor "code -w"
```

The `editor` config field lets different projects open in different editors. The command supports editors that take arguments (e.g. `code -w`) and replaces the grove process with the editor, so terminal editors like `vim` attach to the terminal correctly.

---

### `grove exec <name-or-number> -- <command> [args...]`

Run a command inside a worktree without `cd`. Handy in scripts and for AI agents, whose shell calls don't keep the working directory.

```sh
grove exec auth -- npm test
grove exec 3 -- git status --short
grove exec auth -- sh -c 'npm run dev -- --port "$GROVE_PORT"'
```

The command runs in the worktree directory (or the subdirectory that matches [a config in a subdirectory](#config-in-a-subdirectory)) with `GROVE_PATH` and `GROVE_BRANCH`. Managed worktrees also get `GROVE_ALIAS`, `GROVE_PORT`, and `GROVE_PORT_<NAME>` for each [named port](#multiple-ports). The command also gets `COMPOSE_PROJECT_NAME` when `composeProject` is enabled. It runs without a shell (use `sh -c` for pipes and `&&`) and replaces the grove process, so the exit code passes through unchanged. Not supported on Windows.

---

### `grove rename <name-or-number> <new-alias>`

Rename a managed worktree alias. The first argument can be an alias or a list index.

```sh
grove rename auth login
grove rename 2 login
grove rename auth login --json
```

For worktrees created at Grove's standard `<worktreeDir>/<prefix>-<alias>` path, the directory is moved to match the new alias. Adopted worktrees at custom paths stay in place. The branch, assigned port, protection, note, creation time, and config hash are preserved.

If updating `.grove/state.json` fails after the directory move, Grove moves the worktree back to its original path.

---

### `grove note <name-or-number> [text]`

Attach a short local note to a managed worktree, show its current note, or clear it. Notes appear in `grove list`, `grove status`, and their JSON output.

```sh
grove note auth "waiting for API review"
grove note auth
grove note auth --clear

# Print the worktree and its note as JSON (the note key is omitted when unset)
grove note auth --json
```

Notes are stored only in `.grove/state.json`, are limited to one line and 200 Unicode characters, and are preserved by `grove rename`. Main and orphan worktrees cannot have Grove notes.

---

### `grove remove <name|index>`

Removes a worktree by alias, list index, branch, or path. Checks for uncommitted changes first and asks for confirmation. Supports tab completion for aliases.

For managed worktrees, `beforeRemove` runs before deletion and can stop it; `afterRemove` runs after successful deletion and state update.

Protected worktrees are refused unless you pass `--include-protected`.
Worktrees containing initialized Git submodules require an explicit `--force` because removal may discard local-only submodule commits.
Pass `--delete-branch` to delete the local branch after the worktree is removed. Branch deletion is safe by default; unmerged branches are kept with a warning. Combine it with `--force` to force-delete the branch.

```sh
grove remove auth

# Allow discarding uncommitted changes or local-only submodule commits
grove remove auth --force

# Remove even if protected
grove remove auth --include-protected

# Remove the worktree and its merged local branch
grove remove auth --delete-branch

# Also delete the branch when it has unmerged commits
grove remove auth --force --delete-branch

# Print the removed worktree as JSON. Never prompts: a worktree with
# uncommitted changes needs --force. Progress and hook output go to stderr.
grove remove auth --json
```

The JSON object always has `branch` and `path`. `alias` and `port` appear for managed worktrees, and `ports` when the worktree has [named ports](#multiple-ports). `orphan` and `branchDeleted` appear only when they are `true`, so a missing key means `false`. Orphan worktrees have no `alias` or `port` and set `"orphan": true`. If `afterRemove` fails after the removal, the JSON is still printed and the command exits non-zero.

---

### `grove protect <name>` / `grove unprotect <name>`

Protect a managed worktree from accidental removal. Protected worktrees are skipped by `grove clean` and `grove prune`, and `grove remove` refuses them unless `--include-protected` is passed.

```sh
grove protect auth
grove unprotect auth

# {"alias", "branch", "path", "protected"}
grove protect auth --json
```

The name can be an alias, list index, branch, or path.

---

### `grove clean`

Removes all grove-managed worktrees, keeping the main working tree intact.
Worktrees with initialized or retained submodule data require an explicit `--force` and are not forced by confirming changes in another worktree.
Without a terminal, `grove clean` and `grove prune` fail with a message that names `--yes` instead of exiting 0 without removing anything. Answering `n` at the prompt still prints `Aborted.` and exits 0.

```sh
grove clean

# Preview managed and orphan candidates, including their working-tree status
grove clean --dry-run
grove clean --dry-run --json

# Skip the confirmation prompts. Worktrees with uncommitted changes are
# skipped; add --force to remove them too
grove clean --yes

# Allow discarding uncommitted changes or local-only submodule commits
grove clean --force

# Include protected worktrees too
grove clean --include-protected
```

---

### `grove prune`

By default, removes grove-managed worktrees whose branch has already been merged into the base branch. Use `--stale` to select worktrees with neither an origin branch nor an open GitHub PR instead, or `--reviews` to select every worktree created by `grove review`. Merge detection supports both regular and squash merges (the GitHub PR default). Merges are checked against the **local** base branch, so pull it first to catch PRs merged on the remote.
Worktrees with initialized or retained submodule data require an explicit `--force`.

```sh
grove prune

# Check against a specific branch
grove prune --base develop

# Non-interactive — skip the confirmation prompt
grove prune --yes

# Also allow discarding uncommitted changes or local-only submodule commits
grove prune --force

# Preview removals as JSON without deleting anything
grove prune --dry-run --json

# Preview worktrees with neither an origin branch nor an open GitHub PR
grove prune --stale --dry-run

# Remove every worktree created by grove review
grove prune --reviews

# Include protected merged worktrees
grove prune --include-protected

# Delete local branches for worktrees that are removed
grove prune --delete-branch
```

The base branch is `--base`, else `baseBranch` from `.groverc.json`, else auto-detected from the remote's default (`origin/HEAD`), falling back to the main working tree's branch. If PRs merge into a branch other than the remote's default, set `baseBranch` (for example `develop`) so `grove prune` finds them without `--base`. To compare against the last fetched remote branch instead of the local one, use a remote-tracking name such as `origin/develop`. Without `--force`, a non-interactive run (`--yes`) skips worktrees with uncommitted changes rather than discarding them.

`--stale` replaces the merge check with two conditions: the branch is absent from **live origin** and has no **open PR in origin's GitHub repository**. It also recognizes the `pr-<number>` branches created for fork PRs by `grove review`. This requires network access and an installed, authenticated `gh`; any failed or incomplete remote check aborts before removing anything. A GitLab `origin` is not supported yet, and `--stale` stops with an error before any check. Even `--dry-run` checks the network, without updating local refs. Protected worktrees are skipped unless `--include-protected` is passed; the base and default branches are always excluded.

Stale candidates can include **unpublished, unmerged local work**. Inspect `grove prune --stale --dry-run` before running `grove prune --stale`. The selection reason is shown in the text heading and each JSON candidate's `reason`. With `--stale --delete-branch`, branch deletion uses `git branch -d`, keeping unmerged branches with a warning; `--force` permits `-D`. In the ordinary merged-only mode, `--delete-branch` deletes a branch only while it still points at the commit that the merge check proved merged. A branch that moved since the check, or that another worktree has checked out, is rebasing, or is bisecting, is kept with a warning. A worktree whose checked-out branch no longer matches Grove state, for example after `git switch`, is skipped.

`--reviews` replaces the merge check with one condition: `grove review` created the worktree. It selects those worktrees whether or not the PR is merged, and needs neither `gh` nor network access. A worktree counts when `grove review` saved its PR number in state, which also covers a custom `--name`. Worktrees created with `grove create` (including `grove create --pr` and `--name pr-<number>`) are never selected. Any other legacy entry without a saved source counts only when its alias is `pr-<number>`; this covers review worktrees created by earlier Grove versions, which have no saved PR number. A worktree on the base branch is never selected. The reason is shown in each JSON candidate's `reason`. `--reviews` cannot be combined with `--stale` or `--base`. With `--reviews --delete-branch`, branch deletion uses `git branch -d`, keeping unmerged branches with a warning; `--force` permits `-D`.

**Flags:**

| Flag             | Description                                                |
| ---------------- | ---------------------------------------------------------- |
| `--base <branch>`| Branch to check merges against (default: `baseBranch` from config, else auto-detected) |
| `--stale`       | Select worktrees with neither an origin branch nor an open GitHub PR instead of checking merges |
| `--reviews`     | Select worktrees created by `grove review` instead of checking merges |
| `--yes`, `-y`    | Skip the confirmation prompt                               |
| `--force`        | Remove despite changes or initialized submodule data        |
| `--dry-run`      | Show what would be removed without removing worktrees      |
| `--json`         | Print dry-run result as JSON (requires `--dry-run`)        |
| `--include-protected` | Include protected worktrees in prune candidates       |
| `--delete-branch` | Delete local branches after removal; `--stale` and `--reviews` keep unmerged branches unless `--force` is set |

---

### `grove detach`

Remove symlinks in the current worktree so it becomes fully independent. Run this from inside a worktree.

```sh
cd $(grove cd auth)
grove detach
```

By default, prompts whether to copy each symlink's contents before removing it. Use `--copy` to copy all without prompting. When a copy fails or a link's target is missing, the link stays, `grove detach` exits with an error, and the worktree is not marked detached.

```sh
# Copy node_modules (and other symlinked dirs) then remove symlinks
grove detach --copy
```

**Flags:**

| Flag     | Description                           |
| -------- | ------------------------------------- |
| `--copy` | Copy symlink targets before removing  |

Useful when your branch has different dependencies and you need a standalone `node_modules` (or other symlinked directories).

---

### `grove adopt`

Register a worktree that was created outside of Grove (e.g. via `git worktree add` directly). These show as `?` in `grove list`.

```sh
# Auto-selects if only one orphan exists
grove adopt

# Specify by branch name
grove adopt feature/legacy

# Choose the alias without a prompt
grove adopt feature/legacy --name legacy

# Print {"alias", "branch", "path", "port"}. Never prompts: with several
# orphans, pass a branch or path
grove adopt feature/legacy --json
```

With several orphans and no terminal, `grove adopt` fails and asks for a branch or path.

---

### `grove template`

Save and reuse `.groverc.json` configurations across projects.

Templates live in `$XDG_CONFIG_HOME/grove/templates/` (or `~/.config/grove/templates/`).

```sh
# In a configured project, save the current config as a template
grove template save nextjs

# Overwrite an existing template without prompting (required without a terminal)
grove template save nextjs --force

# List saved templates (--json prints {"dir": "...", "templates": [...]})
grove template list
grove template list --json

# Show a template's contents (always JSON; --json is accepted and changes nothing)
grove template show nextjs

# Apply a template to the current directory
# (--force overwrites an existing .groverc.json without prompting; required without a terminal)
cd new-project
grove template apply nextjs

# Or initialize from a template (skips the interactive wizard)
grove init --template nextjs

# Delete
grove template delete nextjs
```

Template names: letters, digits, dash, underscore.

Without a terminal, `template save` and `template apply` fail with a message that names `--force` instead of exiting 0 without changes. Answering `n` at the prompt still prints `Aborted.` and exits 0.

---

### `grove doctor`

Diagnose grove configuration and worktree health. Reports problems as `✓`, `⚠`, or `✗` and exits non-zero if any errors are found. `grove doctor` and `grove doctor --json` are read-only.

Checks:
- `.groverc.json` is valid and `portRange` is sane
- every worktree path in `.grove/state.json` exists on disk
- no orphan worktrees (git knows about them, grove doesn't)
- tracked paths match the path git reports (older versions could store a symlinked spelling, such as `/var` instead of `/private/var` on macOS)
- tracked worktrees were created with the current `.groverc.json` setup
- configured symlinks in each worktree point to real targets. Outside detached worktrees, a link to an existing target other than the one in the main worktree is a warning. A target that cannot be checked, for example because of a symlink loop, is also a warning
- no port collisions in state, named ports included
- every worktree has the ports named in `ports` (a warning otherwise)
- configured `symlink` and `copyDirs` paths still exist in the main repo (warn on stale entries)
- detected project conventions (husky, package managers, direnv, mise, Python, Cargo, Gradle, …) suggest config additions
- the CLI for the `origin` code host (`gh` or `glab`) is installed (needed for `grove review` and `grove create --pr`)

```sh
grove doctor

# Machine-readable diagnostics
grove doctor --json

# Repair only safe, unambiguous local issues, then diagnose again
grove doctor --fix

# Machine-readable diagnostics plus a fixes[] audit trail
grove doctor --fix --json
```

`--fix` runs without prompts. It removes stale state entries after rechecking them under the state lock, rewrites a tracked path to git's path when both point to the same worktree on the same branch and no other entry claims it, repairs an existing broken configured symlink only when its canonical target exists in the main worktree, and adopts an orphan only when its branch-derived alias is valid, available, and unique among current orphans. Ambiguous or changed cases are skipped and remain visible in the final diagnostics.

Repair mode never removes a worktree, overwrites a real destination, changes `.groverc.json`, runs lifecycle hooks, or rewrites port assignments. It reruns diagnostics after all attempted repairs, so the exit code reflects the final state; a failed repair is also reported as an error.

```
  ✓ project root: /home/dev/myapp
  ✓ .groverc.json valid
  ✓ 3 tracked worktree(s), all paths exist
  ⚠ orphan worktree: /home/dev/myapp-legacy (branch feature/legacy) — run 'grove adopt'
  ✓ no config drift
  ✓ 6 symlink(s) checked, all healthy
  ✓ no port collisions
  ✓ gh CLI available (code host from origin: github; for a self-hosted GitLab on another domain, run grove review --provider gitlab)

Summary: 7 ok, 1 warn, 0 error
```

---

### `grove analyze`

Scan the project for known framework signals and suggest `.groverc.json` additions. Non-mutating by default — review before applying.

```sh
# Print suggested additions (non-mutating)
grove analyze

# Include stale entries (paths in cfg.symlink / cfg.copyDirs that no longer exist in the main repo)
grove analyze --clean

# Apply additions interactively
grove analyze --apply

# Apply additions + remove stale entries, no prompt
grove analyze --apply --clean --yes

# Preview the resulting config without writing
grove analyze --apply --clean --dry-run

# Machine-readable output
grove analyze --json
```

Detected today:

| Signal | Suggestion |
| --- | --- |
| `.gitmodules` with a `[submodule]` section | `afterCreate: git submodule update --init --recursive`, listed first. Initialized submodules make `grove remove`, `clean`, and `prune` require `--force`, and `grove rename` cannot move the worktree |
| `.husky/` + `.husky/_` (gitignored) | symlink `.husky/_`, or `afterCreate: npx husky` if the runtime dir is missing |
| `package.json` + `node_modules/`, not a JS workspace | symlink `node_modules` |
| `package.json` `packageManager` field | `afterCreate: <pnpm\|yarn\|bun\|npm> install` |
| `pnpm-lock.yaml` / `yarn.lock` / `bun.lockb` / `package-lock.json` | matching `<pm> install` afterCreate |
| `next.config.*` | copyDir `.next/cache` |
| `compose.yaml` / `docker-compose.yml` | `afterCreate: docker compose pull` |
| `vite.config.*` / `remix.config.*` / `svelte.config.*` without a lockfile | `afterCreate: npm install` fallback |
| `svelte.config.*` | copyDir `.svelte-kit` |
| `turbo.json` | copyDir `.turbo` |
| `.envrc` | `afterCreate: direnv allow` |
| `.mise.toml` / `.tool-versions` | `afterCreate: mise install` |
| `uv.lock` / `poetry.lock` / `Pipfile.lock` / `requirements.txt` | matching Python install command |
| `go.mod` | `afterCreate: go mod download` |
| `Cargo.toml` | `afterCreate: cargo fetch` |
| `build.gradle*` + `gradlew` | `afterCreate: ./gradlew --no-daemon dependencies` |
| `CMakePresets.json` with a visible configure preset and no `condition` | `afterCreate: cmake --preset <name>` (`default` if present, else the first) |
| `Gemfile` / `Gemfile.lock` | `afterCreate: bundle install` |
| `composer.json` / `composer.lock` | `afterCreate: composer install` |
| `Makefile` with `setup:` target | `afterCreate: make setup` |

Suggestions already covered by your config are filtered out automatically, including paths matched by a glob entry such as `packages/*/node_modules`. `grove init` runs the same detector and offers each suggestion as a y/n prompt during the wizard.

**JS workspaces install per worktree.** When `pnpm-workspace.yaml`, `package.json` `workspaces`, or `lerna.json` declares packages, the detector never suggests a `node_modules` symlink, and the install stays in `afterCreate`. Every package manager links workspace packages into `node_modules` with relative symlinks, so a shared `node_modules` resolves them to the main checkout and ignores the branch's changes. `grove doctor` warns about `node_modules` symlink entries in such a project.

**Symlink-aware install routing.** When the detector finds an install command (e.g. `yarn install`) and the corresponding shared directory is already in `cfg.symlink` (e.g. `node_modules`), the suggestion is routed to `afterDetachedCreate` instead of `afterCreate`. Reason: running an install through a shared symlink would mutate the main worktree's dependencies. Routed install commands only execute when you explicitly request an independent worktree via `grove create --detach`.

---

### `grove review [number]`

Check out a GitHub pull request or a GitLab merge request into a new worktree. Requires the [GitHub CLI](https://cli.github.com) (`gh`) or the [GitLab CLI](https://gitlab.com/gitlab-org/cli) (`glab`), installed and authenticated.

```sh
# List open PRs
grove review

# Check out PR #42 into a lightweight review worktree (skips afterCreate and create hooks)
grove review 42

# Also run afterCreate and the create event hooks
grove review 42 --setup

# Custom alias (default: pr-42)
grove review 42 --name hotfix

# Machine-readable output: open PRs, or the created worktree plus "pr", "fork", and "provider"
grove review --json
grove review 42 --json

# Self-hosted GitLab on a domain without "gitlab" in its name
grove review 42 --provider gitlab

# Skip all hooks, including review and create hooks
grove review 42 --no-hooks
```

Grove picks the code host from the `origin` remote: a host name that contains `gitlab` means GitLab, anything else means GitHub. To override the choice, pass `--provider github` or `--provider gitlab`. For GitLab, the number is the merge request's `!` number (`iid`) without the `!`, and `--json` lists merge requests in the same shape as pull requests: `number`, `title`, `author.login`, and `headRefName`.

Grove fetches the PR branch, creates the worktree, copies `.env*` files, creates symlinks and `copyDirs`, assigns a port, and runs `hooks.before.review` and `hooks.after.review`. Works with fork PRs too.

By default, `grove review` skips `afterCreate`, `hooks.before.create`, and `hooks.after.create` so reviews stay fast and avoid running project setup commands on untrusted PRs. Pass `--setup` to run them (or run `grove sync --hooks` later to run `afterCreate`). To check out a PR for active development instead of review, use `grove create --pr <number>`.

Fork PRs are checked out into a dedicated local branch `pr-<number>`, so a fork's `main` never touches your local `main`. GitLab merge requests from a fork are fetched through `refs/merge-requests/<number>/head` into the same `pr-<number>` branch. For both same-repo and fork PRs, an existing local branch is fast-forwarded to the fetched head; a diverged branch is kept as is, with a warning.

`--no-hooks` skips all hooks (`afterCreate`, `create`, and `review` event hooks) and cannot be combined with `--setup`. What it leaves undone is described under [`grove create`](#grove-create-branch).

To remove every review worktree at once, run `grove prune --reviews`.

---

## Shell integration

The quickest setup is `grove shell-init`. It prints tab completion **and** a `gcd` helper (`cd` straight into a worktree, with the fuzzy picker when called with no argument). Add one line to your shell startup file:

```sh
# ~/.zshrc or ~/.bashrc
eval "$(grove shell-init zsh)"

# ~/.config/fish/config.fish
grove shell-init fish | source
```

Then: `gcd auth` — or `gcd` for the picker.

Supported shells: `bash`, `zsh`, `fish`, `powershell`.

### Completion only

If you only want completion (no `gcd` helper):

```sh
# Zsh (current session)
source <(grove completion zsh)

# Zsh (permanent)
grove completion zsh > "${fpath[1]}/_grove"

# Bash
grove completion bash > /etc/bash_completion.d/grove

# Fish
grove completion fish > ~/.config/fish/completions/grove.fish
```

Tab completion works for:
- Subcommands and flags
- Worktree aliases in `cd`, `open`, `sync`, `rename`, `note`, `remove`, and protection commands
- Orphan branch names in `adopt`

## Config

### `.groverc.json` — commit this

Project config, lives in the repo root.

```json
{
  "$schema": "https://raw.githubusercontent.com/verbaux/grove/v0.20.0/groverc.schema.json",
  "worktreeDir": "../",
  "prefix": "myapp",
  "symlink": ["node_modules"],
  "copyDirs": [".next", "packages/*/dist"],
  "copyDirsOnDetach": false,
  "afterCreate": "npm install",
  "afterDetachedCreate": "npm ci",
  "beforeRemove": "docker compose -p myapp-$GROVE_ALIAS down",
  "afterRemove": "rm -f .grove/runtime/$GROVE_ALIAS.pid",
  "portRange": { "min": 3001, "max": 3999 },
  "editor": "code -w",
  "baseBranch": "develop"
}
```

`grove init` writes the `$schema` line automatically, pinned to the grove version that wrote it (dev builds fall back to `main`) so validation matches your binary. Editors that understand JSON Schema (VS Code and others) use it for autocomplete, inline validation, and field descriptions while you edit `.groverc.json`.

| Field                 | Default            | Description                                           |
| --------------------- | ------------------ | ----------------------------------------------------- |
| `worktreeDir`         | `../`              | Where to place worktrees relative to the project root |
| `prefix`              | folder name        | Prefix for worktree directory names                   |
| `symlink`             | `[]`               | File/directory paths or glob patterns to symlink from the main worktree |
| `copyDirs`            | `[]`               | File/directory paths or glob patterns to copy for a warm start |
| `copyDirsOnDetach`    | `true`             | Copy `copyDirs` during `grove create --detach`; set `false` for a clean dependency boundary |
| `envInclude`          | `[]`               | Glob patterns for files to copy in addition to `.env*` files (see How `.env` copying works) |
| `envExclude`          | `[]`               | Glob patterns for files and directories to leave out of the `.env*` copy (see How `.env` copying works) |
| `afterCreate`         | `""`               | Shell command(s) to run after setup — string, object with `run` and `dir`, or an array (see below) |
| `afterDetachedCreate` | `""`               | Shell command(s) to run before `afterCreate` when `--detach` is passed (string or array) |
| `hooks`               | none               | Commands that run before and after `create`, `review`, and `remove` (see Event hooks) |
| `beforeRemove`        | `""`               | Shell command(s) to run before removing a managed worktree (string or array) |
| `afterRemove`         | `""`               | Shell command(s) to run after removing a managed worktree (string or array) |
| `portRange`           | `3001–3999`        | Port range assigned to each worktree (see Ports below) |
| `portEnv`             | `[]`               | Variable names, such as `PORT`, that Grove sets to the assigned port in copied `.env*` files (see Per-worktree ports) |
| `ports`               | `{}`               | Extra named ports for each worktree, each mapped to the `.env*` variables set to that port (see Multiple ports) |
| `composeProject`      | `false`            | Set `COMPOSE_PROJECT_NAME` to `<prefix>-<alias>` in hooks and `grove exec` (see Docker Compose isolation) |
| `editor`              | `""`               | Editor command for `grove open` (overrides `$VISUAL`/`$EDITOR`) |
| `maxWorktrees`        | `0` (no limit)    | Maximum number of managed worktrees. `grove create` and `grove review` refuse to add one at the limit. Orphans and the main worktree do not count, and `grove adopt` is not limited |
| `baseBranch`          | remote's default   | Branch that `grove prune` checks merges against and `grove status` measures freshness against; `grove prune --base` overrides it |

Worktree path formula: `worktreeDir` + `prefix` + `-` + alias
Example: `../` + `myapp` + `-` + `auth` → `../myapp-auth`

`.env*` files are always found and copied automatically — no config needed. `envInclude` and `envExclude` adjust which files are copied.

`symlink` and `copyDirs` entries use Go glob syntax relative to the project root. `*`, `?`, and character classes such as `[ab]` are supported; recursive `**` is not. Absolute patterns and patterns containing `..` do not match. Escape metacharacters to address a literal name that contains them—for example, write `"app\\[dev\\]"` for the directory `app[dev]`. Matches are deduplicated and sorted. Glob patterns that match nothing, and files matched by a glob, are skipped with a warning. Existing literal file entries remain supported. The patterns themselves remain unchanged when Grove saves the config.

`copyDirs` copies keep file permissions. Symlinks inside copied directories are recreated as symlinks, not followed, so relative links such as `node_modules/.bin` keep working in the copy.

### `.grove/state.json` — don't commit this

Local state that maps aliases to paths, ports, protection flags, optional notes, the PR number and source (`create` or `review`) of worktrees, and the `.groverc.json` setup hash used when each worktree was created. Add `.grove/` to your `.gitignore`.

Grove writes this file atomically. Mutating commands also coordinate through `.grove/state.lock`, wait up to 10 seconds for another Grove process, and reread the latest state before applying a change. The lock file may remain on disk; the operating system releases the actual lock when the process exits.

```
echo '.grove/' >> .gitignore
```

## Project detection

Grove ships with a built-in detector that recognizes common project conventions (husky hooks, package managers, direnv, mise, Python/Cargo/Gradle ecosystems, Next.js, Turbo, …) and proposes matching `.groverc.json` entries.

- **`grove init`** offers detected suggestions as y/n prompts during the wizard.
- **`grove doctor`** warns when a detected suggestion is missing from the config, when an existing `symlink` / `copyDirs` entry points to a path that no longer exists in the main repo, or when a tracked worktree was created with an older or unknown config setup.
- **`grove analyze`** is the dedicated command for inspecting and applying detector output (see above).

The detector is conservative: symlink suggestions only fire when the target actually exists in the main repo, so applying a suggestion will not produce broken symlinks in fresh worktrees.

## How `.env` copying works

Grove walks your project directory recursively and copies every file matching `.env*` — `.env`, `.env.local`, `.env.production`, nested ones in subdirectories, all of it.

Files that git tracks in the main checkout or in the new worktree are skipped. The worktree keeps its own committed version, `portEnv` does not change it, and a file that the branch deleted stays deleted.

Skips: `node_modules/`, `.git/`, `dist/`, `.next/`, `build/`

Directory structure is preserved. If you have `apps/api/.env.local`, the copy lands at `<worktree>/apps/api/.env.local`.

Copies keep the source file permissions (a `0600` `.env` stays `0600`). Other git worktrees nested under the project (when `worktreeDir` points inside it) are skipped.

### Include and exclude files

To copy other local files, such as `.dev.vars` or `config/master.key`, list them in `envInclude`. To leave files or whole directories out, list them in `envExclude`:

```json
{
  "envInclude": [".dev.vars", "config/master.key"],
  "envExclude": [".env.production", "apps/legacy", "fixtures"]
}
```

- Patterns use Go `path.Match` syntax with forward slashes: `*`, `?`, and character classes such as `[ab]`. Recursive `**` is not supported.
- Patterns are relative to the directory of `.groverc.json`.
- A pattern without `/` matches a file or directory name at any depth. A pattern with `/` matches the whole relative path, so `apps/*/.env` matches only one level of `apps`.
- `envExclude` wins over `envInclude`. When `envExclude` matches a directory, Grove skips that directory entirely.
- The skipped directories listed above and nested worktrees stay skipped, whatever the patterns say.
- `portEnv` and `ports` rewrite their variables in included files too.

`grove create`, `grove review`, `grove sync`, and `grove sync --dry-run` use the same rules. `grove sync` copies newly included files that the worktree lacks. Grove never deletes a file, so files copied before you excluded them stay in existing worktrees.

`grove doctor` warns about an `envInclude` pattern that selects no file and an `envExclude` pattern that matches nothing in the main checkout. `.groverc.json` fails to load when a pattern is empty, absolute, contains `..` or `**`, is not in clean form (such as `./x` or `apps/`), or is malformed. A non-empty `envInclude` or `envExclude` is part of the setup hash, so existing worktrees show config drift until you run `grove sync`.

### Config in a subdirectory

In a monorepo, `.groverc.json` can live in a subdirectory, for example `apps/web`. Grove then works in the same subdirectory of each worktree: `.env*` files from `apps/web` are copied to `<worktree>/apps/web`, `symlink` and `copyDirs` entries are created there, and hooks and `grove exec` run there. `GROVE_PATH` is still the top of the worktree. If a branch has no such subdirectory, `grove create`, `grove sync`, and `grove exec` fail with an error that names it.

## How symlinks work

Instead of running `npm install` in each worktree (slow), Grove creates a symlink from the new worktree's `node_modules` to the original. Both worktrees share the same `node_modules` on disk.

This works well when the branches have the same dependencies. If a branch changes `package.json` significantly, use `afterCreate: "npm install"` — it will install into the symlink's target, or you can remove the symlink and install fresh.

Don't symlink `node_modules` in a JS workspace (pnpm, npm, yarn, or bun workspaces, or Lerna). Package managers link workspace packages into `node_modules` with relative symlinks, so a shared `node_modules` resolves them to the main checkout, and the worktree never sees the branch's changes to those packages. Run the install in `afterCreate` instead; pnpm reuses its global store, so a per-worktree `pnpm install` is fast. `grove doctor` warns about `node_modules` entries in `symlink` for such projects.

## Lifecycle hooks

### Create hooks

Single command (legacy, still supported):

```json
{ "afterCreate": "npm install" }
```

Or an array of commands — run sequentially, fail-fast:

```json
{
  "afterCreate": [
    "npm ci",
    "npm run build",
    "echo \"ready on $GROVE_PORT\""
  ]
}
```

Each command runs in the worktree directory via `sh -c` (in the matching subdirectory when [the config is in a subdirectory](#config-in-a-subdirectory)), so pipes, `&&`, subshells all work. The `$GROVE_*` env vars are available in every command.

To run a command in one package of a monorepo, write it as an object with `dir`. `dir` is relative to the directory the hook runs in, and must be a relative path without `..`:

```json
{
  "afterCreate": [
    "pnpm install",
    { "run": "pnpm prisma generate", "dir": "packages/api" }
  ]
}
```

Every hook key, including the `hooks` block, accepts this form. If `dir` does not exist in the worktree, the command fails like any other failing command. `grove why` shows such a command as `pnpm prisma generate (in packages/api)`.

### Remove hooks

`beforeRemove` and `afterRemove` use the same string-or-array format:

```json
{
  "beforeRemove": "test ! -f DO_NOT_REMOVE",
  "afterRemove": [
    "docker compose -p myapp-$GROVE_ALIAS down -v",
    "rm -f .grove/runtime/$GROVE_ALIAS.pid"
  ]
}
```

Remove hooks run only for Grove-managed worktrees removed by `grove remove`, `grove clean`, or `grove prune`. Orphan cleanup does not run them.

`beforeRemove` runs in the worktree directory (the matching subdirectory when [the config is in a subdirectory](#config-in-a-subdirectory), or the worktree's top if that subdirectory is missing) before deletion; failure stops removal. `afterRemove` runs from the project root after the worktree is removed and `.grove/state.json` is updated. Stale state entries whose path is already gone are cleaned without hooks.

### Event hooks

The `hooks` block runs commands before and after `create`, `review`, and `remove`. Each value is a string or an array, like `afterCreate`. The older keys keep working and run alongside these hooks.

```json
{
  "hooks": {
    "before": { "create": "scripts/check-quota.sh", "review": "echo reviewing $GROVE_PR" },
    "after": {
      "create": "scripts/notify.sh",
      "review": ["scripts/open-pr-notes.sh"],
      "remove": "scripts/cleanup.sh"
    }
  }
}
```

| Hook | Runs | Directory | Failure |
|------|------|-----------|---------|
| `before.create` | After the limit and port checks, before `git worktree add` | Project root | Stops the command before any change |
| `after.create` | After `afterCreate`, as part of setup | New worktree | Rolls the new worktree back |
| `before.review` | After the PR lookup, before the branch fetch | Project root | Stops the command before any change |
| `after.review` | After the worktree is created and tracked | New worktree | Exits non-zero and keeps the worktree |
| `before.remove` | After `beforeRemove` | The worktree | Stops the removal |
| `after.remove` | After `afterRemove` | Project root | Exits non-zero; the worktree is already removed |

`grove review` runs `before.review` and `after.review` by default, skipping `afterCreate`, `before.create`, and `after.create`; pass `--setup` to run `before.review`, `before.create`, `afterCreate`, `after.create`, and `after.review`. `grove create --pr` runs `before.create`, `afterCreate`, and `after.create`, and skips `review` hooks. `grove sync` and orphan or stale-entry cleanup run no event hooks. A before hook stops the command when it fails; checks that fail earlier (a taken alias, the `maxWorktrees` limit) stop it before any before hook runs. `grove why` lists the configured event hooks.

Every command gets `GROVE_EVENT` (`create`, `review`, or `remove`). In a `grove review` or `grove create --pr` run, every command in `hooks` also gets `GROVE_PR`. Remove hooks get it too when state holds a PR number for the worktree. `before.review` gets only `GROVE_ALIAS` and `GROVE_BRANCH`, because the path and port do not exist yet; the other hooks get the usual `GROVE_*` variables. An unknown phase or event name, such as `"creat"`, is an error when Grove loads the config.

## Detached worktrees (`--detach`)

By default, `grove create` symlinks `node_modules` (and any other configured `symlink` directories) to the main worktree to avoid reinstalling. That is great when branches share dependencies, but breaks down when a branch bumps `package.json` significantly — installing into the symlink mutates the main worktree's modules.

`grove create <branch> --detach` creates a fully independent worktree:
- All entries in `symlink` are skipped.
- If `afterDetachedCreate` is configured, its commands run **before** `afterCreate` so you can install dependencies locally.
- `.env*` copying and `afterCreate` behave exactly as in normal mode.
- `copyDirs` are copied by default; set `copyDirsOnDetach` to `false` to avoid reusing build artifacts when dependencies diverge.
- Later `grove sync` runs preserve detached setup: symlinks stay skipped, and `copyDirsOnDetach` still applies.

```json
{
  "symlink": ["node_modules"],
  "copyDirs": ["packages/*/dist"],
  "copyDirsOnDetach": false,
  "afterCreate": "npm run build",
  "afterDetachedCreate": "npm ci"
}
```

```sh
grove create feature/big-bump --detach
# → no node_modules symlink
# → npm ci  (afterDetachedCreate)
# → npm run build  (afterCreate)
```

If you have an existing worktree with symlinks and want to make it standalone, use `grove detach` instead. Grove records that mode so later syncs do not recreate the symlinks. Use `grove sync <name> --reattach` to reverse it safely. Existing real destinations are preserved and reported as skipped conflicts; the worktree remains detached until those conflicts are moved or removed and `--reattach` succeeds.

Detached worktrees created by an older Grove version have no stored mode. Run `grove detach` once from each of them before syncing; the command records detached mode even when no symlinks remain.

## Per-worktree ports

Each worktree gets a port from `portRange` (default `3001–3999`). Grove hashes the alias to pick the preferred port. If that port is taken, Grove tries the following ports in order and wraps around at the end of the range. The assigned port is saved in `.grove/state.json` and doesn't change while Grove tracks the worktree. A new worktree with the same alias can get a different port if the set of taken ports differs.

A port is taken if Grove state assigns it to another worktree. `grove create` and `grove review` also skip TCP ports that are listening. They scan once, with `lsof` or with `netstat` as a fallback. If the scan fails, they print a warning to stderr and use only the ports in Grove state. `grove adopt` and `grove doctor --fix` don't scan listeners.

The scan doesn't reserve the port, so another process can start listening on it later. Without root access, `lsof` can omit other users' listeners.

Available as `$GROVE_PORT` in `afterCreate`:

```json
{
  "afterCreate": "echo \"Dev server on $GROVE_PORT\" && PORT=$GROVE_PORT npm run dev &"
}
```

Also exposed: `$GROVE_ALIAS`, `$GROVE_BRANCH`, `$GROVE_PATH`, `$GROVE_PORT_<NAME>` for each [named port](#multiple-ports), and, with `composeProject` enabled, `$COMPOSE_PROJECT_NAME`.

### Port in `.env` files

To make a copied `.env` file use the assigned port, list the variable names in `portEnv`:

```json
{
  "portEnv": ["PORT"]
}
```

`grove create`, `grove review`, and `grove sync` then rewrite the `PORT=...` line, with or without a leading `export`, keeping a trailing `# comment`, in the `.env*` files they copy into the worktree. Grove changes only lines that already exist and never edits the main worktree's files. `grove sync` rewrites only files it copies, so an existing `.env` in the worktree stays as it is. Grove writes each copy in one step, so a failed copy leaves no partial file. A copy refuses a destination that leads outside the worktree through a symlink.

### Multiple ports

To give each worktree more ports, such as one for an API and one for a database, name them in `ports`. Each name maps to the `.env` variables that Grove sets to that port, as `portEnv` does for the primary port:

```json
{
  "portEnv": ["PORT"],
  "ports": { "api": ["API_PORT"], "db": [] }
}
```

- Names use lowercase letters, digits, and underscores. `port` is reserved.
- Grove assigns each named port from `portRange` the same way as the primary port, starting from the hash of `<alias>/<name>`. Ports in Grove state, named ports included, and listening ports are taken. The primary port is assigned first, then the named ports in name order.
- Hooks and `grove exec` get each port as `GROVE_PORT_<NAME>`, such as `$GROVE_PORT_API`. `grove exec` drops every inherited `GROVE_PORT_<NAME>` variable first.
- A variable can appear only once across `portEnv` and `ports`.
- The ports are saved in `.grove/state.json` under `ports` and are kept by `grove rename`. `grove adopt` and `grove doctor --fix` assign them too.
- A worktree created before you added a name has no port for it. Grove doesn't assign one later: `grove status` lists it under `missingPorts`, `grove why` shows it as unassigned, and `grove doctor` warns. Recreate the worktree to get the port.
- Adding `ports` changes the setup hash, so existing worktrees show config drift. Without `ports`, the hash stays as it was.
- JSON output of `create`, `review`, `adopt`, `rename`, `remove`, `list`, and `status` adds a `ports` object, such as `{"api": 3488}`, when the worktree has named ports. `grove ps --json` adds a `ports` array with each port's `name`, `port`, `status`, and `listeners`, and the table shows them as `3488/api`. `grove why --json` adds `port.named`.

### Docker Compose isolation

To give each worktree its own Compose project, set `"composeProject": true` in `.groverc.json`. Hooks and `grove exec` then set `$COMPOSE_PROJECT_NAME` to `<prefix>-<alias>`, lowercased, with characters Compose rejects replaced by hyphens. Two worktrees running `docker compose up` get separate containers, networks, and volumes.

The option is off by default because Compose gives an environment variable precedence over `COMPOSE_PROJECT_NAME` in a `.env` file. With the option on, Grove replaces an inherited value for managed worktrees. `grove rename` changes the name, so stop the containers before you rename.

## Agent skill

Grove ships with an [agent skill](https://agentskills.io/specification) that teaches AI coding agents (Claude Code, Codex CLI, Gemini CLI, and others) to use `grove` instead of raw `git worktree` commands.

The skill is embedded in the `grove` binary. Install it with:

```sh
# Autodetect installed agents (~/.claude, ~/.agents) and install into each
grove skill install

# Install for a specific agent
grove skill install --target claude
grove skill install --target codex

# Install into a custom directory
grove skill install --dir ~/some/skills

# Overwrite existing files without prompting
grove skill install --force

# Show current install paths and status
grove skill path

# Same, as JSON: [{"target": "claude", "path": "...", "status": "installed"}]
# status is installed, detected (agent directory exists, skill missing), or not-installed
grove skill path --json

# Remove (--force skips the prompt)
grove skill uninstall
```

Without a terminal, `skill install` and `skill uninstall` fail with a message that names `--force` when they need a confirmation. Answering `n` still skips the directory and exits 0.

After install, the agent will detect `.groverc.json` and route worktree operations through Grove (create, list, review PRs, adopt orphans, etc.).

## License

MIT
