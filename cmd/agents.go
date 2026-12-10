package cmd

const groveAgentsSection = `## Grove — Git Worktree Manager

This project uses [Grove](https://github.com/verbaux/grove) to manage git worktrees.
Use Grove commands instead of raw ` + "`git worktree`" + ` commands.

Config lives in ` + "`.groverc.json`" + `: ` + "`worktreeDir`" + `, ` + "`prefix`" + `, ` + "`symlink`" + ` (shared from main), ` + "`copyDirs`" + ` (copied build cache), ` + "`envInclude`" + ` / ` + "`envExclude`" + ` (extra or skipped files in the ` + "`.env*`" + ` copy), ` + "`afterCreate`" + ` / ` + "`afterDetachedCreate`" + ` / ` + "`beforeRemove`" + ` / ` + "`afterRemove`" + ` / ` + "`hooks`" + ` (hooks), ` + "`portRange`" + `, ` + "`ports`" + ` (named ports), ` + "`portEnv`" + `, ` + "`composeProject`" + `, ` + "`maxWorktrees`" + ` (worktree limit).
Worktree path formula: ` + "`<worktreeDir>/<prefix>-<alias>/`" + `.

### Commands

- ` + "`grove create <branch> --json`" + ` — create worktree (.env copy, symlinks, hooks); prints alias, path, port. ` + "`--pr <number>`" + ` (check out a PR/MR for development with full setup, no review hooks), ` + "`--provider gitlab`" + `, ` + "`--name <alias>`" + `, ` + "`--from <base>`" + `, ` + "`--detach`" + ` (no shared symlinks), ` + "`--no-hooks`" + ` (skip hooks)
- ` + "`grove review <pr-number> --json`" + ` — check out a GitHub PR or GitLab MR for review (requires gh or glab CLI; skips ` + "`afterCreate`" + ` and ` + "`create`" + ` hooks by default, runs ` + "`review`" + ` hooks; ` + "`--setup`" + ` also runs setup/create hooks, ` + "`--provider gitlab`" + ` for self-hosted GitLab, ` + "`--no-hooks`" + ` skips all hooks); without a number lists open PRs
- ` + "`grove exec <alias-or-index> -- <command>`" + ` — run in a worktree with ` + "`GROVE_PORT`" + ` etc. set (cd does not persist between shell calls; use ` + "`sh -c`" + ` for pipes)
- ` + "`grove list --json`" + ` / ` + "`grove status [alias] --json`" + ` — worktrees with path, port, status, note
- ` + "`grove why <alias> --json`" + ` — explain a worktree's path, port, env vars, symlinks, hooks (read-only)
- ` + "`grove ps --json`" + ` — live listeners on assigned worktree ports (read-only)
- ` + "`grove sync <alias> --json`" + ` — apply current config to an existing worktree; add ` + "`--dry-run`" + ` to preview without changes
- ` + "`grove note <alias> \"text\"`" + ` — short local note; ` + "`--clear`" + ` removes it
- ` + "`grove rename <alias-or-index> <new-alias>`" + ` — rename a managed worktree; keeps its port
- ` + "`grove detach`" + ` — run inside a worktree to remove shared symlinks; ` + "`--copy`" + ` copies their contents first
- ` + "`grove doctor --json`" + ` — diagnostics; ` + "`--fix`" + ` repairs only safe, unambiguous issues
- ` + "`grove remove <alias>`" + ` — remove worktree; ` + "`--delete-branch`" + ` also deletes a merged branch
- ` + "`grove protect <alias>`" + ` / ` + "`grove unprotect <alias>`" + ` — keep a worktree out of remove, clean, and prune
- ` + "`grove prune --dry-run --json`" + ` — preview merged worktrees that prune would remove
- ` + "`grove prune --stale --dry-run --json`" + ` — instead preview worktrees with neither an origin branch nor an open PR in origin's GitHub repository; requires authenticated gh and network access
- ` + "`grove clean --dry-run --json`" + ` — preview managed and orphan worktrees clean would remove, including which ones require ` + "`--force`" + `

### Rules

- NEVER use ` + "`git worktree add/remove`" + ` directly — it bypasses Grove state tracking
- Always pass an alias or index to ` + "`grove cd`" + ` / ` + "`grove open`" + `; without one they need an interactive terminal
- Run dev servers on the worktree's own port: ` + "`$GROVE_PORT`" + ` inside ` + "`grove exec`" + ` and hooks, or ` + "`port`" + ` in ` + "`grove list --json`" + `; it is stable per worktree. Named ports from ` + "`ports`" + ` in ` + "`.groverc.json`" + ` are ` + "`$GROVE_PORT_<NAME>`" + ` and ` + "`ports`" + ` in the JSON
- Do not pass ` + "`--force`" + `, ` + "`--include-protected`" + `, or run ` + "`grove clean`" + ` / ` + "`grove prune`" + ` without user confirmation
- Before asking the user to confirm ` + "`grove clean`" + `, show the preview with the same flags plus ` + "`--dry-run`" + `
- If ` + "`beforeRemove`" + ` or a ` + "`hooks.before`" + ` command blocks a command, treat it as intentional
- If ` + "`grove create`" + ` fails with ` + "`limit reached`" + `, remove a worktree or ask the user; do not raise ` + "`maxWorktrees`" + ` yourself
- Stale candidates may contain unpublished, unmerged work; preview them before asking for removal approval. With ` + "`--stale --delete-branch`" + `, unmerged branches are kept unless ` + "`--force`" + ` is set
`
