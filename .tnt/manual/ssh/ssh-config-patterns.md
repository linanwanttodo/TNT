---
title: SSH Client Config Patterns, Keepalive, and Multiplexing
domain: ssh
tags: [ssh, ssh-config, config, host, match, include, keepalive, serveraliveinterval, controlmaster, controlpath, controlpersist, multiplexing]
symptoms:
  - "~/.ssh/config is ignored"
  - "Bad configuration option"
  - "ssh -G shows wrong user, hostname, identityfile, or proxyjump"
  - "ssh hangs after idle and prints client_loop: send disconnect: Broken pipe"
  - "ControlPath too long"
  - "unix_listener: ... too long for Unix domain socket"
  - "Control socket connect(...): No such file or directory"
  - "ControlSocket ... already exists, disabling multiplexing"
  - "No ControlPath specified for \"-O\" command"
risk: low
---

# SSH Client Config Patterns, Keepalive, and Multiplexing

## When to use

Use this page to structure `~/.ssh/config` with `Host`, `Match`, and `Include`, to
understand which value wins when several blocks match, to stop idle sessions from
dying behind NAT or firewalls, and to share one TCP connection across many `ssh`,
`scp`, `sftp`, `rsync`, or `git` commands with connection multiplexing.

## 30-second triage

1. Ask what the client will actually use (`ssh -G` evaluates `Host`/`Match` and exits):
   ```sh
   ssh -G app1 | grep -Ei '^(hostname|user|port|identityfile|identitiesonly|proxyjump|proxycommand|serveraliveinterval|serveralivecountmax|controlmaster|controlpath|controlpersist|addkeystoagent) '
   ```
2. Check which files were read and which block applied:
   ```sh
   ssh -vvv app1 true 2>&1 | head -25
   ```
   Look for `debug1: Reading configuration data /home/you/.ssh/config` and `debug1: /home/you/.ssh/config line N: Applying options for app1`. No user-config line means wrong `HOME`, a different `-F`, or rejected permissions.
3. Validate syntax without connecting: `ssh -G app1 >/dev/null; echo "exit=$?"`. `exit=0` means it parsed; errors name the file and line.
4. For multiplexing: `ssh -O check app1; echo "exit=$?"`. `Master running (pid=...)` and exit 0 is healthy; `No such file or directory` or `Connection refused` means no live master at that path.

## Stop the bleeding

- Back up before editing and keep a working terminal open: `cp ~/.ssh/config ~/.ssh/config.bak.$(date +%F-%H%M)`.
- Bypass a broken config for one command: `ssh -F /dev/null user@host` (or `-F none`) with explicit `-i`, `-p`, `-l`, and `-o` flags.
- For idle drops, test before changing defaults: `ssh -o ServerAliveInterval=30 -o ServerAliveCountMax=3 app1`.
- Bypass a broken master: `ssh -o ControlMaster=no -o ControlPath=none app1`.
- Stop a master cleanly: `ssh -O exit app1`. Only if `-O check` says it is dead, remove the stale socket file named in the error (`rm ~/.ssh/cm/<hash>`); never `rm -rf` the directory.
- Keep `~/.ssh/config` mode 600 and owned by you; do not `chmod 777` it.

## Root cause and investigation

### Precedence: first value wins, with exceptions

`ssh` reads command-line options, then `~/.ssh/config`, then `/etc/ssh/ssh_config` (on Debian/Ubuntu this includes `/etc/ssh/ssh_config.d/*.conf` at the top). For each parameter, the **first** obtained value wins. Put specific `Host` blocks at the top and general defaults in `Host *` at the bottom.

Exceptions that accumulate: `IdentityFile`, `CertificateFile`, `LocalForward`, `RemoteForward`, and `SendEnv`. Multiple `IdentityFile` lines add to the list, and the built-in defaults (`~/.ssh/id_rsa`, `id_ecdsa`, `id_ed25519`, and `_sk` variants) are still tried unless `IdentitiesOnly yes` is set. Use `ssh -G host | grep identityfile` to see the ordered list.

### Host matching, Match, and Include

- `Host` patterns match the name you typed (the alias), not the resolved `HostName`. `Host app1` matches `ssh app1`, not `ssh 10.0.1.15`.
- Patterns support `*` and `?`, are whitespace-separated, and can be negated with `!`: `Host *.example.com !bastion.example.com`. A negated match rejects the block.
- `Match` adds conditions: `host`, `originalhost`, `user`, `localuser`, `exec`, `localnetwork`, `tagged`, `command`, `version`, `canonical`, `final`, and `all`. Example: `Match host *.internal.example.com !originalhost bastion` followed by `User deploy` and `ProxyJump bastion`.
- `Include` expands globs in lexical order and may appear at top level or inside a `Host`/`Match` block. Relative paths resolve against `~/.ssh` for user config and `/etc/ssh` for system config. `Include config.d/*.conf` reads files where the `Include` line sits, so placement controls precedence.
- Tokens expand in selected options (`IdentityFile`, `ControlPath`, `Include`, `UserKnownHostsFile`, and others): `%h` remote hostname, `%n` original name typed, `%p` port, `%r` remote user, `%C` hash of `%l%h%p%r%j`, `%d` home directory.
- `~/.ssh/config` only affects client tools (`ssh`, `scp`, `sftp`, `rsync -e ssh`, `git` over SSH). Server behavior lives in `/etc/ssh/sshd_config` on the remote host; editing `sshd_config` locally never fixes a client alias or key problem.

### Multiplexing: ControlMaster, ControlPath, ControlPersist

`ControlMaster auto` makes the first connection create a Unix socket at `ControlPath` and act as master; later connections for that path reuse the TCP connection. `ControlPersist 10m` keeps the master in the background for 10 minutes after the last client exits (`yes`/`0` keeps it until `ssh -O exit`).

- **Path too long:** `ControlPath too long` or `unix_listener: ... too long for Unix domain socket`. `sun_path` allows 108 bytes on Linux and 104 on macOS/BSD, and OpenSSH briefly creates a temporary name with 17 extra characters. Use a short directory plus `%C` (fixed 40-hex hash): `ControlPath ~/.ssh/cm/%C`.
- **Stale socket after reboot/crash:** `Control socket connect(...): No such file or directory` or `Connection refused`. `ControlMaster auto` removes a stale socket and connects normally; with `yes`, delete the dead file yourself.
- **`ControlSocket ... already exists, disabling multiplexing`:** `ControlMaster yes` while another master owns the path; switch to `auto`.
- **`MaxSessions`:** server default is 10 sessions per connection; open a new connection or raise `MaxSessions` on the server.
- **NFS home:** Unix sockets are unreliable on NFS. Use local disk, for example `/tmp/ssh-cm-$USER/%C` inside a mode-700 directory owned by you.
- **Agent and X11 forwarding:** belong to the master connection; all multiplexed clients share the master's agent/display. Forwarding options added later must target the master (`ssh -O forward ...`).
- **Windows OpenSSH:** the standard Win32-OpenSSH client does not support `ControlMaster`; omit those options in `%USERPROFILE%\.ssh\config`.

### Keepalive and timeout layers

- `ServerAliveInterval N` sends an encrypted keepalive after N idle seconds; `ServerAliveCountMax` (default 3) is how many go unanswered before disconnect. `30` + `3` gives up after about 90 seconds. Default interval is 0 (disabled; Debian sets 300 when `BatchMode yes`).
- `TCPKeepAlive yes` (default) uses TCP-level keepalives; spoofable, slow to notice failure, and can drop sessions during brief route outages.
- `ConnectTimeout 10` limits TCP connect plus initial handshake; default is the system TCP timeout (often minutes). `ConnectionAttempts` retries.
- Server side, `ClientAliveInterval` and `ClientAliveCountMax` do the same job. NAT gateways, firewalls, and load balancers silently drop idle flows after 5-30 minutes; keepalives keep the mapping alive.
- `WarnWeakCrypto` (default on in OpenSSH 10.1+) warns when the connection negotiates non-post-quantum key exchange. It is informational; upgrade the peer rather than disabling the warning.

## Solutions

### Safe default

```sh
install -d -m 700 ~/.ssh/cm
```

```sshconfig
# ~/.ssh/config   (mode 600)
Include config.d/*.conf

Host bastion
    HostName bastion.example.com
    User jump
    IdentityFile ~/.ssh/id_ed25519_bastion
    IdentitiesOnly yes
    ForwardAgent no
    ProxyJump none

Host app1
    HostName 10.0.1.15
    User deploy
    IdentityFile ~/.ssh/id_ed25519_app
    IdentitiesOnly yes
    ProxyJump bastion

Host *.internal.example.com
    User deploy
    ServerAliveInterval 30
    ServerAliveCountMax 3

Host *
    IdentitiesOnly yes
    AddKeysToAgent yes
    ServerAliveInterval 30
    ServerAliveCountMax 3
    TCPKeepAlive yes
    ConnectTimeout 10
    ControlMaster auto
    ControlPath ~/.ssh/cm/%C
    ControlPersist 10m
```

- `Host *` last: first value wins, so specific blocks override these defaults.
- `IdentitiesOnly yes` plus per-host `IdentityFile` stops the agent from offering
  every key and hitting `Too many authentication failures`.
- `ServerAliveInterval 30` + `ServerAliveCountMax 3` detects dead links and keeps
  NAT mappings alive; `ConnectTimeout 10` fails fast on unreachable hosts.
- `ControlMaster auto` + `%C` + `ControlPersist 10m` shares connections with short,
  collision-free socket paths.
- `ProxyJump none` on the bastion prevents a `Host *` `ProxyJump` from making the
  bastion jump through itself.

Validate and exercise:

```sh
ssh -G app1 | grep -E '^(hostname|user|identityfile|proxyjump|controlpath|serveraliveinterval) '
ssh app1 true                      # first connection starts the master
ssh -O check app1                  # expect: Master running (pid=...)
ssh -O exit app1                   # expect: Exit request sent.
```

Add or remove forwards on a running master without a new TCP connection:

```sh
ssh -O forward -L 127.0.0.1:8080:localhost:80 app1
ssh -O cancel -L 127.0.0.1:8080:localhost:80 app1
```

### Alternatives and trade-offs

- **`ControlMaster autoask`:** like `auto` but asks before using or creating a
  master; needs `ssh-askpass`. `ask` always asks.
- **`ControlPersist yes`:** master never expires; every multiplexed session drops
  when it dies, and it survives until reboot or `ssh -O exit`. Prefer a bounded time.
- **Script multiplexing:** `ssh -M -S /tmp/cm-$USER/%C -o ControlPersist=10m -fN app1`
  starts a master; then `ssh -S /tmp/cm-$USER/%C -O check app1` or run commands with
  `ssh -S /tmp/cm-$USER/%C app1`. `-O` needs `ControlPath` or `-S`.
- **`ControlPath` in `/tmp`:** only inside a directory you own with mode 700
  (`install -d -m 700 /tmp/ssh-cm-$USER`). A shared directory lets other local users
  connect to your control socket.
- **Per-topic config files:** `Include config.d/*.conf` with names such as
  `10-work.conf`; lexical order and the `Include` position decide precedence.
- **`Match exec`:** conditional config from a local command, for example
  `Match exec "test -f ~/.ssh/use-bastion"`. It runs a shell command per connection
  and is harder to audit than `Host` blocks.
- **Keepalive tuning:** `ServerAliveInterval 15` reacts faster on flaky links but
  disconnects sooner during short outages; `60` is gentler. For roaming laptops,
  `mosh` or a `tmux`/`screen` session on the server survives network changes better.
- **`TCPKeepAlive no`:** avoids dropping sessions on brief route outages, but dead
  peers are then noticed only via `ServerAliveInterval` (or never if that is 0).
- **macOS:** add `UseKeychain yes` and `IgnoreUnknown UseKeychain` so the same
  config works on Linux; `ssh-add --apple-use-keychain` stores the passphrase.
- **Windows:** config lives at `%USERPROFILE%\.ssh\config`; `ssh -G` works in
  PowerShell. Omit `ControlMaster`/`ControlPath`.

## Verify the fix

```sh
ssh -G app1 | grep -Ei '^(hostname|user|identityfile|proxyjump|controlpath|serveraliveinterval|serveralivecountmax) '
```
Values must match the intended block; `identityfile` should list your key first (or
only yours with `IdentitiesOnly yes`).

```sh
ssh -O check app1 && ssh app1 'echo OK'
```
`Master running (pid=...)` plus `OK` proves config parsing, authentication, and
multiplexing. `ssh -vvv app1 true 2>&1 | grep -E 'Reading configuration|Applying options|Control socket'`
should show your config file, the applied block, and the socket path.

For keepalive, `ssh -o ServerAliveInterval=5 -o ServerAliveCountMax=2 app1 'sleep 20'`
should stay connected across the idle period; if it drops, the network path is
dropping packets, not SSH itself.

## Rollback and aftercare

- Restore a backup: `cp ~/.ssh/config.bak.YYYY-MM-DD-HHMM ~/.ssh/config`, then
  `ssh -G app1` to confirm it parses.
- Close masters before removing sockets: `ssh -O exit app1`. **DANGER:** `-O exit`
  closes the master and can terminate sessions sharing it; check active sessions first.
- Remove only stale socket files you confirmed are dead (`ssh -O check` fails, no
  master process). `find ~/.ssh/cm -type s -mmin +60 -delete` is safer than deleting
  the directory.
- After changing keepalive values, leave one long-lived session open through the
  same NAT/firewall for an hour to confirm it survives.
- Keep `config.d` files in version control only if they contain no secrets;
  `~/.ssh/config` itself should stay private.

## Common mistakes

- Putting `Host *` at the top; first value wins, so it overrides every block below.
- Expecting `Host app1` to match the `HostName` IP or real DNS name.
- Setting `IdentityFile` in `Host *`; it accumulates and is tried for every host.
- Leaving `ProxyJump bastion` in `Host *` without `ProxyJump none` for the bastion.
- Using `ControlPath ~/.ssh/control/%r@%h:%p` with long names and hitting the Unix
  socket path limit; use `%C` in a short directory.
- Sharing a control-socket directory with mode 777 or placing it on NFS.
- Setting `ServerAliveInterval 0` and blaming SSH when NAT drops an idle session.
- Editing `/etc/ssh/sshd_config` locally to fix client aliases or key selection.
- Setting `ControlPersist yes` and wondering why connections stay open forever.

## Official documentation

- [OpenSSH ssh](https://man.openbsd.org/ssh) — client options, config files and escape sequences.
- [OpenSSH ssh_config](https://man.openbsd.org/ssh_config) — client configuration keywords and precedence.
- [OpenSSH sshd_config](https://man.openbsd.org/sshd_config) — server configuration and hardening options.

## Related pages

- [SSH Keys, Permissions, and ssh-agent](./ssh-keys-and-agent.md)
- [Debugging SSH Connections with -vvv](./connection-debugging.md)
- [sshd Server Configuration and Hardening](./sshd-server-hardening.md)
- [ProxyJump, Bastions, and Agent Forwarding Safety](./proxyjump-and-bastions.md)
- [Port Forwarding, SOCKS, and Reverse Tunnels](./port-forwarding-and-tunnels.md)
- [File Transfer with scp, sftp, and rsync](./scp-sftp-rsync.md)
