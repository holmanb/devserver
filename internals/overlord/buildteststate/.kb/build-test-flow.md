# Preface

How `build-test` changes execute: task setup, build retry, websocket
streaming, and temp-directory lifecycle. Read before touching `handlers.go`
or `manager.go`.

IMPORTANT: Read the `.kb/agents.md` file.


# Concepts

## Tasks and setup

- `BuildTest` (request.go) creates a `build-test-build` task and a
  `build-test-run` task; run waits for build. TaskSet edges: `build`, `run`.
- Setup (`buildTestSetup`) is held in the in-memory state cache keyed by
  the build task ID, so it does not survive a daemon restart. `doBuild`
  logs and returns nil when it is missing; `doRun` reads its settings from
  the build task's cache entry and silently proceeds with zero values if
  absent.
- Change kind: `build-test`. Temp dir per change:
  `$DEVSERVER/build-test/<change-id>/`. The uploaded tarball is saved to
  `$DEVSERVER/build-test/source-*.tar.gz` and deleted after extraction.
- Cleanups: the build task clears the setup cache entry; the run task
  removes the change's temp dir.

## Build (`doBuild`)

- Extracts the tarball (`tarball.go` skips absolute and non-local entry
  names - path-traversal guard) and runs `snapcraft` in the temp dir.
- On non-zero exit, retries once after `snapcraft clean`
  (`maxBuildRetries = 1`). The clean timeout is min(30s, 10% of the build
  timeout) with a 5s floor; a clean failure does not abort the retry.
- api-data: `stdout`, `stderr`, `exit-code`; on retry also `retried`,
  `original-exit-code`, `original-stderr` (truncated to 1024 bytes).

## Run (`doRun`)

- Runs `spread` in the same temp dir, only if the build task succeeded
  (task dependency). api-data: `stdout`, `stderr`, `exit-code`.

## Websockets (manager.go)

- IDs: `build-stdout`, `build-stderr`, `build-stdio`, `build-control`,
  `run-stdout`, `run-stderr`, `run-stdio`, `run-control`.
- Non-interactive: stdout/stderr websockets; if no client connects within
  5s (`connectTimeout`), execution falls back to buffered capture.
- Interactive: bidirectional stdio plus a control websocket carrying
  signal/resize JSON commands; a PTY is allocated via `internals/ptyutil`
  when `Terminal` is set.
- Executions register per task ID before the command starts; clients must
  connect to the run task's websockets only after the build task finishes
  (see `client/.kb/client.md`).

## Testing seams

- `FakeRunCommand`/`FakeCleanCommand` (export_test.go) mock command
  execution; `RegisterExecutionForTest` and `RunCleanupForTest` expose
  manager internals.
