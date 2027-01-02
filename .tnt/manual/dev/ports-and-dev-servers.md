---
title: Ports and Dev Servers
domain: dev
tags: [ports, eaddrinuse, dev-server, vite, nextjs, webpack, localhost, ipv6, inotify, hmr, lsof, ss, docker, firewall]
symptoms:
  - "Error: listen EADDRINUSE: address already in use :::3000"
  - "OSError: [Errno 98] Address already in use or listen tcp :8080: bind: address already in use"
  - "Port 5173 is in use, trying another one... (and OAuth redirect or CORS breaks)"
  - "curl: (7) Failed to connect to localhost port 3000 / browser ERR_CONNECTION_REFUSED"
  - "ENOSPC: System limit for number of file watchers reached, watch '/path'"
  - "dev server unreachable from phone or LAN IP; 502 Bad Gateway from dev proxy; HMR websocket fails"
  - "docker: Bind for 0.0.0.0:3000 failed: port is already allocated"
risk: low
---

# Ports and Dev Servers

## When to use

A dev server refuses to start because a port is taken, starts but is unreachable, is reachable on `127.0.0.1` but not `localhost` (or the reverse), cannot be opened from another device, breaks HMR websockets, or hits file-watcher limits. This page helps you find which process owns a port, stop it safely, choose bind addresses deliberately, and keep dev servers from leaking across terminals, worktrees, and containers.

## 30-second triage

1. Find the listener on the port (replace `3000`):
   ```sh
   ss -ltnp 'sport = :3000'          # Linux: userspace process names (same user or root)
   lsof -nP -iTCP:3000 -sTCP:LISTEN  # Linux and macOS
   ```
   Expected when free: header only (no rows). When taken: `Local Address:Port` shows `127.0.0.1:3000`, `0.0.0.0:3000`, or `[::]:3000`, and `Process` shows `users:(("node",pid=12345,fd=23))`. If `Process` is empty, rerun with `sudo` or inspect `lsof`/`fuser`.
2. Identify the process before touching it:
   ```sh
   ps -fp <PID>
   readlink /proc/<PID>/cwd            # Linux: which project it serves
   tr '\0' ' ' < /proc/<PID>/cmdline; echo
   ```
3. Test IPv4 and IPv6 separately:
   ```sh
   curl -sS -o /dev/null -w '127.0.0.1: %{http_code}\n' http://127.0.0.1:3000/
   curl -sS -o /dev/null -w 'localhost: %{http_code}\n' http://localhost:3000/
   curl -g -sS -o /dev/null -w '::1: %{http_code}\n' 'http://[::1]:3000/'
   ```
   `127.0.0.1` works while `localhost` fails means the server is bound to IPv4 only and `localhost` resolved to `::1` first. The reverse means an IPv6-only bind.

## Stop the bleeding

Confirm the PID belongs to your dev server, then stop it gracefully:

```sh
kill <PID>            # SIGTERM: lets the server clean up
sleep 2
kill -0 <PID> 2>/dev/null && echo "still running" || echo "stopped"
```

Only if the process ignores SIGTERM and you confirmed it is yours:

```sh
kill -9 <PID>         # DANGER: no cleanup; may corrupt dev databases, lockfiles, or uploads in progress
```

**DANGER:** never run `pkill node`, `killall node`, `pkill python`, or `sudo fuser -k 3000/tcp` on a shared machine without checking what they match. They kill unrelated editors, language servers, notebooks, and other projects' servers. Never kill PID 1 or a process you cannot identify; if the listener belongs to a system service, use `systemctl status <unit>` and `sudo systemctl stop <unit>`.

If a Docker container publishes the port, stop the container rather than killing the proxy process:

```sh
docker ps --format 'table {{.Names}}\t{{.Ports}}' | rg ':3000'
docker stop <container>    # DANGER: use rm -f only for disposable containers
```

## Root cause and investigation

### Why the port is taken

- An orphaned dev server from a closed terminal tab, IDE task, or `nohup npm run dev &` keeps running after the shell exits.
- Another project uses the same default port (3000, 5173, 8000, 8080, 5000, 4321, 4200).
- A previous run crashed without releasing the listener, or a supervisor (nodemon, PM2, systemd) restarted it.
- `TIME_WAIT` sockets rarely block a new bind on Linux because servers set `SO_REUSEADDR`; if `ss -tan state time-wait | rg ':3000'` shows entries but no `LISTEN`, the port is usually actually free.
- A container publishes `0.0.0.0:3000` to the host; the host listener is `docker-proxy` or the container runtime, not your Node process.
- Ports below 1024 require root or `CAP_NET_BIND_SERVICE`; `EACCES` / `permission denied` on port 80 or 443 is a privilege issue, not a conflict.

### Why `localhost` and `127.0.0.1` differ

`localhost` resolves to both `127.0.0.1` and `::1`, with `::1` first on many systems. Node.js 17+ no longer reorders DNS results, so a server bound only to `127.0.0.1` is unreachable as `http://localhost` from Node `fetch`/`http`, while browsers may fall back. A server bound to `::` on Linux usually accepts IPv4-mapped connections too (check `ss -ltnp`: `[::]:3000` vs `[::1]:3000`). Choose one convention and use it consistently in browser URLs, API base URLs, OAuth redirect URIs, and cookie domains:

- Bind to `127.0.0.1` and open `http://127.0.0.1:3000`.
- Or bind to `0.0.0.0` / `::` and open `http://localhost:3000` (works for both families; also exposes the server on the LAN unless firewalled).

### Why other devices cannot reach the server

1. The server binds to loopback only (`127.0.0.1` or `::1`). Check `ss -ltnp 'sport = :3000'`: `127.0.0.1:3000` is local-only; `0.0.0.0:3000` or `*:3000` accepts LAN connections.
2. Host firewall blocks the port. Check `sudo ufw status` (Ubuntu), `sudo firewall-cmd --list-all` (Fedora/RHEL), or `sudo iptables -L -n`. Open only to your local subnet while testing, and remove the rule afterwards.
3. Wrong address: find the LAN IP with `ip -4 addr show` or `hostname -I`; guest Wi-Fi and VPN often isolate clients or change the route.
4. Cloud VM or container: security groups, NAT, or `-p 127.0.0.1:3000:3000` restrict access.
5. Dev server host checks: recent Vite (`server.allowedHosts`) and Next.js (`allowedDevOrigins`) reject unknown `Host` headers to prevent DNS rebinding. Add only the specific hostname you use; never set `allowedHosts: true` on an untrusted network.

### HMR, websockets, and proxies

- Vite HMR uses a websocket on the dev server port. Behind a reverse proxy or container port mapping, set `server.hmr.clientPort` and `server.hmr.host` so the browser connects to the public port.
- Webpack Dev Server and Vite reject cross-origin dev requests unless the host is allowed (`allowedHosts`, `server.cors`). Configure explicit origins instead of `*`.
- A `502 Bad Gateway` from a local reverse proxy (nginx, Caddy, Traefik) usually means the upstream port in the proxy config differs from the port the app actually bound, or the app bound to `127.0.0.1` inside a container while the proxy connects from outside.
- Service workers or aggressive browser caching can serve an old bundle after the server changed ports; unregister the service worker or use a private window.

### File watcher and file descriptor limits

```sh
cat /proc/sys/fs/inotify/max_user_watches /proc/sys/fs/inotify/max_user_instances
ulimit -n
```

- `ENOSPC: System limit for number of file watchers reached, watch '/path/to/repo'` (webpack, Vite, nodemon, Jest): inotify watches are exhausted. Large monorepos, `node_modules`, and multiple editors each consume watches. The limit is per user, so other users or containers do not affect it, but multiple IDE windows do.
- `EMFILE: too many open files`: raise `ulimit -n` in the shell before starting the dev server (`ulimit -n 8192`), or raise the hard limit in `/etc/security/limits.conf` for the user.
- WSL2 projects under `/mnt/c` generate heavy watcher and filesystem overhead; keep repositories in the Linux home directory (`~/code`).

## Solutions

### Safe default

1. Find and stop the owner cleanly:
   ```sh
   ss -ltnp 'sport = :3000'
   ps -fp <PID>
   kill <PID>
   ```
   If the listener is a systemd service you own, `systemctl --user stop <unit>` or `sudo systemctl stop <unit>`.
2. If you need both servers running, change the port explicitly instead of letting the framework silently pick the next one:
   ```sh
   PORT=3001 npm run dev
   pnpm exec vite --port 5174 --strictPort
   python3 -m http.server 8001 --bind 127.0.0.1
   go run ./cmd/server -addr 127.0.0.1:8081
   ```
   In Vite, set `server.strictPort: true` so a taken port fails loudly instead of shifting and breaking OAuth callbacks, CORS allowlists, and stored redirect URLs. In Next.js use `next dev -p 3001`; check the framework's `PORT` support.
3. Bind deliberately for the access you need:
   - Local only: `127.0.0.1` (safest on shared or public networks).
   - LAN or phone testing: `0.0.0.0` (Vite `--host 0.0.0.0`, Next `-H 0.0.0.0`, Flask `--host 0.0.0.0`, Django `runserver 0.0.0.0:8000`), plus a temporary firewall rule scoped to your subnet. Do not do this on public Wi-Fi; dev servers often have no authentication.
   - Multiple instances on one port on Linux: bind different loopback addresses in `127.0.0.0/8` (`127.0.0.2:3000`, `127.0.0.3:3000`) with `--host 127.0.0.2`. macOS needs `sudo ifconfig lo0 alias 127.0.0.2` first.
4. Keep processes from leaking:
   - Stop dev servers with `Ctrl+C`; avoid `nohup npm run dev &` without a cleanup plan.
   - For background starts, record the PID (`echo $! > .dev.pid`) and stop with `kill "$(cat .dev.pid)"`; add `.dev.pid` to `.gitignore`.
   - In scripts, clean up children on exit: `trap 'kill 0' EXIT` before starting the server.
   - Prefer one terminal or process manager per project; check `jobs -l` for forgotten background jobs.
5. Raise inotify limits permanently only when needed:
   ```sh
   printf 'fs.inotify.max_user_watches=524288\nfs.inotify.max_user_instances=512\n' | \
     sudo tee /etc/sysctl.d/99-inotify.conf
   sudo sysctl --system
   sysctl fs.inotify.max_user_watches fs.inotify.max_user_instances
   ```
   Trade-off: kernel memory grows with watches; raise to a measured value, not an arbitrary huge one. For WSL2 or network filesystems where inotify does not work, polling (`CHOKIDAR_USEPOLLING=true`, Vite `server.watch.usePolling: true`) is a fallback at the cost of CPU.

### Alternatives and trade-offs

- **Let the OS pick a port** (`PORT=0`, `listen(0)`), then read the printed port. Good for parallel test servers and previews; requires the caller to parse the assigned port.
- **`fuser -k 3000/tcp` or `npx kill-port 3000`**: one-command cleanup that kills whatever owns the port. **DANGER:** no confirmation of what gets killed; use only when you are certain the port belongs to your own dev server.
- **`systemd-run --user --unit=devserver --working-directory="$PWD" npm run dev`**: managed lifecycle with `systemctl --user stop devserver` and logs in the journal. More setup, but no orphaned servers after closing the terminal.
- **Reverse proxy (Caddy, nginx) with local HTTPS**: gives stable `https://project.test` URLs, avoids port collisions, and matches production headers. Requires host entries or a local DNS resolver and certificates (for example `mkcert` for a local CA).
- **`mkcert` for local HTTPS**: `mkcert -install && mkcert localhost 127.0.0.1 ::1` creates a locally trusted certificate. The local CA is trusted by browsers on that machine only; remove it with `mkcert -uninstall` when no longer wanted.
- **Tunnel tools** (cloudflared, ngrok, SSH remote forwarding) for webhook and phone testing: expose the dev server without opening the LAN. Treat any tunnel URL as public; enable auth or a random subdomain and stop the tunnel when finished.
- **Docker port mapping**: `-p 3001:3000` maps host port 3001 to container port 3000. Avoid `-p 3000:3000` if a host dev server already uses 3000; check `docker ps` before starting.

## Verify the fix

```sh
ss -ltnp 'sport = :3000'                     # only your expected listener, or no rows
curl -sS -o /dev/null -w 'ipv4: %{http_code}\n' http://127.0.0.1:3000/
curl -sS -o /dev/null -w 'localhost: %{http_code}\n' http://localhost:3000/
curl -sS -o /dev/null -w 'lan: %{http_code}\n' "http://$(hostname -I | awk '{print $1}'):3000/"
sysctl fs.inotify.max_user_watches            # raised value persisted
```

Passing result: the port is owned by the expected process (or free), both IPv4 and `localhost` return the app's status code (200, 302, or 401 as designed), the LAN address responds only if you intended LAN exposure, and the dev server starts without `EADDRINUSE` or `ENOSPC` and hot-reloads after editing a file. For HMR, open browser devtools, edit a source file, and confirm the websocket stays connected and the page updates without a full reload.

## Rollback and aftercare

- Restart any service you stopped by accident (`sudo systemctl start <unit>` or your normal start command).
- Remove temporary firewall rules (`sudo ufw delete allow 3000/tcp`, or the matching `firewall-cmd --remove-port=3000/tcp`), stop tunnels, and stop extra dev servers you started.
- If you changed sysctl settings, delete `/etc/sysctl.d/99-inotify.conf` and run `sudo sysctl --system` to return to the distribution defaults; verify with `sysctl fs.inotify.max_user_watches`.
- Remove `.dev.pid`, temporary logs, and local certificates (`mkcert -uninstall` removes the local CA from the trust store) when the task is done.
- Remove `strictPort`, `allowedHosts`, `host`, or proxy changes from config if they were only for a one-off test, and check `git status` for stray config edits.

## Common mistakes

- Running `pkill -f node`, `pkill -f python`, or `killall node`, which kills editors, language servers, and other projects.
- Reaching for `kill -9` before trying `kill` and before confirming the PID.
- Running `sudo npm run dev` to "fix" a permission error on port 80; files and caches end up owned by root.
- Binding `0.0.0.0` on public Wi-Fi and exposing an unauthenticated dev server with source maps and debug endpoints.
- Ignoring Vite's silent port increment and then debugging broken OAuth redirects or CORS for an hour.
- Mixing `localhost` in the browser with `127.0.0.1` in API config (cookies, CORS origins, and OAuth redirect URIs treat them as different hosts).
- Setting `allowedHosts: true` or disabling the Host check to make a tunnel work instead of listing the tunnel hostname.
- Raising `fs.inotify.max_user_watches` to millions without checking whether the real problem is a `node_modules` tree being watched or a WSL `/mnt/c` checkout.
- Leaving `nohup npm run dev &` servers running for days and later wondering why ports and CPU are consumed.

## Official documentation

- [GNU Make manual](https://www.gnu.org/software/make/manual/) — official Makefile syntax and build behavior.
- [curl documentation](https://curl.se/docs/) — official curl command and library documentation.
- [Official documentation hub](../official-docs/INDEX.md) — curated official links for every toolchain.

## Related pages

- [Debuggers, Profilers, and IDE Diagnostics](./debuggers-profilers-and-ide-diagnostics.md)
- [Environment Variables and .env Files](./env-vars-and-dotenv.md)
- [Proxy and TLS Certificate Trust](./proxy-and-tls-trust.md)
- [PATH and Version Managers](./path-and-version-managers.md)
