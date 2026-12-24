# HTTP Wire Protocol: `tnt remote` <-> `tnt serve`

This document describes the HTTP protocol used for communication between the
`tnt remote` client and the `tnt serve` server.

## Overview

One `tnt serve` process hosts one session. It listens on
`127.0.0.1:8000` by default (`--port`, `--host`) and serves:

- `GET /state` - full session snapshot for polling or reconnect resync
- `GET /events` - live engine events as server-sent events (SSE)
- `POST /message` - queue a user message
- `POST /permission` - approve or reject a pending tool permission
- `POST /pause` - pause the active run
- `GET /diff` - git diff against the main branch
- `POST /exit` - shut the server down

The client refreshes from `GET /state` on connect and after every reconnect,
and uses `/events` while the stream is open. All request and response bodies
are JSON.

## Endpoints

### `GET /state`

Returns the current session snapshot. This is the source of truth after a
disconnect: history, processing status, queue length and any pending tool
permission are all here.

**Response:**

```json
{
  "session": {
    "sessionId": "string",
    "history": [],
    "workspaceDirectory": "string"
  },
  "isProcessing": false,
  "messageQueueLength": 0,
  "pendingPermission": {
    "toolName": "string",
    "toolArgs": {},
    "requestId": "string",
    "timestamp": 0,
    "toolCallPreview": []
  }
}
```

`pendingPermission` is `null` when no tool is waiting for approval.

### `GET /events`

Streams the engine event contract as server-sent events. Each message carries
an `event:` line with the event type and a `data:` line with the JSON payload.
The payload includes `sessionId`, `turnId`, a monotonic `seq`, and a timestamp.

Event types come from `core/protocol/agentEvents.ts` (for example
`turn.started`, `content.delta`, `reasoning.delta`, `tool.started`,
`tool.updated`, `tool.finished`, `permission.requested`).

- The server sends `: keep-alive` comments every 15 seconds.
- The stream has no replay buffer and ignores `Last-Event-ID`. Reconnect, then
  read `GET /state` to resynchronize.
- A token configured on the server may travel as `?token=` for this route,
  because browser `EventSource` cannot set request headers.

### `POST /message`

Queues a user message. Messages are processed one at a time.

**Request Body:**

```json
{
  "message": "string"
}
```

**Response:**

```json
{
  "queued": true,
  "position": 1
}
```

An empty or missing `message` is rejected with `400`. Interrupting a run is
`POST /pause`, not an empty message. There is no `/exit` special case in the
message text; use `POST /exit`.

### `POST /pause`

Pauses the run in flight and stops background subagents.

**Response:**

```json
{
  "success": true,
  "message": "Agent run paused"
}
```

When nothing is running it answers:

```json
{
  "success": false,
  "message": "No active processing to pause"
}
```

### `POST /permission`

Approves or rejects the pending tool permission.

**Request Body:**

```json
{
  "requestId": "string",
  "approved": true
}
```

**Responses:**

- `200` `{ "success": true, "approved": true }`
- `400` `{ "error": "No pending permission request" }` when nothing is pending
- `400` `{ "error": "Invalid request ID" }` when the id does not match

### `GET /diff`

Returns the git diff between the current branch and the main branch.

**Response (Success):**

```json
{
  "diff": "string"
}
```

**Response (Error):**

- `404`: Not in a git repository
- `500`: Git command failed

### `POST /exit`

Gracefully shuts down the server.

**Response:**

```json
{
  "message": "Server shutting down",
  "success": true
}
```

## Protocol Flow

1. **Client starts**: fetches `GET /state`, then opens `GET /events`
2. **User sends message**: client posts to `POST /message`
3. **Server queues message**: returns queue position
4. **Server processes**: emits events on `/events` and updates `/state`
5. **Client refreshes**: refetches `/state` on events and reconnects
6. **Permission**: server exposes `pendingPermission` on `/state`; client
   answers with `POST /permission`
7. **Interruption**: client posts `POST /pause`
8. **Exit**: client posts `POST /exit`

## Implementation Files

- **Server**: `src/commands/serve.ts` (routes and turn processing)
- **Serve helpers**: `src/commands/serve.helpers.ts` (token gate, SSE route,
  diff route, pause)
- **Client helpers**: `src/ui/hooks/useChat.remote.helpers.ts`
- **Event bus**: `core/protocol/eventBus.ts`
- **Mock server for tests**: `test-utils/mockRemoteServer.ts`

## Features

### Message Queueing

- Messages are queued and processed one at a time
- Queue position is returned on message submission
- Interruption goes through `POST /pause`

### SSE and State Snapshots

- `GET /events` pushes engine events while connected
- `GET /state` is the authoritative snapshot for polling and reconnect
- Events are not replayed; a reconnect resynchronizes from `/state`

### Auto-shutdown

- The server exits after `--timeout` seconds of inactivity (default: 300)
- `--timeout 0` disables the idle shutdown
- The startup banner prints the session id for later resume

### Error Handling

- HTTP status codes for error conditions
- JSON error bodies

## Security Considerations

- The server binds `127.0.0.1` by default (localhost only). `--host <addr>`
  selects the interface. A bind beyond loopback requires a token
  (`--token <value>` or `TNT_SERVE_TOKEN`): the run is refused instead of
  starting quietly anonymous, because an exposed port that can post prompts,
  answer permission requests and pause a run must not be anonymous
- When a token is configured, every route demands it ahead of every handler:
  `Authorization: Bearer <token>`, the `tnt_serve_token` cookie, or `?token=`
  (the query form exists because EventSource cannot set request headers). An
  unauthenticated request answers 401 on every interface
- A browser page in the same machine can still reach a loopback port, so every
  request passes a browser-origin guard before any handler runs: a Host header
  naming anything but the loopback host on the served port is rejected (DNS
  rebinding), and a request whose Origin header is not a loopback origin is
  rejected (cross-site writes). Command-line clients send neither header and
  are unaffected
- The server does not terminate TLS; use an SSH local forward or an HTTPS
  reverse proxy when the link is not trusted
- Tool execution has the same file system access as the user running `serve`
