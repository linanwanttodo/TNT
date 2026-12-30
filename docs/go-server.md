# TNT Go stack

Go implementation of the server (replaces the old JVM server for a lightweight
single-binary footprint). The desktop host has been removed; host-side
integration lives in a separate VS Code extension.

## Layout

- `internal/protocol` — AHP JSON-RPC 2.0 constants and error codes.
- `internal/hub` — WebSocket JSON-RPC router, session store (persisted to
  `sessions.json`), event log/reconnect, resource read/write/delete, action
  dispatch and the turn runner. Turns use an ACP agent (`BAREZEN_ACP_CMD`) or
  fall back to a simulated agent.
- `internal/acp` — ACP JSON-RPC client over agent stdio (`initialize`,
  `session/new`, `session/load`, `session/prompt`, `session/cancel`,
  `session/update`, permission requests, terminal helpers).
- `internal/automations` — automation CRUD store and cron scheduler.
- `internal/e2ee` — Noise XX (`Noise_XX_25519_ChaChaPoly_SHA256`) handshake and
  transport cipher.
- `internal/vcs` — workspace git status/diff and PR list from env JSON.
- `internal/bus` — optional horizontal-scale bus: Redis pub/sub (`go-redis/v9`)
  for cross-instance broadcasts plus presence and session-routing keys, with an
  in-memory implementation for tests. Enabled only when `BAREZEN_REDIS_ADDR` is
  set; otherwise the hub stays fully in-process.
- `cmd/server` — HTTP server (default `127.0.0.1:8787`):
  - `GET /health`, `WS /ws` (AHP)
  - `/api/auth/*`, `/api/me`, `/api/usage`
  - `/api/oauth/device/*` (OAuth2 device-code flow for CLI/desktop login)
  - `/api/admin/*` + `/admin` console
  - `/api/automations*`, `/api/vcs/*`, `/api/review/prs`
  - `/api/telemetry/*`, `/api/version`, `/api/e2ee/handshake`
  - `/link-pair/v0/*` (pairing REST)
  - landing site and `/app/` from `webapp/dist`
- `cmd/tool` — ops CLI: `backup` (consistent SQLite snapshot + data dir to a
  timestamped tar.gz), `restore <file>` (`-force` keeps the old dir as
  `<data>.pre-restore-*`), `export-users [out.csv]` and `stats`. Data dir comes
  from `-data` or `BAREZEN_DATA_DIR` (default `./data`).

## Run

```bash
go run ./cmd/server -addr 127.0.0.1:8787
# open http://127.0.0.1:8787

go run ./cmd/tool -data data backup -out backups
go run ./cmd/tool -data data restore backups/backup-YYYYMMDD-HHMMSS.tar.gz
go run ./cmd/tool -data data export-users users.csv
go run ./cmd/tool -data data stats

go test ./...
```

## Horizontal scale (Redis)

Unset `BAREZEN_REDIS_ADDR` keeps the original single-process behavior. Setting
it (for example `BAREZEN_REDIS_ADDR=127.0.0.1:6379` or a `redis://` URL) attaches
the hub to the Redis bus:

- hub broadcasts are published on `barezen:events` and replayed to local
  clients on peer instances (origin instance IDs prevent echo loops);
- user presence is stored in `barezen:presence:<email>:<instanceID>` keys with a
  TTL refreshed by a heartbeat and removed when the last local connection closes;
- session routing is stored in `barezen:route:session:<sessionID>` keys pointing
  to the instance that owns the session.

`docker-compose.yml` + `deploy/nginx.conf` bring up nginx, two server instances
and Redis for a local multi-instance setup:

```bash
docker compose up --build
# open http://127.0.0.1:8080
```

See `../docs/architecture.md` for the component/protocol overview and
`../docs/runbook.md` for build, deploy and environment variables.

## Protocol reference

See `../docs/protocol-ahp.md` and `../docs/protocol-dto.md` (extracted from the
decompiled AHP jar) and `../../桌面/air/notes/logic-protocol.md` for the wire
details from the decompiled mobile client.
