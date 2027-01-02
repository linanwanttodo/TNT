---
title: "Runtime Errors: Ports, OpenSSL, TLS, and Network"
domain: node
tags: [eaddrinuse, port-in-use, eacces, openssl, legacy-provider, err_ossl_evp_unsupported, tls, certificate, self-signed, node-extra-ca-certs, proxy, fetch-failed, emfile, enospc, network]
symptoms:
  - "Error: listen EADDRINUSE: address already in use :::3000"
  - "Error: listen EACCES: permission denied 0.0.0.0:80"
  - "Error: error:0308010C:digital envelope routines::unsupported / ERR_OSSL_EVP_UNSUPPORTED"
  - "SELF_SIGNED_CERT_IN_CHAIN / UNABLE_TO_VERIFY_LEAF_SIGNATURE / DEPTH_ZERO_SELF_SIGNED_CERT"
  - "CERT_HAS_EXPIRED / ERR_TLS_CERT_ALTNAME_INVALID / unable to get local issuer certificate"
  - "TypeError: fetch failed with cause ECONNREFUSED / ENOTFOUND / ETIMEDOUT / UND_ERR_HEADERS_TIMEOUT"
  - "EMFILE: too many open files / ENOSPC: System limit for number of file watchers reached"
  - "socket hang up / ECONNRESET / EPIPE"
  - "端口被占用 / 证书错误 / OpenSSL 报错 / fetch 失败 / 打开文件过多"
risk: medium
---

# Runtime Errors: Ports, OpenSSL, TLS, and Network

## When to use

Use this page when a running Node app fails at the network, TLS, or OS-resource layer rather than in your code: the port is already bound, OpenSSL rejects a legacy algorithm during a build or at runtime, HTTPS calls fail certificate verification behind a corporate proxy, `fetch()` rejects with a vague `TypeError: fetch failed`, or the process hits open-file and watcher limits. It covers Node 22–26 (OpenSSL 3) on Linux, macOS, and Windows. For general proxy and trust-store concepts see [Proxy and TLS Certificate Trust](../dev/proxy-and-tls-trust.md); for dev-server port issues see [Ports and Dev Servers](../dev/ports-and-dev-servers.md).

## 30-second triage

1. Print the real error code, message, and `cause` chain:

   ```js
   // save as /tmp/err.mjs and run: node /tmp/err.mjs
   try {
     await fetch('https://example.com');
   } catch (err) {
     console.error('message:', err.message);
     for (let c = err.cause; c; c = c.cause) console.error('cause:', c.code, c.message);
   }
   ```

   The top-level `fetch failed` message hides everything; the `cause` carries `ECONNREFUSED`, `ENOTFOUND`, `CERT_HAS_EXPIRED`, `UNABLE_TO_VERIFY_LEAF_SIGNATURE`, `UND_ERR_CONNECT_TIMEOUT`, and similar codes.

2. Classify by error string:

   | Error signature | Group |
   | --- | --- |
   | `listen EADDRINUSE: address already in use :::3000` | Port conflict |
   | `listen EACCES: permission denied 0.0.0.0:80` | Privileged port or permissions |
   | `ERR_OSSL_EVP_UNSUPPORTED`, `error:0308010C:digital envelope routines::unsupported` | OpenSSL 3 legacy algorithm |
   | `SELF_SIGNED_CERT_IN_CHAIN`, `UNABLE_TO_VERIFY_LEAF_SIGNATURE`, `DEPTH_ZERO_SELF_SIGNED_CERT`, `CERT_HAS_EXPIRED`, `ERR_TLS_CERT_ALTNAME_INVALID` | TLS trust or certificate |
   | `fetch failed`, `ECONNREFUSED`, `ENOTFOUND`, `EAI_AGAIN`, `ETIMEDOUT`, `socket hang up`, `ECONNRESET` | Connectivity, DNS, or proxy |
   | `EMFILE: too many open files`, `ENOSPC: System limit for number of file watchers reached` | OS resource limits |

3. Run the matching read-only check from **Root cause and investigation** before changing anything.

## Stop the bleeding

- Do not set `NODE_TLS_REJECT_UNAUTHORIZED=0` or `npm config set strict-ssl false` to "make HTTPS work". Both disable certificate verification process-wide or tool-wide; use them only for a single diagnostic run, never in committed config, CI, or production.
- Do not add `NODE_OPTIONS=--openssl-legacy-provider` permanently to `.npmrc`, CI, or production start scripts; fix the tool that needs MD4 instead.
- Do not run `pkill node`, `killall node`, or `fuser -k 3000/tcp` on a shared machine; identify the PID first and stop it gracefully (`kill <PID>`), using `kill -9` only after confirming it is yours (**DANGER:** no cleanup, may corrupt writes).
- Do not `chmod 777` files, keys, or directories to get past `EACCES`; fix ownership or move the file.
- Capture evidence before restarting: `curl -v https://host/` (or `openssl s_client`) output, the full error with `cause`, and the listening socket list.

## Root cause and investigation

### Port already in use (`EADDRINUSE`)

```text
Error: listen EADDRINUSE: address already in use :::3000
```

Find the listener, read-only:

```sh
ss -ltnp 'sport = :3000'                          # Linux
lsof -nP -iTCP:3000 -sTCP:LISTEN                  # macOS / Linux alternative
netstat -ano | findstr :3000                      # Windows, then: tasklist /FI "PID eq <PID>"
```

Common causes: an orphaned dev server from a closed terminal or IDE task; another project using the same default port (3000, 5173, 8080, 5000); a Docker-published port (`docker ps --format 'table {{.Names}}\t{{.Ports}}' | rg ':3000'`, stop the container instead of the proxy process); an IPv4/IPv6 mismatch (`:::3000` is an IPv6 wildcard socket that usually also accepts IPv4, while `127.0.0.1:3000` and `0.0.0.0:3000` conflict differently). Bind explicitly with `server.listen(3000, '127.0.0.1')` when only local access is needed. `TIME_WAIT` sockets rarely block a bind because servers set `SO_REUSEADDR`; `ss -tan state time-wait | rg ':3000'` with no `LISTEN` usually means the port is free.

`EACCES` on ports below 1024 (`listen EACCES: permission denied 0.0.0.0:80`): Linux requires root or `CAP_NET_BIND_SERVICE` for privileged ports. Use a reverse proxy (nginx, Caddy) on 80/443 forwarding to Node on a high port, grant the capability to the Node binary (`sudo setcap 'cap_net_bind_service=+ep' "$(readlink -f "$(command -v node)")"` — reapply after Node upgrades), or set `AmbientCapabilities=CAP_NET_BIND_SERVICE` in the systemd unit. Prefer the proxy.

### OpenSSL 3 legacy algorithms (`ERR_OSSL_EVP_UNSUPPORTED`)

Node 17+ ships OpenSSL 3, which moves MD4, RC4, DES, and other legacy algorithms into the optional legacy provider. Old tooling that hashes with MD4 fails:

```text
Error: error:0308010C:digital envelope routines::unsupported
  opensslErrorStack: [ 'error:03000086:digital envelope routines::initialization error' ],
  library: 'digital envelope routines',
  reason: 'unsupported',
  code: 'ERR_OSSL_EVP_UNSUPPORTED'
```

Confirm with a one-liner: `node -e "console.log(require('crypto').createHash('md4').update('x').digest('hex'))"`. The classic sources are webpack 4 (and webpack 5 before 5.61), older Vue CLI/CRA setups, and custom code calling `crypto.createHash('md4')`. Fix the cause: upgrade webpack to 5.61+ (default `hashFunction` is `xxhash64`) or set `output.hashFunction: 'xxhash64'`, upgrade the build framework, or replace MD4 with SHA-256. To unblock a legacy build temporarily:

```sh
NODE_OPTIONS=--openssl-legacy-provider npm run build
node --openssl-legacy-provider old-script.js
```

Both flags work on Node 24 (verified), but they weaken crypto defaults and fail on FIPS-hardened or minimal OpenSSL builds; keep them out of production and CI configuration. `--openssl-config=/path/openssl.cnf` is the alternative when you must enable specific legacy algorithms through an OpenSSL config file.

### TLS and certificate errors

Node uses its own bundled Mozilla CA store by default; it does not read the OS trust store unless you ask it to. Corporate TLS inspection proxies, antivirus HTTPS scanners, and self-signed internal services therefore fail:

| Error code | Meaning |
| --- | --- |
| `SELF_SIGNED_CERT_IN_CHAIN` | A self-signed or private root CA is in the chain (typical corporate proxy) |
| `UNABLE_TO_VERIFY_LEAF_SIGNATURE` | Missing intermediate or root certificate |
| `DEPTH_ZERO_SELF_SIGNED_CERT` | The server certificate itself is self-signed |
| `CERT_HAS_EXPIRED` | Server or intermediate certificate expired (check the system clock too) |
| `ERR_TLS_CERT_ALTNAME_INVALID` | Hostname does not match certificate SANs (use the exact hostname or fix the cert) |
| `unable to get local issuer certificate` | CA not trusted by Node's store (often appears in `openssl s_client`) |

Inspect what the server actually sends:

```sh
openssl s_client -connect api.example.com:443 -servername api.example.com -showcerts </dev/null 2>/dev/null | head -40
curl -v https://api.example.com/ 2>&1 | head -30
```

If `curl` succeeds and Node fails, curl is using the OS trust store while Node is not. Fixes, in order of preference:

1. Trust the corporate or internal root CA explicitly for Node: `export NODE_EXTRA_CA_CERTS=/etc/ssl/certs/corp-root-ca.pem`. It must point to a PEM **file** (not a directory), is read once at startup, and extends Node's bundled CAs. Set it in the service environment before launching Node; setting it inside the app is too late. For npm, `npm config set cafile /path/corp-root-ca.pem` (npm also honors `NODE_EXTRA_CA_CERTS`).
2. Use the OS trust store instead of Node's bundle: `node --use-system-ca app.js` (Node 23.8+/24, verified in Node 24.15), `NODE_USE_SYSTEM_CA=1 node app.js` (Node 22.19+/24.6+), or `node --use-openssl-ca app.js` (OpenSSL's default CA locations). On Windows and macOS, `--use-system-ca` reads the OS certificate store where corporate CAs are usually installed.
3. Pass the CA directly in code: `https.Agent({ ca: fs.readFileSync('/path/ca.pem') })`, `tls.connect({ ca })`, or `undici` `Agent({ connect: { ca } })`. Explicit and testable, but every client must be updated.

**DANGER:** `NODE_TLS_REJECT_UNAUTHORIZED=0`, `rejectUnauthorized: false`, and `npm config set strict-ssl false` disable verification entirely, exposing every request to interception. Use only for a one-off diagnostic command, never as a committed or service-level setting.

### Proxy, DNS, and `fetch failed`

- Node's `fetch` (undici) does not honor `HTTP_PROXY`/`HTTPS_PROXY`/`NO_PROXY` by default on older Node. On Node 24, pass `--use-env-proxy` or set `NODE_USE_ENV_PROXY=1` so `fetch` and `http` read those variables; on older Node, install `undici` and use `EnvHttpProxyAgent` as the dispatcher. npm reads its own `proxy`, `https-proxy`, and `noproxy` config plus the environment; `curl` reads the environment. That is why one tool works and another fails behind the same proxy.
- Always set `NO_PROXY` for internal hosts and localhost (`NO_PROXY=localhost,127.0.0.1,.internal.example.com`), otherwise internal requests go to the proxy and fail with `ECONNREFUSED` or 502/503.
- `cause.code = 'ENOTFOUND'` or `'EAI_AGAIN'`: DNS failed or timed out; test with `getent hosts api.example.com` or `nslookup` (see [DNS Resolution and Caching](../network/dns-resolution-and-caching.md)). `ECONNREFUSED`: nothing is listening at that host/port or a firewall rejects it. `ETIMEDOUT` / `UND_ERR_CONNECT_TIMEOUT`: packets dropped (firewall, security group, wrong IP family; compare `curl -4` and `curl -6`).
- `UND_ERR_HEADERS_TIMEOUT` / `HeadersTimeoutError`: the server accepted the connection but sent no headers within undici's default 300 seconds. Fix the server or use a custom `undici` `Agent({ headersTimeout, bodyTimeout, connectTimeout })` as the `dispatcher`.
- `socket hang up`, `ECONNRESET`, `EPIPE`: the peer closed the connection mid-request (server crash or restart, idle keep-alive timeout, proxy limit, writing to a closed socket). Check server logs at that timestamp and retry idempotent requests.

### OS resource limits (`EMFILE`, `ENOSPC` watchers)

```text
Error: EMFILE: too many open files, open '/app/data/file-1234'
Error: ENOSPC: System limit for number of file watchers reached, watch '/app/src'
```

```sh
ulimit -n                                   # current soft limit
ulimit -Hn                                  # hard limit
cat /proc/sys/fs/inotify/max_user_watches   # Linux watcher limit
cat /proc/sys/fs/inotify/max_user_instances
```

- `EMFILE`: the process opened more file descriptors than its `ulimit -n`. Raise it for the shell (`ulimit -n 65536`), systemd (`LimitNOFILE=65536`), or Docker (`--ulimit nofile=65536:65536`), then fix the leak: unclosed files, sockets, or database connections; dev watchers (`--watch`, Vite, webpack, nodemon) multiply descriptors on large trees.
- `ENOSPC` watchers (Linux inotify): raise `fs.inotify.max_user_watches` and `max_user_instances` via `/etc/sysctl.d/` (`sudo sysctl -w fs.inotify.max_user_watches=524288` is temporary), or exclude `node_modules`, `dist`, and `.git` from watching.
- `ENOSPC: no space left on device`: check `df -h` and `df -i` (inode exhaustion) before deleting anything; see [Disk Space, Inodes, and Mounts](../linux/disk-space-inodes-mounts.md).

## Solutions

### Safe default

1. Port conflict: identify the exact listener, stop it gracefully, or choose another port for the current run:

   ```sh
   ss -ltnp 'sport = :3000'                 # confirm PID belongs to your app
   kill <PID>                               # SIGTERM; wait a few seconds
   PORT=3001 npm run dev                    # or configure your app's PORT env var
   ```

   Add a `SIGTERM`/`SIGINT` handler that calls `server.close()` so restarts release the port promptly. For privileged ports, put nginx/Caddy in front instead of running Node as root.

2. OpenSSL legacy error: upgrade the build tool (webpack 5.61+, current Vite, current framework CLI). If that is impossible today, limit the workaround to the single command (`NODE_OPTIONS=--openssl-legacy-provider npm run build`) and track the upgrade as a task.

3. Certificate error behind a corporate proxy: obtain the corporate root CA in PEM format from IT, install it in the OS trust store, then run Node with `--use-system-ca` (Node 24) or set `NODE_EXTRA_CA_CERTS=/path/corp-root-ca.pem` in the service environment. For npm, also set `npm config set cafile /path/corp-root-ca.pem` if `npm ping` still fails.

4. Proxy: set `HTTPS_PROXY`, `HTTP_PROXY`, and `NO_PROXY` consistently for the process; on Node 24 add `--use-env-proxy` (or `NODE_USE_ENV_PROXY=1`) so `fetch` honors them; on older Node use an undici `EnvHttpProxyAgent` dispatcher. Verify with `curl -v` and a small `node -e "fetch(...)"` script.

5. Resource limits: raise `ulimit -n` / `LimitNOFILE` and inotify limits, then find and close leaked handles. Restart watchers after raising inotify limits.

### Alternatives and trade-offs

- **Reverse proxy instead of privileged ports**: nginx/Caddy/Envoy listens on 80/443 and proxies to Node on 3000. Extra moving part, but no root Node process, no `setcap` reapplication after upgrades, and TLS termination in one place.
- **`setcap` or systemd `AmbientCapabilities=CAP_NET_BIND_SERVICE`**: lets Node bind low ports without root; capabilities are lost when Node is upgraded or replaced, while systemd unit capabilities are more durable.
- **`NODE_EXTRA_CA_CERTS` vs `--use-system-ca`**: the env var adds one specific CA and works on every supported Node; `--use-system-ca` follows OS trust-store updates automatically but needs Node 23.8+/24 and may trust more roots than you want on a shared machine.
- **`--openssl-legacy-provider` vs upgrading**: the flag is a one-line unblock; upgrading removes weak algorithms. The legacy provider may be unavailable in FIPS mode or custom OpenSSL builds.
- **Custom `undici` Agent**: per-service timeouts, CA, and proxy settings without touching global env; more code to maintain, so keep it in one shared HTTP client module.
- **`UV_THREADPOOL_SIZE`**: raising it (default 4) helps when async fs/crypto/DNS calls queue behind each other; it does not fix CPU-bound JS or network latency.

## Verify the fix

```sh
ss -ltnp 'sport = :3000' || true
curl -fsS http://127.0.0.1:3000/health && echo "http ok"
node --use-system-ca -e "fetch('https://api.example.com').then(r=>console.log('tls ok', r.status)).catch(e=>{console.error(e.cause||e);process.exit(1)})"
npm ping
rg -n "openssl-legacy-provider|NODE_TLS_REJECT_UNAUTHORIZED|strict-ssl" package.json .npmrc 2>/dev/null || echo "no insecure workarounds"
```

Passing result: the port is bound by your process or is free, HTTPS requests succeed without disabling verification, `npm ping` reports success, and no insecure workaround flags remain in committed configuration.

## Rollback and aftercare

- Remove temporary environment variables (`NODE_EXTRA_CA_CERTS`, `NODE_OPTIONS`, `HTTPS_PROXY`) from the shell or service file if they did not help, and restart the service so the old environment is restored.
- Revert temporary npm settings (`npm config delete cafile`, `npm config delete strict-ssl`) if they caused new failures; check `npm config list`.
- Undo `setcap` with `sudo setcap -r "$(readlink -f "$(command -v node)")"` if you switch to a reverse proxy.
- Aftercare: record required proxy variables, CA paths, and port assignments in the service unit or deployment manifest (not in a personal shell profile); add a startup health check that calls the critical upstream once; keep OpenSSL tooling upgrades on the maintenance calendar.

## Common mistakes

- Setting `NODE_TLS_REJECT_UNAUTHORIZED=0` in a Dockerfile or CI variable to get past a corporate proxy; every HTTPS call silently becomes interceptable.
- Copying `NODE_EXTRA_CA_CERTS` as a directory path or a DER file; Node expects a PEM bundle file, and setting it inside JavaScript after startup is too late.
- Leaving `NODE_OPTIONS=--openssl-legacy-provider` in CI or production long after upgrading webpack.
- Killing every Node process with `pkill node` and taking down an IDE language server or another project's server.
- Running Node as root or `chmod 777`-ing directories to bind port 80.
- Assuming `fetch` honors `HTTPS_PROXY` without `--use-env-proxy` / `NODE_USE_ENV_PROXY=1` (or an undici proxy dispatcher).
- Raising `ulimit -n` without looking for leaked sockets, files, or database connections; the leak returns under load.

## Official documentation

- [Node.js: Errors](https://nodejs.org/api/errors.html) — system error codes (`EADDRINUSE`, `EACCES`, `EMFILE`, `ENOSPC`, TLS codes) and Node-specific error classes.
- [Node.js: TLS (SSL)](https://nodejs.org/api/tls.html) — certificate verification, `ca`, `rejectUnauthorized`, and TLS client options.
- [Node.js: Command-line API](https://nodejs.org/api/cli.html) — `--use-system-ca`, `--use-openssl-ca`, `--openssl-legacy-provider`, `--use-env-proxy`, and `NODE_OPTIONS` rules.

## Related pages

- [Proxy and TLS Certificate Trust](../dev/proxy-and-tls-trust.md)
- [Ports and Dev Servers](../dev/ports-and-dev-servers.md)
- [Processes, Signals, and Ports](../linux/processes-signals-ports.md)
- [Files, Permissions, and ACLs](../linux/files-permissions-acl.md)
- [HTTP Debugging with curl](../network/http-debugging-with-curl.md)
- [TypeScript, Vite, and webpack Build Errors](./typescript-vite-webpack-build-errors.md)
- [Debugging, Profiling, Heap, and Memory Problems](./debugging-profiling-and-memory.md)
