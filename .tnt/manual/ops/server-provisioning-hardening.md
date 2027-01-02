---
title: Server Provisioning, Users, SSH, and Firewall Hardening
domain: ops
tags: [provisioning, hardening, ssh, sshd, ufw, firewalld, nftables, fail2ban, sudo, users, cloud-init, lynis]
symptoms:
  - "how do I set up and harden a new Ubuntu, Debian, or RHEL server"
  - "Permission denied (publickey) after changing sshd_config"
  - "locked out of SSH after enabling the firewall"
  - "PasswordAuthentication no is ignored on Ubuntu cloud image"
  - "sudo: user is not in the sudoers file"
  - "ufw enable disconnects my SSH session"
  - "firewall-cmd not allowing port 443"
  - "new server checklist / baseline security"
  - "新服务器初始化 / 安全加固 / 防火墙放行 / SSH 登录不上 / 用户 sudo 权限"
risk: high
---

# Server Provisioning, Users, SSH, and Firewall Hardening

## When to use

Use this page when bringing up a fresh Linux server (VPS, cloud instance, or rebuilt host), before exposing a service to the internet, or when a hardening change locked you out of SSH, sudo, or a network port. It covers the baseline every server needs: a non-root admin user, key-only SSH, a default-deny firewall, brute-force protection, time sync, and automatic security updates. Ubuntu 22.04/24.04/26.04 LTS, Debian 12/13, and RHEL/Rocky/Alma 9/10 are assumed; commands note where the distributions differ.

## 30-second triage

1. Confirm who and where you are, and make sure you have a second way in (a second open SSH session, or the cloud provider's web/serial console) before changing anything:
   ```sh
   whoami; id; hostnamectl; cat /etc/os-release | head -4
   sudo -v && echo "sudo works"
   ```
   Expected: your admin user, `sudo works`, and a known distro. If sudo fails, fix sudoers through the console before touching SSH or the firewall.
2. Check what listens on the network and what the firewall currently allows:
   ```sh
   sudo ss -tulpn
   sudo ufw status verbose 2>/dev/null || sudo firewall-cmd --list-all 2>/dev/null || sudo nft list ruleset | head -40
   ```
   Expected: only intended ports listening (22, 80/443, app ports); firewall active with an explicit allow for SSH. If the firewall is inactive, enable it only after the SSH allow rule exists.
3. Check effective SSH settings (not just the file, because drop-ins override each other):
   ```sh
   sudo sshd -T | grep -E '^(permitrootlogin|passwordauthentication|pubkeyauthentication|kbdinteractiveauthentication|allowusers|port) '
   ```
   Expected for a hardened host: `permitrootlogin no`, `passwordauthentication no`, `pubkeyauthentication yes`, `kbdinteractiveauthentication no`.
4. Decision: fresh host → follow **Safe default** end to end; locked out → **Stop the bleeding**; SSH key rejected or firewall rule not working → **Root cause and investigation**.

## Stop the bleeding

- **Locked out of SSH but still have one session:** do not close it. Revert the SSH drop-in or firewall change from that session, validate, and open a new terminal to test before closing the old one.
  ```sh
  # SSH: move the last hardening drop-in aside, validate, reload
  sudo mv /etc/ssh/sshd_config.d/00-hardening.conf /root/00-hardening.conf.bak
  sudo sshd -t && sudo systemctl reload ssh     # RHEL/Rocky: systemctl reload sshd
  # ufw: temporarily disable (rules stay saved) or allow SSH
  sudo ufw allow OpenSSH && sudo ufw reload
  ```
- **Locked out completely:** use the provider's web console / serial console / rescue mode. From there, edit `/etc/ssh/sshd_config.d/`, `/etc/ssh/sshd_config`, `/etc/sudoers.d/`, or run `ufw disable`. If the provider has a "recovery" or "rescue" boot that mounts the disk elsewhere, fix files on the mounted root and reboot back.
- **Firewall blocking a service port:** add the rule before removing any temporary allow-all rule:
  ```sh
  sudo ufw allow 443/tcp && sudo ufw status verbose
  # firewalld
  sudo firewall-cmd --permanent --add-service=https && sudo firewall-cmd --reload
  ```
- **Suspected compromise (new SSH keys, strange cron jobs, crypto-miner CPU, brute-force success):** isolate the host at the cloud security group / network level (block inbound except your admin IP, consider blocking outbound), take a disk snapshot and copy `/var/log/auth.log` or `/var/log/secure` off the host, then rebuild from a clean image and rotate every credential that lived on it. Do not keep running a compromised host while "investigating" in production.
- **DANGER:** do not run `sudo iptables -F`, `sudo nft flush ruleset`, or `sudo ufw reset` over a remote SSH session unless you have console access and accept losing connectivity. Do not set `PasswordAuthentication no` or `PermitRootLogin no` before proving key login works in a second terminal. Do not edit `/etc/sudoers` directly with a normal editor; a syntax error can lock out sudo entirely — use `sudo visudo`.
- **DANGER:** never disable `sshd` (`systemctl stop sshd`) to "test"; a reload (`systemctl reload ssh`) keeps existing sessions and is enough.

## Root cause and investigation

### SSH key login rejected

Run SSH with verbose output from the client and read the server log at the same time:
```sh
ssh -vvv deploy@203.0.113.10
sudo journalctl -u ssh -n 50 --no-pager        # Debian/Ubuntu service is "ssh"
sudo journalctl -u sshd -n 50 --no-pager       # RHEL/Rocky service is "sshd"
```
Typical causes and checks:

- **Server refuses the key type or user:** `AllowUsers` excludes the user, or `AllowGroups` does not match. Check `sudo sshd -T | grep -E 'allowusers|allowgroups|denyusers'`.
- **Wrong permissions:** `~/.ssh` must be `700`, `authorized_keys` `600`, owned by the user, and the home directory must not be writable by group/others (`chmod go-w ~`). On RHEL-family systems with SELinux, restore contexts: `sudo restorecon -Rv /home/deploy/.ssh`.
- **Config precedence:** `sshd` uses the first value it reads for most options, and the `Include /etc/ssh/sshd_config.d/*.conf` line sits at the top of `sshd_config` on Ubuntu/Debian and RHEL. Drop-ins are read in lexical order, so a `50-cloud-init.conf` that sets `PasswordAuthentication yes` wins over a `99-hardening.conf` that sets `no`. Name your file `00-hardening.conf` and always confirm with `sudo sshd -T`. On Ubuntu cloud images also check `/etc/ssh/sshd_config.d/50-cloud-init.conf`.
- **Wrong user or key:** verify with `ssh -i ~/.ssh/key -o IdentitiesOnly=yes deploy@host` and check `sudo tail -n 20 /var/log/auth.log` (Debian/Ubuntu) or `/var/log/secure` (RHEL) for `Invalid user` or `Authentication refused`.

### Firewall rules not taking effect

- **Two layers:** the cloud security group / VPC firewall is outside the OS firewall. Open the port in both places. Check from outside with `nc -vz 203.0.113.10 443` or `curl -v telnet://...`.
- **Docker bypasses ufw:** published container ports are DNATed in the `DOCKER` iptables chain before ufw's rules, so `ufw deny 8080` does not block a container published on `0.0.0.0:8080`. Bind containers to `127.0.0.1:8080:8080` or use the `DOCKER-USER` chain.
- **Wrong rule or wrong interface:** inspect with `sudo ufw status numbered`, `sudo firewall-cmd --list-all --zone=public`, or `sudo nft list ruleset`. On RHEL, `--permanent` changes need `--reload`; runtime-only changes vanish on reboot.
- **Ordering:** ufw `deny` rules before `allow` can shadow later allows; delete with `sudo ufw delete <number>`.

### User and sudo problems

```sh
id deploy
getent group sudo wheel
sudo -l -U deploy
sudo visudo -c
```
Debian/Ubuntu administrators are in group `sudo`; RHEL/Rocky use `wheel`, and `/etc/sudoers` must have `%wheel ALL=(ALL) ALL` uncommented (it is by default). A broken sudoers drop-in fails `visudo -c` with the file and line number; fix it from the console by removing or editing the file in `/etc/sudoers.d/`.

## Solutions

### Safe default

Work through these steps in order, keeping an existing root/console session open until step 3 is proven.

**1. Base setup, time sync, and hostname**
```sh
# Debian/Ubuntu
sudo apt update && sudo apt install -y ufw fail2ban unattended-upgrades chrony curl ca-certificates
# RHEL/Rocky/Alma
sudo dnf install -y firewalld fail2ban chrony curl ca-certificates
sudo systemctl enable --now chronyd            # Debian/Ubuntu: systemd-timesyncd or chrony
sudo timedatectl set-timezone Asia/Shanghai    # choose your real operating timezone
timedatectl timesync-status                    # or: chronyc tracking
```
Expected: `System clock synchronized: yes` and a sane timezone; clock skew breaks TLS, JWT, cron, and logs.

**2. Create a non-root admin user with an SSH key**
```sh
sudo adduser --disabled-password --gecos "" deploy
sudo usermod -aG sudo deploy        # RHEL/Rocky: sudo usermod -aG wheel deploy
sudo install -d -m 700 -o deploy -g deploy /home/deploy/.ssh
# from your workstation:
ssh-copy-id -i ~/.ssh/id_ed25519.pub deploy@203.0.113.10
```
Test in a **new** terminal: `ssh deploy@203.0.113.10` then `sudo -v`. Only after that, optionally restrict sudo:
```sh
sudo visudo -f /etc/sudoers.d/90-deploy
# deploy ALL=(ALL:ALL) ALL
sudo visudo -c
```

**3. Harden SSH with a first-match drop-in**
```sh
sudo tee /etc/ssh/sshd_config.d/00-hardening.conf >/dev/null <<'EOF'
PermitRootLogin no
PasswordAuthentication no
KbdInteractiveAuthentication no
PubkeyAuthentication yes
MaxAuthTries 3
X11Forwarding no
AllowUsers deploy
ClientAliveInterval 300
ClientAliveCountMax 2
EOF
sudo sshd -t && sudo systemctl reload ssh     # RHEL/Rocky: systemctl reload sshd
```
If you must keep root login for a migration window, use `PermitRootLogin prohibit-password` (key-only) and remove it later. Keep the current session open, open a new SSH session to prove login works, then close the old one. If you use other admin accounts, list them all in `AllowUsers` or omit that line.

**4. Enable the firewall with SSH allowed first**
```sh
# Debian/Ubuntu (ufw)
sudo ufw default deny incoming
sudo ufw default allow outgoing
sudo ufw allow OpenSSH
sudo ufw allow 80,443/tcp
sudo ufw enable
sudo ufw status verbose

# RHEL/Rocky (firewalld)
sudo systemctl enable --now firewalld
sudo firewall-cmd --permanent --add-service=ssh
sudo firewall-cmd --permanent --add-service=https
sudo firewall-cmd --reload
sudo firewall-cmd --list-all
```
Then repeat the port openings in the cloud security group. Bind admin interfaces (databases, dashboards, Prometheus, Grafana) to `127.0.0.1` or a VPN address instead of opening them publicly.

**5. Brute-force protection with fail2ban**
```sh
sudo tee /etc/fail2ban/jail.local >/dev/null <<'EOF'
[sshd]
enabled = true
backend = systemd
maxretry = 5
bantime = 1h
EOF
sudo systemctl enable --now fail2ban
sudo fail2ban-client status sshd
```
Expected: the jail is listed with `Currently banned` counters. On RHEL with SELinux, check `sudo ausearch -m avc -ts recent` if fail2ban cannot read logs; the `backend = systemd` setting avoids most file-path issues.

**6. Automatic security updates and a baseline audit**
- Debian/Ubuntu: install `unattended-upgrades`, confirm `/etc/apt/apt.conf.d/20auto-upgrades` enables periodic updates and upgrades, and test with `sudo unattended-upgrade --dry-run --debug`. Details and RHEL's `dnf-automatic` are on [Package Updates and Safe Maintenance Windows](./package-updates-safe-maintenance.md).
- Check enabled services and listeners: `systemctl list-unit-files --state=enabled`, `sudo ss -tulpn`. Disable what you do not need (`sudo systemctl disable --now <unit>`).
- Optional but useful baseline audit: `sudo apt install lynis && sudo lynis audit system` (or `dnf install lynis`); read the warnings rather than blindly applying every suggestion.
- Minimal kernel hardening in `/etc/sysctl.d/99-hardening.conf` (`net.ipv4.tcp_syncookies=1`, `net.ipv4.conf.all.rp_filter=1`, `net.ipv6.conf.all.disable_ipv6=1` only if you truly do not use IPv6) then `sudo sysctl --system`.
- Cloud-init users can put users, `ssh_authorized_keys`, and `package_upgrade: true` in user-data so every rebuild starts from the same baseline; keep firewall rules in cloud-init or IaC, not only in a shell history.

### Alternatives and trade-offs

- **Infrastructure as Code (Ansible, cloud-init, Nix, images):** best for more than a couple of hosts because it makes the baseline repeatable and reviewable. More upfront effort than the shell steps above; use it as soon as you have a second server.
- **VPN-only administration (WireGuard/Tailscale) + firewall allowing SSH only from the VPN:** much smaller attack surface than public SSH, but you need the VPN to be as reliable as your console access. Keep the provider console as break-glass.
- **Non-standard SSH port:** reduces log noise from internet scanners but is not a security control; key-only auth, patching, and fail2ban matter far more. It also breaks assumptions in some networks.
- **SSH certificates or short-lived access (Teleport, smallstep, cloud IAP/SSM Session Manager):** removes long-lived keys from servers and gives audit trails; worth it for teams, overkill for a single hobby host.
- **`PermitRootLogin prohibit-password` vs `no`:** key-only root login is acceptable temporarily when a provider injects keys only for root, but a named admin user with sudo gives accountability and safer `authorized_keys` handling.
- **CIS benchmark tooling (OpenSCAP, Lynis hardening mode):** gives a scored checklist for compliance; can break workflows if applied wholesale, so review each change and test on a staging host first.
- **ufw vs firewalld vs raw nftables:** ufw is simple and default on Ubuntu, firewalld is default on RHEL-family, nftables is the underlying framework on modern kernels. Use the distro default unless you already manage nftables centrally; do not run two managers at once.

## Verify the fix

```sh
sudo sshd -T | grep -E '^(permitrootlogin|passwordauthentication|pubkeyauthentication|allowusers) '
sudo ss -tlnp
sudo ufw status verbose 2>/dev/null || sudo firewall-cmd --list-all
sudo fail2ban-client status sshd
sudo -l -U deploy
timedatectl
```
Passing state: key-only SSH works from a fresh terminal, password login is refused (`ssh -o PreferredAuthentications=password deploy@host` fails), only intended ports listen, firewall is active and allows SSH, fail2ban jail is running, sudo works for the admin user, and time is synchronized. Finally, test from outside the host (`nc -vz host 22`, `curl -I https://host`) and reboot once during a maintenance window to prove the firewall, SSH, and services come back without manual help.

## Rollback and aftercare

- Keep timestamped backups before edits: `sudo cp -a /etc/ssh/sshd_config /etc/ssh/sshd_config.bak.$(date +%F)` and copy drop-ins to `/root/`.
- SSH rollback: restore the drop-in or move it out of `/etc/ssh/sshd_config.d/`, run `sudo sshd -t`, then `sudo systemctl reload ssh` (or `sshd`). Never restart the service mid-session without a second session open.
- Firewall rollback: `sudo ufw disable` keeps rules for later re-enable; to remove one rule use `sudo ufw delete <rule>` or `sudo ufw status numbered`. On firewalld, remove the permanent rule and `--reload`.
- Sudo rollback: delete the bad file in `/etc/sudoers.d/` from the console, then `sudo visudo -c`.
- Aftercare: document the host in your inventory (owner, purpose, admin access path, firewall openings, update policy), store the recovery/console procedure somewhere reachable without the host, rotate any keys that were ever copied to a compromised machine, and review `journalctl -u ssh` / fail2ban bans monthly. Re-run the checklist on every rebuild rather than hand-patching snowflake servers.

## Common mistakes

- Enabling ufw or firewalld before allowing SSH, then closing the only session.
- Setting `PasswordAuthentication no` before verifying key login in a second terminal.
- Adding `AllowUsers` that omits your own account or a service account you still need.
- Naming a hardening drop-in `99-*.conf` when an earlier drop-in (for example `50-cloud-init.conf`) already sets the opposite value; sshd keeps the first value it reads.
- Adding the admin user to `sudo` on RHEL (group does not exist there) or to `wheel` on Ubuntu; check the group with `getent group`.
- Fixing SSH permissions with `chmod -R 777 ~/.ssh` or leaving the home directory group-writable.
- Forgetting SELinux context restore on RHEL-family after copying keys (`restorecon -Rv ~/.ssh`).
- Forgetting the cloud security group, or assuming ufw blocks Docker-published ports.
- Opening database, Redis, Prometheus, or Grafana ports to `0.0.0.0` "temporarily" and never closing them.
- Installing fail2ban and assuming it works without checking `fail2ban-client status sshd` and the ban log.
- Treating a compromised host as salvageable; rebuild and rotate credentials instead.

## Official documentation

- [OpenSSH sshd_config(5)](https://man.openbsd.org/sshd_config) — option names, first-match precedence, `Match` blocks, and defaults to verify every hardening line.
- [Ubuntu Server: Firewalls](https://documentation.ubuntu.com/server/how-to/security/firewalls/) — current ufw workflow and rule syntax for Ubuntu releases.
- [firewalld documentation](https://firewalld.org/documentation/) — zones, `--permanent` vs runtime rules, and `firewall-cmd` usage for RHEL-family systems.

## Related pages

- [Package Updates and Safe Maintenance Windows](./package-updates-safe-maintenance.md)
- [systemd Services and Timers, and Cron Jobs](./systemd-services-timers-cron.md)
- [Logs: journald, rsyslog, and logrotate](./logs-journald-logrotate.md)
- [SSH Keys and ssh-agent](../ssh/ssh-keys-and-agent.md)
- [SSH Config Patterns](../ssh/ssh-config-patterns.md)
- [Processes, Signals, and Ports](../linux/processes-signals-ports.md)
- [Incident Runbooks, Common Outage Patterns, and Postmortems](./incident-runbooks-postmortems.md)
