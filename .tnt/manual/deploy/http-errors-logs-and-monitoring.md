---
title: "HTTP Errors, Logs, and Monitoring"
domain: deploy
tags: [http-errors, 403, 404, 413, 502, 504, 499, redirect-loop, mixed-content, logs, logrotate, journalctl, monitoring, healthcheck, uptime]
symptoms:
  - "403 Forbidden or directory index of ... is forbidden"
  - "404 Not Found after deploy or on SPA deep links"
  - "413 Request Entity Too Large / Content Too Large"
  - "502 Bad Gateway with connect() failed (111: Connection refused) or upstream prematurely closed connection"
  - "504 Gateway Time-out / upstream timed out (110: Connection timed out)"
  - "499 client closed request or requests time out in the browser"
  - "ERR_TOO_MANY_REDIRECTS redirect loop"
  - "No space left on device because /var/log filled up"
  - "Need to find logs, set up a health check, or alert when the site is down"
risk: medium
---

# HTTP Errors, Logs, and Monitoring

## When to use

A production site or API returns an unexpected status code, redirects in circles, or feels slow; or you need to find where each component writes logs, analyze them quickly, stop logs from filling the disk, and add health checks plus uptime alerting. Use this page as the triage hub, then follow the linked page for configuration detail: [Web Server Configuration](./web-server-config-nginx-apache-caddy.md), [HTTPS, TLS, and Certbot](./https-tls-certbot-acme.md), [systemd Services](./systemd-service-deploy.md), or [Docker Compose](./docker-compose-deployment.md).

## 30-second triage

1. Reproduce with headers and timing, without following redirects:
   ```sh
   curl -sS -o /dev/null -D - --max-time 10 https://example.com/path
   ```
   Read the status line, `server:`, `location:`, `content-type:`, `retry-after:`, and `cache-control:`.
2. Check the upstream directly, bypassing the proxy and DNS:
   ```sh
   curl -sS -o /dev/null -w 'http=%{http_code} time=%{time_total}\n' --max-time 10 http://127.0.0.1:3000/healthz
   sudo ss -ltnp | grep -E ':(80|443|3000)\b'
   ```
   A `200` here with a public `502`/`504` isolates the problem to the proxy or network path.
3. Read the last error lines from the component that owns the failing hop:
   ```sh
   sudo tail -n 40 /var/log/nginx/error.log
   sudo tail -n 40 /var/log/apache2/error.log      # RHEL: /var/log/httpd/error_log
   sudo journalctl -u caddy -u myapp -n 40 --no-pager
   ```
   Decide using the status table below: `4xx` → request, permissions, routing, or limits; `5xx` → upstream process, timeout, or proxy config; redirect loop → two competing redirect rules.

## Stop the bleeding

Preserve evidence before restarting anything, then restore service:

```sh
sudo cp -a /var/log/nginx/error.log /tmp/nginx-error-$(date +%s).log 2>/dev/null
sudo journalctl -u myapp --since '30 min ago' --no-pager > /tmp/myapp-$(date +%s).log
docker compose logs --no-color > /tmp/compose-$(date +%s).log 2>/dev/null
```

- **502/504 from a crashed app:** copy the logs, then `sudo systemctl restart myapp` or `docker compose up -d --no-deps app`. Do not restart Nginx for an upstream failure; it is only the messenger.
- **Bad deploy suspected:** roll back first (see [CI/CD and Rollback](./ci-cd-zero-downtime-rollback.md)), debug the failed release afterward.
- **Disk full from logs:** find the consumer, keep a sample, then reclaim space safely:
  ```sh
  df -h /
  sudo du -xh /var/log /var/lib/docker/containers 2>/dev/null | sort -h | tail -15
  sudo journalctl --disk-usage
  sudo journalctl --vacuum-size=200M
  ```
  For a single oversized application log, copy it, then `sudo truncate -s 0 /var/log/myapp/app.log` (or use `copytruncate` in logrotate). **DANGER:** `rm` on an open log file frees no space until the process closes it, and deleting arbitrary `/var/log` files destroys audit evidence. Never run `docker system prune -a --volumes` or `docker compose down -v` to "clean up" in production — that deletes images or data volumes.
- **413 on uploads:** temporarily raise the edge limit only if you accept the size, and make sure the app/DB/proxy layers agree; otherwise return a clear 413 earlier.

## Root cause and investigation

### Status code map

| Code | What it means here | Most likely causes | First check |
| --- | --- | --- | --- |
| 400 | Malformed request | Oversized headers/cookies, bad `Host`, invalid JSON, proxy protocol mismatch | Error log `client sent too long header`; `large_client_header_buffers` |
| 401 / 403 | Unauthenticated / forbidden | Web-server user cannot read files, missing index, `deny` rule, WAF/CDN block, wrong doc root, SELinux | `namei -l <file>`, `sudo -u www-data test -r <file>`, error log `Permission denied` |
| 404 | Not found | Wrong `root`/`alias`, no SPA fallback, trailing-slash mismatch, case difference on Linux, changed asset hash, app route missing | `ls -l`, `nginx -T`, access log path, `curl` upstream directly |
| 405 / 415 | Method / media type rejected | POST to static file, missing CORS preflight handling, wrong `Content-Type` | Access log method, app routes |
| 413 | Body too large | Nginx `client_max_body_size` (default `1m`), app parser limit (Express 100kb default, Go `MaxBytesReader`), CDN limit, Apache `LimitRequestBody` | Error log `client intended to send too large body` |
| 429 | Rate limited | Nginx `limit_req`, app limiter, CDN/WAF | Response headers `retry-after`, `x-ratelimit-*` |
| 499 | Client closed request (Nginx-specific) | User/browser gave up or proxy timeout shorter than app response time | Compare `$request_time` with app timing |
| 500 | App crashed on request | Unhandled exception, missing env, DB error | App logs / stack trace |
| 502 | Bad gateway | Upstream not listening, wrong port/address (`localhost` → `::1`), app crashed, TLS mismatch, response headers too large, keepalive race | Error log `connect() failed`, `upstream prematurely closed connection`, `no live upstreams` |
| 503 | Unavailable | Upstream marked down (`max_fails`), maintenance mode, overload | Nginx upstream state, app health |
| 504 | Gateway timeout | Slow endpoint/DB, `proxy_read_timeout` default 60s, locking, external API hang | Error log `upstream timed out (110: Connection timed out)` |

### Reading the logs

| Component | Where the logs are | Useful command |
| --- | --- | --- |
| Nginx | `/var/log/nginx/access.log`, `/var/log/nginx/error.log` | `sudo tail -f /var/log/nginx/error.log` |
| Apache (Debian/Ubuntu) | `/var/log/apache2/access.log`, `error.log` | `sudo tail -f /var/log/apache2/error.log` |
| Apache (RHEL/Fedora) | `/var/log/httpd/access_log`, `error_log` | `sudo tail -f /var/log/httpd/error_log` |
| Caddy | systemd journal (`journald`), access log only if configured | `sudo journalctl -u caddy -f` |
| systemd app | journald | `sudo journalctl -u myapp -f`, `-p err`, `--since '1 hour ago'` |
| Docker Compose | container stdout/stderr via Docker logging driver | `docker compose logs -f --tail=100 app` |
| Kernel/OOM | kernel ring buffer | `sudo dmesg -T \| grep -i 'killed process'` |

Nginx's default `combined` access-log format puts status in field 9 and the request path in field 7, which makes quick aggregation possible without extra tooling:

```sh
# Top URLs returning 5xx in the current access log
sudo awk '$9 ~ /^5/ {print $9, $7}' /var/log/nginx/access.log | sort | uniq -c | sort -rn | head -20
# Count 4xx/5xx by status code
sudo awk '$9 ~ /^[45]/ {print $9}' /var/log/nginx/access.log | sort | uniq -c | sort -rn
# Requests slower than 2 seconds (requires $request_time in a custom log_format)
sudo awk '$NF > 2 {print $7, $NF}' /var/log/nginx/access.log | sort -k2 -rn | head -20
```

`$NF > 2` only works if your `log_format` appends `$request_time` as the last field; add `time=$request_time upstream=$upstream_response_time` to the log format when latency matters. For JSON application logs, `jq` is easier than `awk`: `sudo journalctl -u myapp -o cat --since '1 hour ago' | jq -r 'select(.level=="error") | .msg'`.

### Common root causes by symptom

- **403 on static files:** permissions on the document root or a parent directory, missing index file, wrong `root` path, SELinux label (`ls -Z`, `restorecon`), or a CDN/WAF blocking the request (check the `server:` response header — if it is the CDN, origin logs show nothing).
- **404 on SPA routes:** the catch-all `try_files $uri $uri/ /index.html;` is missing, or an `/api/` block falls through to `index.html`. For missing hashed assets, verify the file exists in the deployed build directory and the HTML references the same hash.
- **413:** Nginx rejects the body before the app sees it when it exceeds `client_max_body_size`. If Nginx is not the limiter, check the response `server`/headers and app logs; Express's `express.json()` defaults to 100kb, and Go servers may reject at a custom limit.
- **502:** `ss -ltnp` to confirm the upstream listens, `curl` it directly, and read the exact Nginx error: `Connection refused` = wrong address/port or dead process; `upstream prematurely closed connection` = app crashed or timed out mid-response; `SSL_do_handshake` = proxy using `https://` to an HTTP upstream; `upstream sent too big header` = increase `proxy_buffer_size`/`proxy_buffers` or shrink cookies.
- **504:** check `upstream_response_time` in access logs and the app's own timing. If one endpoint is slow, fix the query/call rather than raising `proxy_read_timeout` to 600s; if a long-running export is legitimate, move it to a background job and return `202` with polling.
- **Redirect loop:** `curl -sSIL --max-redirs 5 http://example.com/` prints every `location:`. Frequent causes: proxy terminates TLS but the app redirects to `http://` because `X-Forwarded-Proto` is missing; CDN SSL mode set to "Flexible" while the origin redirects HTTP→HTTPS; apex and `www` each redirect to the other; a trailing-slash rule that conflicts with the framework. Keep exactly one canonical redirect layer.
- **Mixed content / SSL errors:** covered in depth in [HTTPS, TLS, and Certbot](./https-tls-certbot-acme.md). Quick scan: `curl -sS https://example.com/ | grep -oE 'http://[^"'"'"' ]+' | head`.

## Solutions

### Safe default

1. **Fix the failing hop, not the symptom.** Use the table above; typical minimal fixes:
   - Nginx 413 on a legitimate upload endpoint: `client_max_body_size 25m;` inside the `server` or `location` block, and align the app limit.
   - Nginx 504 on one slow endpoint: first measure and fix the endpoint; only then raise `proxy_read_timeout 120s;` for that `location`.
   - Nginx 502 because upstream is bound to IPv4 only: change `proxy_pass http://localhost:3000` to `http://127.0.0.1:3000`.
   - SPA 404: add `try_files $uri $uri/ /index.html;` in `location /` while keeping `/assets/` as `try_files $uri =404;`.
   - Permission 403: `sudo chown -R root:www-data /var/www/example.com && sudo find /var/www/example.com -type d -exec chmod 755 {} + && sudo find /var/www/example.com -type f -exec chmod 644 {} +`.
2. **Rotate logs so disk cannot fill again.** Create `/etc/logrotate.d/tnt-app`:
   ```
   /var/log/myapp/*.log {
       daily
       rotate 14
       compress
       delaycompress
       missingok
       notifempty
       copytruncate
   }
   ```
   Validate without touching files: `sudo logrotate --debug /etc/logrotate.d/tnt-app`. Nginx and Apache distro packages already ship rotation configs; verify `/etc/logrotate.d/nginx` or `/etc/logrotate.d/apache2` exists and includes `nginx -s reopen` / `invoke-rc.d apache2 reload` via `postrotate`. If you add a custom web-server log path, include a `postrotate` that reopens the file.
3. **Keep journald bounded.** In `/etc/systemd/journald.conf` set `SystemMaxUse=1G` and `Storage=persistent`, then `sudo systemctl restart systemd-journald`. Check with `journalctl --disk-usage`.
4. **Add a health endpoint and uptime monitor.**
   - Expose `GET /healthz` that returns `200` only when the process can serve (optionally check DB with a short timeout) and never leaks versions, credentials, or stack traces. Keep liveness (`/livez`, process alive) separate from readiness (`/readyz`, dependencies ready) if the platform restarts on failure.
   - Point an external uptime monitor at `https://example.com/healthz` every 1–5 minutes from at least two regions; alert after 2–3 consecutive failures; enable TLS-expiry monitoring.
   - Add a local smoke check for internal failures the external monitor cannot see:
     ```sh
     curl -fsS --max-time 5 http://127.0.0.1:3000/healthz >/dev/null || echo "myapp unhealthy"
     ```
   - Watch 5xx rate and latency from access logs or a reverse-proxy dashboard; alert on 5xx > 1% for 5 minutes rather than on single requests.
5. **After fixing a 5xx, confirm no crash loop:** `systemctl show myapp -p NRestarts,ActiveState` or `docker compose ps`; a service that keeps restarting will look "up" between crashes.

### Alternatives and trade-offs

- **Centralized logging** (Loki + Promtail/Alloy, Vector, Fluent Bit, OpenSearch) — searchable across servers and containers, but another service to run and secure; for a single server, `journalctl` + logrotate is enough.
- **Error tracking / APM** (Sentry, OpenTelemetry + Tempo/Jaeger, vendor APM) — catches stack traces and slow spans that access logs cannot; costs setup time and possibly data egress.
- **Managed uptime monitoring** (UptimeRobot, Better Stack, Healthchecks.io, StatusCake) — external vantage point and alerting out of the box; pair with an internal metric so you know *why* it is down, not just that it is.
- **Nginx `stub_status` or Caddy metrics** exposed only on `127.0.0.1` and scraped by Prometheus/node_exporter — low overhead, needs a metrics stack to be useful.
- **CDN/WAF analytics** — good for edge errors (blocked requests, cached 5xx), but never shows origin permission errors; always check origin logs when the `server` header is the CDN.

## Verify the fix

```sh
curl -sS -o /dev/null -w 'status=%{http_code} time=%{time_total}\n' https://example.com/path
curl -sS -o /dev/null -w 'status=%{http_code}\n' http://127.0.0.1:3000/healthz
sudo tail -n 20 /var/log/nginx/error.log
sudo logrotate --debug /etc/logrotate.d/tnt-app
journalctl --disk-usage
df -h /
```

Passing result: the affected URL returns the expected status, the upstream health check returns `200`, the error log shows no new matching entries, `logrotate --debug` reports no errors and shows the intended rotation, and `df -h /` has healthy free space. For monitoring, trigger a controlled test alert in staging (for example, stop the app there and confirm the monitor pages you), then restore it.

## Rollback and aftercare

Revert the config change from your backup, re-test, and reload the component you changed. If you raised a limit (`client_max_body_size`, `proxy_read_timeout`) as an emergency fix, schedule the real fix and lower the limit again so oversized uploads and hung requests are not silently accepted forever. Restore any log file you truncated only if you copied it first; otherwise keep the `/tmp` snapshots until the incident review is done. Aftercare: verify the logrotate timer (`systemctl list-timers | grep logrotate`), check journald limits survive reboot, document where each service logs, and keep alert thresholds tuned to avoid fatigue.

## Common mistakes

- Restarting Nginx for a 502/504 caused by a dead app; it fixes nothing and drops other live connections.
- Deleting an active log file instead of rotating/truncating it, so the process keeps writing to an unlinked inode and disk stays full (`sudo lsof +L1` shows deleted open files).
- Setting `proxy_read_timeout 600s` to hide slow queries; requests pile up and workers exhaust.
- Caching or exposing `/healthz` publicly with internal details, or making `/healthz` do expensive DB work on every probe.
- Treating every 4xx as an attack and blocking the WAF rule that actually catches a real client, or ignoring 499s that show users abandoning slow pages.
- Raising the upload limit at the CDN but not at Nginx or the app (or the reverse), leaving a confusing 413 at a different layer.
- Letting Docker `json-file` logs grow unbounded (`docker compose logs` shows old output, disk quietly fills); configure `max-size`/`max-file` per service.

## Official documentation

- [logrotate(8)](https://man7.org/linux/man-pages/man8/logrotate.8.html) — directive semantics (`copytruncate`, `postrotate`, `rotate`, `compress`) and debug mode.
- [journalctl](https://www.freedesktop.org/software/systemd/man/latest/journalctl.html) — filtering by unit, priority, time, output format, and vacuuming journal disk usage.
- [MDN: 502 Bad Gateway](https://developer.mozilla.org/en-US/docs/Web/HTTP/Reference/Status/502) — standard meaning of the status code and how it differs from 503/504.

## Related pages

- [Web Server Configuration: Nginx, Apache, and Caddy](./web-server-config-nginx-apache-caddy.md)
- [HTTPS, TLS Certificates, and Certbot/ACME](./https-tls-certbot-acme.md)
- [DNS, Domains, Firewall, and Ports](./dns-domains-firewall-ports.md)
- [Deploying App Services with systemd](./systemd-service-deploy.md)
- [Docker Compose Deployment](./docker-compose-deployment.md)
- [CI/CD Deployment, Zero-Downtime Releases, and Rollback](./ci-cd-zero-downtime-rollback.md)
- [Caching, Compression, Security Headers, and Performance](./caching-compression-security-headers.md)
