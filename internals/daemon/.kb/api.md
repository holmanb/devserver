# Preface

The daemon's HTTP API surface, transports, request-handling quirks, and
restart handling. Read before adding endpoints or touching routing.

IMPORTANT: Read the `.kb/agents.md` file.


# Laws

## §1 - Open access

All endpoints use `OpenAccess`; identity management was dropped in the
Pebble fork. Do not add access checks without reintroducing an identity
model.


# Concepts

## Endpoints (`api.go`)

| Path | Verbs | Notes |
| ---- | ----- | ----- |
| `/v1/system-info` | GET | boot-id, version, http-address |
| `/v1/health` | GET | healthy whenever serving; `level`/`names` query params are sent by the client but ignored |
| `/v1/changes` | GET | list/filter changes |
| `/v1/changes/{id}` | GET, POST | POST action: `abort` |
| `/v1/changes/{id}/wait` | GET | long-poll, `timeout` query |
| `/v1/tasks/{task-id}/websocket/{websocket-id}` | GET | streaming/interactive IO |
| `/v1/snapcraft` | POST | multipart upload, async response; change kind `snapcraft` |
| `/v1/snapcraft/{id}/snap` | GET | serves the run's snap artifact (404 if swept) |
| `/v1/spread` | POST | multipart (source) or JSON `{"build": "<id>"}`; async response; change kind `spread`; 409 if the referenced snapcraft run is not done |

## Transports

- Unix socket (default `$DEVSERVER/.devserver.socket`), wrapped by
  `ucrednetListener`; peer pid/uid/socket are encoded into `RemoteAddr`
  (`ucrednet.go`).
- Optional plain HTTP listener via `--http`/`DEVSERVER_HTTP`, in addition
  to the socket. The daemon itself never serves TLS; HTTPS exists only as
  a client transport type.
- `RequestTransportType` is attached in `ConnContext`; unix socket and
  HTTPS are "concealed" transports.

## Request-handling quirks

- `exitOnPanic` deliberately crashes the process on handler panics (opting
  out of net/http recovery) so systemd restarts into a clean state.
- `logit` skips logging `GET /v1/changes/{id}`, `/v1/system-info`, and
  `/v1/health` (client polling noise).
- Degraded mode (`SetDegradedMode`) fails all non-GET requests.

## Restart handling

- `HandleRestart` maps restart types to exit codes 42 (wait for socket),
  10 (service failure), 11 (check failure); see `internals/cli/.kb/cli.md`
  and `systemd/.kb/systemd-user-service.md`.
- No socket activation: `Init` always calls `net.Listen` itself and never
  consumes `SD_LISTEN_FDS`; a `devserver.socket` unit would hold the port.
