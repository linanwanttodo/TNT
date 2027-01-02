---
title: Package Updates and Safe Maintenance Windows
domain: ops
tags: [apt, dnf, unattended-upgrades, dnf-automatic, needrestart, reboot, kernel, maintenance, rollback, snapshot, patch, change-window]
symptoms:
  - "how do I patch an Ubuntu or RHEL server safely"
  - "unattended-upgrades not running / automatic updates not applying"
  - "*** System restart required *** / reboot-required file present"
  - "needrestart shows services need restart after apt upgrade"
  - "apt upgrade vs full-upgrade / dist-upgrade difference"
  - "dpkg was interrupted, you must run dpkg --configure -a"
  - "maintenance window checklist and rollback plan"
  - "服务器更新 / 打补丁 / 内核更新 / 重启维护 / 自动更新 / 回滚"
risk: high
---

# Package Updates and Safe Maintenance Windows

## When to use

Use this page to plan and run OS package updates, configure automatic security updates, decide when a reboot or service restart is required, and execute a safe maintenance window with a rollback path. It covers Debian/Ubuntu (`apt`, `unattended-upgrades`, `needrestart`) and RHEL/Rocky/Alma (`dnf`, `dnf-automatic`, `needs-restarting`), plus host-level change procedure for any planned maintenance (config changes, kernel upgrades, reboots). Application migrations are separate; coordinate them in the same change window.

## 30-second triage

1. Identify the OS and what is pending:
   ```sh
   cat /etc/os-release | head -4
   # Debian/Ubuntu
   apt list --upgradable 2>/dev/null | head -20
   # RHEL/Rocky/Alma
   dnf check-update --security 2>/dev/null | head -20
   ```
   Expected: a clear list of pending packages; security updates should be applied within days, not months.
2. Check whether a reboot or service restart is pending:
   ```sh
   test -f /var/run/reboot-required && cat /var/run/reboot-required      # Debian/Ubuntu
   sudo needrestart -r l 2>/dev/null | head -30                          # Debian/Ubuntu (list only)
   sudo dnf needs-restarting -r; echo "reboot-needed=$?"                # RHEL: exit 1 means reboot
   uname -r; rpm -q kernel-core 2>/dev/null | tail -2
   ```
   Expected: no `reboot-required` file, no kernel/glibc/openssl/outdated-library restarts pending, `uname -r` matching the newest installed kernel. A pending reboot for weeks means the running kernel is unpatched.
3. Check automatic update health and recent history:
   ```sh
   systemctl status unattended-upgrades --no-pager 2>/dev/null | head -6
   tail -n 20 /var/log/unattended-upgrades/unattended-upgrades.log 2>/dev/null
   grep -h 'Start-Date' /var/log/apt/history.log 2>/dev/null | tail -5
   systemctl list-timers 'dnf-automatic*' --all --no-pager 2>/dev/null
   ```
   Expected: auto-updates enabled and a recent successful run; no repeated errors such as held packages, lock contention, or full `/boot`.
4. Decision: routine patching → **Safe default**; already broken upgrade → **Stop the bleeding**; kernel/glibc update or config-changing release → schedule a maintenance window using the procedure below.

## Stop the bleeding

- **Interrupted apt/dpkg:**
  ```sh
  sudo fuser /var/lib/dpkg/lock-frontend 2>/dev/null   # find a running apt process first
  sudo dpkg --configure -a
  sudo apt-get -f install
  ```
  Only run these after confirming no other `apt`/`dpkg` process is active. **DANGER:** do not delete `/var/lib/dpkg/lock*` while apt is running; concurrent dpkg runs can leave the package database half-configured.
- **Interrupted dnf transaction:**
  ```sh
  sudo dnf history list | head -5
  sudo dnf history info last | head -30
  sudo dnf history undo last          # DANGER: only if the transaction is the problem; review the list first
  ```
  If a transaction was killed mid-way, check `dnf check` and consider `dnf-complete-transaction --cleanup-only` before retrying, then re-run `sudo dnf upgrade --refresh`.
- **Update broke a service:** stop the rollout (drain the host from the load balancer, do not patch the remaining hosts), capture logs (`journalctl -u <service> -n 200 --no-pager`, `/var/log/apt/term.log`, `dnf history info`), then roll back using the snapshot or package downgrade below. Keep the broken state until evidence is saved.
- **DANGER:** do not reboot during an active `apt`/`dnf` transaction or while `unattended-upgrades` is running; do not run `do-release-upgrade` or a full distro version jump during a routine patch window; do not disable security updates on an internet-facing host without a compensating control and a written expiry date; do not `--force-all` or `--nodeps` to get past a dependency error without understanding it.

## Root cause and investigation

### Update channels and package holds

- **Debian/Ubuntu sources:** `/etc/apt/sources.list` and `/etc/apt/sources.list.d/` (newer releases use deb822 `.sources` files). Security updates come from `-security` pockets (and ESM/Pro on Ubuntu LTS after standard support). `apt upgrade` installs new versions without removing packages; `apt full-upgrade` (old name `dist-upgrade`) may install/remove dependencies to resolve conflicts; `do-release-upgrade` moves to the next distro release and is a separate project.
- **RHEL/Rocky/Alma:** `/etc/yum.repos.d/*.repo`; `dnf upgrade --security` applies only security advisories, `dnf updateinfo list security` lists them. RHEL point releases are minor version upgrades, not distro jumps.
- **Holds and pins:** `apt-mark showhold` and `/etc/apt/preferences.d/` on Debian/Ubuntu; `dnf versionlock list` (plugin) or `exclude=` in `/etc/dnf/dnf.conf` on RHEL. Document every hold with an owner and review date; held packages are a common reason automatic updates appear "stuck".
- **Why a package did not update:** held/pinned, phased updates (Ubuntu delays some updates across machines), repo metadata stale (`apt update` not run), missing repo key, or the package comes from a third-party repo that has not published a build.

### When a reboot or restart is really needed

Libraries on disk are updated immediately, but running processes keep the old code in memory until restarted:

- `sudo needrestart -r l` (list only) shows services with outdated libraries and whether a new kernel is pending. `-r i` is interactive, `-r a` restarts automatically (risky in production without a window), `-r l` only lists.
- `sudo dnf needs-restarting -r` exits non-zero if a reboot is recommended (kernel, glibc, systemd); `sudo dnf needs-restarting -s` lists services needing restart.
- Kernel updates need a reboot unless you use livepatching (Ubuntu Pro Livepatch, `kpatch`, `kGraft`); livepatch covers the kernel CVE set it ships, not every package, so periodic reboots still matter.
- Reboot only in a controlled window: reboot one host at a time, wait for health checks to pass, and keep console access ready in case the network or firewall fails to come up.

### Auto-update failures

- **Debian/Ubuntu:** `unattended-upgrades` needs both the package and `/etc/apt/apt.conf.d/20auto-upgrades` enabled (`APT::Periodic::Update-Package-Lists "1";` and `APT::Periodic::Unattended-Upgrade "1";`). Origins are controlled by `Unattended-Upgrade::Allowed-Origins` in `/etc/apt/apt.conf.d/50unattended-upgrades`; the defaults include `${distro_id}:${distro_codename}-security`. Runs are triggered by `apt-daily.timer` and `apt-daily-upgrade.timer` (and `unattended-upgrades.service` on newer releases). Check `/var/log/unattended-upgrades/unattended-upgrades.log` and `journalctl -u unattended-upgrades --since "7 days ago"`.
- **RHEL/Rocky/Alma:** install `dnf-automatic`, edit `/etc/dnf/automatic.conf` (`upgrade_type = security`, `apply_updates = yes`, `download_updates = yes`), and enable `dnf-automatic.timer` (`systemctl enable --now dnf-automatic.timer`). `dnf-automatic-notifyonly.timer` and `dnf-automatic-download.timer` override the config for notify-only or download-only behavior. Check `systemctl list-timers 'dnf-automatic*'` and `journalctl -u dnf-automatic.service`.
- **Common blockers:** `/boot` full of old kernels, held packages, dpkg lock held by a stuck process, no network/DNS at 06:00, or auto-reboot disabled while the kernel stays unpatched for months. `sudo apt autoremove --purge` (after checking the list) and a monthly reboot window prevent `/boot` exhaustion.
- **Config file prompts:** interactive upgrades ask about modified config files. In unattended/automated upgrades, dpkg keeps the old file by default with `--force-confold` (or the new one with `--force-confnew`); decide deliberately and review `ucf`/`dpkg --listfiles` diffs for services whose config changed.

## Solutions

### Safe default

**1. Turn on automatic security updates (and keep reboots deliberate).**
Debian/Ubuntu:
```sh
sudo apt install unattended-upgrades
cat /etc/apt/apt.conf.d/20auto-upgrades
# Expect: APT::Periodic::Update-Package-Lists "1"; APT::Periodic::Unattended-Upgrade "1";
sudo unattended-upgrade --dry-run --debug | tail -30
```
If `20auto-upgrades` is missing or disabled, create it (or run `sudo dpkg-reconfigure -plow unattended-upgrades`) with those two lines. Keep `Unattended-Upgrade::Automatic-Reboot "false";` on stateful/single-node hosts and schedule your own reboot window; set `Automatic-Reboot-Time "03:00";` only on stateless hosts behind a load balancer. Add `Unattended-Upgrade::Remove-Unused-Kernel-Packages "true";` and `Remove-Unused-Dependencies "true";` if you have tested them.

RHEL/Rocky/Alma:
```sh
sudo dnf install -y dnf-automatic
sudo sed -i 's/^upgrade_type.*/upgrade_type = security/; s/^apply_updates.*/apply_updates = yes/' /etc/dnf/automatic.conf
sudo systemctl enable --now dnf-automatic.timer
systemctl list-timers 'dnf-automatic*' --all --no-pager
```
Verify the log after the next run; keep `apply_updates = yes` only for security updates unless you have a tested full-update cadence.

**2. Run a safe maintenance window (host-level checklist).**
1. **Plan and announce:** change ticket, affected services, window start/end with explicit timezone, rollback decision point, who is on call, status page/stakeholder notice. Prefer low-traffic hours and patch one environment before production.
2. **Pre-checks and backups:**
   ```sh
   df -h / /boot; free -h; systemctl --failed --no-pager
   sudo dpkg -l > /tmp/pkgs-before.txt 2>/dev/null || sudo rpm -qa > /tmp/pkgs-before.txt
   sudo tar czf /root/etc-backup-$(date +%F).tgz /etc 2>/dev/null; sudo chmod 600 /root/etc-backup-*.tgz
   ```
   Confirm a recent restorable backup (database + files) and a VM/disk snapshot or cloud snapshot exists. Confirm out-of-band console access (provider web console/serial) works.
3. **Drain traffic:** remove the host from the load balancer / DNS rotation or enable maintenance mode, wait for in-flight requests and workers to finish (`systemctl stop` the app if single-node).
4. **Apply updates:**
   ```sh
   # Debian/Ubuntu
   sudo apt update && sudo apt upgrade -y
   # RHEL/Rocky/Alma (security first, then remaining)
   sudo dnf upgrade --security -y
   ```
   Watch the output for config prompts, removed packages, and errors. Do not use `full-upgrade`/`dist-upgrade` unless you have read why it needs to remove packages. For non-interactive automation, keep old configs explicitly with `-o Dpkg::Options::="--force-confdef" -o Dpkg::Options::="--force-confold"` and review pending diffs afterward.
5. **Restart or reboot in a controlled order:**
   ```sh
   sudo needrestart -r l          # Debian/Ubuntu: see what needs restart
   sudo dnf needs-restarting -s   # RHEL: list services with outdated libraries
   sudo systemctl restart myapp   # restart affected services one by one
   # if kernel/glibc/systemd updated and no livepatch covers it:
   sudo systemctl reboot
   ```
6. **Post-checks before re-adding traffic:** service active, `journalctl -u myapp -p err --since "10 min ago"` clean, health endpoint 200, smoke test critical flows, `systemctl --failed` empty, monitoring green, `uname -r` matches the new kernel. Re-add to the load balancer and watch error rate/latency for 15-30 minutes.
7. **Record:** save `pkgs-after`, note the versions and reboot time in the change ticket, keep the snapshot for 48-72 hours (soak period), then clean up.

**3. Patch a fleet in batches:** canary host (1) → 10% → 50% → 100%, waiting one health-check cycle and a short soak between batches. Stop the rollout at the first failed health check and roll back the canary; this turns a fleet-wide outage into a single-host incident.

### Alternatives and trade-offs

- **Security-only auto-updates + manual monthly window** (recommended default): lowest surprise, small steady patch load. Full auto-upgrades catch up non-security bug fixes faster but change more at once.
- **Full unattended upgrades with automatic reboot:** acceptable for stateless workers and containers behind a load balancer; dangerous for single-node databases or stateful services unless the app tolerates abrupt restarts.
- **Livepatching (Ubuntu Pro Livepatch, kpatch) vs reboot:** livepatch reduces reboot frequency for kernel CVEs but does not cover user-space libraries (openssl, glibc, systemd) and requires a subscription/configuration; schedule reboots anyway.
- **Immutable/image-based hosts (Fedora CoreOS, Flatcar, Talos, container-optimized images):** update the image and reboot/roll back to the previous image; simpler rollback, different workflow and less ad-hoc package installation.
- **Configuration management (Ansible, cloud patch manager, SSM Patch Manager):** makes fleet patching repeatable and auditable; more setup, best once you have more than a handful of hosts.
- **Containers over host patching:** rebuilding images updates app dependencies and base OS libraries; the host still needs kernel/container-runtime patches, so keep a minimal host and patch it too.
- **Distro version upgrades (`do-release-upgrade`, RHEL leapp):** treat as a project with staging, backups, and a rollback plan; never bundle them into a routine patch window.

## Verify the fix

```sh
apt list --upgradable 2>/dev/null | head; dnf check-update --security 2>/dev/null | head
test -f /var/run/reboot-required && cat /var/run/reboot-required || echo "no reboot required"
sudo needrestart -r l 2>/dev/null | tail -20
sudo dnf needs-restarting -r; echo "needs-restarting exit=$?"
systemctl --failed --no-pager
uname -r
curl -fsS -m 5 http://127.0.0.1:8080/healthz && echo "app healthy"
tail -n 20 /var/log/unattended-upgrades/unattended-upgrades.log 2>/dev/null
```
Passing state: no unpatched security updates, no pending reboot or obsolete-library warnings, `systemctl --failed` empty, the app responds healthy, and the auto-update log shows a clean recent run. Keep monitoring for 24-48 hours after a kernel or major library update before deleting the snapshot.

## Rollback and aftercare

- **Fastest rollback for a bad patch:** restore the VM/disk snapshot or redeploy the previous image. This reverts everything, including data written since the snapshot — drain traffic and decide whether to accept data loss or export data first.
- **Package downgrade when a snapshot is not available:**
  ```sh
  apt-cache policy <pkg>                         # find the previous version
  sudo apt install <pkg>=<previous-version>      # Debian/Ubuntu (old .deb must still be in cache/repo)
  sudo dnf downgrade <pkg>                       # RHEL/Rocky/Alma
  ```
  Downgrades can leave config files from the new version; restore the matching config from `/root/etc-backup-*.tgz`.
- **Kernel regression:** reboot and select the previous kernel in the GRUB menu (or set `GRUB_DEFAULT` temporarily), then hold/pin the bad kernel package until a fixed one is available.
- **Config rollback:** restore the specific file from the `/etc` backup, validate the service config (`nginx -t`, `sshd -t`, `systemd-analyze verify`), restart only that service.
- **Aftercare:** clean old kernels (`sudo apt autoremove --purge` after checking the list; `dnf remove --oldinstallonly` / `installonly_limit`), review held packages and `/boot` usage, keep the patch calendar and auto-update logs reviewed monthly, update the inventory, and note the change in the runbook/postmortem if anything failed.

## Common mistakes

- Patching production without a verified backup, snapshot, or out-of-band console access.
- Ignoring `reboot-required` / `needrestart` for months, leaving the running kernel and services unpatched.
- Deleting dpkg lock files while another apt process is running.
- Using `apt full-upgrade`/`dist-upgrade` casually when `apt upgrade` would do, or forcing dependencies with `--force-all`.
- Running `do-release-upgrade` as a routine patch or during peak traffic.
- Auto-rebooting a single-node database with `Automatic-Reboot "true"` and no standby.
- Patching all hosts at once instead of canary/batches.
- Forgetting config-file prompts: keeping old configs silently means new defaults never apply; choosing new configs blindly can overwrite local changes.
- Removing "unused" packages or kernels with `autoremove --purge` without reading the list.
- Stopping security updates on an internet-facing host because one update broke something, with no follow-up fix or compensating control.
- Leaving snapshots forever (cost) or deleting them before the soak period ends.

## Official documentation

- [Ubuntu Server: Automatic Updates](https://documentation.ubuntu.com/server/how-to/software/automatic-updates/) — current `unattended-upgrades` setup, config files, and verification on Ubuntu releases.
- [unattended-upgrades(8)](https://manpages.ubuntu.com/manpages/noble/man8/unattended-upgrades.8.html) — command-line options, `--dry-run`, and configuration keys.
- [DNF Automatic](https://dnf.readthedocs.io/en/latest/automatic.html) — `automatic.conf` options, `apply_updates`, `upgrade_type`, and the `dnf-automatic*.timer` units.

## Related pages

- [Backup Operations and Restore Drills](./backups-restore-drills.md)
- [systemd Services and Timers, and Cron Jobs](./systemd-services-timers-cron.md)
- [Monitoring and Alerting](./monitoring-alerting.md)
- [Incident Runbooks, Common Outage Patterns, and Postmortems](./incident-runbooks-postmortems.md)
- [Disk Space, Inodes, Mounts, and fstab](../linux/disk-space-inodes-mounts.md)
- [Incident and Escalation](../playbooks/incident-and-escalation.md)
