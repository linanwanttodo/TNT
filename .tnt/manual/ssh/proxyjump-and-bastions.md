---
title: ProxyJump, Bastions, and Agent Forwarding Safety
domain: ssh
tags: [ssh, proxyjump, jump-host, bastion, proxycommand, agent-forwarding, forwardagent, ssh-agent, jump]
symptoms:
  - "channel 0: open failed: administratively prohibited: open failed"
  - "ssh -J asks for a password twice"
  - "ProxyJump loops or connection to bastion goes through bastion itself"
  - "ssh -J target fails with ssh_exchange_identification: Connection closed by remote host"
  - "ForwardAgent is risky / how to forward an agent safely"
  - "ssh -W: channel open failed"
  - "Connection to target times out through the jump host"
risk: medium
---

# ProxyJump, Bastions, and Agent Forwarding Safety

## When to use

Use this page to reach private hosts through a bastion or jump host with `ssh -J` and `ProxyJump`, to troubleshoot failed jumps, to decide between `ProxyJump` and `ProxyCommand`, and to use — or avoid — SSH agent forwarding safely. The short rule: use `ProxyJump` so keys stay on your machine, and leave `ForwardAgent` off unless a specific remote host genuinely needs your agent.

## 30-second triage

1. Test each hop separately. If `ssh bastion true` fails, fix the bastion login first; if it works, test the full path with `ssh -vvv -J bastion target true`.
2. Print the effective proxy settings for the destination:
   ```sh
   ssh -G app1 | grep -Ei '^(hostname|user|port|proxyjump|proxycommand|forwardagent|identityfile) '
   ```
   Expect `proxyjump bastion` and `forwardagent no`; if `proxycommand` is set, remember the first of `ProxyJump`/`ProxyCommand` wins.
3. On the bastion, check what forwarding policy applies to the jump user:
   ```sh
   sudo sshd -T -C user=jump,host=client.example.com,addr=203.0.113.5 | grep -Ei '^(allowtcpforwarding|permitopen|disableforwarding|allowagentforwarding) '
   ```
4. Read the verbose stages of the jump:
   ```sh
   ssh -vvv app1 true 2>&1 | grep -E 'implicit ProxyCommand|Executing proxy|Authenticating to|Offering public key|Server accepts key|Authenticated to|channel 0: open failed|Connection closed'
   ```
   Expected: `Setting implicit ProxyCommand from ProxyJump: ssh -W '[10.0.1.15]:22' bastion` and `Executing proxy command: exec ssh -W '[10.0.1.15]:22' bastion`, then `Authenticating to 10.0.1.15:22 as 'deploy'`, then `Authenticated to 10.0.1.15 ... using "publickey"`.
5. Decision: bastion auth problem -> fix the bastion block in `~/.ssh/config`; `administratively prohibited` -> enable or allow forwarding on the bastion; `connect failed: Connection refused` or timeout -> target unreachable or sshd down from the bastion; target key problem -> load the target key on your **client**, not the bastion.

## Stop the bleeding

- Do not enable `ForwardAgent yes` globally or pass `-A` to "make the jump work"; `ProxyJump` does not need agent forwarding. If you previously ran `ssh -A bastion` and then `ssh target` from the bastion, your agent was exposed to the bastion for that session: disconnect, remove the setting, and rotate keys if the bastion is shared or untrusted.
- Never copy private keys to a bastion. Only public keys and the client's local agent are needed.
- Do not fix `administratively prohibited` by enabling `AllowTcpForwarding yes` together with password authentication and an unrestricted `AllowUsers` on a public bastion. Allow only `local` forwarding for a dedicated jump user, optionally with `PermitOpen` limited to target port 22.
- Keep direct console or provider access to the bastion and to targets before changing their sshd config.
- If `ProxyJump` loops because a `Host *` block applies to the bastion itself, bypass it for one command with `ssh -o ProxyJump=none bastion true`, then add `ProxyJump none` to the bastion's `Host` block.

## Root cause and investigation

### How ProxyJump works

`ProxyJump` (OpenSSH 7.3+) connects to the jump host, asks it to open a TCP forwarding channel (`direct-tcpip`) to the target's SSH port, and runs the **end-to-end SSH session with the target from your client** through that channel. Consequences:

- Your client authenticates to the target; the target key and the bastion key are both verified locally and stored in `known_hosts` under their own names.
- The bastion only sees encrypted bytes, the target address/port, and metadata (timing, volume); it can block or drop the connection but cannot read the session.
- The bastion's `sshd` must allow local TCP forwarding for the jump user (`AllowTcpForwarding local` or `yes`, the default) and, if configured, `PermitOpen` must include the target's `host:22`.
- No agent forwarding is needed. Private keys never leave your machine.
- The target sees the connection coming from the bastion's address; firewall rules on the target should allow SSH from the bastion only.

Syntax and config:

```sh
ssh -J jump@bastion.example.com:2222 deploy@10.0.1.15   # one hop
ssh -J jump@bastion1,jump@bastion2 deploy@10.0.1.15     # multiple hops, visited in order
```
```sshconfig
Host bastion
    HostName bastion.example.com
    User jump
    Port 2222
    IdentityFile ~/.ssh/id_ed25519_bastion
    IdentitiesOnly yes
    ProxyJump none

Host app1
    HostName 10.0.1.15
    User deploy
    IdentityFile ~/.ssh/id_ed25519_app
    IdentitiesOnly yes
    ProxyJump bastion
```
Command-line options given with `-J` generally apply to the destination, not the jump host; put jump-host user, port, and key in `~/.ssh/config`. `ProxyJump none` disables an inherited value.

### ProxyJump versus ProxyCommand

`ProxyJump` and `ProxyCommand` compete: whichever is specified first prevents later instances of the other from taking effect. `ProxyJump` is effectively shorthand for a `ProxyCommand` of the form `ssh -W %h:%p bastion`. Use `ProxyCommand` when:

- The client is older than 7.3 (`ProxyCommand ssh -W %h:%p bastion`).
- You need a non-SSH transport, for example an HTTP CONNECT proxy:
  `ProxyCommand /usr/bin/nc -X connect -x proxy.example.com:8080 %h %p` (check your `nc` flags).
- A helper passes a connected file descriptor: set `ProxyUseFdpass yes`.

Legacy `ProxyCommand ssh bastion nc %h %p` runs `nc` on the bastion. It can work when the bastion forbids SSH forwarding, but it needs a shell and a `nc` binary there, bypasses forwarding policy, and is harder to audit. Prefer fixing forwarding policy or using `ProxyJump`.

### Common jump failures

- `channel 0: open failed: administratively prohibited: open failed` — the bastion's `sshd` refused the forwarding channel. Causes: `AllowTcpForwarding no`, `DisableForwarding yes`, a `PermitOpen` list that lacks `target:22`, a `Match` block applying to the jump user, or `authorized_keys` options (`restrict`, `no-port-forwarding`, `permitopen=`). Note `AllowTcpForwarding local` is enough for `ProxyJump` and `-L`; `remote` only allows `-R`.
- `channel 0: open failed: connect failed: Connection refused` — the bastion reached the target IP, but nothing accepted on that port: `sshd` not running on the target, wrong port, or target firewall rejecting. Test from the bastion: `nc -vz 10.0.1.15 22`.
- `channel 0: open failed: connect failed: Connection timed out` or the jump hangs — the target is unreachable from the bastion (routing, security group, VPN, wrong private IP). Test on the bastion with `nc -vz` and `ip route`.
- `ssh_exchange_identification: Connection closed by remote host` / `kex_exchange_identification` through an old `ProxyCommand` — the proxy command failed or the bastion closed stdio (missing `nc`, shell banner/policy, or a `ForceCommand` on the bastion). Run the `ProxyCommand` manually to see its stderr.
- Password prompts twice — the jump host has no `Host` block with its key, or `-i` on the command line applied only to the destination. Add a `Host bastion` block with `User`, `Port`, `IdentityFile`, and `IdentitiesOnly yes`.
- `ProxyJump` loop — a `Host *` block sets `ProxyJump bastion` and also matches `bastion`; first value wins, so put `Host bastion` above it with `ProxyJump none`.
- Target key only on the bastion — the wrong design. Put the target's private key on your client (or add its public key to the target's `authorized_keys` from the client) and keep `ForwardAgent no`. Running SSH from inside the bastion is what forces agent forwarding or key copies.

### Agent forwarding safety

`ForwardAgent no` is the default. With `-A` or `ForwardAgent yes`, `sshd` creates a Unix socket on the remote host (under `~/.ssh/agent/` in OpenSSH 10.1+, formerly `/tmp/ssh-*/agent.*`) that relays signing requests to your local agent. Anyone who can access that socket — root, users who can bypass file permissions, or processes in your remote session — can authenticate as you to **any** host that accepts your loaded keys for as long as the session is open. Private key material is not copied, but signing authority is delegated; the `ssh(1)` man page calls agent forwarding risky and points to `-J` as the safer alternative.

Reduce the blast radius when forwarding is genuinely needed:

- Enable it per host only (`Host devbox` with `ForwardAgent yes`), never in `Host *`, and never to a shared or internet-facing bastion.
- Forward a minimal agent: clear keys (`ssh-add -D`), load only the one key needed, give it a lifetime (`ssh-add -t 2h key`), require confirmation (`ssh-add -c key`, needs `ssh-askpass`), or run a dedicated `ssh-agent` socket with one key and point `ForwardAgent` at it (`ForwardAgent /path/to/agent.sock`).
- Use `ssh-add -x` / `-X` to lock and unlock the agent, and `ssh-add -l` on the remote to confirm what is visible.
- End the session when done; forwarded sockets disappear with the session, but stale sockets can remain under `~/.ssh/agent/` (OpenSSH 10.1+ cleans stale agent sockets automatically; older `/tmp/ssh-*` directories may linger).
- Prefer alternatives: `ProxyJump` from the client; deploy keys or per-host keys stored on the remote with narrow `authorized_keys` options; SSH certificates; `ssh -J` plus `-L`/`-D` for non-SSH traffic instead of hopping interactively.

## Solutions

### Safe default

Use one key for the bastion, a different key for targets, both on your client, and no agent forwarding:

```sshconfig
Host bastion
    HostName bastion.example.com
    User jump
    Port 22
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

Host *.prod.internal
    User deploy
    ProxyJump bastion
```

```sh
ssh app1                                   # uses ProxyJump bastion
ssh -J jump@bastion.example.com:2222 deploy@10.0.1.15   # one-off without config
ssh -J jump@bastion1,jump@bastion2 deploy@10.0.1.15     # two hops
```

Harden a jump-only bastion with an early-sorting drop-in (`/etc/ssh/sshd_config.d/00-bastion.conf`):

```sshconfig
PasswordAuthentication no
KbdInteractiveAuthentication no
PermitRootLogin no
AllowUsers jump
AllowTcpForwarding local
PermitOpen 10.0.1.15:22 10.0.1.16:22
PermitTTY no
AllowAgentForwarding no
GatewayPorts no
```

- `AllowTcpForwarding local` permits `-L`, `-D`, `-W`, and `ProxyJump` while denying `-R`.
- `PermitOpen` lists concrete `host:port` destinations separated by spaces (no CIDR ranges, no commas inside a single entry); omit it to allow any destination, or list only the targets the jump user may reach.
- `PermitTTY no` keeps the account forwarding-only; `AllowAgentForwarding no` blocks forwarding on the bastion.
- Validate and reload: `sudo sshd -t && sudo systemctl reload ssh` (or `sshd`), then test from a second terminal before closing your session.

If a host truly needs your agent, scope it to that host and a minimal key:

```sshconfig
Host devbox
    HostName devbox.example.com
    User lin
    IdentityFile ~/.ssh/id_ed25519_dev
    ForwardAgent yes
```
```sh
ssh-add -D                                  # start clean
ssh-add -t 2h ~/.ssh/id_ed25519_git         # only the key needed remotely
ssh-add -c ~/.ssh/id_ed25519_git            # optional: confirm each use
ssh devbox
# On devbox: ssh-add -l shows the forwarded identity.
```

### Alternatives and trade-offs

- **`ProxyCommand ssh -W %h:%p bastion`:** works on older clients and allows per-hop options; equivalent to `ProxyJump`. `ProxyCommand none` disables it.
- **`ProxyCommand` with `nc`:** HTTP CONNECT proxies (`nc -X connect -x proxy:8080 %h %p`) or non-SSH transports; `ProxyUseFdpass yes` for fd-passing helpers.
- **`ProxyCommand ssh bastion nc %h %p`:** last resort when the bastion forbids forwarding. Needs shell and `nc` on the bastion, bypasses `AllowTcpForwarding`, and is less auditable.
- **`-J` versus config:** use `~/.ssh/config` for daily hosts and `-J` for one-offs. Remember `-i`, `-o`, `-p`, and `-l` on the command line configure the destination, not the jump host.
- **Multi-hop chains:** `ProxyJump jump1,jump2`; each hop must allow forwarding to the next, and every hop's host key is verified locally. Keep one `Host` block per hop.
- **Tunnels through a jump:** `ssh -J bastion -L 127.0.0.1:5433:db.internal:5432 target -N` opens the forward on the final target connection; `db.internal` is resolved from `target`.
- **`ssh -W` directly:** `ssh -W 10.0.1.15:22 bastion` streams raw TCP over stdio; useful inside `ProxyCommand` and scripts.
- **Limited forwarding agent:** start a second agent containing only the remote-needed key (`ssh-agent -a ~/.ssh/agent-git.sock`; `SSH_AUTH_SOCK=~/.ssh/agent-git.sock ssh-add key`), then set `ForwardAgent ~/.ssh/agent-git.sock` for that host. Limits what a compromised remote can sign with.
- **Agent alternatives:** deploy keys on the remote, SSH certificates for target access, or `ProxyJump` from the client so the remote never needs your agent at all.
- **Bastion access model:** dedicated `jump` user with key-only auth and `from=` restrictions on its key (`from="203.0.113.0/24",restrict,port-forwarding,permitopen="10.0.1.15:22" ssh-ed25519 AAAA... jump@laptop`); log sessions and monitor `Accepted`/`channel` lines. `restrict` turns off forwarding, PTY, agent, and X11, then `port-forwarding` and `permitopen` re-enable only the needed forward.

## Verify the fix

```sh
ssh app1 true; echo "exit=$?"
ssh -vv app1 true 2>&1 | grep -E 'Executing proxy|Authenticating to|Server accepts key|Authenticated to|Server host key'
ssh -G app1 | grep -Ei '^(proxyjump|proxycommand|forwardagent|identityfile) '
```
Passing: `exit=0`, the verbose output shows the proxy command, target authentication, and target host key, and `ssh -G` shows `proxyjump bastion`, `forwardagent no`, and the intended keys. On the bastion, `sudo journalctl -u ssh -n 20 --no-pager` shows the jump user's `Accepted publickey` and forwarding activity, and `sudo sshd -T | grep -Ei 'allowtcpforwarding|permitopen|allowagentforwarding|permittty'` shows the hardened policy. If agent forwarding is enabled, `ssh-add -l` on the remote lists only the intended key; after `ssh-add -D` locally it lists nothing.

## Rollback and aftercare

- Bypass a bad jump for one command: `ssh -o ProxyJump=none target` (or fix the `Host` block and use `-F /dev/null`). Remove `ProxyJump` lines from config if no longer needed.
- Revert bastion policy: delete the drop-in or restore the backup, `sudo sshd -t && sudo systemctl reload ssh`; keep the current session open until a new jump succeeds.
- Disable agent forwarding: remove `ForwardAgent yes` or pass `-a` to disable it; close forwarded sessions; on the remote, remove stale sockets under `~/.ssh/agent/` (OpenSSH 10.1+) or `/tmp/ssh-*` only if no session uses them.
- If a shared bastion was compromised while your agent was forwarded, treat every key loaded in that agent as exposed: remove those public keys from servers and providers, generate replacements, and review authentication logs.
- Keep bastion keys and target keys separate; rotate the bastion key independently; audit `authorized_keys` for `restrict` and `permitopen`; alert on unexpected jump-user logins.

## Common mistakes

- Enabling `ForwardAgent yes` in `Host *` or forwarding to a shared bastion, then hopping manually with `ssh -A`.
- Copying target private keys to the bastion instead of keeping them on the client.
- Putting `ProxyJump bastion` in `Host *` without `ProxyJump none` in the bastion block, causing a loop.
- Expecting `-i` or `-o` on `ssh -J` to configure the jump host; configure it in `~/.ssh/config`.
- Disabling forwarding on the bastion and then hitting `administratively prohibited` for every jump.
- Forgetting that the client verifies both bastion and target host keys; accepting an unknown target key blindly defeats the jump's protection.
- Using `ProxyCommand ssh bastion nc %h %p` without noting it needs shell and `nc` on the bastion and bypasses forwarding policy.
- Using `PermitOpen` with CIDR notation or comma-separated hosts; it takes space-separated `host:port` entries.
- Forwarding the whole agent when only one key or one host needs it.

## Official documentation

- [OpenSSH ssh](https://man.openbsd.org/ssh) — client options, config files and escape sequences.
- [OpenSSH ssh_config](https://man.openbsd.org/ssh_config) — client configuration keywords and precedence.
- [OpenSSH sshd_config](https://man.openbsd.org/sshd_config) — server configuration and hardening options.

## Related pages

- [SSH Client Config Patterns, Keepalive, and Multiplexing](./ssh-config-patterns.md)
- [SSH Keys, Permissions, and ssh-agent](./ssh-keys-and-agent.md)
- [Port Forwarding, SOCKS, and Reverse Tunnels](./port-forwarding-and-tunnels.md)
- [sshd Server Configuration and Hardening](./sshd-server-hardening.md)
- [Debugging SSH Connections with -vvv](./connection-debugging.md)
- [File Transfer with scp, sftp, and rsync](./scp-sftp-rsync.md)
