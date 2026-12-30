#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
GO_DIR="$ROOT_DIR"
TMP_DIR="$(mktemp -d "${TMPDIR:-/tmp}/tnt-smoke.XXXXXX")"
DATA_DIR="$TMP_DIR/data"
BIN="$TMP_DIR/tnt-server"
SERVER_LOG="$TMP_DIR/server.log"
SERVER_PID=""

stop_server() {
  if [[ -n "$SERVER_PID" ]] && kill -0 "$SERVER_PID" 2>/dev/null; then
    kill "$SERVER_PID" 2>/dev/null || true
    for _ in $(seq 1 30); do
      kill -0 "$SERVER_PID" 2>/dev/null || break
      sleep 0.1
    done
    if kill -0 "$SERVER_PID" 2>/dev/null; then
      kill -9 "$SERVER_PID" 2>/dev/null || true
    fi
    wait "$SERVER_PID" 2>/dev/null || true
  fi
  SERVER_PID=""
}

cleanup() {
  local rc=$?
  stop_server
  rm -rf "$TMP_DIR"
  exit "$rc"
}
trap cleanup EXIT

PORT="$(python3 - <<'PY'
import socket
s = socket.socket()
s.bind(("127.0.0.1", 0))
print(s.getsockname()[1])
s.close()
PY
)"
ADMIN_TOKEN="smoke-admin-$(python3 -c 'import secrets; print(secrets.token_hex(12))')"

if ! (cd "$GO_DIR" && go build -o "$BIN" ./cmd/tnt-server); then
  echo "SMOKE FAILED: go build ./cmd/tnt-server failed" >&2
  exit 1
fi

(
  cd "$ROOT_DIR"
  env -u BAREZEN_ACP_CMD -u BAREZEN_TLS_CERT -u BAREZEN_TLS_KEY \
    BAREZEN_DATA_DIR="$DATA_DIR" \
    BAREZEN_ADMIN_TOKEN="$ADMIN_TOKEN" \
    "$BIN" -addr "127.0.0.1:$PORT"
) >"$SERVER_LOG" 2>&1 &
SERVER_PID=$!

if ! SMOKE_PORT="$PORT" python3 - <<'PY'
import json
import os
import sys
import time
import urllib.request

port = os.environ["SMOKE_PORT"]
opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
deadline = time.time() + 30
last_err = ""
while time.time() < deadline:
    try:
        with opener.open(f"http://127.0.0.1:{port}/health", timeout=2) as resp:
            body = json.load(resp)
            if resp.status == 200 and body.get("ok"):
                sys.exit(0)
    except Exception as exc:
        last_err = str(exc)
    time.sleep(0.15)
print(f"server did not become healthy: {last_err}", file=sys.stderr)
sys.exit(1)
PY
then
  echo "SMOKE FAILED: server failed to start" >&2
  cat "$SERVER_LOG" >&2
  exit 1
fi

set +e
SMOKE_PORT="$PORT" SMOKE_ADMIN_TOKEN="$ADMIN_TOKEN" python3 - <<'PY'
import base64
import hashlib
import json
import os
import socket
import struct
import sys
import time
import urllib.error
import urllib.request
import uuid

PORT = int(os.environ["SMOKE_PORT"])
ADMIN_TOKEN = os.environ["SMOKE_ADMIN_TOKEN"]
BASE = f"http://127.0.0.1:{PORT}"
OPENER = urllib.request.build_opener(urllib.request.ProxyHandler({}))
results = []
state = {}


def record(name, ok, detail=""):
    results.append((name, ok))
    label = "PASS" if ok else "FAIL"
    print(f"[{label}] {name}" + (f": {detail}" if detail else ""), flush=True)


def step(name, fn):
    try:
        detail = fn()
    except Exception as exc:
        record(name, False, f"{type(exc).__name__}: {exc}")
        return False
    record(name, True, detail or "")
    return True


def api(method, path, body=None, token=None):
    headers = {"Accept": "application/json"}
    data = None
    if body is not None:
        data = json.dumps(body).encode("utf-8")
        headers["Content-Type"] = "application/json"
    if token:
        headers["Authorization"] = f"Bearer {token}"
    req = urllib.request.Request(BASE + path, data=data, headers=headers, method=method)
    try:
        with OPENER.open(req, timeout=15) as resp:
            raw = resp.read()
            status = resp.status
    except urllib.error.HTTPError as exc:
        raw = exc.read()
        raise RuntimeError(f"{method} {path} -> HTTP {exc.code}: {raw[:240]!r}") from None
    text = raw.decode("utf-8", "replace")
    try:
        parsed = json.loads(text)
    except json.JSONDecodeError:
        raise RuntimeError(f"{method} {path} returned non-JSON: {text[:240]!r}") from None
    if status != 200:
        raise RuntimeError(f"{method} {path} -> HTTP {status}")
    return parsed


class RawWebSocket:
    def __init__(self, host, port, path, timeout=20):
        self.sock = socket.create_connection((host, port), timeout=10)
        self.sock.settimeout(timeout)
        self.buf = b""
        key = base64.b64encode(os.urandom(16)).decode("ascii")
        request = (
            f"GET {path} HTTP/1.1\r\n"
            f"Host: {host}:{port}\r\n"
            "Upgrade: websocket\r\n"
            "Connection: Upgrade\r\n"
            f"Sec-WebSocket-Key: {key}\r\n"
            "Sec-WebSocket-Version: 13\r\n"
            "\r\n"
        )
        self.sock.sendall(request.encode("ascii"))
        while b"\r\n\r\n" not in self.buf:
            chunk = self.sock.recv(4096)
            if not chunk:
                raise ConnectionError("connection closed during WebSocket handshake")
            self.buf += chunk
        head, self.buf = self.buf.split(b"\r\n\r\n", 1)
        lines = head.decode("latin-1").split("\r\n")
        if len(lines[0].split()) < 2 or lines[0].split()[1] != "101":
            raise RuntimeError(f"WebSocket upgrade rejected: {lines[0]}")
        headers = {}
        for line in lines[1:]:
            if ":" in line:
                k, v = line.split(":", 1)
                headers[k.strip().lower()] = v.strip()
        expected = base64.b64encode(
            hashlib.sha1((key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11").encode("ascii")).digest()
        ).decode("ascii")
        if headers.get("sec-websocket-accept") != expected:
            raise RuntimeError("WebSocket Sec-WebSocket-Accept mismatch")

    def _read_exact(self, n):
        while len(self.buf) < n:
            chunk = self.sock.recv(max(4096, n - len(self.buf)))
            if not chunk:
                raise ConnectionError("WebSocket closed")
            self.buf += chunk
        out, self.buf = self.buf[:n], self.buf[n:]
        return out

    def _read_frame(self):
        b1, b2 = self._read_exact(2)
        fin = bool(b1 & 0x80)
        opcode = b1 & 0x0F
        masked = bool(b2 & 0x80)
        length = b2 & 0x7F
        if length == 126:
            length = struct.unpack("!H", self._read_exact(2))[0]
        elif length == 127:
            length = struct.unpack("!Q", self._read_exact(8))[0]
        mask = self._read_exact(4) if masked else b""
        payload = self._read_exact(length) if length else b""
        if masked:
            payload = bytes(b ^ mask[i % 4] for i, b in enumerate(payload))
        return fin, opcode, payload

    def _send_frame(self, opcode, payload):
        mask = os.urandom(4)
        masked = bytes(b ^ mask[i % 4] for i, b in enumerate(payload))
        header = bytearray([0x80 | opcode])
        length = len(payload)
        if length < 126:
            header.append(0x80 | length)
        elif length < 65536:
            header.append(0x80 | 126)
            header += struct.pack("!H", length)
        else:
            header.append(0x80 | 127)
            header += struct.pack("!Q", length)
        header += mask
        self.sock.sendall(bytes(header) + masked)

    def send_text(self, text):
        self._send_frame(0x1, text.encode("utf-8"))

    def read_message(self):
        fragments = []
        while True:
            fin, opcode, payload = self._read_frame()
            if opcode == 0x9:
                self._send_frame(0xA, payload)
                continue
            if opcode == 0xA:
                continue
            if opcode == 0x8:
                raise ConnectionError("WebSocket closed by server")
            if opcode in (0x1, 0x2):
                fragments = [payload]
            elif opcode == 0x0:
                fragments.append(payload)
            else:
                continue
            if fin:
                return b"".join(fragments).decode("utf-8")

    def close(self):
        try:
            self._send_frame(0x8, b"")
        except Exception:
            pass
        try:
            self.sock.close()
        except Exception:
            pass


class AHPClient:
    def __init__(self, ws):
        self.ws = ws
        self.next_id = 0
        self.events = []

    def call(self, method, params=None, timeout=20):
        self.next_id += 1
        rid = self.next_id
        message = {"jsonrpc": "2.0", "id": rid, "method": method}
        if params is not None:
            message["params"] = params
        self.ws.send_text(json.dumps(message))
        deadline = time.time() + timeout
        while time.time() < deadline:
            incoming = json.loads(self.ws.read_message())
            if "method" in incoming:
                self.events.append(incoming)
                continue
            if incoming.get("id") == rid:
                if incoming.get("error"):
                    raise RuntimeError(f"{method} failed: {incoming['error']}")
                return incoming.get("result") or {}
        raise TimeoutError(f"no response to {method}")

    def wait_event(self, method, chat, timeout=20):
        deadline = time.time() + timeout
        while True:
            for i, event in enumerate(self.events):
                params = event.get("params") or {}
                if event.get("method") == method and params.get("chat") == chat:
                    return self.events.pop(i).get("params") or {}
            if time.time() > deadline:
                seen = [event.get("method") for event in self.events]
                raise TimeoutError(f"timed out waiting for {method}; buffered events: {seen}")
            incoming = json.loads(self.ws.read_message())
            if "method" in incoming:
                self.events.append(incoming)


email = f"smoke-{uuid.uuid4().hex[:10]}@example.com"
password = "smoke-pass-123"


def do_register():
    resp = api("POST", "/api/auth/register", {"email": email, "password": password, "name": "Smoke User"})
    assert resp.get("token"), "missing register token"
    assert (resp.get("user") or {}).get("email") == email, "registered email mismatch"
    state["register_token"] = resp["token"]
    return email


def do_login():
    resp = api("POST", "/api/auth/login", {"email": email, "password": password})
    assert resp.get("token"), "missing login token"
    state["token"] = resp["token"]
    return "token received"


def do_me():
    token = state.get("token")
    assert token, "no login token"
    resp = api("GET", "/api/me", token=token)
    assert (resp.get("user") or {}).get("email") == email or resp.get("email") == email, "me email mismatch"
    return f"email={email}"


def do_usage():
    token = state.get("token")
    assert token, "no login token"
    resp = api("GET", "/api/usage", token=token)
    assert isinstance(resp.get("tokens"), dict), "usage missing tokens"
    assert isinstance(resp.get("days"), list) and isinstance(resp.get("models"), list), "usage missing days/models"
    return f"tokens={resp['tokens'].get('total', 0)}"


def do_version():
    resp = api("GET", "/api/version")
    assert resp.get("version"), "version missing"
    return f"version={resp['version']}"


def do_telemetry_batch():
    day = time.strftime("%Y-%m-%d", time.gmtime())
    resp = api("POST", "/api/telemetry/batch", {
        "installationId": "smoke-installation",
        "clientVersion": "0.1.0",
        "os": "linux",
        "day": day,
        "entries": [{
            "agentId": "smoke-agent",
            "modelId": "smoke-model",
            "requests": 1,
            "tokensIn": 10,
            "tokensOut": 5,
            "day": day,
            "os": "linux",
        }],
    })
    assert resp.get("ok") is True, f"telemetry batch not accepted: {resp}"
    return "ok"


def do_vcs_status():
    resp = api("GET", "/api/vcs/status")
    assert isinstance(resp.get("files"), list), f"vcs status missing files: {resp}"
    return f"isRepo={resp.get('isRepo')} files={len(resp['files'])}"


def do_review_prs():
    resp = api("GET", "/api/review/prs")
    assert isinstance(resp, list), f"review prs is not a list: {resp}"
    return f"{len(resp)} PRs"


def do_pairing():
    created = api("POST", "/link-pair/v0/pairing", {})
    code = created.get("code")
    assert code, f"pairing create missing code: {created}"
    claimed = api("POST", "/link-pair/v0/pairing/claim", {
        "code": code,
        "displayName": "Smoke Phone",
        "platform": "android",
    })
    assert claimed.get("status") == "paired", f"unexpected claim status: {claimed.get('status')}"
    device = claimed.get("device") or {}
    assert device.get("id"), "claim missing device id"
    return f"code={code} device={device['id']}"


def do_ws():
    token = state.get("token")
    assert token, "no login token"
    ws = RawWebSocket("127.0.0.1", PORT, f"/ws?token={token}")
    try:
        client = AHPClient(ws)
        initialized = client.call("initialize", {})
        assert initialized.get("protocolVersion"), f"initialize missing protocolVersion: {initialized}"
        listed = client.call("listSessions", {})
        assert isinstance(listed.get("items"), list), f"listSessions missing items: {listed}"
        created = client.call("createSession", {"prompt": "smoke test session", "repo": "smoke"})
        session = created.get("session") or {}
        session_id = session.get("id") or session.get("sessionUuid")
        assert session_id, f"createSession returned no session id: {created}"
        chat = "ahp-chat:/" + session_id
        subscribed = client.call("subscribe", {"channel": chat})
        assert isinstance(subscribed, dict), f"unexpected subscribe result: {subscribed}"
        client.call("dispatchAction", {
            "channel": chat,
            "action": {"type": "sendMessage", "text": "hello from smoke"},
        })
        started = client.wait_event("chat/turnStarted", session_id)
        assert started.get("turnId"), f"turnStarted missing turnId: {started}"
        completed = client.wait_event("chat/turnComplete", session_id)
        assert completed.get("turnId") == started.get("turnId"), "turnComplete turnId mismatch"
        return f"session={session_id} turn={completed.get('turnId')}"
    finally:
        ws.close()


def do_admin_login():
    resp = api("POST", "/api/admin/login", {"token": ADMIN_TOKEN})
    assert resp.get("ok") is True and resp.get("token"), "admin login failed"
    state["admin_token"] = resp["token"]
    return "admin token received"


def do_admin_telemetry_summary():
    token = state.get("admin_token")
    assert token, "no admin token"
    resp = api("GET", "/api/admin/telemetry/summary", token=token)
    totals = resp.get("totals") or {}
    assert totals.get("batches", 0) >= 1, f"telemetry batches missing: {totals}"
    assert totals.get("entries", 0) >= 1, f"telemetry entries missing: {totals}"
    agents = [row.get("agentId") for row in resp.get("byAgent", []) if isinstance(row, dict)]
    assert "smoke-agent" in agents, f"smoke-agent missing from summary: {agents}"
    return f"batches={totals.get('batches')} entries={totals.get('entries')}"


step("POST /api/auth/register", do_register)
step("POST /api/auth/login", do_login)
step("GET /api/me", do_me)
step("GET /api/usage", do_usage)
step("GET /api/version", do_version)
step("POST /api/telemetry/batch", do_telemetry_batch)
step("GET /api/vcs/status", do_vcs_status)
step("GET /api/review/prs", do_review_prs)
step("LinkPair create + claim", do_pairing)
step("WebSocket AHP flow (initialize/listSessions/createSession/subscribe/dispatchAction/turnComplete)", do_ws)
step("POST /api/admin/login", do_admin_login)
step("GET /api/admin/telemetry/summary", do_admin_telemetry_summary)

passed = sum(1 for _, ok in results if ok)
failed = len(results) - passed
print(flush=True)
print(f"Summary: {passed} passed, {failed} failed, {len(results)} total", flush=True)
sys.exit(1 if failed else 0)
PY
SMOKE_RC=$?
set -e

stop_server

if [[ $SMOKE_RC -ne 0 ]]; then
  echo "SMOKE FAILED ($SMOKE_RC)"
  echo "--- server log ---"
  cat "$SERVER_LOG"
  exit "$SMOKE_RC"
fi

echo "SMOKE PASSED"
exit 0
