# Preface

The project was renamed from buildtest to devserver (2026-12-13). This file
separates project identity from domain vocabulary so agents do not "fix"
domain names as stale rename leftovers.

IMPORTANT: Read the `.kb/agents.md` file.


# Laws

## §1 - Domain names stay

The `build-test` command, the `/v1/build-test` endpoint, the
`build-test-build`/`build-test-run` task kinds, the `buildteststate`
package, `BuildTest*` identifiers, and the `buildtest.go`,
`cmd_buildtest.go`, `api_buildtest.go` file names are domain vocabulary,
not stale references. Do not rename them to match the project name.

## §2 - Project identity is devserver

Binary name, module path (`github.com/holmanb/devserver`), `DEVSERVER*`
environment variables, data paths, and `DisplayName` are project identity.


# Concepts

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
