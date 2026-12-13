# Preface

Notes on running the Devserver daemon as a systemd user service, and on the
`systemd/install.sh` installer. Read this before touching `systemd/user/` or
the install script.

IMPORTANT: Read the `.kb/agents.md` file.


# Laws

## §1 - Restart exit codes

The daemon exits 10 (service failure), 11 (check failure), or 42 (wait for
socket activation) to ask systemd to restart it. Keep these in
`RestartForceExitStatus=` and never in `SuccessExitStatus=`.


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

## Why there is no socket unit

The daemon does NOT support systemd socket activation: `Daemon.Init` builds
an empty listener map and never consumes `SD_LISTEN_FDS`; it always calls
`net.Listen` itself (for both the Unix socket and `--http`). A
`devserver.socket` unit would hold port 8000 while the daemon's own listen
fails. Socket activation would require wiring `sd_listen_fds` into
`getListener` (see `internals/daemon/daemon.go`).

## Install script (`systemd/install.sh`)

- POSIX sh, shellcheck-clean. Builds `./cmd/devserver` if needed, installs to
  `~/bin/devserver` (unit expects `%h/bin/devserver`), copies the unit to
  `~/.config/systemd/user/`, then `daemon-reload` + `enable --now`.
- `--dest-dir <dir>` (or `DEST_DIR`) stages `bin/` + `.config/systemd/user/`
  under a directory for packaging, without touching systemd.
- `HTTP_ADDR` (default `:8000`) is substituted into the unit's `ExecStart`.
- `DEVSERVER_BIN` installs a prebuilt binary instead of building.
- `systemctl --user` needs a user session bus; over plain ssh or in a
  container it fails, and the script dies with a hint.
