# AGENTS.md

## Commands
- Build the CLI with `go build .`; release builds inject the version with `go build -ldflags "-X main.version=0.1.0" .`.
- Fast local verification: `go vet ./...` then `go test ./...`.
- CI is stricter: `go vet ./...`, `go build ./...`, then `go test -race -coverprofile=coverage.out -covermode=atomic ./...` on Ubuntu and macOS.
- Focus a test with package-scoped `go test`, for example `go test ./cmd/ -run TestCreateRollbackOnAfterCreateFailure` or `go test ./internal/files/ -run TestFindEnvFiles`.
- `go install .` installs the local binary. Do not hand-edit the built `/grove` binary or `go.sum`; regenerate them through Go commands.

## Architecture
- Entry point is `main.go`, which sets `cmd.Version` from ldflags or Go build info, then calls `cmd.Execute()`.
- Commands live in `cmd/`; each subcommand registers itself on `rootCmd` in `init()`. Shared command resolution is in `cmd/helpers.go`.
- Config is committed `.groverc.json`, loaded by `internal/config`. Commands find the project root by walking to `.groverc.json`. In a linked worktree, `config.FindRoot` maps a found `.groverc.json`, tracked or not, to the same directory of the main checkout when that one has the file too, because state lives only there. Without a config in the worktree, a git-common-dir fallback searches the main checkout from the matching subdirectory up to its top.
- Local machine state is `.grove/state.json`, managed by `internal/state`; missing state means no worktrees and is not an error. Production mutations must use `state.Update` (usually through `updateManagedState`) so the `.grove/state.lock` covers a fresh read-modify-write transaction. `.grove/` must stay uncommitted.
- Git operations should go through `internal/git`, not direct `exec.Command("git", ...)`, unless the command is intentionally outside that wrapper's scope.

## Grove Behavior To Preserve
- Before you change a command, read its entries in `BEHAVIOR.md`. Tests assert most of them.
- `grove create` must roll back `git worktree add` on any setup failure after the worktree exists (the `setupErr` pattern in `cmd/create.go`).
- Do not reintroduce production `state.Load` → mutate → `state.Save` sequences; they lose concurrent updates. Keep slow git and filesystem work out of `state.Update`.
- `--dry-run` modes, `grove why`, `grove ps`, and `grove doctor` without `--fix` are read-only. `grove doctor --fix` never removes worktrees, overwrites real destinations, modifies config, or runs hooks.
- `grove remove` removes a protected worktree only with `--include-protected`. The default branch is never deleted.

## Orphans And PRs
- An orphan is a git worktree not tracked in Grove state. `grove list` shows it as `?`; `grove adopt`, `grove clean`, `grove doctor`, and `grove remove` all have orphan-specific behavior in `cmd/helpers.go`.
- `resolveWorktree()` resolves in this order: picker (empty query), list index, alias, branch in state, path in state, orphan branch or path. Path queries are normalized (absolute, cleaned, symlinks resolved) before comparison. Numeric-only aliases are reserved for `grove cd 3` style indexes.
- `grove review` and `grove create --pr` depend on the `gh` CLI for GitHub or the `glab` CLI for GitLab, fetch PR branch metadata, then reuse `doCreate`. `grove review` skips `afterCreate` and `create` event hooks by default (pass `--setup` to run them) and runs `review` event hooks; `grove create --pr` runs full `create` setup/hooks, skips `review` hooks, and sets `source: "create"` in state so `prune --reviews` ignores it (even for fork PRs). `reviewHost` in `cmd/review_host.go` describes each host; `detectReviewHost` picks GitLab when the `origin` host name contains `gitlab` and GitHub otherwise (also when origin is missing), and `--provider` overrides it. GitLab responses are mapped to `prInfo`/`prListItem`, a merge request is a fork when `source_project_id` differs from `target_project_id`, and fork MRs are fetched from `refs/merge-requests/<iid>/head`. Fork PRs and MRs use a dedicated `pr-<number>` branch; an existing local branch (for both same-repo and fork PRs) is only fast-forwarded, never reset, and left alone when diverged or checked out elsewhere. `grove doctor` checks the CLI of the detected host and names that host, because it has no `--provider`. `fetchMRInfo` rejects a response without `iid`, `source_branch`, or either project ID. `prune --stale` supports GitHub only and refuses a GitLab origin before running `gh`.

## Embedded Skill
- `skills/grove/SKILL.md` is embedded by root-level `skill_embed.go` into `cmd.SkillContent`; keep the embed file at repo root because Go embed cannot ascend with `..`.
- `grove skill install|uninstall|path` autodetects `~/.claude` and `~/.agents`; flags include `--target`, `--dir`, and `--force`.

## Repo Hygiene
- `CLAUDE.md`, `.reports/`, `.grove/`, and the built `/grove` binary are ignored as local or generated artifacts. Do not copy their prose into this file unless verified against code or CI.
- `.claude/settings.json` is tracked and currently blocks hand edits to `go.sum` and `/grove`, formats edited Go files with `gofmt`, and runs `go vet ./...` after Go edits for Claude Code sessions.
