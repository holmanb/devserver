# Devserver

_Remotely build and test, over HTTP._

**Devserver** is a minimal daemon for remote build-and-test jobs. Upload a
source tree, and the daemon builds it with [snapcraft] and runs your [spread]
tests, streaming output back to the client in real time. When a build fails,
attach an interactive terminal and debug it in place.

Devserver is a stripped-down fork of Canonical's [Pebble] service manager. It
keeps the daemon core — the HTTP API, changes, and tasks — and drops the
service-management surface: no services, no plans or layers, no identities,
notices, checks, or log forwarding. Just `run`, `snapcraft`, `spread`,
`changes`, and `tasks`.

## Commands

| Command      | Purpose                                            |
| ------------ | -------------------------------------------------- |
| `run`        | Start the daemon and its HTTP API                  |
| `snapcraft`  | Upload a source directory and build it with snapcraft |
| `spread`     | Run spread tests, against uploaded source or a snapcraft run |
| `changes`    | List changes (each snapcraft/spread run is a change) |
| `tasks`      | Show the tasks within a change                     |

`snapcraft` and `spread` default their source path to the current
directory.

`snapcraft` options:

* `--debug` — interactive mode: allocate a PTY on the server, forward stdin and
  signals (e.g. Ctrl-C), and handle terminal resizing, so you can debug a
  failing build as it happens
* `--timeout` — timeout for the snapcraft run
* `--output <file>` — download the built snap after the run completes

Output always streams live from the server.

`spread` options:

* `--snapcraft` — build the source with snapcraft first, then run the tests in
  the fresh run's workspace; if the build fails, the tests are skipped
* `--snapcraft-id <id>` — run tests in the workspace of an existing completed
  snapcraft run (change ID) instead of uploading source
* `--debug`, `--timeout` — as above (`--timeout` applies to each phase when
  building)

## Quick start

On the build machine, start the server:

```bash
$ DEVSERVER=~/.local/share/devserver/default ./devserver run --http=:8000 -v --create-dirs
```

Then, from a machine with the source tree, run the client:

```bash
$ DEVSERVER_BASEURL=http://arc.local:8000 $HOME/git/devserver/devserver spread --snapcraft $HOME/git/tako
```

The client tars up the source directory and uploads it; the daemon then runs:

1. **Snapcraft** — `snapcraft` in the uploaded tree. If the build fails, it is
   retried once after `snapcraft clean`.
2. **Spread** — spread tests in the run's workspace. Skipped if the build
   failed.

The client reports the exit code of each step. The steps can also be run
separately: `devserver snapcraft` produces a snap (fetch it with `--output`),
and `devserver spread --snapcraft-id <id>` re-runs the tests against a
completed snapcraft run without rebuilding.

## Running as a systemd user service

To run the daemon under your user session, listening on port 8000:

```bash
$ systemd/install.sh
```

The script builds the binary, installs it to `~/bin/devserver`, installs the
user unit to `~/.config/systemd/user/devserver.service`, and enables and starts
the service. The daemon's state is kept in `~/.local/share/devserver/default`.
The daemon runs `snapcraft` and `spread`, so both must be installed and on
the `PATH` of the shell that runs the script; it fails with install
instructions if either is missing. The script writes that `PATH` into the
unit, because a user service does not read `~/.profile` and so would not see
directories added there, such as `~/go/bin` (where `go install` puts
`spread`). Re-run the script after moving or removing either tool.
Useful commands:

```bash
$ systemctl --user status devserver
$ journalctl --user -u devserver        # daemon logs
$ systemctl --user edit devserver      # override DEVSERVER or the port
```

To change the port, re-run the script with `HTTP_ADDR` set (for example
`HTTP_ADDR=127.0.0.1:9000 systemd/install.sh`), or add a drop-in with
`Environment=DEVSERVER_HTTP=...` and a matching `ExecStart=`.

## Configuration

| Variable            | Used by | Meaning                                                   |
| ------------------- | ------- | --------------------------------------------------------- |
| `DEVSERVER`         | daemon  | Data directory (state is kept here)                       |
| `DEVSERVER_HTTP`    | daemon  | Address for the HTTP API, e.g. `:8000` (same as `--http`) |
| `DEVSERVER_BASEURL` | client  | Base URL of the remote daemon                             |

## Hacking and development

See [HACKING.md](HACKING.md) for how to run and hack on the codebase. In short,
use `go run ./cmd/devserver`.

## Contributing

We welcome quality external contributions. We have good unit tests for much of
the code, and a thorough code review process. For anything beyond a trivial fix,
please open an issue to discuss it before submitting a pull request.

## License

Devserver is licensed under the [GPLv3](COPYING). It is based on
[Pebble](https://github.com/canonical/pebble), Copyright (c) Canonical Ltd.

[snapcraft]: https://snapcraft.io
[spread]: https://github.com/snapcore/spread
[pebble]: https://github.com/canonical/pebble
