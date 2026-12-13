# Preface

The Go client for the daemon's HTTP API: request flow, output streaming,
and interactive mode. Read before changing `Build`, `Test`, or websocket
handling.

IMPORTANT: Read the `.kb/agents.md` file.


# Concepts

## Surface

- `New(&Config{...})`; empty `BaseURL` means unix-socket transport
  (`Socket` path), otherwise HTTP(S) to `BaseURL`.
- Methods: `Snapcraft`, `SnapcraftWithChangeID`, `SnapcraftInteractive`,
  `Spread`, `SpreadInteractive`, `DownloadSnap`, `Changes`, `Change`,
  `WaitChange`, `Abort`, `Health`, `SysInfo`. There is no chained
  convenience method; composition is a client-side pattern (the CLI
  chains the calls).

## Build and test requests

- `createSourceTarball` tars `SourcePath` client-side; the POST to
  `/v1/snapcraft` (or `/v1/spread` with source) is multipart with a
  `request` JSON part and a `source` tarball part. The daemon rejects
  multipart boundaries shorter than 32 chars (RFC 2046).
- `Spread` with `SnapcraftID` sends JSON `{"build": "<id>"}` instead — no
  upload. Exactly one of `SourcePath`/`SnapcraftID` must be set.
- The CLI's `spread --snapcraft` chains `SnapcraftWithChangeID` then
  `Spread` with the fresh run's ID; `spread --snapcraft-id <id>`
  references an existing run. The snapcraft run's output is the spread
  run's input.
- With `Stdout`/`Stderr` writers set, output streams live over task
  websockets; otherwise results are read from task `api-data` after
  `WaitChange`. The wait timeout is the request timeout plus a 30s buffer.
- `DownloadSnap` GETs `/v1/snapcraft/{id}/snap` (RawRequest) and copies the
  body to the writer.

## Streaming

A task's websocket execution is registered only when the task starts
running, but with one task per change the client simply polls the change
until the task appears, then connects the `stdout`/`stderr` websockets
immediately. No phase choreography (the old build-then-run ordering
constraint is gone).

## Interactive mode

- `BuildInteractive`/`TestInteractive` return a `JobProcess` offering
  `SendSignal`, `SendResize` (JSON commands on the `control` websocket),
  and `Wait`.
- Each phase is its own session: stdin feeds the stdio websocket of the
  active task. The CLI's `spread --snapcraft --debug` sequences two
  sessions (snapcraft, then spread against the run).
