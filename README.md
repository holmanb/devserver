# Devserver

_Remotely build and test, over HTTP._

**Devserver** is a minimal daemon for remote build-and-test jobs. Upload a
source tree, and the daemon builds it with [snapcraft] and runs your [spread]
tests, streaming output back to the client in real time. When a build fails,
attach an interactive terminal and debug it in place.

Devserver is a stripped-down fork of Canonical's [Pebble] service manager. It
keeps the daemon core — the HTTP API, changes, and tasks — and drops the
service-management surface: no services, no plans or layers, no identities,
notices, checks, or log forwarding. Just `run`, `build`, `test`, `build-test`,
`changes`, and `tasks`.

## Commands

| Command      | Purpose                                            |
| ------------ | -------------------------------------------------- |
| `run`        | Start the daemon and its HTTP API                  |
| `build`      | Upload a source directory and build it with snapcraft |
| `test`       | Run spread tests, against uploaded source or a build |
| `build-test` | Chain a build and a test against it (sugar)        |
| `changes`    | List changes (each build/test run is a change)     |
| `tasks`      | Show the tasks within a change                     |

`build` and `test` default their source path to the current directory.

`build` options:

* `--stream` — stream build output live
* `--debug` — interactive mode: allocate a PTY on the server, forward stdin and
  signals (e.g. Ctrl-C), and handle terminal resizing, so you can debug a
  failing build as it happens
* `--timeout` — timeout for the build
* `--output <file>` — download the built snap after the build completes

`test` options:

* `--build <id>` — run tests in the workspace of a completed build (change
  ID) instead of uploading source
* `--stream`, `--debug`, `--timeout` — as above

`build-test` options:

* `--stream` — stream build and test output live
* `--debug` — interactive mode across both phases
* `--timeout` — overall timeout for the build and test run

## Quick start

On the build machine, start the server:

```bash
$ DEVSERVER=~/.local/share/devserver/default ./devserver run --http=:8000 -v --create-dirs
```

Then, from a machine with the source tree, run the client:

```bash
$ DEVSERVER_BASEURL=http://arc.local:8000 $HOME/git/devserver/devserver build-test $HOME/git/tako --stream
```

The client tars up the source directory and uploads it; the daemon then runs:

1. **Build** — `snapcraft` in the uploaded tree. If the build fails, it is
   retried once after `snapcraft clean`.
2. **Test** — spread tests in the build's workspace. Skipped if the build failed.

The client reports the exit code of each step. The steps can also be run
separately: `devserver build` produces a snap (fetch it with `--output`), and
`devserver test --build <id>` re-runs the tests against a completed build
without rebuilding.

## Running as a systemd user service

To run the daemon under your user session, listening on port 8000:

```bash
$ systemd/install.sh
```

The script builds the binary, installs it to `~/bin/devserver`, installs the
user unit to `~/.config/systemd/user/devserver.service`, and enables and starts
the service. The daemon's state is kept in `~/.local/share/devserver/default`.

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
| `DEVSERVER_RETENTION` | daemon | How long completed builds are kept (Go duration; default `168h`; `0` = forever) |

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
