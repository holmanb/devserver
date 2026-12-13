# Preface

CLI mechanics: command registration, personality templating, environment
variables, exit codes, daemon startup, and the test harness. Read before
adding commands or touching `cli.go`.

IMPORTANT: Read the `.kb/agents.md` file.


# Laws

## §1 - Reaper before children

The child-process reaper (`internals/reaper`) must be started before the
daemon spawns any child processes. `runDaemon` starts it first and stops it
last.


# Concepts

## Commands

- Each subcommand lives in `cmd_<name>.go` and registers itself in `init()`
  via `AddCommand(&CmdInfo{...})`; `Run` assembles the parser.
- `CmdInfo`: `Name`, `Summary`, `Description`, `ArgsHelp`, `New`, and
  `PassAfterNonOption`.
- Personality (`cmd/personality.go`): `ProgramName`, `DisplayName`,
  `DefaultDir` (`/var/lib/devserver/default`), `StateFile`
  (`.devserver.state`). Help strings are templates (`{{.ProgramName}}`,
  `{{.DisplayName}}`, `{{.DefaultDir}}`) expanded by `applyPersonality`.

## Environment variables

| Variable | Used by | Meaning |
| -------- | ------- | ------- |
| `DEVSERVER` | daemon, client | Data directory |
| `DEVSERVER_HTTP` | run | HTTP listen address (same as `--http`) |
| `DEVSERVER_SOCKET` | client | Unix socket path |
| `DEVSERVER_BASEURL` | client | Daemon base URL |
| `DEVSERVER_VERBOSE` | run | Log to stdout (same as `-v`) |
| `DEVSERVER_PERSIST` | run | `never` disables state persistence |
| `DEVSERVER_COPY_ONCE` | run | Seed an empty data dir from this path |
| `DEVSERVER_DEBUG` | logger | `1` enables debug logging |
| `DEVSERVER_REBOOT_DELAY` | daemon | Tests only |
| `DEVSERVER_RETENTION` | daemon | Workspace retention (Go duration; default 7d; `0` = keep forever) |

## Exit codes

- 42 wait-for-socket, 10 service failure, 11 check failure (`cmd_run.go`);
  systemd must restart on these (`RestartForceExitStatus`, see
  `systemd/.kb/systemd-user-service.md`).
- Exiting is done by `panic(&exitStatus{code})`, recovered in
  `Run`/`DevserverMain`.

## Daemon startup (`runDaemon`)

- Per §1, the reaper is started before the daemon and stopped after it;
  snapcraft/spread children rely on it (they are re-parented to the daemon
  via the subreaper flag and reaped by `reapChildren`).
- `--create-dirs` creates the data dir (0o700); `maybeCopyBuildTestDir`
  seeds it from `DEVSERVER_COPY_ONCE` only when the dir is missing or empty.
- A failed `sanityCheck` puts the daemon in degraded mode (non-GET requests
  error), retried every 5 minutes.
- The software watchdog engages when `WATCHDOG_USEC` is set (systemd).

## Test harness

- `BaseDevserverSuite` redirects `cli.Stdin/Stdout/Stderr`, points
  `DEVSERVER` at a temp dir, and fakes TTY detection.
- `fakeArgs("devserver", ...)` swaps `os.Args`; tests invoke
  `cli.DevserverMain()` (export_test.go) and assert on captured output.
- `ParserForTest` parses arguments without executing commands.
