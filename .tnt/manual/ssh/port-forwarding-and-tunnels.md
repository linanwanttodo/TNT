---
title: Port Forwarding, SOCKS, and Reverse Tunnels
domain: ssh
tags: [ssh, port-forwarding, tunnel, local-forward, remote-forward, dynamic-forward, socks, gatewayports, allowtcpforwarding, autossh, systemd, unix-socket]
symptoms:
  - "channel 2: open failed: connect failed: Connection refused"
  - "channel 3: open failed: administratively prohibited: open failed"
  - "bind [127.0.0.1]:8080: Address already in use"
  - "Warning: remote port forwarding failed for listen port 9000"
  - "ssh -L tunnel not working / connection refused on local port"
  - "Remote forward is not reachable from other hosts (GatewayPorts)"
  - "Allocated port N for remote forward"
risk: medium
---

# Port Forwarding, SOCKS, and Reverse Tunnels

## When to use

Use this page to reach a service that is only accessible from a remote host (`-L`), to expose a local service to a remote host (`-R`), to browse or run CLI tools through a SOCKS proxy (`-D`), to forward Unix sockets, and to make tunnels survive disconnects. It also covers why a tunnel fails with `connect failed`, `administratively prohibited`, `Address already in use`, or `remote port forwarding failed`.

## 30-second triage

1. Write down the direction before running anything: `-L` listens on the **client** and connects to the destination **from the server**; `-R` listens on the **server** and connects to the destination **from the client**; `-D` listens on the client as a SOCKS proxy and resolves/connects **from the server**.
2. Check the listener on the side where it should exist: `ss -tlnp | grep -E ':(5433|8080|9000|1080)\b'` (Linux), `lsof -nP -iTCP:8080 -sTCP:LISTEN` (macOS), or `netstat -ano | findstr :8080` (Windows). Healthy: `127.0.0.1:PORT` owned by `ssh` (local/dynamic) or `sshd` (remote).
3. Run the tunnel with `-v` (no `-N` only if you want a shell) and read the forwarding lines:
   ```sh
   ssh -v -N -L 127.0.0.1:8080:localhost:80 deploy@server
   ```
   Expected: `debug1: Local forwarding listening on 127.0.0.1 port 8080.` For a remote forward: `debug1: Remote connections from LOCALHOST:9000 forwarded to local address localhost:3000`.
4. On the server, check policy: `sudo sshd -T | grep -Ei '^(allowtcpforwarding|gatewayports|permitopen|permitlisten|disableforwarding|allowstreamlocalforwarding) '`.
5. Test end to end from the listener side: `curl -fsS http://127.0.0.1:8080/health` or `nc -vz 127.0.0.1 5433`.

Decision: no listener -> local bind failed or forwarding disabled; listener exists but `connect failed: Connection refused` -> the destination refused from the connecting side; `administratively prohibited` -> server or `authorized_keys` policy; remote listener works locally on the server but not from other machines -> `GatewayPorts`.

## Stop the bleeding

- Close tunnels when finished. Do not bind internal databases or admin ports to `0.0.0.0` "to make it work".
- Never set `GatewayPorts yes` on an internet-facing host without a firewall allowlist and strong authentication; `GatewayPorts clientspecified` plus an explicit `127.0.0.1` bind is the safe default, and `no` (the default) forces remote forwards to loopback.
- Stop a foreground tunnel with Ctrl-C. For a background `-fN` tunnel use `ssh -O exit host` when multiplexed, or find the exact PID with `pgrep -af 'ssh .*-[LRD]'` and `kill <pid>`. Do not use `pkill -f ssh`; it kills your interactive sessions too.
- If a local port is already in use: `sudo ss -tlnp | grep :8080` (or `lsof -nP -iTCP:8080 -sTCP:LISTEN`) identifies the owner; stop the stale tunnel or choose another local port.
- If a publicly exposed tunnel is abused: stop it, rotate credentials for the exposed service, and review its access logs and server auth logs.

## Root cause and investigation

### Direction and address resolution

- `-L [bind:]lport:host:hostport` — client listens on `bind:lport`; for each connection the SSH server connects to `host:hostport`. `host` is resolved **on the server**, so `localhost` means the server itself. Example: `-L 127.0.0.1:5433:db.internal:5432`.
- `-R [bind:]rport:host:hostport` — server listens on `bind:rport`; for each connection the SSH client connects to `host:hostport`. `host` is resolved **on your machine**, so `localhost:3000` means your laptop. Example: `-R 127.0.0.1:9000:localhost:3000`.
- `-D [bind:]port` — client listens as a SOCKS4/SOCKS5 proxy; destinations are resolved and connected from the server. `curl --socks5-hostname` sends DNS through the proxy; `--socks5` resolves locally and can leak internal names.
- `-L local.sock:remote.sock` / `-R remote.sock:local.sock` — Unix-domain socket forwarding. Client `StreamLocalBindUnlink yes` removes a stale local socket before binding; server `AllowStreamLocalForwarding` defaults to `yes`.
- `-W host:port` — forwards stdin/stdout to `host:port` through the server; it implies `-N -T ExitOnForwardFailure ClearAllForwardings` and is what `ProxyCommand ssh -W %h:%p` uses.
- `-g` (or client `GatewayPorts yes`) allows other hosts to connect to **local** forwarded ports; avoid it unless required and firewalled.
- SSH forwards TCP and Unix sockets only, not UDP.

### Why a tunnel fails

- `bind [127.0.0.1]:8080: Address already in use` followed by `channel_setup_fwd_listener_tcpip: cannot listen to port: 8080` / `Could not request local forwarding.` — the local port is taken. Find the owner with `ss -tlnp` and pick another port or stop the old tunnel.
- `channel 2: open failed: connect failed: Connection refused` — the tunnel exists, but the destination refused the connection from the connecting side. Check that the target service is running and listening on the address you named, that you used the right host's `localhost`, and that you did not swap `-L` and `-R`.
- `channel 3: open failed: connect failed: Name or service not known` — target hostname resolution failed on the connecting side (the server for `-L`/`-D`, your machine for `-R`).
- `channel 3: open failed: administratively prohibited: open failed` — server policy denied the channel. Check `AllowTcpForwarding`, `DisableForwarding`, `PermitOpen`, `PermitListen`, `Match` blocks, and `authorized_keys` options (`restrict`, `no-port-forwarding`, `permitopen="host:port"`, `permitlisten="[host:]port"`). Remember `AllowTcpForwarding local` permits `-L`, `-D`, `-W`, and `ProxyJump`; `remote` permits `-R`; `no` blocks all TCP forwarding. Disabling forwarding does not stop users with shell access from installing their own forwarder, so do not treat it as a security boundary by itself.
- `Warning: remote port forwarding failed for listen port 9000` — `sshd` could not bind on the server: port already in use (`sudo ss -tlnp | grep :9000`), `PermitListen`/`AllowTcpForwarding` policy, a privileged port in an environment that forbids it, or a bind conflict. Without `ExitOnForwardFailure=yes`, SSH keeps the session alive with only this warning; add `-o ExitOnForwardFailure=yes` so scripts and systemd notice.
- Remote forward reachable only on the server's loopback: `GatewayPorts no` (default) forces loopback even if you wrote `-R 0.0.0.0:9000:...`. To let other hosts connect, set `GatewayPorts clientspecified` on the server (then bind explicitly) or `yes` (forces wildcard for all remote forwards), open the firewall only to trusted sources, and prefer a reverse proxy instead.
- `-R 0:localhost:3000` asks the server for any free port. SSH prints `Allocated port 49152 for remote forward to localhost:3000` on stderr at the default log level; with `-O forward` it prints only the port number on stdout. With `-f` the message can be missed, so capture stderr or use a master with `-O forward`.
- Tunnels die with the underlying SSH connection: idle NAT timeouts, laptop sleep, or network changes. Use `ServerAliveInterval 30`, `ServerAliveCountMax 3`, `TCPKeepAlive yes`, and `ExitOnForwardFailure yes`, plus systemd or `autossh` to restart.
- `-L` with `ProxyJump` (`ssh -J bastion -L 8080:db.internal:5432 target`): the forward is opened on the final connection to `target`, so `db.internal` is resolved from `target` and `target`'s `AllowTcpForwarding` applies.

## Solutions

### Safe default

1. Reach a remote-only database through a bastion, binding loopback only:
   ```sh
   ssh -N -L 127.0.0.1:5433:db.internal:5432 deploy@bastion
   # In another terminal:
   psql -h 127.0.0.1 -p 5433 -U app appdb
   ```
   The first command holds the terminal (no shell because of `-N`); `ss -tlnp | grep 5433` shows `ssh` listening on `127.0.0.1:5433`.
2. Reach a web UI bound to the server's loopback:
   ```sh
   ssh -N -L 127.0.0.1:8080:localhost:80 deploy@server
   curl -I http://127.0.0.1:8080/
   ```
3. Expose a local dev server on a remote host's loopback (reverse tunnel):
   ```sh
   ssh -N -R 127.0.0.1:9000:localhost:3000 deploy@public-host
   # On public-host:
   curl -I http://127.0.0.1:9000/
   ```
   With default `GatewayPorts no`, only `public-host` itself can reach port 9000. For an ephemeral port: `ssh -N -R 0:localhost:3000 deploy@public-host`.
4. SOCKS proxy for browsers and CLI tools:
   ```sh
   ssh -N -D 127.0.0.1:1080 deploy@bastion
   curl --socks5-hostname 127.0.0.1:1080 https://example.com
   ```
   Configure the browser for SOCKS5 `127.0.0.1:1080` with remote DNS enabled. Use `--socks5-hostname` so DNS is resolved on the server side.
5. Put repeatable tunnels in `~/.ssh/config`:
   ```sshconfig
   Host db-tunnel
       HostName bastion.example.com
       User deploy
       LocalForward 127.0.0.1:5433 db.internal:5432
       ExitOnForwardFailure yes
       ServerAliveInterval 30
       ServerAliveCountMax 3
       SessionType none
   ```
   `SessionType none` is the config equivalent of `-N` (OpenSSH 8.7+). Run `ssh db-tunnel`; add `-f` to background it after authentication.
6. Unix socket forwarding:
   ```sh
   ssh -N -o StreamLocalBindUnlink=yes -L /tmp/app.sock:/var/run/app.sock deploy@server
   ```
   Ensure the local socket directory is writable only by you and the remote socket path is allowed by server policy.
7. Keep a tunnel alive with a systemd user service:
   ```ini
   # ~/.config/systemd/user/ssh-db-tunnel.service
   [Unit]
   Description=SSH tunnel to db.internal
   After=network-online.target
   [Service]
   ExecStart=/usr/bin/ssh -N -o ExitOnForwardFailure=yes -o ServerAliveInterval=30 -o ServerAliveCountMax=3 db-tunnel
   Restart=on-failure
   RestartSec=10
   [Install]
   WantedBy=default.target
   ```
   ```sh
   systemctl --user daemon-reload
   systemctl --user enable --now ssh-db-tunnel.service
   systemctl --user status ssh-db-tunnel.service
   journalctl --user -u ssh-db-tunnel -n 20 --no-pager
   ```
   The key must work without prompts: load it into an agent reachable by the user manager, or use a passphrase-less key dedicated to the tunnel.
8. Add or cancel a forward on a running multiplexed master:
   ```sh
   ssh -O forward -L 127.0.0.1:8080:localhost:80 app1
   ssh -O cancel -L 127.0.0.1:8080:localhost:80 app1
   ```

### Alternatives and trade-offs

- **`-fN` background tunnel:** `ssh -fN -L 127.0.0.1:5433:db.internal:5432 deploy@bastion`. With `ExitOnForwardFailure=yes`, `-f` waits for forwards to succeed before backgrounding. Track the PID (`pgrep -af 'ssh -fN'`) so you can stop the right one.
- **`autossh`:** `autossh -M 0 -N -o ServerAliveInterval=30 -o ServerAliveCountMax=3 -o ExitOnForwardFailure=yes -R 127.0.0.1:9000:localhost:3000 deploy@public-host`. `-M 0` disables autossh's own monitoring port and relies on SSH keepalives. A systemd unit with `Restart=on-failure` often makes autossh unnecessary.
- **`tmux`/`screen`:** run the foreground tunnel inside a session that survives terminal close. Simple, but does not survive reboot; combine with systemd for unattended hosts.
- **`sshuttle`:** VPN-like transparent TCP and DNS forwarding over SSH without server-side software (`sshuttle -r deploy@bastion 10.0.0.0/8`), needs root locally; does not carry UDP.
- **`GatewayPorts clientspecified`:** allows `-R 0.0.0.0:9000:...` for selected tunnels while keeping other `-R 127.0.0.1:...` loopback-only. Pair with firewall rules; `GatewayPorts yes` makes every remote forward public, even ones explicitly bound to `127.0.0.1`.
- **Tunnel-only key restrictions:** on shared hosts, restrict in `authorized_keys`: `restrict,port-forwarding,permitopen="db.internal:5432" ssh-ed25519 AAAA... tunnel@host`, or server-side `Match User tunnel` with `AllowTcpForwarding local` and `PermitOpen`. `PermitOpen` accepts `host:port`, IPv4:port, or IPv6:port entries, not CIDR ranges.
- **Reverse proxy instead of public `-R`:** keep `-R` on loopback and let nginx/Caddy on the server terminate TLS and proxy to `127.0.0.1:9000`. Handles TLS and access control cleanly.
- **WireGuard or an overlay VPN:** better than SSH tunnels for permanent site-to-site, many ports, or UDP; more setup and key management.
- **`-W` and `ProxyCommand`:** stdio forwarding for jump hosts and custom proxies; not for long-lived interactive tunnels.

## Verify the fix

```sh
ss -tlnp | grep -E ':(5433|8080|9000|1080)\b'        # listener exists on the expected side and address
ssh -v -N -L 127.0.0.1:8080:localhost:80 deploy@server   # expect: Local forwarding listening on 127.0.0.1 port 8080.
curl -fsS http://127.0.0.1:8080/health                # end-to-end through the tunnel
curl -fsS --socks5-hostname 127.0.0.1:1080 https://example.com   # SOCKS path
ssh public-host 'curl -fsS http://127.0.0.1:9000/health'          # remote forward from the server side
```
Also confirm `ssh -o ExitOnForwardFailure=yes -N -L ... host` exits non-zero when the port is taken instead of silently running without a tunnel. Check the server log for `Accepted` plus any `refused`/`prohibited` messages when debugging policy.

## Rollback and aftercare

- Stop foreground tunnels with Ctrl-C; background tunnels with `kill <pid>` or `ssh -O exit <host>` (the latter closes the master and all multiplexed sessions on it); systemd units with `systemctl --user disable --now ssh-db-tunnel.service`.
- Remove `LocalForward`/`RemoteForward` lines from config and delete unused systemd units; run `systemctl --user daemon-reload`.
- Revert server changes: remove `GatewayPorts`/`PermitOpen` edits, `sudo sshd -t && sudo systemctl reload ssh`, close firewall ports opened for the tunnel, and confirm with `ss -tlnp` that no stray listener remains.
- Rotate credentials for any service that was exposed publicly, even briefly.
- Prefer per-purpose keys and narrow `PermitOpen` lists so a future tunnel cannot reach more than intended.

## Common mistakes

- Swapping `-L` and `-R`, or thinking `-L 5433:db.internal:5432` resolves `db.internal` on your laptop.
- Binding `0.0.0.0` or enabling `GatewayPorts yes` to avoid understanding loopback.
- Forgetting `-N`, so the tunnel opens a shell and dies when the terminal closes.
- Running a tunnel in a terminal that exits; use `tmux`, systemd, or `autossh`.
- Using `curl --socks5` instead of `--socks5-hostname` and leaking DNS locally.
- Omitting `ExitOnForwardFailure=yes`, so scripts believe a tunnel works when only a warning was printed.
- Putting `LocalForward`/`RemoteForward` under `Host *`; entries accumulate and every connection tries to bind the same ports, producing `Address already in use`.
- Using `pkill -f ssh` to stop one tunnel and killing interactive sessions too.
- Expecting UDP to pass through SSH port forwarding; it forwards TCP and Unix sockets only.

## Official documentation

- [OpenSSH ssh](https://man.openbsd.org/ssh) — client options, config files and escape sequences.
- [OpenSSH ssh_config](https://man.openbsd.org/ssh_config) — client configuration keywords and precedence.
- [OpenSSH sshd_config](https://man.openbsd.org/sshd_config) — server configuration and hardening options.

## Related pages

- [SSH Client Config Patterns, Keepalive, and Multiplexing](./ssh-config-patterns.md)
- [ProxyJump, Bastions, and Agent Forwarding Safety](./proxyjump-and-bastions.md)
- [sshd Server Configuration and Hardening](./sshd-server-hardening.md)
- [Debugging SSH Connections with -vvv](./connection-debugging.md)
