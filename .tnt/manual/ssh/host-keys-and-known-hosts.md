---
title: Host Keys, known_hosts, and Changed-Key Warnings
domain: ssh
tags: [ssh, known_hosts, host-key, fingerprint, ssh-keygen, ssh-keyscan, man-in-the-middle, strict-host-key-checking, update-host-keys]
symptoms:
  - "WARNING: REMOTE HOST IDENTIFICATION HAS CHANGED!"
  - "Host key verification failed."
  - "Offending ED25519 key in /home/user/.ssh/known_hosts:12"
  - "The authenticity of host '...' can't be established."
  - "No ED25519 host key is known for ... and you have requested strict checking."
  - "REMOTE HOST IDENTIFICATION HAS CHANGED after rebuilding a server or reusing a cloud IP"
risk: high
---

# Host Keys, known_hosts, and Changed-Key Warnings

## When to use

Use this page when SSH asks you to confirm a host fingerprint, refuses a host with a changed-key warning, or when you manage `known_hosts` for scripts, CI, load balancers, rebuilt servers, and cloud instances that reuse IP addresses. The central rule: a host key warning is a potential man-in-the-middle alarm until you verify the new fingerprint through a channel that does not depend on the SSH connection.

## 30-second triage

1. Read the whole warning before acting. It names the host and port, the key type, the `SHA256:...` fingerprint the server sent, and the conflicting line in `known_hosts` (`Offending ED25519 key in /home/you/.ssh/known_hosts:12`).
2. Find what is stored locally. `ssh-keygen -F` understands hashed entries; use the bracketed `[host]:port` form for non-default ports:
   ```sh
   ssh-keygen -F host
   ssh-keygen -F '[host]:2222'
   ```
   Expected output when found: `# Host host found: line 12` followed by the key line, exit 0. No output and exit 1 means no entry for that name/port.
3. Show the stored fingerprint next to the one from the server:
   ```sh
   ssh-keygen -lf ~/.ssh/known_hosts -F host
   ssh-keyscan -t ed25519 -p 22 host | ssh-keygen -lf -
   ```
   `ssh-keyscan` fetches from the network, so it only confirms what the server sends now; it is not proof of authenticity.
4. Verify the fingerprint out of band: cloud web console, serial/VNC console, provider's documented fingerprints, or on the server console `ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub`. Only after that matches, decide whether this is a legitimate rebuild or an attack.

## Stop the bleeding

- On `WARNING: REMOTE HOST IDENTIFICATION HAS CHANGED!`, **stop**. Do not run `ssh-keygen -R host` and reconnect on autopilot; that deletes the evidence and trains you to accept an unverified key.
- Treat it as a possible MITM until verified: disconnect, switch to a different network path if possible (for example a phone hotspot), and compare fingerprints through an independent channel.
- If you had a session open while the warning appeared, treat it as potentially intercepted: review `who`, `last -n 10`, `sudo ss -tnp`, and auth logs; rotate passwords and keys used in that session if anything looks wrong.
- Back up before any `known_hosts` edit: `cp ~/.ssh/known_hosts ~/.ssh/known_hosts.bak.$(date +%F-%H%M)`.
- Never silence the problem globally with `StrictHostKeyChecking no` or `UserKnownHostsFile /dev/null` in `~/.ssh/config`.

## Root cause and investigation

### How host key verification works

During key exchange the server presents one host key per algorithm it has (`ssh-ed25519`, `ecdsa-sha2-nistp256`, `ssh-rsa`, or a certificate). The client looks up the host in `~/.ssh/known_hosts` (and `/etc/ssh/ssh_known_hosts`, unless overridden) and compares the key. Lookup uses the resolved `HostName` by default, or `HostKeyAlias` if set — not the alias you typed. Non-default ports are stored as `[host]:port`; port 22 is stored bare. With `HashKnownHosts yes` (the default on Debian and Ubuntu) hostnames are stored as `|1|salt|hash` and cannot be grepped; use `ssh-keygen -F`, `-R`, and `-l -F`.

Common warnings and their meaning:

- `The authenticity of host 'host (203.0.113.10)' can't be established. ED25519 key fingerprint is SHA256:... Are you sure you want to continue connecting (yes/no/[fingerprint])?` — first contact, no stored key. Typing `yes` saves the key; typing the expected fingerprint is safer because it only accepts if it matches.
- `No ED25519 host key is known for host and you have requested strict checking.` then `Host key verification failed.` — `StrictHostKeyChecking yes` and no stored key for this host/key type.
- `WARNING: REMOTE HOST IDENTIFICATION HAS CHANGED!`, `Offending ED25519 key in ...:N`, `Host key for host has changed and you have requested strict checking.` — a stored key differs from the presented key.
- `Host key verification failed.` without more detail — usually a strict-mode unknown host or a failed lookup (wrong `UserKnownHostsFile`, running as another user, `HOME` mismatch).

### Legitimate causes of a changed key

- The server was rebuilt or reinstalled, or a cloud instance was replaced and the same public IP/DNS name now points to a new machine.
- A container or VM image was recreated, or a VM template was cloned without regenerating host keys. (Clones sharing host keys is itself a weakness: clients cannot tell instances apart.)
- The DNS name or IP was reassigned to a different host, or a load balancer is sending you to another backend with a different key.
- The server rotated keys: OpenSSH `UpdateHostKeys yes` lets a server send additional keys after you authenticate with an already-trusted key, so future rotations are learned automatically. Large providers also rotate published host keys from time to time.
- The port changed: a key stored for `host` does not cover `[host]:2222` and vice versa.

### Malicious or suspicious causes

A rogue Wi-Fi access point, ARP/DNS spoofing, a malicious proxy, or a compromised server can present a different key. There is no way to distinguish this from a rebuild using SSH alone, which is why out-of-band verification is mandatory before accepting.

### Server-side facts to check

```sh
sudo sshd -T | grep -iE '^(hostkey|hostkeyalgorithms|hostcertificate) '
ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub
ssh-keygen -lf /etc/ssh/ssh_host_rsa_key.pub
ls -l /etc/ssh/ssh_host_*_key.pub
```
`sshd` normally uses `/etc/ssh/ssh_host_ed25519_key`, `ssh_host_ecdsa_key`, and `ssh_host_rsa_key`. Windows clients keep `known_hosts` in `%USERPROFILE%\.ssh\known_hosts`; macOS uses `~/.ssh/known_hosts` like Linux. `ssh-keygen -A` generates any missing host keys (DSA is no longer generated). `UpdateHostKeys` is enabled by default when `UserKnownHostsFile` is the default and `VerifyHostKeyDNS` is off; it only learns keys after the current key is already trusted, and `ask` is incompatible with `ControlPersist`.

### Automation-relevant behavior

`StrictHostKeyChecking` accepts `ask` (default), `yes`, `accept-new`, and `no`. `accept-new` automatically adds keys for unknown hosts but still rejects changed keys. `no` adds new keys and permits changed keys. `CheckHostIP` defaults to `no`, so IP address changes alone do not trigger warnings unless you enable it or store IP-based entries.

## Solutions

### Safe default

**First connection to a new host**

1. Get the fingerprint from an independent source: cloud console, provider docs, or the server console.
2. Connect and compare the prompt's `SHA256:...` value. Prefer pasting the verified fingerprint at the `(yes/no/[fingerprint])` prompt over typing `yes`.
3. Confirm the stored entry afterwards:
   ```sh
   ssh-keygen -F host
   ssh-keygen -lf ~/.ssh/known_hosts -F host
   ```

**Legitimate server rebuild or IP reuse**

1. Verify the new fingerprint out of band (console or provider).
2. Back up and remove the old entry. `-R` keeps the previous file as `known_hosts.old`:
   ```sh
   cp ~/.ssh/known_hosts ~/.ssh/known_hosts.bak.$(date +%F-%H%M)
   ssh-keygen -R host
   # Non-default port:
   ssh-keygen -R '[host]:2222'
   ```
   Expected output: `# Host host found: line 12`, `/home/you/.ssh/known_hosts updated.`, and `Original contents retained as /home/you/.ssh/known_hosts.old`.
3. Reconnect, verify the prompt's fingerprint matches the out-of-band value, and accept it.
4. Test strict mode: `ssh -o StrictHostKeyChecking=yes host true` must succeed without a prompt.

**Load balancers and multiple backends**

Store every backend key as a separate line for the same hostname (multiple entries per host are allowed), or give each backend its own alias plus `HostKeyAlias` so each has an independent known_hosts identity. Keep `UpdateHostKeys yes` so a trusted server can teach the client its other key types.

**Automation and CI**

Pre-seed a dedicated `known_hosts` file with verified keys (injected from configuration management or a secret store) and refuse anything else:

```sh
ssh -o StrictHostKeyChecking=yes \
    -o UserKnownHostsFile="$HOME/.ssh/known_hosts_ci" \
    -o BatchMode=yes host true
```
If keys cannot be pre-seeded, `StrictHostKeyChecking=accept-new` is the least-bad bootstrap: it trusts the first key (TOFU) but blocks later changes. Never use `StrictHostKeyChecking=no` for automation.

**Baseline client config**

```sshconfig
Host *
    StrictHostKeyChecking ask
    UserKnownHostsFile ~/.ssh/known_hosts
    HashKnownHosts yes
    UpdateHostKeys yes
```
Use `StrictHostKeyChecking yes` for hosts where you have pre-installed keys and want zero prompts. `VisualHostKey yes` adds randomart to prompts and `ssh-keygen -lv -f key.pub` prints it for comparison.

### Alternatives and trade-offs

- **`StrictHostKeyChecking yes`:** strongest interactive/automation setting; rejects unknown hosts and changed keys. Cost: you must distribute keys first, so it is awkward for ephemeral hosts.
- **`StrictHostKeyChecking accept-new`:** adds unknown hosts automatically but rejects changed keys. Good for CI and first-run tooling; still vulnerable to MITM on the very first connection.
- **`StrictHostKeyChecking no`:** auto-adds and accepts changed keys. Only acceptable in an isolated test lab; it removes protection against MITM entirely.
- **`-o UserKnownHostsFile=/dev/null -o StrictHostKeyChecking=no`:** common in disposable containers, but disables verification every run. Prefer baking verified known_hosts into the image.
- **`HostKeyAlias`:** lets several hosts or ports share one name, or gives a tunneled host a stable identity. Use it deliberately; a wrong alias causes mismatches.
- **`@cert-authority` and `@revoked` lines:** trust host certificates signed by a CA (`@cert-authority *.example.com ssh-ed25519 AAAA...`) and block specific keys (`@revoked ssh-ed25519 AAAA...`). Scales well for fleets but requires a CA.
- **SSHFP / `VerifyHostKeyDNS`:** publishes host key fingerprints in DNSSEC-signed DNS. Rarely deployed; only trustworthy with DNSSEC validation.
- **`ssh-keyscan -H -t ed25519 -p 2222 host >> known_hosts`:** useful for bootstrapping, but unauthenticated. Verify the fetched fingerprint out of band before trusting the file.
- **`UpdateHostKeys ask`:** asks before learning new keys from a server; more control, but incompatible with `ControlPersist` and adds prompts.
- **Regenerating server host keys:** `sudo ssh-keygen -A` creates missing keys. **DANGER:** deleting `/etc/ssh/ssh_host_*` and regenerating changes the server's identity for every client and breaks strict automation. Do it only when keys are compromised or cloned, back up first, and announce new fingerprints out of band.

## Verify the fix

```sh
ssh-keygen -F host && ssh-keygen -lf ~/.ssh/known_hosts -F host
ssh -o StrictHostKeyChecking=yes host true; echo "exit=$?"
ssh -vvv host true 2>&1 | grep -E 'Server host key|is known and matches|Authenticated to'
```
Passing: `-F` prints the entry, its fingerprint matches the out-of-band value, the strict connection exits 0 without prompting, and `-vvv` shows `Server host key: ssh-ed25519 SHA256:...`, `Host 'host' is known and matches the ED25519 host key.`, and `Authenticated to ...`.

## Rollback and aftercare

- Restore the backup: `cp ~/.ssh/known_hosts.bak.YYYY-MM-DD-HHMM ~/.ssh/known_hosts`, or copy `known_hosts.old` (only the most recent pre-`-R` state).
- If you accepted a wrong key, remove it (`ssh-keygen -R host`), then rotate passwords, API tokens, and keys used during any session to that host, and review server logs for unexpected logins.
- After a legitimate rebuild, update CI known_hosts, monitoring checks, and teammates' entries so they do not hit the same warning.
- **DANGER:** never delete or regenerate server host keys as a "fix" for client warnings; that shifts the problem to every client and breaks strict verification. Back up `/etc/ssh/ssh_host_*` and distribute fingerprints out of band if rotation is truly required.

## Common mistakes

- Reflexively running `ssh-keygen -R host` and reconnecting without verifying the new fingerprint; this defeats the warning entirely.
- Setting `StrictHostKeyChecking no` or `/dev/null` known_hosts in `~/.ssh/config` to stop prompts.
- Treating `ssh-keyscan` output as proof: it comes over the same network path an attacker controls.
- Using `ssh-keygen -F host` for a host on port 2222; the entry is `[host]:2222`.
- Grepping a hashed `known_hosts` for a hostname; use `ssh-keygen -F`.
- Confusing a user key fingerprint (`ssh-keygen -lf ~/.ssh/id_ed25519.pub`) with a server host key fingerprint.
- Cloning VM or container images without regenerating host keys, so every clone shares one identity.
- Accepting a changed key on a production host because "the IP was recycled" without checking the console first.

## Official documentation

- [OpenSSH ssh](https://man.openbsd.org/ssh) — client options, config files and escape sequences.
- [OpenSSH ssh_config](https://man.openbsd.org/ssh_config) — client configuration keywords and precedence.
- [OpenSSH sshd_config](https://man.openbsd.org/sshd_config) — server configuration and hardening options.

## Related pages

- [Debugging SSH Connections with -vvv](./connection-debugging.md)
- [SSH Client Config Patterns, Keepalive, and Multiplexing](./ssh-config-patterns.md)
- [sshd Server Configuration and Hardening](./sshd-server-hardening.md)
- [SSH Keys, Permissions, and ssh-agent](./ssh-keys-and-agent.md)
