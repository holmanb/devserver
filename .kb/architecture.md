# Preface

Big-picture map of Devserver: package layering, the end-to-end
snapcraft/spread flow, state handling, and version/test mechanics. Read
this before diving into any subsystem.

IMPORTANT: Read the `.kb/agents.md` file.


# Concepts

## Layering

- `cmd/devserver` - thin `main`; calls `internals/cli.Run`.
- `internals/cli` - flag parser and subcommands; `cmd_run.go` starts the daemon.
- `client` - importable Go client for the daemon's HTTP API.
- `internals/daemon` - HTTP API server, routing, restart handling.
- `internals/overlord` - state engine: ensure loop, changes, tasks.
- `internals/overlord/buildteststate` - build/test managers and task handlers.
- `internals/overlord/state` - persistent state (changes/tasks) in
  `$DEVSERVER/.devserver.state`.

## Snapcraft/spread pipeline

Snapcraft and spread are separate primitives whose data flow composes:
a snapcraft run's output (its workspace) is a spread run's input.

1. The client tars the source directory and POSTs multipart to
   `/v1/snapcraft` (parts: `request` JSON metadata, `source` tarball), or to
   `/v1/spread` for a standalone spread run.
2. The daemon saves the tarball under `$DEVSERVER/build-test/` and creates
   a change of kind `snapcraft` (or `spread`) with a single task of the same
   kind. One task per change.
3. The snapcraft task extracts the tarball into
   `$DEVSERVER/build-test/<change-id>/` and runs `snapcraft` there,
   retrying once after `snapcraft clean` on failure. The snap artifact
   stays in the workspace (api-data: `snap-path`, `snap-size`) until the
   retention sweep removes it.
4. A spread run either uploads its own source (multipart) or references a
   completed snapcraft run (`POST /v1/spread {"build": "<id>"}`, 409 if
   the run is not done) and runs `spread` in its workspace.
5. Results (`stdout`, `stderr`, `exit-code`) land in the task's
   `api-data`; the client reads them back via the changes/tasks endpoints.
6. `spread --snapcraft` is CLI sugar: it chains snapcraft -> wait ->
   spread-against-the-run client-side. There is no `/v1/build-test`
   endpoint and no `build-test` command.

Details: `internals/overlord/buildteststate/.kb/build-test-flow.md` and
`client/.kb/client.md`.

## Pebble heritage

Devserver is a stripped-down fork of Canonical's Pebble. Kept: the daemon
core (HTTP API, changes, tasks, state, restart). Dropped: services, plans,
layers, identities, notices, checks, log forwarding. Consequences: all API
endpoints are open access, `internals/servicelog` is only imported by tests,
and some comments and error strings still reference dropped concepts.

## State

- State file: `$DEVSERVER/.devserver.state` (JSON).
- `DEVSERVER_PERSIST=never` disables persistence (used by tests).
- The overlord requires the data dir to be absolute, existing, and
  writable; `run --create-dirs` creates it (mode 0o700).

## Version and tests

- `go generate ./cmd` runs `cmd/mkversion.sh`, which derives a version from
  `git describe` and writes `cmd/version_generated.go` plus `cmd/VERSION`.
  Snap builds require this step first (see `snap/snapcraft.yaml`).
- Unit tests use `gopkg.in/check.v1` suites on top of `testutil.BaseTest`
  (`go test -race ./... -check.vv`).
- Integration tests live in `tests/` behind the `integration` build tag;
  `TestMain` builds `../devserver` from `./cmd/devserver` unless
  `-devserverbin` is given.
