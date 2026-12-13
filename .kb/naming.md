# Preface

The project was renamed from buildtest to devserver (2026-12-13), and the
build-test composite was split into build/test pipeline primitives
(2026-12-13). This file separates project identity from domain vocabulary
so agents do not "fix" domain names as stale rename leftovers.

IMPORTANT: Read the `.kb/agents.md` file.


# Laws

## §1 - Domain names stay

The `build-test` command, the `buildteststate` package, `BuildTest*`
identifiers, and the `buildtest.go`, `cmd_buildtest.go`,
`api_buildtest.go` file names are domain vocabulary, not stale references.
Do not rename them to match the project name.

## §2 - Project identity is devserver

Binary name, module path (`github.com/holmanb/devserver`), `DEVSERVER*`
environment variables, data paths, and `DisplayName` are project identity.


# Concepts

## Pipeline vocabulary (2026-12-13 split)

- Task kinds are `build` and `test` (one task per change); change kinds
  are `build` and `test`. The old `build-test-build`/`build-test-run`
  kinds are gone.
- Websocket IDs are `stdout`, `stderr`, `stdio`, `control` — scoped by
  task in the URL, so no phase prefix.
- `build-test` is CLI sugar: it chains POST /v1/builds, wait, then
  POST /v1/tests {"build": "<id>"} client-side. There is no
  /v1/build-test endpoint.

## Rename map (2026-12-13, clean break)

- Module path: `github.com/holmanb/buildtest` -> `github.com/holmanb/devserver`.
- Env vars: `BUILDTEST*` -> `DEVSERVER*` (no fallbacks to the old names).
- Paths: `/var/lib/devserver/default`, `~/bin/devserver`,
  `~/.local/share/devserver/default`, `.devserver.state`,
  `.devserver.socket`.
- Files/dirs: `cmd/devserver/`, `devserver.service`, `devserver-wrapper`.
- Identifiers: `DevserverMain`, `DevserverSuite`, `BaseDevserverSuite`,
  `devserverDaemon`, `devserverBin`, logger appID, help-string variables.
- Outside the repo: GitHub repo name, snap name (snap names are immutable -
  a new `devserver` snap must be registered), and the
  `DEVSERVER_DEV_MAILING_LIST` CI secret.
