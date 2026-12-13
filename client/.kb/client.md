# Preface

The Go client for the daemon's HTTP API: request flow, output streaming, and
interactive mode. Read before changing `BuildTest` or websocket handling.

IMPORTANT: Read the `.kb/agents.md` file.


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

A task's websocket execution is registered only when the task starts
running, and `build-test-run` starts only after `build-test-build` finishes.
The client therefore polls the change until tasks appear, connects the
build websockets, polls until the build task is `Done` (or the change is
ready), and only then connects the run websockets. Changing this ordering
breaks streaming.

## Interactive mode

- `BuildTestInteractive` returns a `BuildTestProcess` offering `SendSignal`,
  `SendResize` (JSON commands on the `*-control` websocket), and `Wait`.
- Stdin is not forwarded to the build phase (snapcraft is non-interactive);
  an "end" command is sent instead. Stdin feeds the run phase only.
