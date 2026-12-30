# HTTPS / WSS deployment for the TNT server

The Go server (`go/cmd/server`) can terminate TLS itself. When both
`BAREZEN_TLS_CERT` and `BAREZEN_TLS_KEY` are set it calls
`http.ListenAndServeTLS` instead of `http.ListenAndServe`, so `/api/*`, `/ws`
and `/link-pair/*` are all served over HTTPS, and WebSocket clients must use
`wss://`.

This guide puts **Cloudflare DNS** in front of a single origin and uses a
**Cloudflare Origin Certificate** on the server, managed by **systemd**.

## 1. Environment variables

| Variable | Required | Purpose |
| --- | --- | --- |
| `BAREZEN_TLS_CERT` | for HTTPS | PEM certificate chain (or file containing it) |
| `BAREZEN_TLS_KEY` | for HTTPS | PEM private key for the certificate |
| `BAREZEN_REQUIRE_AUTH` | production | Any value other than empty/`0`/`false`/`off` rejects `/ws` connections that carry no bearer token |
| `BAREZEN_DATA_DIR` | recommended | Directory for `users.json`, sessions and the workspace (default `data`) |
| `BAREZEN_ADMIN_TOKEN` | recommended | Bearer token for `/admin` API (default dev value `admin-test-token`) |

`BAREZEN_REQUIRE_AUTH` keeps local development working: when it is unset, a
`/ws` connection with **no** token is accepted as anonymous. A token that
*is* supplied (query parameter `token`, or `Authorization: Bearer <token>`)
is always verified against the same token store used by `/api/auth/login`,
and an invalid/expired token gets HTTP 401 before the WebSocket upgrade.

## 2. Cloudflare DNS

1. Add the domain to Cloudflare (nameservers delegated to Cloudflare).
2. In **DNS → Records**, create an `A` (and `AAAA` if you have IPv6) record:

   | Type | Name | Content | Proxy status |
   | --- | --- | --- | --- |
   | A | `link` | `<origin public IP>` | Proxied (orange cloud) |

3. In **SSL/TLS → Overview**, set the encryption mode to
   **Full (strict)**. This requires a valid certificate on the origin —
   the Cloudflare Origin Certificate below. *Flexible* must not be used: it
   makes Cloudflare talk plain HTTP to an HTTPS-only origin and causes
   redirect loops.

Cloudflare proxies WebSockets automatically, so `wss://link.example.com/ws`
works once the record is proxied. Keep **Bot Fight Mode** and WAF rules from
blocking WebSocket upgrades on `/ws` if you enable them.

Cloudflare's proxy accepts HTTPS origin ports 443, 2053, 2083, 2087, 2096
and 8443. Using 443 (the normal choice) needs `CAP_NET_BIND_SERVICE`
capability in systemd, shown below. If you prefer not to grant it, listen on
8443 instead and connect to `https://link.example.com:8443`.

## 3. Cloudflare Origin Certificate

1. In the Cloudflare dashboard open **SSL/TLS → Origin Server → Create
   Certificate**.
2. Keep the default **RSA 2048** key, list the hostnames that terminate on
   this origin (for example `link.example.com` and `*.example.com`), and pick
   a validity period (15 years is the maximum).
3. Copy the **Origin Certificate** PEM and the **Private Key** PEM, and save
   them on the server:

```bash
sudo install -d -m 750 -o root -g barezen /etc/tnt/certs
sudo tee /etc/tnt/certs/origin.pem >/dev/null <<'EOF'
-----BEGIN CERTIFICATE-----
...
-----END CERTIFICATE-----
EOF
sudo tee /etc/tnt/certs/origin.key >/dev/null <<'EOF'
-----BEGIN PRIVATE KEY-----
...
-----END PRIVATE KEY-----
EOF
sudo chown root:barezen /etc/tnt/certs/origin.pem /etc/tnt/certs/origin.key
sudo chmod 640 /etc/tnt/certs/origin.pem /etc/tnt/certs/origin.key
```

The certificate is only trusted by Cloudflare, not by browsers directly, so
clients must connect through the proxied hostname. If you also need direct
access to the origin, use a public certificate (for example Let's Encrypt,
on port 8443 or via DNS-01) instead; the server accepts any PEM cert/key
pair.

## 4. systemd unit

Create a service user and directories, then install the binary:

```bash
sudo useradd --system --home /var/lib/tnt --shell /usr/sbin/nologin barezen
sudo install -d -m 750 -o barezen -g barezen /opt/tnt /var/lib/tnt
sudo install -m 755 tnt-server /opt/tnt/tnt-server
# optional: webapp/dist next to the binary for the dashboard/landing site
sudo rsync -a go/webapp/dist/ /opt/tnt/webapp/dist/
```

Secrets (`BAREZEN_ADMIN_TOKEN`) go in a root-owned env file so they are not
visible in `systemctl cat` output:

```bash
sudo tee /etc/tnt/tnt.env >/dev/null <<'EOF'
BAREZEN_ADMIN_TOKEN=replace-with-a-long-random-token
EOF
sudo chown root:root /etc/tnt/tnt.env
sudo chmod 600 /etc/tnt/tnt.env
```

`/etc/systemd/system/tnt.service`:

```ini
[Unit]
Description=TNT server (HTTPS/WSS)
After=network-online.target
Wants=network-online.target

[Service]
User=barezen
Group=barezen
WorkingDirectory=/opt/tnt
Environment=BAREZEN_DATA_DIR=/var/lib/tnt/data
Environment=BAREZEN_REQUIRE_AUTH=1
Environment=BAREZEN_TLS_CERT=/etc/tnt/certs/origin.pem
Environment=BAREZEN_TLS_KEY=/etc/tnt/certs/origin.key
EnvironmentFile=/etc/tnt/tnt.env
ExecStart=/opt/tnt/tnt-server -addr 0.0.0.0:443
AmbientCapabilities=CAP_NET_BIND_SERVICE
CapabilityBoundingSet=CAP_NET_BIND_SERVICE
NoNewPrivileges=true
PrivateTmp=true
ProtectHome=true
ProtectSystem=strict
ReadWritePaths=/var/lib/tnt
Restart=on-failure
RestartSec=2

[Install]
WantedBy=multi-user.target
```

Enable and start:

```bash
sudo systemctl daemon-reload
sudo systemctl enable --now tnt
sudo systemctl status tnt
sudo journalctl -u tnt -n 50 --no-pager
```

The log should show:

```
acp-link server listening on https://0.0.0.0:443 (wss://0.0.0.0:443/ws)
```

Notes:

- The service user must be able to read `BAREZEN_TLS_KEY`; the
  `root:barezen` + `0640` ownership above allows that. If you run the unit as
  another user, adjust the group.
- `/var/lib/tnt/data` holds `users.json`; tokens live in memory, so
  a restart signs everyone out and clients must log in (or refresh before the
  restart) again.
- For port 8443, change `-addr` to `0.0.0.0:8443`; the capability lines can
  then be removed.

## 5. Verify

```bash
# TLS + health through Cloudflare
curl -sS https://link.example.com/health

# Register / login (change the credentials)
TOKEN=$(curl -sS -X POST https://link.example.com/api/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"email":"you@example.com","password":"secret1"}' |
  python3 -c 'import sys,json; print(json.load(sys.stdin)["token"])')

# Refresh rotates the token; the old one stops working
NEW=$(curl -sS -X POST https://link.example.com/api/auth/refresh \
  -H "Authorization: Bearer $TOKEN" |
  python3 -c 'import sys,json; print(json.load(sys.stdin)["token"])')
curl -sS -o /dev/null -w '%{http_code}\n' https://link.example.com/api/me \
  -H "Authorization: Bearer $TOKEN"        # 401
curl -sS -o /dev/null -w '%{http_code}\n' https://link.example.com/api/me \
  -H "Authorization: Bearer $NEW"          # 200

# WebSocket auth: 401 for a bad token, upgrade for a valid one
curl -sS -o /dev/null -w '%{http_code}\n' "https://link.example.com/ws?token=bad"   # 401
websocat "wss://link.example.com/ws?token=$NEW"

# Logout invalidates the token
curl -sS -X POST https://link.example.com/api/auth/logout \
  -H "Authorization: Bearer $NEW"          # {"ok":true}
curl -sS -o /dev/null -w '%{http_code}\n' https://link.example.com/api/me \
  -H "Authorization: Bearer $NEW"          # 401
```

With an authenticated WebSocket, the `initialize` JSON-RPC result contains
the account email:

```json
{
  "protocolVersion": "1.0.0",
  "serverInfo": {"name": "acp-link", "version": "0.1.0"},
  "snapshots": [],
  "authenticated": true,
  "email": "you@example.com"
}
```

In production (`BAREZEN_REQUIRE_AUTH=1`), a `/ws` request with neither
`?token=` nor `Authorization: Bearer` receives HTTP 401 before the upgrade.
Mobile/desktop clients can pass either form:

- `wss://link.example.com/ws?token=<token>`
- `Authorization: Bearer <token>` request header during the WebSocket
  handshake (preferred: tokens in URLs end up in access logs).

## 6. Hardening (optional but recommended)

- **Firewall**: allow inbound 443 only from Cloudflare's published IP ranges
  (https://www.cloudflare.com/ips/), or keep the port closed to the internet
  and use a Cloudflare Tunnel instead of an origin certificate.
- **Authenticated Origin Pulls**: in Cloudflare enable **SSL/TLS → Origin
  Server → Authenticated Origin Pulls** and require the client cert in the
  origin (e.g. via nginx in front of the Go server) if you need to guarantee
  that only Cloudflare reaches the origin.
- **Origin leak**: if an attacker finds the origin IP, HTTPS still protects
  the traffic; the certificate only covers the hostname, so also enable
  Cloudflare's "Always Use HTTPS" and consider a WAF rule blocking direct
  origin access.

## 7. Running in Docker

The provided `deploy/docker-compose.yml` runs the plain HTTP binary. Mount
the certificate files and set the same environment variables to enable TLS
in the container:

```yaml
services:
  acp-link:
    image: acp-link:latest
    ports:
      - "443:443"
    environment:
      BAREZEN_REQUIRE_AUTH: "1"
      BAREZEN_TLS_CERT: /certs/origin.pem
      BAREZEN_TLS_KEY: /certs/origin.key
    volumes:
      - ./certs:/certs:ro
      - barezen-data:/app/data
    restart: unless-stopped

volumes:
  barezen-data:
```

and override the command to bind 443:
`command: ["/app/tnt-server", "-addr", "0.0.0.0:443"]`.
