# Preface

Notes on running the Devserver daemon as a systemd user service, and on the
`systemd/install.sh` installer. Read this before touching `systemd/user/` or
the install script.

IMPORTANT: Read the `.kb/agents.md` file.


# Laws

## §1 - Restart exit codes

The daemon exits 10 (service failure), 11 (check failure), or 42 (wait for
socket activation) to ask systemd to restart it. Keep these in
`RestartForceExitStatus=`.


# Concepts

## Unit design (`systemd/user/devserver.service`)

- `Type=notify` works because the daemon calls `sd_notify("READY=1")` from the
  main process (`internals/daemon/daemon.go`, `Start`), so the default
  `NotifyAccess=main` suffices. Do not add `NotifyAccess=all`.
- `Environment=DEVSERVER=%h/...` is valid: systemd expands `%h` in
  `Environment=` (via `unit_env_printf`).
- Restart exit codes (§1): set in `internals/cli/cmd_run.go` (`run`). Listing
  them in `SuccessExitStatus=` would make `Restart=on-failure` treat them as
  success and refuse to restart — hence `RestartForceExitStatus=`.
- The unit has an `[Install]` section (`WantedBy=default.target`); without it
  `systemctl --user enable` fails.
- The unit sets `PATH` because the daemon runs `snapcraft` and `spread` by
  name, and a user service does not read `~/.profile`. The repo unit carries
  a default listing the usual user tool directories (`~/go/bin`,
  `~/.local/bin`, `~/bin`, `/snap/bin`) ahead of the system ones; the
  installer replaces it (see below). The value is double-quoted, as an
  unquoted `PATH` containing a space does not parse.

## Why there is no socket unit

The daemon does NOT support systemd socket activation: `Daemon.Init` builds
an empty listener map and never consumes `SD_LISTEN_FDS`; it always calls
`net.Listen` itself (for both the Unix socket and `--http`). A
`devserver.socket` unit would hold port 8000 while the daemon's own listen
fails. Socket activation would require wiring `sd_listen_fds` into
`getListener` (see `internals/daemon/daemon.go`).

## Install script (`systemd/install.sh`)

- POSIX sh, shellcheck-clean. Checks for `snapcraft` and `spread`, builds
  `./cmd/devserver` if needed, installs to `~/bin/devserver` (unit expects
  `%h/bin/devserver`), copies the unit to `~/.config/systemd/user/`, then
  `daemon-reload`, `enable`, and `restart`.
- The tool check fails before the build when either tool is missing, listing
  each one with its install command. It is skipped in staging mode, where
  the build host is not the machine the service will run on.
- The installer writes the `PATH` of its own shell into the unit, replacing
  the default `PATH` line. It bakes the whole `PATH`, not only the two tool
  directories: `snapcraft` and `spread` spawn children (`git`, `lxc`, `ssh`)
  that inherit the daemon's `PATH`. The value is a snapshot, so re-run the
  installer after moving or removing a tool.
- The service is restarted, not only started: `enable --now` leaves an
  already-running daemon on its old environment, so a re-run (the expected
  step after installing a missing tool) would otherwise change nothing.
- `--dest-dir <dir>` (or `DEST_DIR`) stages `bin/` + `.config/systemd/user/`
  under a directory for packaging, without touching systemd. The staged unit
  keeps the default `PATH` line.
- `HTTP_ADDR` (default `:8000`) is substituted into the unit's `ExecStart`.
- `DEVSERVER_BIN` installs a prebuilt binary instead of building.
- `systemctl --user` needs a user session bus; over plain ssh or in a
  container it fails, and the script dies with a hint.
