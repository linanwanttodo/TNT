---
title: HTTP Debugging with curl
domain: network
tags: [curl, http, headers, status-codes, redirects, timing, rate-limits, 429, retry-after, http2, http3, api-debugging]
symptoms:
  - "curl returns HTTP 429 Too Many Requests or a Retry-After header"
  - "curl: (22) The requested URL returned error: 404 (with --fail)"
  - "curl: (47) Maximum (50) redirects followed"
  - "need to see response headers, not just the body"
  - "response is slow: is it DNS, TCP, TLS, or the server?"
  - "401 vs 403 vs 404 confusion"
  - "HTTP 502 / 503 / 504 from a load balancer"
  - "curl exits 0 even though the API returned an error"
risk: low
---

# HTTP Debugging with curl

## When to use

Use this page to inspect what an HTTP server actually returned and where time is spent: status codes, headers, redirects, auth failures, compression, HTTP version, rate-limit headers, and per-phase timing. Commands target curl 8.x (`%header{}` needs 7.84+, `%{exitcode}`/`%{errormsg}` need 7.75+); older curl works for everything else. Connection-level failures (refused, timeout, reset, TLS) are covered by the linked pages; this page focuses on HTTP semantics.

## 30-second triage

1. Print status line and response headers without saving the body:
   ```sh
   curl -sS -o /dev/null -D - --max-time 20 https://api.example.com/health
   ```
   Healthy: `HTTP/2 200`, then headers such as `content-type`, `date`, `server`, `cache-control`. `-sS` hides the progress meter but still prints errors; `-D -` writes headers to stdout; `-o /dev/null` discards the body.
2. Print the failing status, remote address, and timing phases in one line:
   ```sh
   curl -sS -o /dev/null --max-time 20 \
     -w 'code=%{http_code} http=%{http_version} ip=%{remote_ip} dns=%{time_namelookup} conn=%{time_connect} tls=%{time_appconnect} ttfb=%{time_starttransfer} total=%{time_total} exit=%{exitcode}\n' \
     https://api.example.com/health
   ```
   Example healthy output: `code=200 http=2 ip=203.0.113.10 dns=0.012 conn=0.045 tls=0.110 ttfb=0.230 total=0.245 exit=0`
3. Decision: status 3xx -> redirects; 4xx -> request/auth/route/rate limit; 5xx -> server/gateway; a large `dns`, `conn`, `tls`, `ttfb`, or `total - ttfb` value -> the timing table below; connection failure with `code=000` -> the connection playbook or TLS page.

## Stop the bleeding

- Stop retry loops and CI jobs that are hammering a failing or rate-limited endpoint before investigating; retries turn a small outage into overload.
- On `429` or `503` with `Retry-After`, wait at least that long. Do not retry immediately; see the rate-limit section and the retries page.
- Never paste API tokens into shell commands where they land in history and `ps` output. Put headers in a `chmod 600` file and pass `-H @headers.txt`, or use `--netrc-file` for basic auth. Do not share raw `-v` or `--trace-ascii` output without removing `Authorization`, `Cookie`, and `Set-Cookie` values.
- Do not use `curl -k` / `--insecure` as a permanent workaround for certificate errors; use it only to confirm a TLS problem, then fix trust on the TLS page.
- curl does not change system state; the only cleanup risk is leaving temp files (`headers.txt`, `cookies.txt`, trace files) containing secrets.

## Root cause and investigation

### Status line and headers

```sh
curl -sS -D - -o /dev/null https://api.example.com/v1/items
curl -sS -i https://api.example.com/v1/items | head -40
```
`-D -` prints headers only; `-i` includes headers in the body stream. To inspect headers while still sending a GET, prefer `-D - -o /dev/null` over `-I`, because `-I` sends `HEAD` and some servers answer `405` or omit headers for HEAD.

Common status codes and what to check:

| Code | Meaning | Check first |
| --- | --- | --- |
| 101 | Switching Protocols | WebSocket handshake; needs HTTP/1.1 Upgrade headers |
| 200/201/204 | Success | Body/headers, `Content-Type`, `Location` |
| 301/302 | Moved (may change POST to GET) | `Location`, `-L` chain, `Cache-Control` |
| 307/308 | Temporary/permanent redirect, method preserved | `Location`, redirect loop |
| 400 | Malformed request | Query/JSON body, `Content-Type` |
| 401 | Unauthenticated | `WWW-Authenticate`, missing/expired token |
| 403 | Forbidden | Permissions, WAF, IP allowlist, or rate limit |
| 404 | Not found | Path, `Host`/vhost, or hidden existence (GitHub returns 404 for private repos) |
| 405 | Method not allowed | `Allow` header; `-I` against a GET-only route |
| 407 | Proxy authentication required | `Proxy-Authenticate`; see proxies page |
| 408 | Request timeout | Slow client/body upload, proxy timeout |
| 409 | Conflict | Concurrent edit or duplicate create |
| 413/415 | Too large / unsupported media type | Payload size, `Content-Type` |
| 422 | Validation error | Error body details |
| 429 | Too many requests | `Retry-After`, `RateLimit-*`/`X-RateLimit-*` |
| 499 | Client closed request (nginx) | Client timeout shorter than server work |
| 500 | Application error | App logs with request ID |
| 502 | Bad gateway | Backend refused/reset/invalid response, idle-timeout race |
| 503 | Service unavailable | No healthy upstream, overload, or rate limiter |
| 504 | Gateway timeout | Backend slower than proxy/LB timeout |
| 520-524 | Cloudflare origin errors | 521 refused, 522 connect timeout, 523 unreachable, 524 origin timeout |

Headers worth reading:
- Routing/identity: `Server`, `Via`, `X-Forwarded-For`, `X-Forwarded-Proto`, `X-Request-Id`, `CF-Ray`, `Age`, `Cache-Control`.
- Errors and limits: `Retry-After`, `RateLimit-Limit`, `RateLimit-Remaining`, `RateLimit-Reset`, `X-RateLimit-*`, `WWW-Authenticate`.
- Content: `Content-Type`, `Content-Length`, `Transfer-Encoding`, `Content-Encoding`, `Location`, `Alt-Svc`, `Strict-Transport-Security`.

### Redirects and virtual hosts

```sh
curl -sS -o /dev/null -L --max-redirs 10 \
  -w 'final=%{http_code} redirects=%{num_redirects} url=%{url_effective}\n' \
  https://example.com/
```
- `-L` follows `Location`; `--max-redirs` caps loops (`curl: (47)` means the cap was hit).
- `--location-trusted` forwards credentials to other hosts; avoid it.
- Test a vhost or backend before changing DNS or LB config:
  ```sh
  curl -sS --resolve api.example.com:443:203.0.113.10 https://api.example.com/health
  ```
  `--resolve` changes only the address used; TLS SNI and `Host` remain `api.example.com`. `--connect-to api.example.com:443:backend.internal:8443` does the same while changing the connection target host/port.

### Request bodies, methods, and auth

```sh
curl -sS -X POST -H 'Content-Type: application/json' \
  -d '{"name":"demo"}' https://api.example.com/v1/items
curl -sS --data-binary @payload.json -H 'Content-Type: application/json' \
  https://api.example.com/v1/items
curl -sS -F 'file=@report.pdf' https://api.example.com/v1/upload
curl -sS --netrc-file ~/.netrc https://api.example.com/v1/me
```
- `-d` implies POST; `-X POST` with no body is usually unnecessary.
- `-u user:pass` puts credentials in the process list and shell history; prefer `--netrc-file` or `-H @headers.txt` with `chmod 600`.
- Cookie jars (`-c jar -b jar`) contain session tokens; treat them as secrets.
- `--compressed` negotiates and decodes gzip/br/zstd. If a body looks truncated or a stream stalls, compare with `-H 'Accept-Encoding: identity'`.
- `-f`/`--fail` exits 22 on HTTP >= 400 but discards the body; `--fail-with-body` keeps the error body and still exits 22.

### Timing phases

| Variable | Measures | Slow when |
| --- | --- | --- |
| `time_namelookup` | DNS resolution | DNS server slow/dead; see DNS page |
| `time_connect` | TCP handshake | Network/firewall, far server, SYN drops |
| `time_appconnect` | TLS handshake (cumulative) | TLS misconfig, large chain, slow TLS; TLS page |
| `time_pretransfer` | Ready to send request | Usually close to `time_appconnect` |
| `time_starttransfer` | First byte (TTFB) | App/DB slow, LB queuing, cold start, 504 risk |
| `time_total` | Whole transfer | Large body, slow client bandwidth, streaming |
| `remote_ip`, `remote_port` | Which backend answered | Detect one bad backend behind a LB |
| `http_version` | `2`, `1.1`, `3` | Protocol mismatch, proxy downgrade |
| `ssl_verify_result` | 0 = verified | Non-zero = certificate failure (TLS page) |
| `num_connects` | New connections made | Unexpected reconnects (keepalive closed) |

Other useful write-out variables: `%{size_download}`, `%{speed_download}`, `%{url_effective}`, `%{scheme}`, `%{errormsg}`, `%{exitcode}` (curl 7.75+), and `%header{name}` (curl 7.84+) for a single response header, for example `-w '%{http_code} %header{retry-after}\n'`.

### HTTP/2 and HTTP/3

```sh
curl -V | grep -E '^(Protocols|Features):'
curl -sS --http2 -o /dev/null -w '%{http_version}\n' https://example.com/
curl -sS --http1.1 -o /dev/null -w '%{http_version}\n' https://example.com/
```
- HTTPS negotiates HTTP/2 via ALPN when available; `--http2` requests it. `--http2-prior-knowledge` is for cleartext h2c and often fails through proxies.
- `--http3` / `--http3-only` work only if curl was built with HTTP/3; otherwise curl prints `curl: option --http3-only: the installed libcurl version does not support this`. Check `Features:` from `curl -V` first. An `Alt-Svc` header advertises HTTP/3 availability but does not guarantee the network allows UDP.
- Compare `--http1.1` when a bug appears only on HTTP/2 (multiplexing, header case, `Upgrade` for WebSocket requires HTTP/1.1).

### Rate-limit headers and 429

```sh
curl -sS -o /dev/null -D - https://api.github.com/meta \
  | grep -iE '^(HTTP|retry-after|x-ratelimit|ratelimit)'
```
Typical output includes `x-ratelimit-limit`, `x-ratelimit-remaining`, `x-ratelimit-used`, `x-ratelimit-reset` (UTC epoch seconds), and `x-ratelimit-resource`. GitHub's primary limits return `403` or `429` with `x-ratelimit-remaining: 0`; secondary limits return `403` or `429` with a `retry-after` header. Other providers use IETF `RateLimit-Limit`, `RateLimit-Remaining`, `RateLimit-Reset` or vendor-specific `X-RateLimit-*` names (for example remaining-requests/reset-requests); always confirm units (seconds vs epoch vs duration string) in the provider's docs. On `429`, the `Retry-After` value is either delay-seconds or an HTTP-date.

### Trace and verbose output

```sh
curl -sS -v -o /dev/null https://api.example.com/health 2>&1 | head -40
curl -sS --trace-time --trace-ascii /tmp/curl-trace.txt -o /dev/null \
  https://api.example.com/health
```
`-v` shows DNS/connect/TLS/proxy lines and request/response headers prefixed with `>` and `<`. `--trace-ascii` shows the raw bytes sent and received. Both can expose `Authorization`, cookies, and tokens; redact before sharing. Use `curl -q` (first argument) to ignore `~/.curlrc` when debugging surprising proxy/header defaults.

## Solutions

### Safe default

1. Run the one-line diagnostic from 30-second triage and record status, `remote_ip`, and phase timings.
2. Act on the status class:
   - 2xx but wrong data: check `Content-Type`, `--compressed`, `Accept` header, and `-i` body; for JSON use `curl -sS URL | jq .`.
   - 3xx: inspect `Location` with `-D -`; follow with `-L --max-redirs 10`; check for HTTP->HTTPS loops.
   - 401/403: verify credentials from a file, scopes, and source IP; check `WWW-Authenticate`; remember 403 may be rate limiting or WAF, not only permissions.
   - 404/405: test with `--resolve` against the intended backend and compare `Host`; check method and path; try a GET with `-D - -o /dev/null`.
   - 429: read `Retry-After` and rate-limit headers, pause, then retry with backoff (see retries page).
   - 5xx: check gateway vs app logs with the request ID; test each backend directly with `--resolve`; see load balancer section in the playbook.
3. For slow responses, rerun with timing and compare:
   - same URL with `--resolve` to each backend IP;
   - `--http1.1` vs default;
   - `-4` vs `-6`;
   - without proxy (`env -u https_proxy -u HTTPS_PROXY -u all_proxy -u ALL_PROXY`).
4. Save the failing exchange safely:
   ```sh
   umask 077
   curl -sS -D /tmp/resp.headers -o /tmp/resp.body \
     --max-time 20 https://api.example.com/v1/items
   head -20 /tmp/resp.headers
   ```
   Remove these files when done; they may contain sensitive data.

### Alternatives and trade-offs

- `xh` or `httpie`: friendlier JSON/header formatting; not installed everywhere and may behave differently with proxies; curl is the baseline.
- `wget -S --spider URL`: quick header/status check; no per-phase timing variables or custom methods.
- `openssl s_client`: deeper TLS inspection (see TLS page).
- Browser DevTools / HAR export: shows cookies, CORS, browser caching, and timings including queueing; not scriptable, and HAR files contain tokens and cookies that must be sanitized.
- `printf 'GET / HTTP/1.1\r\nHost: api.example.com\r\nConnection: close\r\n\r\n' | nc api.example.com 80`: raw HTTP for checking proxies/LBs that rewrite headers; no TLS, no redirects.
- `curl --trace-ascii` vs `-v`: wire bytes vs readable summary; both can leak secrets.
- `--retry` on curl: fine for single commands and idempotent requests; not a substitute for application-level retry policy (see playbook).

## Verify the fix

```sh
curl -sS -o /dev/null -D - --max-time 20 https://api.example.com/health
curl -sS -o /dev/null --max-time 20 \
  -w 'code=%{http_code} ip=%{remote_ip} ttfb=%{time_starttransfer} total=%{time_total} verify=%{ssl_verify_result} exit=%{exitcode}\n' \
  https://api.example.com/health
```
Passing: expected 2xx status, expected `remote_ip`/`http_version`, `verify=0`, `exit=0`, timings within the service's normal range, and for APIs a body that parses (`curl -sS URL | jq -e . >/dev/null`). Re-test through the real entry point (LB/proxy) and from another network if the issue was intermittent.

## Rollback and aftercare

- curl makes no persistent change; remove temp files (`/tmp/resp.headers`, `/tmp/resp.body`, trace files, cookie jars).
- If a token was pasted into a command or shared in a trace, rotate it; shell history and process logs may retain it.
- If you changed a DNS record, proxy, LB, or nginx config as part of the fix, follow that page's rollback steps and keep the previous config backup.
- Add monitoring on status-code classes and p95/p99 TTFB per endpoint so regressions surface before users report them.

## Common mistakes

- Assuming curl exit code 0 means HTTP success: curl exits 0 on 404/500 unless you use `-f`/`--fail-with-body` or inspect `%{http_code}`.
- Using `-k` permanently to silence certificate errors.
- Using `-I` (HEAD) to test a GET endpoint and treating 405/404 as an outage.
- Retrying 400/401/403/404/422, or retrying 429 immediately without reading `Retry-After`.
- Forgetting `-L` when testing redirects, or using `--location-trusted` and leaking credentials to another host.
- Treating every 403 as a rate limit or every 404 as a missing route; check headers, auth, and backend IP.
- Putting tokens in the command line or sharing `-v` output without redaction.
- Comparing timings across HTTP/2 and HTTP/1.1, or through a proxy vs direct, without noting the difference.

## Official documentation

- [RFC Editor](https://www.rfc-editor.org/) — official protocol specifications and errata.
- [curl documentation](https://curl.se/docs/) — official curl options, errors and protocol behavior.
- [OpenSSL documentation](https://docs.openssl.org/) — official command and library reference for certificates and TLS.

## Related pages

- [DNS Resolution and Caching](./dns-resolution-and-caching.md)
- [TLS and Certificate Errors](./tls-certificate-errors.md)
- [Ports, Listeners and Host Firewalls](./ports-listeners-and-firewalls.md)
- [Proxies and NO_PROXY](./proxies-and-no-proxy.md)
- [Connection Timeouts, Retries, Load Balancers and Intermittent Failures](./connection-timeouts-retries-and-intermittent.md)
- [Packet Capture with tcpdump](./packet-capture-tcpdump.md)
