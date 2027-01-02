---
title: Debugging SSH Connections with -vvv
domain: ssh
tags: [ssh, debugging, vvv, verbose, connection-refused, timeout, kex-exchange-identification, permission-denied, keepalive, broken-pipe, algorithms]
symptoms:
  - "Permission denied (publickey)."
  - "Connection refused"
  - "Connection timed out / Operation timed out"
  - "kex_exchange_identification: Connection closed by remote host"
  - "kex_exchange_identification: read: Connection reset by peer"
  - "no matching key exchange method found. Their offer: ..."
  - "no matching host key type found. Their offer: ssh-rsa"
  - "Unable to negotiate with ... port 22"
  - "Received disconnect ... Too many authentication failures"
  - "client_loop: send disconnect: Broken pipe"
  - "Timeout, server ... not responding."
  - "PTY allocation request failed on channel 0"
risk: low
---

# Debugging SSH Connections with -vvv

## When to use

Use this page for any SSH connection that fails, hangs, drops, or behaves differently from another client. `-vvv` prints each protocol stage, so one run tells you whether the failure is DNS, routing, TCP reachability, the SSH banner/key exchange, authentication, or the session/forwarding layer.

## 30-second triage

1. Capture a full debug log and extract the lines that mark each stage:
   ```sh
   ssh -vvv -o ConnectTimeout=10 user@host true > /tmp/ssh-debug.log 2>&1; echo "exit=$?"
   grep -nE 'Reading configuration|Connecting to|Connection established|Remote protocol|Server host key|Authentications that can continue|Offering public key|Server accepts key|Authenticated to|Permission denied|Connection refused|timed out|kex_exchange_identification|no matching|Too many|Broken pipe|PTY allocation' /tmp/ssh-debug.log
   ```
2. Test raw reachability and name resolution:
   ```sh
   getent hosts host                       # or: dig +short host
   nc -vz -w 5 host 22                     # expect: Connected to host:22 / succeeded!
   ```
   If `nc` is unavailable: `timeout 5 bash -c '</dev/tcp/host/22' && echo open`.
3. Compare what the client intended with what it used:
   ```sh
   ssh -G host | grep -Ei '^(hostname|user|port|identityfile|proxyjump|proxycommand|connecttimeout|addressfamily) '
   ```
4. Decision: no `Connection established` -> network/port/firewall; `Connection established` but no `Remote protocol` -> sshd/banner/kex; `Remote protocol` but no `Authenticated to` -> authentication (see [SSH Keys, Permissions, and ssh-agent](./ssh-keys-and-agent.md)); authenticated but failing afterwards -> shell, PTY, forwarding, or session timeout.

## Stop the bleeding

- Write the debug log to a file instead of scrolling a terminal; the **first** error or `debug1:` failure is usually the cause, not the last line.
- Do not "fix" connection errors by disabling host key checking or changing algorithms globally. Use one-off `-o` flags for a single test and revert them.
- Keep one working SSH session (or console) open before touching server config; never restart `sshd` remotely without a second way in.
- A hung interactive session can be dropped with the escape sequence `Enter`, then `~`, then `.` (the default `EscapeChar ~` is recognized after a newline).
- Stop retry loops. Repeated failed connections can trigger the server's `PerSourcePenalties` (OpenSSH 9.8+, on by default) or fail2ban and extend the block.
- Before sharing `/tmp/ssh-debug.log`, redact usernames, internal hostnames, IPs, and key fingerprints.

## Root cause and investigation

### Stage 1: configuration, DNS, and TCP connect

- `debug1: Reading configuration data /home/you/.ssh/config` and `debug1: /home/you/.ssh/config line N: Applying options for host` show what the client parsed. No user-config line means wrong `HOME`, `-F`, or permissions.
- `debug1: Connecting to host [203.0.113.10] port 22.` -> `debug1: Connection established.` means TCP works; move to stage 2.
- `ssh: connect to host host port 22: Connection refused` — the packet reached a host that answered with TCP RST: `sshd` is not running, is listening on another port/address, or a firewall is rejecting. Check `ssh -G host | grep port`, `nc -vz host 2222`, and on the server `ss -tlnp | grep sshd`.
- `ssh: connect to host host port 22: Connection timed out` or `Operation timed out` — packets are dropped or routed nowhere: firewall `DROP`, cloud security group, VPN not connected, wrong IP, or the host is down. `No route to host` means an ICMP unreachable was returned; `Network is unreachable` means no local route.
- `ssh: Could not resolve hostname host: Name or service not known` — DNS or a typo in the alias/`HostName`; check `ssh -G host | grep hostname` and `getent hosts host`.

### Stage 2: banner, key exchange, host key

- `debug1: Local version string SSH-2.0-OpenSSH_...` then `debug1: Remote protocol version 2.0, remote software version ...` means you reached an SSH server.
- `kex_exchange_identification: Connection closed by remote host` (older clients: `ssh_exchange_identification: Connection closed by remote host`) — TCP worked but the server or a middlebox closed before/at the banner. Usual causes: wrong port (something non-SSH listens), `sshd` stopped or restarting, TCP wrappers/hosts allowlist, `MaxStartups` full, `PerSourcePenalties` or fail2ban blocking your IP, or a load balancer/proxy closing idle handshakes. Check the server log for `banner exchange`, `drop connection`, `PerSourcePenalties` penalty messages, or `error: kex_exchange_identification`.
- `kex_exchange_identification: read: Connection reset by peer` — an active reset, often an IDS/firewall/load balancer or a crashing/restarting daemon.
- `Unable to negotiate with 203.0.113.10 port 22: no matching key exchange method found. Their offer: diffie-hellman-group14-sha1` — the peer only offers legacy KEX. Temporary client bridge for one host: `ssh -o KexAlgorithms=+diffie-hellman-group14-sha1 user@host`. OpenSSH 10.0 removed finite-field DH from `sshd` defaults, so old clients connecting to a new server may need `KexAlgorithms +diffie-hellman-group14-sha256` on the server. Prefer upgrading the peer; these algorithms are deprecated for a reason.
- `no matching host key type found. Their offer: ssh-rsa` — a legacy server offers only SHA-1 RSA host keys. Temporary bridge: `ssh -o HostKeyAlgorithms=+ssh-rsa user@host` (and `-o PubkeyAcceptedAlgorithms=+ssh-rsa` only if your user key itself must use SHA-1). OpenSSH 8.8+ disabled `ssh-rsa` signatures by default; OpenSSH 10.0 removed DSA entirely. Upgrade the server instead of keeping the flag.
- `no matching MAC found` / `no matching cipher found` — similarly old peer; use one-off `-o MACs=+hmac-sha1` or `-o Ciphers=+aes128-cbc` only to migrate.
- `Host key verification failed.` or the `REMOTE HOST IDENTIFICATION HAS CHANGED` banner: stop and follow [Host Keys, known_hosts, and Changed-Key Warnings](./host-keys-and-known-hosts.md).
- `WarnWeakCrypto` warnings (OpenSSH 10.1+, e.g. a note that a non-post-quantum key exchange was negotiated) are informational, not failures.

### Stage 3: authentication

- `debug1: Authentications that can continue: publickey,password` lists methods the server allows. If `publickey` is absent, the server has `PubkeyAuthentication no` or a `Match` block disables it.
- `debug1: Offering public key: /home/you/.ssh/id_ed25519 ...` means the client tried a key; `debug1: Server accepts key: ...` means the key matched an `authorized_keys` entry; `debug1: Authenticated to host ([ip]:22) using "publickey".` means login succeeded.
- `Permission denied (publickey).` — server offered only public key and rejected every offered key. Check `Offering` lines and server logs (`Failed publickey`, `Authentication refused: bad ownership or modes`).
- `Permission denied (publickey,password).` — key failed and password is still allowed; either fix the key or supply the password, then fix the key.
- `Permission denied, please try again.` — wrong password (up to `NumberOfPasswordPrompts`, default 3); not a key problem.
- `Received disconnect from ... port 22:2: Too many authentication failures` — the agent offered more keys than `MaxAuthTries` (default 6) before the right one. Use `IdentitiesOnly yes` plus an explicit `IdentityFile`.
- Key accepted but session denied: check the server log for `AllowUsers`/`DenyUsers`, locked account, expired password, `ForceCommand`, or `nologin` shell.

### Stage 4: session, PTY, forwarding, idle disconnects

- `PTY allocation request failed on channel 0` — the server refused a TTY (account restricted, `PermitTTY no`, or `ForceCommand internal-sftp`). Use `ssh -T host` for commands without a TTY.
- `shell request failed on channel 0` — no shell is allowed for this account (`ForceCommand`, restricted shell, SFTP-only user).
- `channel 0: open failed: administratively prohibited: open failed` — forwarding or `ProxyJump` blocked by the server; see [Port Forwarding, SOCKS, and Reverse Tunnels](./port-forwarding-and-tunnels.md).
- `client_loop: send disconnect: Broken pipe`, `Connection to host closed by remote host`, `Timeout, server host not responding.` — the session died mid-stream: NAT/firewall/load balancer idle timeout, Wi-Fi/VPN drop, server reboot, or `ClientAliveInterval` expiry. Fix with keepalives (below).
- `Connection reset by peer` mid-session can also be an MTU/PMTU black hole or a middlebox; test from another network before blaming SSH.

### Server-side evidence

```sh
sudo journalctl -u ssh -n 50 --no-pager      # Debian/Ubuntu unit: ssh
sudo journalctl -u sshd -n 50 --no-pager     # RHEL/Fedora/Arch unit: sshd
sudo tail -n 50 /var/log/auth.log            # Debian/Ubuntu fallback
sudo tail -n 50 /var/log/secure              # RHEL/Fedora fallback
```
macOS: `/var/log/system.log` or `log show --last 10m --predicate 'process == "sshd"'`. Windows: Event Viewer > Applications and Services Logs > OpenSSH > Operational, or `Get-WinEvent -LogName 'OpenSSH/Operational' -MaxEvents 50`.
Useful lines: `Accepted publickey for deploy from 203.0.113.5 ...`, `Failed publickey for deploy ...`, `Invalid user`, `Connection closed by authenticating user ... [preauth]`, `banner exchange: Connection from ... invalid format` (port scanner), `Too many authentication failures`, `drop connection ... past MaxStartups`, and `PerSourcePenalties` penalty lines (block logging improved in 10.1). Check effective policy with `sudo sshd -T | grep -Ei 'permitrootlogin|passwordauthentication|pubkeyauthentication|allowusers|maxauthtries|allowtcpforwarding|logingracetime|clientalive|persource'`; apply `Match` blocks with `sshd -T -C user=deploy,host=client.example.com,addr=203.0.113.5`.

## Solutions

### Safe default

1. Fix the failing stage, not the last error line:
   - **DNS/connect:** correct the alias/`HostName`, port, VPN, firewall, or security group. Test with `ssh -G host | grep -E 'hostname|port'` and `nc -vz -w 5 host <port>`.
   - **Timeouts on reachable networks:** bound connect attempts so scripts and terminals fail fast: `ssh -o ConnectTimeout=10 -o ConnectionAttempts=3 user@host true`.
   - **Banner closed:** on the server confirm the daemon and listener: `systemctl status ssh` (or `sshd`) and `ss -tlnp | grep -E ':22\b'`; check `PerSourcePenalties`/fail2ban; if blocked, connect from an allowed address or console and add your admin IP to `PerSourcePenaltyExemptList`.
   - **Legacy algorithms:** use the single-host `-o` override only as a bridge, and plan the upgrade.
   - **Authentication:** apply `IdentitiesOnly yes`, `IdentityFile`, permission and agent checks from [SSH Keys, Permissions, and ssh-agent](./ssh-keys-and-agent.md).
   - **Idle drops:** add keepalives on the client and, if you control the server, on both ends:
     ```sshconfig
     Host flaky-host
         ServerAliveInterval 30
         ServerAliveCountMax 3
         TCPKeepAlive yes
         ConnectTimeout 10
     ```
     Server drop-in (`/etc/ssh/sshd_config.d/00-keepalive.conf`): `ClientAliveInterval 300` and `ClientAliveCountMax 2` (disconnect an unresponsive client after roughly 10 minutes; `0` disables).
2. Run the staged checks and keep the log:
   ```sh
   ssh -vvv -o ConnectTimeout=10 user@host true > /tmp/ssh-debug.log 2>&1; echo "exit=$?"
   ssh -o BatchMode=yes -o ConnectTimeout=10 user@host true; echo "exit=$?"
   ```
   Expected success: the first ends with `Authenticated to ... using "publickey"` and `exit=0`; the second prints no prompt and exits 0. `BatchMode=yes` returns non-zero instead of prompting, which is what scripts and CI need.
3. For a hung interactive session, press `Enter`, `~`, `.` to close it, then reconnect with keepalives and inspect `/tmp/ssh-debug.log`.

### Alternatives and trade-offs

- **`-E /path/to/log`** appends debug output to a file instead of stderr; useful when SSH runs under `-f` or a wrapper. `-v` (1) is a quick auth summary, `-vv` (2) adds key/config detail, `-vvv` (3) is the maximum.
- **`BatchMode=yes`** for automation: never prompts, fails fast. Trade-off: it cannot use passphrase-protected keys that are not in an agent, and it does not fall back to password prompts.
- **Raw packet view:** `sudo tcpdump -ni any port 22 -c 20` distinguishes a firewall `DROP` (SYN retransmits, no answer) from `REJECT`/no listener (RST). `strace -f -e trace=network ssh host true` on Linux shows `connect()` errno (`ECONNREFUSED`, `ETIMEDOUT`, `EHOSTUNREACH`).
- **Force address family:** `ssh -4 host` or `ssh -6 host` when DNS returns both and one path is broken; permanent via `AddressFamily inet` in the `Host` block.
- **HTTP proxy egress:** `ProxyCommand /usr/bin/nc -X connect -x proxy.example.com:8080 %h %p` (check your `nc` syntax with `nc -h`).
- **Server debug without touching the running daemon:** on the console run `sudo /usr/sbin/sshd -d -p 2222` (handles one connection, logs to stderr), then connect with `ssh -p 2222`. For ongoing logs set `LogLevel VERBOSE` temporarily (records key fingerprints); avoid `DEBUG1` except during a short test, and revert.
- **Unstable links:** `mosh` survives IP changes and roaming; run `tmux` on the server so dropped sessions keep their work. Neither fixes a firewall blocking SSH.
- **Algorithm migration:** update both ends instead of permanent `+` overrides; keep legacy flags scoped to one `Host` block, never in `Host *`.

## Verify the fix

```sh
ssh -vvv user@host true 2>&1 | grep -E 'Connection established|Remote protocol|Server host key|Authenticated to'
```
All four lines should appear and the command must exit 0.

```sh
ssh -o BatchMode=yes -o ConnectTimeout=10 user@host 'echo OK'
```
Passing output is `OK`; failure exits non-zero without hanging.

For idle-drop fixes, hold a quiet session open longer than the suspected NAT timeout: `ssh -o ServerAliveInterval=5 -o ServerAliveCountMax=2 user@host 'sleep 60'` should stay connected. The server log should show `Accepted` and, later, a clean disconnect rather than a timeout.

## Rollback and aftercare

- Remove temporary `-o KexAlgorithms=+...`, `HostKeyAlgorithms=+ssh-rsa`, or `Ciphers=+...` overrides once the peer is upgraded; keep them out of shared config files.
- Revert `LogLevel VERBOSE`/`DEBUG1` on the server with `sshd -t && systemctl reload ssh` (or `sshd`) and confirm with `sshd -T | grep -i loglevel`.
- Delete debug logs when done or keep them in a restricted directory; they reveal internal names, usernames, and fingerprints. Never paste raw logs into public issues without redaction.
- If you added firewall rules or temporary `PerSourcePenaltyExemptList` entries, remove them after confirming normal access.

## Common mistakes

- Running `-v` and missing the key-exchange or auth detail; use `-vvv` and redirect `2>&1` to a file.
- Reading only the final `Connection closed` line instead of the first failure.
- Treating `Connection refused` and `Connection timed out` as the same problem: refused usually means RST (no listener or REJECT), timeout means packets dropped.
- Fixing a key problem with `-o StrictHostKeyChecking=no`: that disables host verification, not authentication.
- Hammering retries after `Too many authentication failures` or a penalty block; each retry can extend the penalty.
- Changing `sshd_config` without `sshd -t` and reloading, or closing the only working session before testing the new one.
- Leaving legacy algorithm overrides in `~/.ssh/config` forever.

## Official documentation

- [OpenSSH ssh](https://man.openbsd.org/ssh) — client options, config files and escape sequences.
- [OpenSSH ssh_config](https://man.openbsd.org/ssh_config) — client configuration keywords and precedence.
- [OpenSSH sshd_config](https://man.openbsd.org/sshd_config) — server configuration and hardening options.

## Related pages

- [SSH Keys, Permissions, and ssh-agent](./ssh-keys-and-agent.md)
- [SSH Client Config Patterns, Keepalive, and Multiplexing](./ssh-config-patterns.md)
- [Host Keys, known_hosts, and Changed-Key Warnings](./host-keys-and-known-hosts.md)
- [sshd Server Configuration and Hardening](./sshd-server-hardening.md)
- [Port Forwarding, SOCKS, and Reverse Tunnels](./port-forwarding-and-tunnels.md)
- [File Transfer with scp, sftp, and rsync](./scp-sftp-rsync.md)
