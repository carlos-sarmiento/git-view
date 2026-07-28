# GitViewer P0 parity acceptance

This document converts the implementation plan and VS Code parity matrix into
release gates. GitKraken is the visual and interaction quality reference; VS
Code Source Control defines functional scope. A gate is complete only when its
automated evidence passes and its manual boundary has been reviewed against a
production build.

## Gate policy

- Git is the source of truth. Acceptance tests compare API/UI state with
  independent Git commands against temporary repositories.
- Browser operations use only the structured requests in
  `api/openapi.yaml`. No endpoint accepts a working directory, shell text, or raw
  Git arguments.
- Reads may overlap. Mutations and network operations are serialized by the
  canonical common Git directory and always trigger authoritative refreshes.
- Fixture tests create real repositories with the installed Git executable.
- A visible error or skip reason is part of the product behavior, not optional
  diagnostics.
- A known failure in a gate blocks release; later phases do not waive an earlier
  acceptance boundary.

## P0 capability gates

| Gate                              | P0 outcome                                                                                                                            | Automated evidence                                                                                                                                                                                                                   | Manual acceptance boundary                                                                                                                                                                         |
| --------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| P0-01 Discovery                   | Every repository and linked worktree below a configured root is indexed or has a visible skip reason.                                 | Discovery fixture suite passes all ten cases below; scanner API golden tests validate counts, skips, errors, reconciliation, and SSE invalidation.                                                                                   | Start a scan over a representative large root while using the dashboard; progress remains visible and newly created/deleted repositories appear without restart.                                   |
| P0-02 Dashboard                   | A user can find and triage hundreds of repositories by name, path, branch, remote, alias, and attention state.                        | Repository API contract tests cover search, cursor pagination, dirty/staged/conflicted/ahead/behind/detached/interrupted filters, metadata persistence, and stale entries. Frontend virtual-list tests use at least 1,000 summaries. | At 1024×768, 1440×900, and 1920×1080, branch and attention state are scannable without opening a repository; aliases, pins, favorites, and groups survive restart/rescan.                          |
| P0-03 Status and live refresh     | Staged, unstaged, untracked, renamed, deleted, submodule, and conflicted state matches Git and external changes arrive automatically. | Porcelain v2/NUL parser fixtures cover clean, unborn, detached, mixed index/worktree, unusual filename, linked-worktree, conflict, and submodule cases. Watcher tests cover debounce, overflow fallback, and selective invalidation. | Modify the selected repository from a terminal or agent; the browser updates within one second without losing repository, file, diff mode, or scroll selection.                                    |
| P0-04 Read-only files and diffs   | File browsing is contained and staged/unstaged/commit diffs use the correct baseline.                                                 | Path-containment and symlink-escape tests run on every file endpoint. Golden/API tests cover mixed staged+unstaged files, rename/delete, binary content, byte/line limits, and commit diffs.                                         | Compare staged and unstaged views of the same mixed-state file with `git diff --cached` and `git diff`; binary and oversized results explain the limit without freezing the page.                  |
| P0-05 Stage, unstage, and discard | Files, folders, and all changes can be staged/unstaged; tracked restore and untracked deletion are explicit and safe.                 | Real-Git mutation tests assert state before/after, operation record, lock release, invalidations, stale confirmation token rejection, and linked-worktree refresh.                                                                   | Destructive previews name every path and restore source; untracked deletion requires stronger confirmation and cannot traverse outside the worktree.                                               |
| P0-06 Commit and amend            | Staged-only, all-tracked, and amend are separate modes with multiline messages, host hooks, and signing behavior.                     | Integration fixtures cover normal commit, all-tracked inclusion, untouched untracked files, amend, failed hook, signing failure, locked index, and command timeout.                                                                  | Commit never includes unstaged work unless `all-tracked` was selected; amending a likely-published commit warns; stdout/stderr and the resulting state remain understandable after failure.        |
| P0-07 Remotes and sync            | Fetch, pull, pull-rebase, push, publish, and sync run noninteractively against configured remotes.                                    | Local-bare-remote tests cover ahead, behind, diverged, unpublished, rejected push, non-fast-forward pull, rebase conflict, unreachable remote, auth failure, hook rejection, timeout, and URL redaction.                             | Sync displays pull and push as distinct phases; failed pull prevents push; no credential/editor prompt can hang; upstream and ahead/behind refresh after completion.                               |
| P0-08 Branches                    | Local/remote branches are visible; users can create from a validated source and safely switch local branches.                         | Real-Git tests validate ref names with `git check-ref-format`, reject unknown/raw inputs, create with/without checkout, and explain dirty-worktree checkout failure.                                                                 | Current, local, and remote-tracking branches are distinguishable; create preview shows source; unsafe checkout preserves changes and provides an actionable explanation.                           |
| P0-09 History graph               | Recent history is paginated, deterministic, and inspectable without exposing graph mutations.                                         | Structured-log parser and lane golden tests cover merges, incoming/outgoing commits, ref labels, deterministic pagination boundaries, changed files, and commit/file diffs. Virtual-list tests exercise large histories.             | WIP appears above history; message, author, date, SHA, and refs align; selecting commits/files is read-only; graph remains responsive and intentionally narrower than an all-refs GitKraken graph. |
| P0-10 Interrupted operations      | Merge, rebase, cherry-pick, and revert states are detected from repository metadata and can be continued or aborted only when valid.  | Restartable fixtures cover every state, conflict stages, external resolution, readiness, operation-specific continue/abort, confirmation token expiry, and linked-worktree invalidation.                                             | Restart the service mid-operation; the banner and conflict grouping remain accurate; externally resolving/staging files enables Continue automatically; Abort states exact consequences.           |
| P0-11 Operations and recovery     | Every browser-triggered mutation is queued, bounded, observable, and safely recoverable.                                              | Common-Git-directory concurrency tests prove one mutation across linked worktrees, concurrent reads, queued cancellation, process-group timeout, output bounds/redaction, retention, and before/after snapshots.                     | The operation drawer distinguishes queued/running/succeeded/failed/cancelled, preserves readable failure history, and exposes sanitized labels rather than reconstructable shell commands.         |
| P0-12 Production and security     | One user-level systemd service serves the embedded frontend behind a trusted reverse proxy.                                           | CI validates strict config failures, Go/Bun tests, OpenAPI, production embedding, Playwright, origin/Host mutation protection, containment, secure headers, packaging, checksums, and `systemd-analyze --user verify`.               | Install under a non-hard-coded user; verify Git config, SSH, credential helpers, hooks, filters, signing, and configured roots work; restart in clean, dirty, conflicted, and interrupted states.  |

## Discovery fixture contract

The P0-01 scanner gate is not complete until these exact cases pass:

| ID   | Fixture                                                                  | Required result                                                                          |
| ---- | ------------------------------------------------------------------------ | ---------------------------------------------------------------------------------------- |
| D-01 | Standard working tree with a `.git/` directory                           | Repository is discovered and validated by Git.                                           |
| D-02 | Linked worktree represented by a `.git` file                             | Worktree is a first-class entry and shares its common-Git-directory relationship.        |
| D-03 | Repository nested inside a parent repository under a parent-ignored path | Nested repository is discovered because `.gitignore` is never a discovery filter.        |
| D-04 | Repository under a hidden directory                                      | Repository is discovered.                                                                |
| D-05 | Candidate above a `.git` object database                                 | Scanner validates the working tree but never descends into `.git`.                       |
| D-06 | Directory symlink leaving the configured root                            | Scanner does not follow it and records the reason.                                       |
| D-07 | Explicit exclusion and inaccessible subtree                              | Every skipped subtree has a category, relative path, and reason/rule in the scan report. |
| D-08 | Exact-path registration under an allowed root                            | Registration deterministically scans that path; paths outside roots are rejected.        |
| D-09 | Rescan of repositories with alias, pin, favorite, and group              | Organization metadata is preserved.                                                      |
| D-10 | Repository created and removed while the service runs                    | New entry appears and removed entry becomes visibly stale without service restart.       |

## CI gate mapping

| CI gate             | Required checks                                                                                                          | Release meaning                                                                                 |
| ------------------- | ------------------------------------------------------------------------------------------------------------------------ | ----------------------------------------------------------------------------------------------- |
| OpenAPI             | Redocly validation and an allowlist check for every P0 path                                                              | Contract remains parseable, complete, structured, and free of raw command/cwd fields.           |
| Go quality          | `gofmt`, `go vet`, `staticcheck`, race-enabled unit/integration tests, and `govulncheck`                                 | Backend correctness, concurrency, static analysis, and known-vulnerability checks pass.         |
| Web quality         | Frozen Bun install, Prettier check, ESLint, TypeScript, Vitest, and Vite production build                                | Frontend source, behavior, types, and production assets pass.                                   |
| Production artifact | Build web assets, build the Go service with embedded assets, execute its version/help smoke path, and inspect the binary | The deployable output is one native binary rather than a development-only split service.        |
| End to end          | Install Playwright Chromium and run the real-repository browser suite                                                    | The daily-driver workflow works across browser, HTTP API, service, SQLite, filesystem, and Git. |
| Service and package | Verify the user unit, reject hard-coded identity, stage binary/unit/config, build tarball, and verify checksums/contents | Installation layout is user-agnostic and release inputs are complete.                           |

## Daily-driver release walkthrough

A production candidate must complete this sequence without using VS Code Server
or a terminal to discover Git state:

1. Scan configured roots, find a normal repository, nested repository, and
   linked worktree, and inspect visible scan skips.
2. Search/filter the dashboard and identify dirty, staged, conflicted, ahead,
   behind, diverged, detached, and interrupted repositories.
3. Open a mixed-state file and independently verify its staged and unstaged
   baselines.
4. Stage/unstage files and a folder, safely restore a tracked path, then confirm
   and delete an untracked path.
5. Commit staged work, explicitly commit all tracked work, and amend after
   reviewing the published-commit warning.
6. Create and switch a branch; publish it to a local test remote; fetch, pull,
   pull with rebase, push, and sync while inspecting each operation phase.
7. Inspect WIP, incoming/outgoing commits, a merge lane, changed files, and a
   commit-file diff.
8. Cause a merge or rebase conflict, resolve it externally, observe automatic
   refresh, then continue; repeat and abort.
9. Restart the service and verify repository organization, operation history,
   pane dimensions, diff mode, and interrupted Git state persist correctly.
10. Exercise a failed hook, signing failure, unreachable remote, rejected push,
    and timeout; each failure remains actionable in the operation drawer.

## Visual and accessibility review

- Review dashboard, Changes, History, Files, operation drawer, conflict, empty,
  loading, and error states in light and dark themes at 1024×768, 1440×900, and
  1920×1080.
- Preserve four persistent regions: repository rail, repository toolbar,
  primary workspace, and operation drawer/status strip. Panes are resizable and
  dimensions persist.
- Git status uses text/icon/tooltip in addition to semantic color. Text and
  critical indicators meet WCAG AA contrast.
- Keyboard focus is always visible; focus order, labels, stage/unstage, diff
  navigation, confirmations, and commit flow pass accessibility tests.
- Reduced-motion mode removes nonessential motion. Predictable layouts use
  skeletons and do not clear the current selection while refreshing.
- The interface is original and dense, with crisp branch/ref treatment and
  contextual details; it does not copy GitKraken artwork or become a stock admin
  dashboard.

## Explicit non-goals

These capabilities are excluded from P0 and do not become implied acceptance
requirements:

- General code editing, an integrated terminal, arbitrary shell execution, or
  arbitrary Git argument entry.
- GitHub, GitLab, or other hosting-provider APIs; pull requests, issues, reviews,
  checks, CI views, or remote-provider authentication.
- Application accounts, teams, RBAC, SSO, or an application login; the reverse
  proxy supplies authentication.
- AI-generated commits, reviews, explanations, or conflict resolution.
- Interactive rebase planning, managed history rewriting, all-refs graph
  manipulation, or GitKraken-style drag-and-drop operations.
- A full three-way merge editor in P0.
- General Git hosting, bare-repository serving, remote repository creation, or
  non-Git source control.
- Plugin/extension marketplaces.
- Git LFS administration beyond invoking configured system Git behavior;
  submodule administration beyond parent status.
- Bisect, reflog browsing, filter-branch/filter-repo, and expert recovery tools.
- P1 work such as range/hunk operations, stash workflows, worktree creation,
  branch rename/delete/merge/compare, selected-remote push/pull, commit-history
  search, accept-current/incoming/both, or undo-last-commit.
