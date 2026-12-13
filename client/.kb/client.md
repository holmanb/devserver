# Preface

The Go client for the daemon's HTTP API: request flow, output streaming, and
interactive mode. Read before changing `BuildTest` or websocket handling.

IMPORTANT: Read the `.kb/agents.md` file.


# Laws

## §1 - Websocket lifetime

A task's websockets are registered when the task starts running and
unregistered when it finishes. Clients must poll the change until the task
has started before connecting.


# Concepts

## Surface

- `New(&Config{...})`; empty `BaseURL` means unix-socket transport
  (`Socket` path), otherwise HTTP(S) to `BaseURL`.
- Methods: `BuildTest`, `BuildTestInteractive`, `Changes`, `Change`,
  `WaitChange`, `Abort`, `Health`, `SysInfo`.

## BuildTest request

- `createSourceTarball` tars `SourcePath` client-side; the POST to
  `/v1/build-test` is multipart with a `request` JSON part and a `source`
  tarball part. The daemon rejects multipart boundaries shorter than 32
  chars (RFC 2046).
- With `Stdout`/`Stderr` writers set, output streams live over task
  websockets; otherwise results are read from task `api-data` after
  `WaitChange`. The wait timeout is the request timeout plus a 30s buffer.

## Streaming ordering constraint

Per §1, executions register at task start. Since the test task starts only
after the build task finishes, the client connects the build websockets
first, polls until the build task is `Done` (or the change is ready), and
only then connects the test websockets.

## Interactive mode

- `BuildTestInteractive` returns a `BuildTestProcess` offering `SendSignal`,
  `SendResize` (JSON commands on the `*-control` websocket), and `Wait`.
- Stdin is not forwarded to the build phase (snapcraft is non-interactive);
  an "end" command is sent instead. Stdin feeds the run phase only.
