---
title: Connection Timeouts, Retries, Load Balancers and Intermittent Failures
domain: network
tags: [connection-refused, timeout, retries, backoff, load-balancer, 502, 503, 504, websocket, sse, rate-limit, 429, intermittent, keepalive]
symptoms:
  - "curl: (7) Failed to connect ... Connection refused"
  - "curl: (28) Connection timed out / Operation timed out after N milliseconds"
  - "curl: (52) Empty reply from server / curl: (56) Recv failure: Connection reset by peer"
  - "HTTP 502 Bad Gateway / 503 Service Unavailable / 504 Gateway Timeout"
  - "works sometimes, fails intermittently / only large requests hang / one backend bad"
  - "HTTP 429 Too Many Requests / Retry-After / rate limit exceeded"
  - "WebSocket disconnects after 60 seconds / SSE events arrive in bursts / stream cuts off"
  - "retry storm or duplicate POSTs after retries"
risk: medium
---

# Connection Timeouts, Retries, Load Balancers and Intermittent Failures

## When to use

Use this page as the hub for "the request failed or failed sometimes": classify connection refused vs timeout vs reset vs empty reply, isolate one bad backend or a broken IPv6/MTU path, debug load balancer 502/503/504 and idle timeouts, design safe retries with backoff and idempotency, handle 429 rate limits, and fix WebSocket/SSE disconnects or buffering. It links to the DNS, firewall, routing, TLS, and tcpdump pages for layer-specific detail.

## 30-second triage

1. Capture the exact failure, address, timing, and exit code in one command:
   ```sh
   curl -sS -v -o /dev/null --connect-timeout 5 --max-time 20 \
     -w '\ncode=%{http_code} ip=%{remote_ip} conn=%{time_connect} tls=%{time_appconnect} ttfb=%{time_starttransfer} total=%{time_total} exit=%{exitcode} err=%{errormsg}\n' \
     https://api.example.com/health
   ```
   `code=000` with `exit=6` DNS, `7` refused/connect fail, `28` timeout, `35` TLS, `52` empty reply, `56` reset, `60` certificate. `ttfb`/`total` show whether the response stalled after connecting.
2. Compare paths:
   ```sh
   curl -4 -sS -o /dev/null -w 'v4 code=%{http_code} ip=%{remote_ip}\n' https://api.example.com/health
   curl -6 -sS -o /dev/null -w 'v6 code=%{http_code} ip=%{remote_ip}\n' https://api.example.com/health
   curl -sS --resolve api.example.com:443:203.0.113.10 -o /dev/null -w 'backend code=%{http_code} ip=%{remote_ip}\n' https://api.example.com/health
   env -u http_proxy -u https_proxy -u HTTP_PROXY -u HTTPS_PROXY -u all_proxy -u ALL_PROXY curl -sS -o /dev/null -w 'direct code=%{http_code}\n' https://api.example.com/health
   ```
   Direct backend works but LB fails -> LB layer; IPv4 works but default fails -> IPv6 path; one backend IP fails -> bad node; direct works but proxy fails -> proxy.
3. Decision:
   - Connection refused (instant RST) -> listener/firewall REJECT; see ports page.
   - Timeout (no response) -> firewall DROP, cloud SG, routing, dead host, overloaded backlog, or slow response; see routing/firewall pages.
   - Reset/empty reply -> app crash, LB/NAT idle timeout, keepalive race, middlebox; use logs + LB timeouts + tcpdump.
   - HTTP 429 -> rate limit; honor `Retry-After`.
   - HTTP 502/503/504 -> gateway/LB layer; see LB section.
   - WebSocket/SSE drop or burst -> streaming section.

## Stop the bleeding

- Stop retry storms first: pause scripts/CI/cron that are retrying; unbounded retries turn a brief outage into sustained overload and duplicate writes. On 429/503 honor `Retry-After`; otherwise back off exponentially with jitter.
- Do not fix timeouts by raising every timeout to infinity; identify the slow phase first. Do not retry POST/PATCH without an idempotency key or server dedupe.
- For LB/backend idle-timeout races, temporarily align timeouts: backend keepalive/idle timeout slightly longer than the LB idle timeout (for example ALB idle 60 s -> backend keepalive 65-75 s) and keep health checks enabled.
- For streaming cutoffs, add heartbeats (WebSocket ping every 15-30 s; SSE `: ping` comment every 15-30 s) and set `proxy_read_timeout` above the heartbeat interval; disable proxy buffering for SSE.
- **DANGER**: do not run `conntrack -F` (flush connection tracking table) to "fix" intermittent issues; it drops all tracked connections including VPN/NAT/firewall state and can cause a wider outage. Do not restart shared load balancers/proxies during business hours without a change window.
- Preserve evidence before changing config: failing timestamps, request IDs, `curl -w` loop output, LB access logs, and a narrow `tcpdump` capture.

## Root cause and investigation

### Classify the failure

| Symptom | Meaning | First checks |
| --- | --- | --- |
| `(7) Connection refused` / `nc` refused | Host reachable, port closed or REJECT | `ss -ltnp` on server, bind address, firewall REJECT, crashed service, wrong port |
| `(28) Connection timed out` / `Operation timed out ... 0 bytes received` | No SYN-ACK or no response | firewall DROP, cloud SG, routing, dead host, proxy, accept backlog full |
| `(28) Operation timed out ... N bytes received` | Response started then stalled | slow app/DB, LB/proxy read timeout, streaming idle, body transfer |
| `(56) Recv failure: Connection reset by peer` | RST during transfer | app crash/restart, LB/NAT idle timeout, keepalive race, middlebox, conntrack |
| `(52) Empty reply from server` | TCP accepted, closed without HTTP response | worker crash, protocol mismatch (TLS/plain), proxy misroute, overload |
| `(35) TLS connect error ...` | TLS handshake failed/reset | TLS page; middlebox; SNI |
| `(6) Could not resolve host` | DNS failure | DNS page |
| 502 / 503 / 504 | Gateway got bad/no/timely backend response | LB/backend logs, health checks, timeouts |

### Reproduce intermittent failures

```sh
for i in $(seq 1 30); do
  curl -sS -o /dev/null --connect-timeout 3 --max-time 15 \
    -w "$i code=%{http_code} ip=%{remote_ip} conn=%{time_connect} tls=%{time_appconnect} ttfb=%{time_starttransfer} total=%{time_total} exit=%{exitcode} err=%{errormsg}\n" \
    https://api.example.com/health 2>&1
  sleep 1
done | tee /tmp/curl-loop.log
```
`-w` prints even on failures; group by `exit`, `ip`, and phase: `awk '{print $3, $4, $NF}' /tmp/curl-loop.log | sort | uniq -c`. Run the same loop against each backend IP (`dig +short api.example.com` then `--resolve`) and against `-4` and `-6`. Compare with server logs at the same timestamps.

### Server and network state

```sh
journalctl -u myservice --since '10 min ago' --no-pager | tail -100
systemctl status myservice --no-pager
dmesg -T | grep -iE 'oom|killed process|nf_conntrack.*table full|conntrack: table full'
sysctl net.netfilter.nf_conntrack_count net.netfilter.nf_conntrack_max 2>/dev/null
nstat -az TcpExtListenOverflows TcpExtListenDrops TcpRetransSegs 2>/dev/null
ss -s
ss -lnt
sysctl net.ipv4.ip_local_port_range
ss -tan state time-wait | wc -l
```
- OOM kills and crash loops explain resets and empty replies; correlate times.
- `ListenOverflows`/`ListenDrops` > 0: accept backlog full (`ss -lnt` Send-Q is the backlog); raise backlog or fix slow accepts.
- `nf_conntrack: table full, dropping packet` in `dmesg`: new connections are dropped under load; raise `nf_conntrack_max` or reduce connection churn.
- Many `TIME_WAIT` sockets from a client to one destination can exhaust ephemeral ports (`EADDRNOTAVAIL`/connect timeouts): use connection pooling and keepalive, spread across destinations, or widen `net.ipv4.ip_local_port_range`; do not use removed `tcp_tw_recycle`.
- `ss -tinp 'dport = :443'` shows per-socket RTT and retransmit counters.

### Load balancer and gateway layer

- **502 Bad Gateway**: LB connected to the backend but got an invalid, empty, or reset response. Common causes: backend closed a keepalive connection at the same moment the LB reused it (idle timeout race), backend crash/restart, wrong backend port/protocol (HTTP sent to an HTTPS port), oversized response headers, malformed response. Check LB access logs (`upstream_status`, `upstream_addr`, `request_time`, `upstream_response_time`) and backend logs at the same timestamp; test each backend directly with `--resolve`.
- **503 Service Unavailable**: no healthy backends (health check path/port/TLS wrong, health endpoint returning 5xx or too slow), maintenance/overload, or a rate limiter. nginx `limit_req` returns **503** by default; set `limit_req_status 429;` to separate throttling from outages. Check the `Retry-After` header and LB target health.
- **504 Gateway Timeout**: LB/proxy got no backend response within its timeout (nginx `proxy_read_timeout 60s`, `proxy_connect_timeout 60s`, ALB idle timeout, Cloudflare 524 after its 125 s Proxy Read Timeout). The backend is slow or hung: check DB locks/slow queries, worker saturation, and app p99. Raising timeouts only helps legitimately long requests; prefer async jobs or streaming with heartbeats.
- **Cloudflare 520-524**: 520 unknown/empty origin response, 521 origin refused, 522 TCP connect timeout (19 s) or no data after connect (90 s), 523 origin unreachable (routing/DNS), 524 origin response timeout (125 s default).
- **Timeouts to know**: ALB idle timeout default 60 s (ALB does not reset it with HTTP/2 PING); NLB idle timeout default 350 s; nginx `proxy_read_timeout` default 60 s and `keepalive_timeout` default 75 s. Set backend keepalive timeout slightly above LB idle timeout to avoid the 502 race, and keep LB idle timeout above app response gaps (or use heartbeats).
- Identify the hop from headers: `Server`, `Via`, `X-Forwarded-For`, `X-Forwarded-Proto`, `X-Request-Id`, `CF-Ray`, `Age`.

### Retries, timeouts, and rate limits

- Timeout budget: short connect timeout (2-5 s), bounded per-attempt total (10-30 s), and an overall retry budget (`--retry-max-time` or a deadline). Avoid `attempts x max-time` surprises.
- curl retry behavior: `--retry` retries transient failures (timeouts, HTTP 408, 429, 500, 502, 503, 504, 522, 524) and honors `Retry-After`; default backoff doubles starting at 1 s unless `--retry-delay` is set; `--retry-connrefused` adds refused connections; `--retry-all-errors` retries everything (dangerous for POST and permanent errors). Example:
  ```sh
  curl -sS --fail-with-body --connect-timeout 5 --max-time 20 \
    --retry 3 --retry-delay 1 --retry-max-time 60 https://api.example.com/items
  ```
- Idempotency: GET/HEAD/PUT/DELETE are idempotent; POST/PATCH are not. Retry writes only with a server-supported `Idempotency-Key` generated once per logical operation and reused across retries, or not at all.
- Backoff with jitter: `delay = min(cap, base * 2^attempt) + random(0, base)`; cap attempts (for example 5); stop immediately on 400/401/403/404/422; one layer owns retries (client library or proxy, not both).
- Rate limits: 429 Too Many Requests with `Retry-After` (delay-seconds or an HTTP-date); 503 can also carry `Retry-After`. Inspect headers:
  ```sh
  curl -sS -o /dev/null -D - https://api.github.com/meta \
    | grep -iE '^(HTTP|retry-after|x-ratelimit|ratelimit)'
  ```
  GitHub: `x-ratelimit-limit/remaining/used/reset` (reset is UTC epoch seconds) and `x-ratelimit-resource`; primary limit returns 403/429 with `x-ratelimit-remaining: 0`, secondary limits return 403/429 with `retry-after` (wait that long, else at least 60 s then back off). IETF headers: `RateLimit-Limit`, `RateLimit-Remaining`, `RateLimit-Reset`. Provider-specific `X-RateLimit-*` names and units vary; read the provider's docs. Fix by reducing concurrency, caching, batching, conditional requests, authenticating for higher quota, honoring reset times, and adding jitter.

### WebSocket and SSE

- **WebSocket handshake**: HTTP/1.1 `GET` with `Upgrade: websocket`, `Connection: Upgrade`, `Sec-WebSocket-Key`, `Sec-WebSocket-Version: 13`; success is `101 Switching Protocols` with `Sec-WebSocket-Accept`. Test with:
  ```sh
  curl -i --http1.1 -N --max-time 5 \
    -H 'Connection: Upgrade' -H 'Upgrade: websocket' \
    -H 'Sec-WebSocket-Version: 13' \
    -H "Sec-WebSocket-Key: $(openssl rand -base64 16)" \
    https://app.example.com/ws
  ```
  Expect `HTTP/1.1 101 Switching Protocols`. Curl builds with `ws`/`wss` protocols (`curl -V`) can connect directly: `curl -N --max-time 5 wss://app.example.com/ws` (an ordinary HTTP endpoint returns `curl: (22) Refused WebSocket upgrade: 200`). Node 22+ has a global `WebSocket`; `websocat -v wss://...` works if installed. Failure modes: 400/403 (auth/origin), 404 (path), 426 (upgrade required), 502 (proxy did not forward Upgrade headers), disconnect after ~60 s idle.
- **nginx WebSocket config**:
  ```nginx
  location /ws {
      proxy_pass http://backend;
      proxy_http_version 1.1;
      proxy_set_header Upgrade $http_upgrade;
      proxy_set_header Connection "upgrade";
      proxy_read_timeout 3600s;
  }
  ```
  Default `proxy_read_timeout 60s` closes idle WebSockets; send ping frames or application heartbeats every 15-30 s. Proxies/CDNs often have 30-120 s idle limits; test an idle connection through the real path.
- **SSE format**: response `Content-Type: text/event-stream`, `Cache-Control: no-cache`; lines `data:`, `event:`, `id:`, `retry:` (ms) and `: comment` heartbeats; a blank line dispatches an event; browsers reconnect with `Last-Event-ID`. Test with:
  ```sh
  curl -N -sS --max-time 30 -D /tmp/sse.headers \
    -H 'Accept: text/event-stream' https://app.example.com/events | head -40
  ```
  Timestamp events to see if they arrive incrementally: `curl -N -sS https://app.example.com/events | while IFS= read -r l; do printf '%s %s\n' "$(date +%T)" "$l"; done`
- **SSE symptoms**: events arrive in bursts every N seconds -> proxy buffering (`proxy_buffering off;` or app header `X-Accel-Buffering: no`), gzip compression buffering (`gzip off;` or `Accept-Encoding: identity`), or client buffering (`curl` without `-N`, Python requests without `stream=True`); stream closes after 60 s silence -> `proxy_read_timeout` default; `curl: (18) transfer closed with outstanding read data remaining` -> proxy/LB closed the chunked stream at idle timeout; HTTP/1.1 browsers limit 6 connections per origin (use HTTP/2 or fewer streams). nginx SSE location:
  ```nginx
  location /events {
      proxy_pass http://backend;
      proxy_http_version 1.1;
      proxy_set_header Connection "";
      proxy_buffering off;
      proxy_cache off;
      proxy_read_timeout 3600s;
      gzip off;
  }
  ```
- Diagnose disconnect/buffering: test direct vs through proxy, capture with tcpdump to see who sends FIN/RST, check proxy/LB logs at the timestamp, and measure idle time before disconnect.

## Solutions

### Safe default

1. Classify with the triage command and decision table; pin the failing layer (DNS/route/firewall/TLS/LB/app/rate limit) before changing anything.
2. Connection refused/timeout: fix listener/bind address/firewall/cloud SG using the ports page; check route/MTU/IPv6 using the routing page.
3. LB 5xx/timeouts: correlate request IDs in LB and backend logs; test each backend directly with `--resolve`; fix health checks; align timeouts (backend keepalive > LB idle; app p99 < LB read timeout); make long work async or streaming with heartbeats; verify with repeated requests.
4. Retries: add bounded retries with jitter only for idempotent/transient failures; honor `Retry-After`; reuse one `Idempotency-Key` per logical write (for example `-H "Idempotency-Key: $(uuidgen)"`); keep retries in one layer.
5. Rate limits: read headers, wait for `Retry-After`/reset, reduce concurrency, cache/batch, authenticate; set `limit_req_status 429;` on nginx so clients can distinguish throttling from outages.
6. WebSocket/SSE: configure Upgrade headers and `proxy_read_timeout` for WS; disable buffering/gzip and raise read timeout for SSE; add heartbeats and `Last-Event-ID` replay; verify an idle stream stays open past the old limit.
7. Intermittent failures: run the loop script, pin suspect backends, compare IPv4/IPv6 and direct/proxy/LB, check OOM/conntrack/ephemeral ports, and capture packets on both ends; fix the root cause rather than adding retries.

### Alternatives and trade-offs

- Retry at client vs proxy/LB vs app: one layer only. LB retries can duplicate non-idempotent requests unless configured safely; client retries know idempotency; an app-level queue/outbox is best for writes.
- Raise timeouts vs async/streaming: raising timeouts masks slow backends and ties up workers; async jobs or streaming with heartbeats handle long work better. Raising ALB idle timeout (up to 4000 s) is valid for long uploads but consumes connections.
- Fixed retry delay vs exponential backoff with jitter: fixed is simpler but synchronizes fleets into retry storms; exponential + jitter is standard.
- `--retry-all-errors` vs targeted retries: convenient for flaky GETs, risky for POSTs and permanent errors; prefer the default transient set plus `--retry-connrefused` when needed.
- SSE vs WebSocket: SSE is simpler, auto-reconnects with `Last-Event-ID`, and works over HTTP/1.1 or HTTP/2 when buffering is disabled; it is one-way and hits the HTTP/1.1 6-connection-per-origin limit. WebSocket is bidirectional but needs Upgrade support and heartbeats, and is harder through strict proxies/CDNs.
- Polling vs long-lived connections: polling with ETag/caching is resilient to proxy timeouts and simplest operationally; use long-lived streams only when latency requires it.
- TCP keepalive vs app-level heartbeats: app-level heartbeats traverse L7 proxies/LBs and detect dead peers faster; TCP keepalive is L4 and often ignored by middleboxes.
- Cloudflare proxied vs DNS-only: proxying adds WAF/caching/DDoS protection but introduces its 125 s origin timeout (524) and idle limits; DNS-only exposes the origin directly.

## Verify the fix

- Loop test: 30 consecutive requests with 0 failures, expected status and timing; each backend IP via `--resolve` succeeds; IPv4 and IPv6 both succeed.
- LB: no new 502/503/504 in access logs during a test window; targets healthy; `curl -D -` shows expected `Via`/request ID; direct and LB timings agree.
- Retries: test against a local server that returns 503/429 twice then 200 and confirm attempt count, backoff, and `Retry-After` handling; confirm POSTs are not duplicated (idempotency key present).
- Rate limits: `curl -D -` shows remaining > 0 after fix; 429 disappears under normal load; backoff respects `Retry-After`.
- WebSocket: handshake returns `101`; idle connection survives past the old timeout (for example 5 minutes with heartbeats); messages flow.
- SSE: events print incrementally with timestamps; stream survives past the old timeout; reconnect resumes with `Last-Event-ID`.
- Intermittent: `mtr -rwzc 20` clean, `dmesg` free of OOM/conntrack errors, `nstat` shows no new listen overflows, `ss -s` TIME_WAIT reasonable, tcpdump shows no unexplained RST/retransmits.

## Rollback and aftercare

- Revert proxy/LB timeout, buffering, and heartbeat changes from backup (`sudo nginx -t && sudo systemctl reload nginx`; LB console history); revert retry-policy changes; remove temp scripts/logs (`/tmp/curl-loop.log`, pcap).
- Remove temporary firewall allows or test routes; restore original timeout values if they were changed only for debugging.
- Aftercare: document LB idle/read timeouts, backend keepalive, heartbeat intervals, and retry budgets per service; alert on 5xx/429 rates and retry counts; track p95/p99 latency; load-test long requests and streaming through the real LB path; keep idempotency keys for write APIs.

## Common mistakes

- Retrying POST/PATCH blindly, creating duplicate orders/payments; use idempotency keys or do not retry.
- Retrying 400/401/403/404/422, or ignoring `Retry-After` on 429.
- Setting `--max-time` shorter than normal TTFB (kills slow-but-valid responses) or setting no timeout at all (hangs forever).
- Treating 503 as always an outage when nginx `limit_req` returns 503 by default; check rate limiting and set `limit_req_status 429`.
- Debugging 502/504 only in app logs when the LB generated the error; check LB access logs and request IDs.
- Making backend keepalive timeout shorter than LB idle timeout (502 race), or LB idle timeout shorter than backend response gaps (504/dropped streams).
- Using curl without `-N` for SSE and concluding the server buffers, or using `--compressed` and blaming the proxy for buffering.
- Proxying WebSocket through nginx without `proxy_http_version 1.1` and Upgrade headers (400/502), or forgetting `proxy_read_timeout` (drops after 60 s).
- Clearing conntrack (`conntrack -F`) or disabling health checks/firewalls to stop intermittent failures, causing wider outages and hiding the cause.
- Unbounded retries at client, LB, and app layers multiplying load in an outage.

## Official documentation

- [RFC Editor](https://www.rfc-editor.org/) — official protocol specifications and errata.
- [curl documentation](https://curl.se/docs/) — official curl options, errors and protocol behavior.
- [OpenSSL documentation](https://docs.openssl.org/) — official command and library reference for certificates and TLS.

## Related pages

- [DNS Resolution and Caching](./dns-resolution-and-caching.md)
- [HTTP Debugging with curl](./http-debugging-with-curl.md)
- [TLS and Certificate Errors](./tls-certificate-errors.md)
- [Ports, Listeners and Host Firewalls](./ports-listeners-and-firewalls.md)
- [Routing, Ping, Traceroute and IPv6](./routing-ping-traceroute-and-ipv6.md)
- [Proxies and NO_PROXY](./proxies-and-no-proxy.md)
- [Packet Capture with tcpdump](./packet-capture-tcpdump.md)
