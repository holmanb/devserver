# Preface

How `build` and `test` changes execute: task setup, build retry, websocket
streaming, workspace lifecycle, and retention. Read before touching
`handlers.go` or `manager.go`.

IMPORTANT: Read the `.kb/agents.md` file.


# Concepts

## Tasks and setup

- One task per change. `Build` (request.go) creates a single `build`
  task; `Test` creates a single `test` task. Change kinds: `build`,
  `test`.
- Each task owns its setup cache entry (`buildSetup`/`testSetup` keyed
  by the task's own ID), so it does not survive a daemon restart. The
  handlers log and return nil when it is missing (retried after
  restart).
- Workspace per change: `$DEVSERVER/build-test/<change-id>/`. The
  uploaded tarball is saved to `$DEVSERVER/build-test/source-*.tar.gz`
  and deleted after extraction.
- Cleanups: each task clears its own setup cache entry; a test task
  removes its change's workspace unless it ran in a build's workspace
  (which the build change owns).

## Build (`doBuild`)

- Extracts the tarball (`tarball.go` skips absolute and non-local entry
  names - path-traversal guard) and runs `snapcraft` in the workspace.
- On non-zero exit, retries once after `snapcraft clean`
  (`maxBuildRetries = 1`). The clean timeout is min(30s, 10% of the build
  timeout) with a 5s floor; a clean failure does not abort the retry.
- api-data: `stdout`, `stderr`, `exit-code`; on retry also `retried`,
  `original-exit-code`, `original-stderr` (truncated to 1024 bytes). On
  success also `snap-path`, `snap-size` (from `findSnapArtifact`, glob
  `*.snap` in the workspace).
- The workspace is retained after the build completes (it holds the
  snap) until the retention sweep removes it.

## Test (`doTest`)

- Two modes: uploaded source (extracts the tarball into its own
  workspace) or build reference (runs `spread` in the build's workspace,
  touching its mtime so retention treats it as active).
- api-data: `stdout`, `stderr`, `exit-code`. A non-zero exit code does
  NOT fail the task (mirrors the old run-task behavior).
- The daemon rejects a test referencing a build that is not `Done` with
  409 before creating the change; a swept workspace surfaces as a task
  error at execution time.

## Websockets (manager.go)

- IDs: `stdout`, `stderr`, `stdio`, `control` — scoped by task in the
  API path, so no phase prefix.
- Non-interactive: stdout/stderr websockets; if no client connects within
  5s (`connectTimeout`), execution falls back to buffered capture.
- Interactive: bidirectional stdio plus a control websocket carrying
  signal/resize JSON commands; a PTY is allocated via `internals/ptyutil`
  when `Terminal` is set.
- Executions register per task ID before the command starts; with one
  task per change, clients connect right after POST and poll for the
  task (see `client/.kb/client.md`).

## Retention (manager.go)

- `Ensure()` runs `sweepExpiredWorkspaces` at most once per hour
  (`sweepInterval`), removing workspaces whose dir mtime is older than
  `Retention`. Default 7 days (`DefaultRetention`); `DEVSERVER_RETENTION`
  overrides (Go duration, `0` = keep forever, invalid values are logged
  and ignored by the overlord).
- The mtime check also cleans orphaned directories left by a state wipe.

## Testing seams

- `FakeRunCommand`/`FakeCleanCommand` (export_test.go) mock command
  execution; `RegisterExecutionForTest` and `RunCleanupForTest` expose
  manager internals.
