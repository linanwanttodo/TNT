---
title: sshd Server Configuration and Hardening
domain: ssh
tags: [sshd, sshd_config, hardening, permitrootlogin, passwordauthentication, ssh.socket, systemd, fail2ban, selinux, firewall, macos, windows]
symptoms:
  - "PasswordAuthentication no is ignored and password login still works"
  - "PermitRootLogin no has no effect"
  - "sshd: no hostkeys available -- exiting"
  - "Missing privilege separation directory: /run/sshd"
  - "Bad configuration option"
  - "Changing Port in sshd_config does not change the listening port on Ubuntu 24.04"
  - "Authentication refused: bad ownership or modes"
  - "Locked out after disabling password authentication"
  - "Connection closed by ... port 22 [preauth]"
risk: high
---

# sshd Server Configuration and Hardening

## When to use

Use this page to configure and harden the SSH daemon on Linux servers, to understand why a setting in `/etc/ssh/sshd_config` appears to be ignored, to change the SSH port safely, to avoid and recover from lockouts, and for the macOS and Windows server equivalents. Almost every "my sshd setting does nothing" report comes from first-value-wins precedence and drop-in files, not from sshd ignoring you.

## 30-second triage

1. Read the **effective** configuration, not the file you edited:
   ```sh
   sudo sshd -T | grep -Ei '^(permitrootlogin|passwordauthentication|kbdinteractiveauthentication|pubkeyauthentication|permitemptypasswords|allowusers|allowgroups|maxauthtries|allowtcpforwarding|gatewayports|clientaliveinterval|clientalivecountmax|logingracetime|maxstartups|persourcepenalties|permitopen) '
   ```
   For settings inside `Match` blocks, add the connection spec: `sudo sshd -T -C user=deploy,host=client.example.com,addr=203.0.113.5 | grep -Ei '...'`.
2. Validate syntax: `sudo sshd -t; echo "exit=$?"`. No output and `exit=0` means valid; errors name the file and line.
3. Find who owns the listener and which units are active:
   ```sh
   systemctl is-active ssh.socket ssh.service 2>/dev/null   # Debian/Ubuntu; RHEL/Fedora uses sshd.service
   sudo ss -tlnp | grep -E 'sshd|systemd'
   systemctl cat ssh.socket 2>/dev/null | grep -i ListenStream
   ```
4. Inspect drop-ins and the `Include` line:
   ```sh
   ls -l /etc/ssh/sshd_config.d/
   grep -n '^Include' /etc/ssh/sshd_config
   ```
5. Recent server log: `sudo journalctl -u ssh -n 30 --no-pager` (or `-u sshd`).

## Stop the bleeding

- Keep an existing SSH session open until a **new** connection from a second terminal (ideally from outside your current network path) succeeds.
- Confirm you have out-of-band access before changing authentication, `AllowUsers`, the port, or the firewall: cloud serial/VNC console, provider web console, or physical/IPMI access.
- Back up before editing:
  ```sh
  sudo cp -a /etc/ssh/sshd_config /etc/ssh/sshd_config.bak.$(date +%F-%H%M)
  sudo cp -a /etc/ssh/sshd_config.d /root/sshd_config.d.bak.$(date +%F-%H%M)
  ```
- Always `sudo sshd -t` before `sudo systemctl reload ssh` (Debian/Ubuntu) or `sudo systemctl reload sshd` (RHEL/Fedora/Arch). Reload re-reads config without replacing the listener.
- Allow any new SSH port in the firewall **before** switching, and keep the old rule until the new port is proven.
- Do not run `ufw enable` or tighten firewall defaults over SSH without first checking that SSH is allowed: `sudo ufw status verbose`.
- If a change locks you out, use the console/rescue path in Rollback instead of retrying logins (retries can trigger `PerSourcePenalties`).

## Root cause and investigation

### Why your sshd_config line is ignored

`sshd_config` uses **first obtained value wins**. Most distributions put `Include /etc/ssh/sshd_config.d/*.conf` near the top of `/etc/ssh/sshd_config`, and the glob is read in lexical order. Files such as Ubuntu/Debian cloud-init's `50-cloud-init.conf` (often `PasswordAuthentication yes`) or RHEL/Fedora's `50-redhat.conf` are read before `99-hardening.conf`, so the vendor file wins. Settings placed in the main file after the `Include` line also lose to any drop-in.

Fix: put your overrides in a file that sorts first, `/etc/ssh/sshd_config.d/00-hardening.conf`, and comment out conflicting active lines above the `Include` in the main file. Do not edit `50-cloud-init.conf` directly; cloud-init can rewrite it. Then prove the result with `sudo sshd -T | grep -i passwordauthentication`. Cloud-init images can also be configured through `ssh_pwauth: false` in user-data.

`sshd -T` prints the effective configuration after includes, first-wins, and (with `-C`) `Match` evaluation. Reading config files by hand is not proof.

### Ubuntu/Debian socket activation and port changes

On Ubuntu 22.10+ and Debian 13, `ssh.socket` (systemd socket activation) may own the listening port. Editing `Port` in `sshd_config` and restarting `ssh.service` can leave systemd still listening on 22. Check `systemctl is-active ssh.socket` and `systemctl cat ssh.socket`. Fix by overriding the socket unit:

```sh
sudo systemctl edit ssh.socket
```
Add, with the empty `ListenStream=` first (it clears inherited values):
```ini
[Socket]
ListenStream=
ListenStream=0.0.0.0:2222
ListenStream=[::]:2222
```
Then apply and allow the port before testing:
```sh
sudo systemctl daemon-reload
sudo systemctl restart ssh.socket
sudo ss -tlnp | grep -E ':22\b|:2222\b'
sudo ufw allow 2222/tcp        # or the firewalld equivalent
```
On systems without active `ssh.socket`, set `Port 2222` in `/etc/ssh/sshd_config` or a drop-in, `sudo sshd -t`, `sudo systemctl restart ssh`, and open the firewall. On RHEL/Fedora with SELinux, label the new port: `sudo semanage port -a -t ssh_port_t -p tcp 2222` (or `-m` if it exists) and check `sudo semanage port -l | grep ssh`. Keep the old port open until `ssh -p 2222 user@host` succeeds from a second terminal.

### Common sshd startup and configuration errors

- `sshd: no hostkeys available -- exiting` — host keys are missing or unreadable. Check `ls -l /etc/ssh/ssh_host_*` and `sudo sshd -T | grep -i '^hostkey '`; generate missing keys with `sudo ssh-keygen -A`.
- `Missing privilege separation directory: /run/sshd` — the runtime directory does not exist (common in containers). Create it: `sudo install -d -m 0755 /run/sshd` (and ensure it is recreated at boot via tmpfiles/systemd on real hosts).
- `Bad configuration option: ...` — typo or an option newer than the installed OpenSSH; compare with `sshd -V` and the man page for that version.
- `Directive '...' is not allowed within a Match block` — move that keyword above the first `Match`.
- `Authentication refused: bad ownership or modes for ...` — `StrictModes` rejection; see [SSH Keys, Permissions, and ssh-agent](./ssh-keys-and-agent.md).

### Authentication and access-control facts

- `PermitRootLogin` default is `prohibit-password` (key-only root). `no` disables root entirely; make sure a non-root sudo user works before choosing `no`.
- `PasswordAuthentication yes` and `KbdInteractiveAuthentication yes` are upstream defaults; distro and cloud drop-ins vary. Disabling both is what actually stops password-style logins (`KbdInteractiveAuthentication` covers PAM keyboard-interactive, often password prompts).
- `AllowUsers`/`AllowGroups` are checked after `DenyUsers`/`DenyGroups`; a typo in `AllowUsers` can lock out everyone. Test with `sshd -T -C user=...`.
- `MaxAuthTries` default 6: lowering it increases `Too many authentication failures` for clients with large agents; pair with client `IdentitiesOnly yes`.
- `PerSourcePenalties` (OpenSSH 9.8+, on by default) blocks source addresses that fail auth, connect without authenticating, or hit grace timeouts. Defaults include `authfail:5s`, `grace-exceeded:10s`, `min:15s`, `max:10m`. Behind NAT one bad client can block colleagues; exempt trusted admin/monitoring IPs with `PerSourcePenaltyExemptList 203.0.113.10` and check the server log for `PerSourcePenalties`/penalty messages (block logging improved in 10.1).
- Defaults worth knowing: `AllowTcpForwarding yes`, `GatewayPorts no`, `ClientAliveInterval 0`, `ClientAliveCountMax 3`, `LoginGraceTime 120`, `MaxStartups 10:30:100`, `MaxSessions 10`. Check the installed version with `sshd -V`.

## Solutions

### Safe default

Write a single early-sorting hardening drop-in. Keep `UsePAM yes` so PAM account and session handling (expired passwords, limits) keeps working.

```sh
sudo tee /etc/ssh/sshd_config.d/00-hardening.conf >/dev/null <<'EOF'
# Managed SSH hardening. First value wins; 00- sorts before vendor drop-ins.
PermitRootLogin no
PasswordAuthentication no
KbdInteractiveAuthentication no
PubkeyAuthentication yes
PermitEmptyPasswords no
MaxAuthTries 3
LoginGraceTime 30
ClientAliveInterval 300
ClientAliveCountMax 2
X11Forwarding no
AllowAgentForwarding no
PermitTunnel no
MaxStartups 10:30:60
MaxSessions 5
LogLevel VERBOSE
UsePAM yes
# PerSourcePenaltyExemptList 203.0.113.10
# AllowUsers deploy admin
# AllowTcpForwarding no      # only if no -L/-R/-D tunnels or ProxyJump are needed
EOF
sudo sshd -t && sudo sshd -T | grep -Ei '^(permitrootlogin|passwordauthentication|kbdinteractiveauthentication|pubkeyauthentication|maxauthtries|logingracetime|clientaliveinterval|clientalivecountmax|allowtcpforwarding|x11forwarding|usePAM) '
```

Adjust before applying:

- Do **not** uncomment `AllowUsers` until it lists a user who can log in and escalate; a typo locks everyone out.
- `PermitRootLogin no` requires a working non-root sudo user. Use `prohibit-password` if root key login is genuinely needed.
- `AllowTcpForwarding no` and `AllowAgentForwarding no` break tunnels, SOCKS, and `ProxyJump` through this host. Leave them at `yes` on bastions and tunnel servers; restrict forwarding with `PermitOpen`/`Match` instead.
- For per-user exceptions use `Match` blocks at the end of the file, for example:
  ```sshconfig
  Match User tunnel
      AllowTcpForwarding local
      PermitOpen 10.0.1.15:5432
  ```
  Verify with `sudo sshd -T -C user=tunnel,host=client.example.com,addr=203.0.113.5 | grep -Ei 'allowtcpforwarding|permitopen'`.
- On cloud images also check `grep -R PasswordAuthentication /etc/ssh/sshd_config.d/` and confirm `sshd -T` shows `passwordauthentication no`.
- Add your admin/monitoring IPs to `PerSourcePenaltyExemptList` if NAT or automated probes cause blocks.

Apply and test without closing your current session:

```sh
sudo sshd -t && sudo systemctl reload ssh    # or: sudo systemctl reload sshd
# From a second terminal:
ssh -o BatchMode=yes deploy@server 'echo OK'
```

Firewall and brute-force layer:

```sh
sudo ufw status verbose
sudo ufw allow 22/tcp          # or: sudo ufw limit 22/tcp
sudo firewall-cmd --permanent --add-service=ssh && sudo firewall-cmd --reload   # firewalld
```
`PerSourcePenalties` already throttles password guessing and pre-auth floods; fail2ban is optional. If you use fail2ban, keep one jail and test it: create `/etc/fail2ban/jail.d/sshd.local` with `[sshd]`, `enabled = true`, `backend = systemd`, then `sudo systemctl restart fail2ban` and `sudo fail2ban-client status sshd`. Avoid aggressive bans on NATed or monitoring IPs; allowlist them.

macOS server: enable Remote Login in System Settings > General > Sharing (or `sudo systemsetup -setremotelogin on`). Config is `/etc/ssh/sshd_config`; test with `sudo /usr/sbin/sshd -t`; reload by toggling Remote Login or `sudo launchctl kickstart -k system/com.openssh.sshd`.

Windows server: install the optional feature `OpenSSH.Server~~~~0.0.1.0` if needed, then `Start-Service sshd; Set-Service -Name sshd -StartupType Automatic`. Config lives at `C:\ProgramData\ssh\sshd_config`; validate with `sshd -t` in an elevated prompt and apply with `Restart-Service sshd`. Administrators' keys go in `C:\ProgramData\ssh\administrators_authorized_keys` with ACLs set via `icacls.exe "C:\ProgramData\ssh\administrators_authorized_keys" /inheritance:r /grant "Administrators:F" /grant "SYSTEM:F"`. Logs are in Event Viewer under Applications and Services Logs > OpenSSH > Operational.

### Alternatives and trade-offs

- **Cloud-init user-data:** set `ssh_pwauth: false` and inject keys via `ssh_authorized_keys` at provisioning time. Cleaner than post-boot edits, but only applies at instance creation.
- **Configuration management (Ansible/Packer image build):** the right way for fleets; test with `sshd -T` in CI or on a canary host before rolling out.
- **`AuthenticationMethods publickey`:** explicit single-factor key-only policy; equivalent to disabling password and keyboard-interactive for most setups. `publickey,password` forces two factors.
- **`Match Address`/`Match User` exceptions:** allow password login or forwarding only from a management network or for a specific user. More flexible, but harder to audit; verify each case with `sshd -T -C`.
- **SSH certificates:** `TrustedUserCAKeys /etc/ssh/ca.pub` lets you drop `authorized_keys` sprawl; pair with short-lived certificates. Requires CA operations and clock hygiene.
- **`AllowGroups` instead of `AllowUsers`:** easier to maintain with group membership; remember group changes affect new logins only.
- **Port change:** reduces scanner noise, not real security; key-only auth and patching matter more. If you change it on Ubuntu 24.04, edit `ssh.socket` as shown and update firewall, SELinux, fail2ban, and monitoring.
- **fail2ban vs `PerSourcePenalties`:** built-in penalties need no extra service and act before auth; fail2ban adds longer bans and custom filters. Running both can double-block shared IPs; choose one primary mechanism or allowlist carefully.
- **macOS:** keep Remote Login limited to needed users (System Settings > Sharing); macOS `sshd` reads `/etc/ssh/sshd_config` and supports drop-ins on recent versions. `UseKeychain` is a client option, not server.
- **Windows:** firewall rule `OpenSSH-Server-In-TCP` is created automatically; use `Get-NetFirewallRule -Name *OpenSSH*` to inspect. Windows `sshd` re-reads config only on service restart.

## Verify the fix

```sh
sudo sshd -T | grep -Ei '^(permitrootlogin|passwordauthentication|kbdinteractiveauthentication|pubkeyauthentication|allowusers|maxauthtries|allowtcpforwarding|clientaliveinterval|clientalivecountmax|logingracetime) '
```
Values must match the intended policy (for example `permitrootlogin no`, `passwordauthentication no`, `kbdinteractiveauthentication no`).

```sh
# Key login must still work without prompts.
ssh -o BatchMode=yes deploy@server 'echo OK'
# Password and keyboard-interactive must be refused.
ssh -o PubkeyAuthentication=no -o PreferredAuthentications=password,keyboard-interactive -o NumberOfPasswordPrompts=1 deploy@server true
```
The first prints `OK`. The second should fail with `Permission denied (publickey).` (or the remaining allowed methods), not a password prompt. Check `sudo journalctl -u ssh -n 20 --no-pager` for `Accepted publickey for deploy` and no unexpected `Accepted password` lines. `sudo ss -tlnp | grep sshd` must show only the intended ports.

## Rollback and aftercare

- Revert the drop-in and reload:
  ```sh
  sudo rm /etc/ssh/sshd_config.d/00-hardening.conf    # or move it to /root for keeping
  sudo sshd -t && sudo systemctl reload ssh
  ```
  If you edited the main file, restore the backup:
  `sudo cp -a /etc/ssh/sshd_config.bak.YYYY-MM-DD-HHMM /etc/ssh/sshd_config && sudo sshd -t && sudo systemctl reload ssh`.
- **DANGER:** removing the only entry from `AllowUsers`, disabling password auth before keys are proven, or blocking port 22 before the new port works can lock out every admin. Always keep a session open and console access available.
- Lockout recovery: open the provider's web/serial console or boot rescue mode, mount the root filesystem, edit `/etc/ssh/sshd_config` and `/etc/ssh/sshd_config.d/`, and validate inside the mounted system (`chroot /mnt sshd -t` or `sshd -t -f /mnt/etc/ssh/sshd_config -h /mnt/etc/ssh/ssh_host_ed25519_key`), then reboot. On a local machine use single-user mode (`init=/bin/bash`, remount root read-write) to remove the bad drop-in.
- Aftercare: review `sudo journalctl -u ssh --since '24 hours ago' | grep -E 'Failed|Invalid user|Accepted'`; confirm no unexpected `Accepted password`; remove unused accounts; rotate keys; keep config backups outside `/etc/ssh` and out of world-readable locations.

## Common mistakes

- Putting hardening in `99-hardening.conf` while `50-cloud-init.conf` or `50-redhat.conf` wins; verify with `sshd -T`, not by reading files.
- Editing `/etc/ssh/sshd_config` while forgetting `Include` drop-ins.
- Disabling password authentication before installing and testing a key for a sudo-capable user.
- Changing `Port` on Ubuntu 24.04 without editing `ssh.socket`, then seeing sshd still on 22.
- Running `ufw enable` or removing the old firewall rule before proving the new path.
- Disabling `AllowTcpForwarding`/`AllowAgentForwarding` on a bastion that needs `ProxyJump` or tunnels.
- Lowering `MaxAuthTries` and then hitting `Too many authentication failures` because clients offer every agent key.
- Trusting `PermitRootLogin no` while password login stays enabled for other accounts.
- Forgetting the SELinux port label on RHEL-family systems after a port change.
- Treating a port change as a substitute for key-only authentication and patching.

## Official documentation

- [OpenSSH ssh](https://man.openbsd.org/ssh) — client options, config files and escape sequences.
- [OpenSSH ssh_config](https://man.openbsd.org/ssh_config) — client configuration keywords and precedence.
- [OpenSSH sshd_config](https://man.openbsd.org/sshd_config) — server configuration and hardening options.

## Related pages

- [SSH Keys, Permissions, and ssh-agent](./ssh-keys-and-agent.md)
- [SSH Client Config Patterns, Keepalive, and Multiplexing](./ssh-config-patterns.md)
- [Debugging SSH Connections with -vvv](./connection-debugging.md)
- [Port Forwarding, SOCKS, and Reverse Tunnels](./port-forwarding-and-tunnels.md)
- [ProxyJump, Bastions, and Agent Forwarding Safety](./proxyjump-and-bastions.md)
