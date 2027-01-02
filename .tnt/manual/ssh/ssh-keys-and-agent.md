---
title: SSH Keys, Permissions, and ssh-agent
domain: ssh
tags: [ssh, ssh-keygen, ssh-agent, ssh-add, ssh-copy-id, authorized-keys, public-key-authentication, permissions, passphrase]
symptoms:
  - "Permission denied (publickey)."
  - "Too many authentication failures"
  - "WARNING: UNPROTECTED PRIVATE KEY FILE!"
  - "Permissions 0644 for '/home/user/.ssh/id_ed25519' are too open."
  - "Authentication refused: bad ownership or modes for directory /home/user/.ssh"
  - "ssh-add: Could not open a connection to your authentication agent."
  - "Enter passphrase for key ... every time I connect"
  - "sign_and_send_pubkey: signing failed ... agent refused operation"
risk: medium
---

# SSH Keys, Permissions, and ssh-agent

## When to use

Use this page when key-based login fails, or when you need to create, install, protect, or retire SSH keys. It covers `ssh-keygen`, `ssh-copy-id`, `ssh-agent`, `ssh-add`, permission checks, passphrases, and the usual `Permission denied (publickey)` causes on Linux, macOS, and Windows.

## 30-second triage

1. Check ownership and modes. Healthy: home is not group/world-writable (755/750),
   `~/.ssh` is 700, private keys and `config` are 600, public keys are 644.
   ```sh
   stat -c '%a %U:%G %n' ~ ~/.ssh ~/.ssh/* 2>/dev/null   # macOS: stat -f '%Lp %Su:%Sg %N' ...
   ```
2. Check the agent. Exit 0 lists fingerprints; exit 1 means no reachable agent;
   exit 2 means the agent has no identities.
   ```sh
   ssh-add -l; echo "exit=$?"
   ```
3. Check what the client will use for this host:
   ```sh
   ssh -G deploy@app1.example.com | grep -iE '^(user|hostname|port|identityfile|identitiesonly|addkeystoagent) '
   ```
4. Capture one verbose login and keep the key lines:
   ```sh
   ssh -vvv -o ConnectTimeout=10 deploy@app1.example.com true 2>&1 | \
     grep -E 'Offering public key|Server accepts key|Authenticated to|Permission denied|Too many authentication'
   ```
   - `Offering public key` -> `Server accepts key` -> `Authenticated to ... using "publickey"` means auth worked; later failures are not key problems.
   - No `Offering public key`: wrong user, wrong `IdentityFile`, or key not loaded.
   - `Too many authentication failures`: the agent offered too many keys before the right one.

## Stop the bleeding

Fix modes minimally; never use recursive `chmod 777`.

```sh
chmod 700 ~/.ssh
chmod 600 ~/.ssh/config ~/.ssh/authorized_keys ~/.ssh/id_* 2>/dev/null
chmod 644 ~/.ssh/*.pub 2>/dev/null
```

If a private key may have leaked (pasted into chat, committed to git, copied to a
shared host), remove its public key from every `authorized_keys`, revoke it in any
hosting provider UI (removing it locally does not revoke it), and generate a
replacement. Back up before editing:

```sh
cp ~/.ssh/authorized_keys ~/.ssh/authorized_keys.bak.$(date +%F)
```

**DANGER:** deleting or truncating `authorized_keys` can lock every key out of the
account. Back it up and keep an existing session open while editing.

## Root cause and investigation

### 1. Local private-key permissions

`WARNING: UNPROTECTED PRIVATE KEY FILE!` or `Permissions 0644 for ... are too open`
is emitted by the client before authentication. Check every path component, not
just the key. `~/.ssh` must be 700 and private keys 600; fix with the `chmod`
commands above.

### 2. Server-side StrictModes rejections

With `StrictModes yes` (default), `sshd` refuses keys when the home directory,
`~/.ssh`, or `authorized_keys` is owned by another user or is group/world-writable.
Read the server log:

```sh
sudo journalctl -u ssh -n 30 --no-pager     # Debian/Ubuntu unit is ssh
sudo journalctl -u sshd -n 30 --no-pager    # RHEL/Fedora/Arch
sudo grep -E 'Authentication refused|bad ownership|Failed publickey|Accepted publickey' /var/log/auth.log
```

- `Authentication refused: bad ownership or modes for directory /home/deploy/.ssh`
  or `... for file .../authorized_keys` — on the server run
  `chmod go-w ~ ~/.ssh; chmod 700 ~/.ssh; chmod 600 ~/.ssh/authorized_keys`.
- `Failed publickey for deploy from 203.0.113.5 ...` — key received and rejected:
  wrong account, key not installed, or restricted by `from=`, `command=`,
  `expiry-time=`, or `restrict` options in `authorized_keys`.
- `Accepted publickey for deploy ... ED25519 SHA256:...` — authentication succeeded.
- On RHEL/Fedora with SELinux, wrong context also blocks keys:
  `ls -Z ~/.ssh ~/.ssh/authorized_keys` then `restorecon -Rv ~/.ssh` (expect
  `ssh_home_t`). A home directory on NFS with root squash can make
  `authorized_keys` unreadable to `sshd`; keep it on local disk or set
  `AuthorizedKeysFile`.

### 3. The client never offers the key

Common causes: wrong remote user (`ssh host` uses your local username); a `Host` block matches the alias you typed, not the `HostName`; `IdentityFile` names a missing file; `IdentitiesOnly yes` without listing the key; or an encrypted key not loaded in the agent. Confirm with `ssh -G` (triage step 3). A world-writable or unreadable `~/.ssh/config` is ignored or rejected; keep it 600.

### 4. Too many keys in the agent

`Received disconnect from ...: 2: Too many authentication failures` appears when the agent tries more keys than the server's `MaxAuthTries` (default 6). Stop offering everything with a host block:

```sshconfig
Host app1
    HostName 203.0.113.10
    User deploy
    IdentityFile ~/.ssh/id_ed25519_app1
    IdentitiesOnly yes
```

### 5. Public key not installed correctly

- Confirm the key is in the right account's `~/.ssh/authorized_keys`, or the path set by `AuthorizedKeysFile`. Windows administrators use `C:\ProgramData\ssh\administrators_authorized_keys`.
- One key per line, no wrapping, trailing newline present. If edited on Windows, `grep -c $'\r' ~/.ssh/authorized_keys` must be 0.
- Key options (`from=`, `command=`, `no-pty`, `restrict`) can silently deny login; test with a fresh line containing only `ssh-ed25519 AAAA... comment`.
- Compare `ssh-keygen -lf ~/.ssh/id_ed25519_app1.pub` locally with `ssh-keygen -lf ~/.ssh/authorized_keys` on the server.

### 6. Agent and passphrase problems

- `Could not open a connection to your authentication agent`: `SSH_AUTH_SOCK` is unset or stale. Run `eval "$(ssh-agent -s)"` in that shell.
- `sign_and_send_pubkey: signing failed ... agent refused operation`: agent locked (`ssh-add -x`), a `ssh-add -c` confirmation was dismissed, or no askpass prompt.
- OpenSSH 10.1+ keeps agent sockets under `~/.ssh/agent/` instead of `/tmp/ssh-*/agent.*`. Old shells still exporting a deleted `/tmp` socket cannot reach a new agent; re-evaluate `ssh-agent` there. `ssh-agent -T` restores `/tmp`.
- Encrypted key not in an agent prompts every login; use `ssh-add` or `AddKeysToAgent yes`.

### 7. Key type and algorithm mismatches

- DSA (`ssh-dss`) was removed in OpenSSH 10.0; replace those keys with Ed25519.
- RSA keys still work: OpenSSH 8.8+ disabled only the SHA-1 `ssh-rsa` signature, not RSA keys. RSA keys sign with `rsa-sha2-256` or `rsa-sha2-512`.
- `ssh-ed25519` is the default and works on OpenSSH 6.5+. For an old appliance that rejects it, create a dedicated RSA key instead of weakening global defaults.
- FIDO keys (`-t ed25519-sk`) require a supported token, touch confirmation, and server support for `sk-ssh-ed25519@openssh.com`.

## Solutions

### Safe default

1. Generate a dedicated Ed25519 key with a passphrase:
   ```sh
   ssh-keygen -t ed25519 -C "lin@laptop-2027-01-app1" -f ~/.ssh/id_ed25519_app1
   ```
   Expected: `Your identification has been saved in ...`, a `SHA256:...`
   fingerprint, and randomart. Enter a non-empty passphrase. Check later with
   `ssh-keygen -lf ~/.ssh/id_ed25519_app1.pub`.
2. Lock down modes (see Stop the bleeding).
3. Install the public key with `ssh-copy-id` (add `-p 2222` for a custom port;
   `-s` for SFTP-only servers; `-n` for a dry run):
   ```sh
   ssh-copy-id -i ~/.ssh/id_ed25519_app1.pub deploy@app1.example.com
   ssh -i ~/.ssh/id_ed25519_app1 -o IdentitiesOnly=yes deploy@app1.example.com 'echo OK'
   ```
   Expected final line from `ssh-copy-id`: `Number of key(s) added: 1`. Manual
   install on the server (use `>>`, never `>`):
   ```sh
   install -d -m 700 ~/.ssh
   printf '%s\n' 'ssh-ed25519 AAAAC3Nza... lin@laptop-2027-01-app1' >> ~/.ssh/authorized_keys
   chmod 600 ~/.ssh/authorized_keys
   ```
4. Add a per-host block to `~/.ssh/config`:
   ```sshconfig
   Host app1
       HostName 203.0.113.10
       User deploy
       Port 22
       IdentityFile ~/.ssh/id_ed25519_app1
       IdentitiesOnly yes
       AddKeysToAgent yes
   ```
5. Load the key into an agent. Linux:
   ```sh
   eval "$(ssh-agent -s)"
   ssh-add ~/.ssh/id_ed25519_app1
   ssh-add -l
   ```
   macOS keychain: `ssh-add --apple-use-keychain ~/.ssh/id_ed25519_app1`, plus `UseKeychain yes` and `IgnoreUnknown UseKeychain` in the config so the same file works on Linux (`-K`/`-A` are deprecated aliases). Windows, once in elevated PowerShell: `Get-Service ssh-agent | Set-Service -StartupType Automatic; Start-Service ssh-agent`, then in a normal shell `ssh-add $env:USERPROFILE\.ssh\id_ed25519_app1`. Systems with a user unit: `systemctl --user enable --now ssh-agent`; verify with `systemctl --user status ssh-agent`.
6. Verify with triage step 4: `Authenticated to app1 ... using "publickey"`, exit 0.

### Alternatives and trade-offs

- **RSA 4096 for legacy peers:** `ssh-keygen -t rsa -b 4096 -a 64 -f ~/.ssh/id_rsa_legacy`.
  Slower and larger, but accepted by very old servers. Never generate new DSA keys.
- **FIDO security key:** `ssh-keygen -t ed25519-sk -O resident -f ~/.ssh/id_ed25519_sk`.
  Private key stays on hardware; login needs a touch. Add a backup key early.
- **One key per role or host:** limits blast radius and makes revocation precise;
  costs more `Host` blocks. Pair with `IdentitiesOnly yes`.
- **SSH certificates:** a CA signs short-lived keys
  (`ssh-keygen -s ca_key -I lin -n deploy -V +12h key.pub`); servers trust the CA
  via `TrustedUserCAKeys`. Better for fleets, but needs a CA and sane clocks.
- **Agent controls:** `ssh-add -t 8h key` expires an identity; `ssh-add -c key` confirms each use (needs `ssh-askpass`); `ssh-add -x` / `-X` lock and unlock; `ssh-add -d key` removes one; `ssh-add -D` clears all.
- **Fixed agent socket:** `ssh-agent -a ~/.ssh/agent.sock` plus `export SSH_AUTH_SOCK=~/.ssh/agent.sock` survives tmux/screen shells.
- **Housekeeping:** `ssh-keygen -p -f key` changes a passphrase; `ssh-keygen -y -f key > key.pub` regenerates the public key from the private key.

## Verify the fix

```sh
ssh -o BatchMode=yes -o IdentitiesOnly=yes -i ~/.ssh/id_ed25519_app1 deploy@app1.example.com 'echo OK'
```
Passing output is `OK` with exit 0. `BatchMode=yes` also proves no passphrase
prompt is needed (the key is loaded or unencrypted).

```sh
ssh -vvv -o IdentitiesOnly=yes app1 true 2>&1 | grep -E 'Server accepts key|Authenticated to'
ssh-add -l
ssh-keygen -lf ~/.ssh/id_ed25519_app1.pub
```
The two fingerprints must match. On the server, `journalctl -u ssh -n 5` should
show `Accepted publickey for deploy ... ED25519 SHA256:...`.

## Rollback and aftercare

- Remove a server key: back up `authorized_keys`, delete only the matching line, and test from a **second** terminal while keeping the current session open.
- `ssh-add -d ~/.ssh/id_ed25519_app1` removes one agent identity; `ssh-add -D` clears all (every shell using that agent loses access).
- **DANGER:** `rm ~/.ssh/id_ed25519_app1` is irreversible. Keep an encrypted backup until the replacement is proven on every host and any encrypted data is migrated.
- Rotation order: create new key, install on all servers, test every host, then remove old public keys and delete the old local key.
- Store `~/.ssh` backups encrypted only; never commit keys to git. Audit servers with `ssh-keygen -lf ~/.ssh/authorized_keys`.

## Common mistakes

- `chmod -R 777 ~/.ssh`: breaks `StrictModes` further and exposes private keys.
- Overwriting `authorized_keys` with `>` instead of appending with `>>`.
- Copying a private key to a server or jump host; only public keys belong there.
- One passphrase-less key for every host, then fighting the agent key order.
- Running `ssh-add` in one terminal and expecting another terminal with a different `SSH_AUTH_SOCK` to see the key.
- Using the real hostname in `Host` when you connect through an alias, or regenerating keys when the server log already shows the real cause (`Failed publickey`, `bad ownership or modes`, `AllowUsers`).

## Official documentation

- [OpenSSH ssh](https://man.openbsd.org/ssh) — client options, config files and escape sequences.
- [OpenSSH ssh_config](https://man.openbsd.org/ssh_config) — client configuration keywords and precedence.
- [OpenSSH sshd_config](https://man.openbsd.org/sshd_config) — server configuration and hardening options.

## Related pages

- [SSH Client Config Patterns, Keepalive, and Multiplexing](./ssh-config-patterns.md)
- [Debugging SSH Connections with -vvv](./connection-debugging.md)
- [sshd Server Configuration and Hardening](./sshd-server-hardening.md)
- [ProxyJump, Bastions, and Agent Forwarding Safety](./proxyjump-and-bastions.md)
- [File Transfer with scp, sftp, and rsync](./scp-sftp-rsync.md)
