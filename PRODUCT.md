# Product

<!-- impeccable:product-schema 1 -->

## Platform

web

## Users

Grove serves two audiences with equal weight:

- **Developers working on several branches at once.** They keep multiple branches checked out side by side instead of stashing. Their projects need `.env` files, installed dependencies, warm build caches, and a free dev-server port before a worktree is usable. JS and Next.js projects are the most common case, but Grove also detects Go, Python, Ruby, Cargo, Gradle, CMake, and Docker Compose projects.
- **Developers who run coding agents in parallel.** Each agent gets its own branch and worktree. The developer needs those worktrees to boot, stay on separate ports, stay within a limit, and report conflicts, without supervising every step.

Both audiences evaluate Grove from the terminal and from the README or the project site at `docs/index.html`.

## Product Purpose

Grove is a CLI that creates and manages git worktrees and does the setup work that `git worktree add` leaves out. Success means a new worktree is ready to run with one command, and cleanup never loses work or leaves orphans behind.

## Positioning

`git worktree add` is the solved part. Grove owns everything after it: recursive `.env*` copies, `node_modules` symlinks, build-cache copies, a stable per-worktree port, and setup hooks. If setup fails, Grove rolls the worktree back. Agent features (worktree limit, parallel-edit warnings, JSON output, non-interactive failures) follow from this claim; they are not the headline.

## Operating Context

- Used in a terminal, inside an existing git repository, configured by a committed `.groverc.json` and local state in `.grove/state.json`.
- Daily commands: `grove create`, `grove cd`, `grove list`, `grove status`, `grove exec`, `grove review` (GitHub PRs via `gh`, GitLab MRs via `glab`), `grove remove`, `grove prune`.
- Agents use Grove through an embedded skill that `grove skill install` places in Claude or Codex-style skill directories.
- Installed with Homebrew (`brew install verbaux/tap/grove`), `go install`, or a binary from GitHub Releases.

## Capabilities and Constraints

- Single static Go binary. The only runtime dependency is `git`; `grove review`, `grove create --pr`, and `prune --stale` also need `gh` or `glab`.
- Platforms: darwin and linux, amd64 and arm64. MIT license.
- The project site is plain static HTML and CSS in `docs/` (`index.html`, `base.css`, `skin-manual.css`, `favicon.svg`), deployed by `.github/workflows/deploy-site.yml` over rsync. The release workflow rewrites the `data-version` span and the CSS `?v=` query strings, so those markers must survive edits.
- Terminology: worktree, alias, orphan, managed worktree, protected, detached, port range, named ports, hooks (`afterCreate`, `before.*`/`after.*`), sync, drift.
- Behavior claims on any page must match `README.md`, `CHANGELOG.md`, `AGENTS.md`, and `BEHAVIOR.md`; the code is the source of truth.

## Brand Commitments

- Name: Grove, written `grove` in commands and in the site wordmark.
- Mark: the branching-tree SVG in `docs/favicon.svg` and the site header.
- Voice (observed in the README and site, not separately confirmed): direct, technical, concrete. Real command output stands in for marketing claims.

## Evidence on Hand

- `README.md`, `CHANGELOG.md`, `ROADMAP.md`, and real terminal output from the CLI.
- No star counts, download numbers, named users, or testimonials. Future work must not invent users, metrics, quotes, or benchmarks.

## Product Principles

1. **Setup is the product.** Lead with what happens after `git worktree add`, not with git itself.
2. **Never leave a mess.** Failed setup rolls back, cleanup skips protected and dirty worktrees, and diagnostics are read-only unless asked to fix.
3. **Show the terminal.** Prove behavior with real commands and output, not adjectives.
4. **Humans and agents get the same tool.** Every interactive path has a flag or JSON form, and fails with a hint instead of doing nothing.
5. **Small and conservative.** One binary, only git required, detection that suggests rather than guesses.
