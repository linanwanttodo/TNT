---
title: "Safe Uninstall Checklists: Services, Containers, Packages, and Platform Removal"
domain: install-uninstall
tags: [uninstall, checklist, systemd, launchd, windows-service, cron, docker-compose, volumes, firewall, certbot, users, backup]
symptoms:
  - "uninstall an app or service completely without leaving processes, ports, timers, or config behind"
  - "remove Docker containers and images but keep or deliberately delete volumes"
  - "stop and remove systemd units, launchd agents, Windows services, cron jobs, or scheduled tasks"
  - "clean up firewall rules, reverse proxy configs, TLS certificates, users, or environment variables after removal"
  - "checklist for decommissioning software on Linux, macOS, and Windows"
risk: high
---

# Safe Uninstall Checklists: Services, Containers, Packages, and Platform Removal

## When to use

You are decommissioning an application, service, database, or container stack, or replacing one with another and need to remove it without leaving a process listening on a port, a timer restarting it, a firewall hole, a certificate, or orphaned data volumes. Use this page as the top-level runbook; follow the linked pages for package-manager details, repair, and leftover cleanup.

## 30-second triage

1. Inventory what exists and what is running:
   ```sh
   systemctl list-units --type=service --state=running --no-pager | rg -i '<name>'
   systemctl list-unit-files | rg -i '<name>'
   systemctl list-timers --all --no-pager | rg -i '<name>'
   pgrep -afil '<name>' || echo "no matching processes"
   ss -tulpn 2>/dev/null | rg -i '<name>|<port>'
   docker ps -a --format '{{.Names}}\t{{.Image}}\t{{.Status}}' 2>/dev/null | rg -i '<name>'
   ```
   macOS: `launchctl list | rg -i '<name>'`, `pgrep -ifl '<name>'`, `lsof -nP -iTCP -sTCP:LISTEN | rg -i '<name>'`.
   Windows PowerShell: `Get-Service | Where-Object DisplayName -match '<name>'`, `Get-Process`, `Get-NetTCPConnection -State Listen`.
2. Back up configuration and data, and export the package list, before stopping or deleting anything (commands in **Stop the bleeding**).
3. Decide the branch:
   - Package removal only: [Linux](./linux-package-managers.md), [macOS](./macos-homebrew-and-apps.md), or [Windows](./windows-winget-choco-scoop.md).
   - Service, container, timer, or integration cleanup: follow the checklist in **Solutions → Safe default**.
   - Leftover data directories and disk space: [Leftover Config, Caches, and Disk Space](./leftovers-disk-space-and-cleanup.md).

## Stop the bleeding

Take a backup and record the inventory. If the app owns a database, use its native dump command (`pg_dump`, `mysqldump`, `sqlite3 <db> ".backup <file>"`) instead of copying live files.

```sh
backup_dir="$HOME/uninstall-backup-$(date +%Y%m%d-%H%M%S)"
mkdir -p "$backup_dir"
sudo tar czf "$backup_dir/etc-<app>.tgz" /etc/<app> 2>/dev/null
sudo tar czf "$backup_dir/var-lib-<app>.tgz" /var/lib/<app> 2>/dev/null
crontab -l > "$backup_dir/crontab.txt" 2>/dev/null
systemctl list-unit-files --state=enabled --no-pager > "$backup_dir/enabled-units.txt"
docker ps -a > "$backup_dir/docker-ps.txt" 2>/dev/null
docker volume ls > "$backup_dir/docker-volumes.txt" 2>/dev/null
```

Stop services and traffic before deleting files. Disable reverse-proxy vhosts or DNS records first if the app is still serving users, then stop and disable the unit:

```sh
sudo systemctl stop <unit>
sudo systemctl disable <unit>
```

**DANGER:** These actions are irreversible without a backup:

- `rm -rf` on `/etc/<app>`, `/var/lib/<app>`, `/var`, `/usr`, `/opt`, `/Library`, `/System`, `C:\Windows`, or `C:\Program Files`.
- `docker compose down -v`, `docker volume rm`, `docker volume prune`, `docker system prune --volumes`: delete data volumes.
- `podman system reset`: deletes all containers, images, volumes, and networks.
- `userdel -r` / `deluser --remove-home`: deletes the user's home directory.
- `apt purge`, `pacman -Rns`, `snap remove --purge`, `flatpak uninstall --delete-data`, `brew uninstall --zap`: delete configuration and app data.
- `pkgutil --forget`: does **not** delete files, so it cannot be used to undo or replace file deletion.
- `certbot delete --cert-name <name>`: removes the certificate; check other vhosts first.
- Never run `rm -rf "$VAR/"` with a possibly empty variable; use `rm -rf "${VAR:?}/"` or `mv` to staging.

## Root cause and investigation

### Where installed software hides

| Area | Linux | macOS | Windows |
| --- | --- | --- | --- |
| Package | apt/dpkg, dnf/rpm, pacman, zypper, snap, Flatpak, AppImage | Homebrew formula/cask, `/Applications/<App>.app`, `pkgutil` receipt | WinGet, Chocolatey, Scoop, MSI, Store/MSIX, vendor EXE |
| Service | systemd unit in `/etc/systemd/system` or `/usr/lib/systemd/system`, drop-ins in `<unit>.d/`, user units in `~/.config/systemd/user` | LaunchAgent in `~/Library/LaunchAgents` or `/Library/LaunchAgents`; LaunchDaemon in `/Library/LaunchDaemons`; login items | Windows service (`Get-Service`, `sc.exe qc`), scheduled task (`Get-ScheduledTask`) |
| Timer / schedule | `systemctl list-timers --all`, cron `/etc/cron.d`, `/etc/crontab`, user crontab, `atq` | LaunchAgent with `StartInterval`/`StartCalendarInterval`, cron | Task Scheduler, `schtasks /query` |
| Config | `/etc/<app>`, `~/.config/<app>` | `~/Library/Preferences/<bundle-id>.plist`, `/Library/Preferences`, `~/Library/Application Support` | Registry `HKLM\SOFTWARE`, `HKCU\Software`, `%APPDATA%`, `%PROGRAMDATA%` |
| State / data | `/var/lib/<app>`, `/var/lib/<db>`, `/opt/<app>`, `~/.local/share/<app>`, `~/snap/<snap>`, `~/.var/app/<app-id>` | `~/Library/Application Support/<App>`, `~/Library/Containers/<bundle-id>`, `/Library/Application Support` | `%PROGRAMDATA%\<Vendor>`, `%LOCALAPPDATA%\<Vendor>`, `%LOCALAPPDATA%\Packages\<pkg>` |
| Logs | `/var/log/<app>`, `journalctl -u <unit>` | `~/Library/Logs`, `/Library/Logs`, Console.app | Event Viewer, `%PROGRAMDATA%\<Vendor>\logs` |
| Network | ufw/firewalld/nftables/iptables, nginx/apache/caddy vhosts, `/etc/hosts` | Application Firewall (System Settings → Network), pf, vhosts | Windows Defender Firewall rules, hosts file, IIS |
| Identity | system user/group, sudoers drop-in, SSH keys, API tokens | launchd user, Keychain items, login keychain | service account, `LocalSystem`, stored credentials |

### Services: systemd, launchd, cron, and Windows

**systemd**

```sh
systemctl cat <unit>                         # unit file path + drop-ins
systemctl status <unit> --no-pager
systemctl is-enabled <unit>; systemctl is-active <unit>
systemctl list-dependencies --reverse <unit> # units that depend on it
systemctl list-sockets --no-pager | rg -i '<name>'
```

Unit files under `/usr/lib/systemd/system` or `/lib/systemd/system` belong to a package and disappear when the package is removed. Units under `/etc/systemd/system` and drop-ins in `/etc/systemd/system/<unit>.d/` are local: remove them explicitly after `disable --now`, then run `sudo systemctl daemon-reload` and `sudo systemctl reset-failed`. Check `~/.config/systemd/user` with `systemctl --user` for user services. Also check `/etc/tmpfiles.d`, `/etc/sysctl.d`, `/etc/udev/rules.d`, and `/etc/logrotate.d` for app-specific files.

**cron and timers**

```sh
crontab -l
sudo ls -la /etc/cron.d /etc/cron.daily /etc/cron.hourly 2>/dev/null
systemctl list-timers --all --no-pager | rg -i '<name>'
```

Remove only the lines or files that belong to the app; back up the crontab first (`crontab -l > crontab.bak`).

**macOS launchd**

```sh
launchctl list | rg -i '<label>'
launchctl print "gui/$(id -u)/<label>" 2>/dev/null | head -20
launchctl bootout "gui/$(id -u)" ~/Library/LaunchAgents/<label>.plist
sudo launchctl bootout system /Library/LaunchDaemons/<label>.plist
```

Then remove the plist and any helper in `/Library/PrivilegedHelperTools`, and remove login items in System Settings → General → Login Items & Extensions.

**Windows services and tasks**

```powershell
Get-Service | Where-Object { $_.Name -match '<name>' -or $_.DisplayName -match '<name>' } |
  Select-Object Name, DisplayName, Status, StartType
sc.exe qc <ServiceName>
Get-ScheduledTask | Where-Object TaskName -match '<name>'
```

Stop and disable first: `Stop-Service -Name '<svc>'; Set-Service -Name '<svc>' -StartupType Disabled`. Delete the service only after confirming it is not a Windows system service: `sc.exe delete <svc>` (DANGER: wrong name can break boot). Remove tasks with `Unregister-ScheduledTask -TaskName '<task>' -Confirm`.

### Containers: Compose, Docker, Podman

```sh
docker compose ls
docker ps -a --format 'table {{.Names}}\t{{.Image}}\t{{.Status}}\t{{.Ports}}'
docker images
docker volume ls
docker network ls
docker system df
```

- `docker compose down` removes containers and networks created by the Compose project but keeps named volumes and images. `docker compose down -v` also deletes named and anonymous volumes declared in the Compose file (DANGER).
- `docker compose down --rmi all` also removes images used by the services (`local` removes only untagged images).
- Bind mounts live on the host outside Docker's control: `docker inspect <container> --format '{{json .Mounts}}'` shows host paths that `compose down` will never delete.
- Back up a named volume before removing it:
  ```sh
  docker volume inspect <volume>
  docker run --rm -v <volume>:/data:ro -v "$PWD":/backup alpine \
    tar czf /backup/<volume>-$(date +%F).tgz -C /data .
  ```
  The backup command needs the `alpine` image locally or pulls it; adjust the image if your registry is restricted.
- Remove a single container, image, network, or volume only after stopping what uses it: `docker rm <container>`, `docker rmi <image>`, `docker network rm <network>`, `docker volume rm <volume>` (DANGER: volume data).
- Never delete `/var/lib/docker` manually; use Docker commands so the daemon stays consistent.
- Podman: `podman ps -a`, `podman volume ls`, `podman system prune`; `podman system reset` is the nuclear option that deletes all containers, images, volumes, and networks (DANGER).
- Kubernetes: `helm list -A`, `kubectl get all -A | rg -i '<name>'`, `kubectl get pvc -A`, then `helm uninstall <release> -n <namespace>`. PersistentVolumeClaims and namespaces are not always removed by `helm uninstall`; check and delete deliberately. Custom Resource Definitions may outlive the release.

### Integrations: network, certificates, users, environment

- **Firewall**: `sudo ufw status numbered`, `sudo firewall-cmd --list-all`, `sudo nft list ruleset`, `sudo iptables -L -n -v` (Linux); `Get-NetFirewallRule | Where-Object DisplayName -match '<name>'` (Windows). Remove only rules you added for the app.
- **Reverse proxy**: nginx sites in `/etc/nginx/sites-enabled` and `/etc/nginx/conf.d`, Apache in `/etc/apache2/sites-enabled` or `/etc/httpd/conf.d`, Caddyfile blocks. Test config (`sudo nginx -t`, `sudo apachectl configtest`) and reload after removal.
- **TLS certificates**: `sudo certbot certificates` lists names and expiry; `sudo certbot delete --cert-name <name>` removes one only if no remaining vhost uses it. Also remove renewal hooks if any.
- **Users and groups**: `id <user>`, `getent passwd <user>`, `sudo userdel <user>` (keeps home), `sudo userdel -r <user>` (DANGER: deletes home), `sudo groupdel <group>`. Check `sudo -l -U <user>`, `/etc/sudoers.d/`, and `authorized_keys` before deleting.
- **Environment and startup**: `/etc/environment`, `/etc/profile.d/<app>.sh`, `/etc/default/<app>`, systemd `EnvironmentFile=`, Windows user/system environment variables, and shell rc lines. Remove app entries and open a new shell.

## Solutions

### Safe default

Follow this order; each step makes the next one safer.

1. **Inventory and back up**: run the **30-second triage** and **Stop the bleeding** commands; dump databases with their native tools; back up volumes; export package lists (`apt-mark showmanual`, `dnf history userinstalled`, `pacman -Qqe`, `brew bundle dump --file=~/Brewfile --force`, `winget export -o packages.json`, `scoop export > scoop.json`).
2. **Stop traffic and services**: remove or disable the reverse-proxy vhost and DNS entry if users are affected; stop and disable systemd units, launchd agents, Windows services, and timers. Confirm with `ss -tulpn` or `Get-NetTCPConnection` that no process still listens on the app port.
3. **Remove containers**: `docker compose down` (keeps volumes); verify the volumes you need are backed up; only then use `docker compose down -v` or `docker volume rm <volume>` for data you mean to delete. Remove images with `docker rmi` or leave them for `docker image prune`.
4. **Remove the package through its owner**: use the platform page: `sudo apt purge <pkg> && sudo apt autoremove --purge`, `sudo dnf remove <pkg> && sudo dnf autoremove`, `sudo pacman -Rns <pkg>`, `sudo zypper rm -u <pkg>`, `sudo snap remove <snap>` (add `--purge` to skip the snapshot), `flatpak uninstall --delete-data <app-id> && flatpak uninstall --unused`, `brew uninstall <formula>` or `brew uninstall --cask --zap <cask>`, `winget uninstall --id <Id> -e`, `choco uninstall <pkg> -y`, `scoop uninstall <app> --purge`, `msiexec /x "{GUID}"`.
5. **Remove local unit files, timers, cron, and tasks** you created: `sudo rm` the unit file or drop-in under `/etc/systemd/system` (DANGER: confirm the path), then `sudo systemctl daemon-reload && sudo systemctl reset-failed`; remove crontab lines and `/etc/cron.d/<app>`; `launchctl bootout` and remove the plist; `sc.exe delete <svc>` and `Unregister-ScheduledTask`.
6. **Remove integrations**: firewall rules, vhosts, certificates, users and groups, environment variables, logrotate entries, sysctl and udev files, `/etc/hosts` entries, monitoring checks and alerts, backup jobs.
7. **Remove leftovers**: verify paths are not package-owned (`dpkg -S`, `rpm -qf`, `pacman -Qo`), move to staging, then delete after verification. See [Leftover Config, Caches, and Disk Space](./leftovers-disk-space-and-cleanup.md).
8. **Verify** with the checks below and reboot if the app installed kernel modules, services, or shell changes.

Platform quick checklists:

- **Linux**: package purged/autoremoved; `systemctl list-unit-files | rg -i '<name>'` empty; `systemctl daemon-reload` done; cron and timers clean; `ss -tulpn` no listener; `ufw status` / firewall rule gone; nginx/apache config valid; certbot certificate deleted only if unused; user/group removed if dedicated; residual configs (`dpkg -l | awk '$1=="rc"{print $2}'`) purged; `/etc`, `/var/lib`, `/var/log`, `/opt` leftovers removed after backup; repository file and keyring removed if third-party.
- **macOS**: app quit; `brew uninstall`/`--cask --zap` done; `brew services stop <formula> && brew services cleanup`; LaunchAgents/LaunchDaemons booted out and plists removed; `/Library/PrivilegedHelperTools` helper removed; receipt forgotten (`sudo pkgutil --forget <pkg-id>`); `/Applications/<App>.app` removed; `~/Library` leftovers removed after backup; login items and Keychain items removed manually; `brew doctor` clean.
- **Windows**: app uninstalled through WinGet/Chocolatey/Scoop/Settings → Apps; service stopped, disabled, and deleted; scheduled tasks unregistered; firewall rules removed; Store app removed with `Remove-AppxPackage`; `%APPDATA%`, `%LOCALAPPDATA%`, `%PROGRAMDATA%` leftovers removed after backup; orphaned registry key exported then removed; new terminal confirms `where.exe <tool>` is empty; reboot if a service or driver was removed.

### Alternatives and trade-offs

- **Partial removal vs full purge**: removing the package but keeping config (`apt remove`, `snap remove` with snapshot, `docker compose down` without `-v`) is reversible and best when you may reinstall. Full purge (`apt purge`, `--purge`, `--delete-data`, `down -v`) frees space and avoids stale config but loses data and settings.
- **Vendor uninstaller vs package manager**: vendor uninstallers know about helpers and system extensions (macOS `.pkg` apps, Windows MSI). Package managers handle files they installed and leave vendor-created data. Run the vendor uninstaller first when one exists, then clean leftovers.
- **Reinstall then uninstall**: when an uninstaller or uninstall entry is broken (Windows registry entry, Homebrew cask missing files), reinstalling the same version restores the uninstaller; then uninstall cleanly. This is usually safer than manual registry or `/Library` surgery.
- **Staging directory vs immediate delete**: move config/data to `~/uninstall-staging/` and delete after a retention period; costs disk temporarily but protects a needed license or preset. **Snapshots before removal** (VM, Btrfs/ZFS/APFS, Windows System Restore) add a rollback path for system-level changes, but never replace database dumps or off-machine backups.

## Verify the fix

```sh
command -v <tool> || echo "binary gone"; pgrep -afil '<name>' || echo "no processes"
systemctl status <unit> --no-pager 2>&1 | head -3        # "could not be found" or inactive/disabled
systemctl list-unit-files | rg -i '<name>' || echo "no unit files"
ss -tulpn 2>/dev/null | rg '<port>' || echo "port closed"
docker ps -a --format '{{.Names}}' | rg -i '<name>' || echo "no containers"; docker volume ls | rg -i '<name>' || echo "no volumes"
```

Platform checks:

```sh
dpkg -l <pkg> 2>&1 | tail -1          # not installed, and no rc line
rpm -q <pkg>; pacman -Q <pkg>         # not installed
brew list --versions <formula>        # empty
launchctl list | rg -i '<label>'      # empty (macOS)
```

```powershell
winget list --id <Id> -e; choco list | Select-String '<pkg>'; scoop list | Select-String '<app>'
Get-Service -Name '<svc>' -ErrorAction SilentlyContinue; Test-Path "$env:APPDATA\<Vendor>"; Test-Path "$env:LOCALAPPDATA\<Vendor>"
```

A passing result: no package row, no binary on PATH, no running process, no listener on the app port, no unit/service/task/timer, no certificate or firewall rule, and leftover paths are either gone or moved to staging intentionally. Reboot and re-run the checks when services or drivers were involved.

## Rollback and aftercare

- Reinstall packages from the saved lists: `sudo apt install <pkg>`, `sudo dnf install <pkg>`, `sudo pacman -S <pkg>`, `brew bundle install --file=~/Brewfile`, `winget import -i packages.json`, `choco install <pkg> -y`, `scoop install <app>`. Restore configuration and data from the backup directory: `sudo tar xzf "$backup_dir/etc-<app>.tgz" -C /`, restore database dumps with the database's restore tool, restore Docker volumes from the tar archive. Restore a removed unit or plist from the backup, then `sudo systemctl daemon-reload` or `launchctl bootstrap`, and re-add firewall rules and vhosts if you backed them up.
- Aftercare: remove staging and backup directories after the retention window, clear caches, update runbooks, monitoring, and inventory, rotate credentials or API tokens the removed service used, remove DNS records, revoke unused certificates, and confirm backups no longer include the retired service.

## Common mistakes

- Deleting `/var/lib/<app>` while the service is still running; stop and disable first.
- Running `docker compose down -v` or `docker system prune --volumes` out of habit and deleting databases.
- Removing a package with `apt remove` and wondering why `/etc/<app>` still exists, or purging and losing config you wanted to keep.
- Forgetting cron jobs, systemd timers, or LaunchAgents, so the app restarts or logs errors after uninstall.
- Leaving a reverse-proxy vhost or firewall rule that keeps a port open for a service that no longer exists.
- Running `userdel -r` without checking what is in the home directory.
- Removing a version manager's files without removing its shell rc lines, causing errors in every new terminal.

## Official documentation

- [systemctl(1) — systemd](https://www.freedesktop.org/software/systemd/man/latest/systemctl.html) — `disable --now`, `list-unit-files`, `list-timers`, `cat`, `daemon-reload`, and unit file locations.
- [Docker Docs: docker compose down](https://docs.docker.com/reference/cli/docker/compose/down/) — `--volumes`, `--rmi`, `--remove-orphans`, and what `down` removes.
- [Microsoft Learn: WinGet](https://learn.microsoft.com/en-us/windows/package-manager/winget/) — uninstall, export/import, and package inventory commands used in the Windows checklist.

## Related pages

- [Linux Package Managers: Install, Repair, and Remove](./linux-package-managers.md)
- [macOS: Homebrew, App Bundles, Launch Agents, and Clean Removal](./macos-homebrew-and-apps.md)
- [Windows: WinGet, Chocolatey, Scoop, and Uninstall Entries](./windows-winget-choco-scoop.md)
- [Leftover Config, Caches, and Disk Space](./leftovers-disk-space-and-cleanup.md)
- [systemd Services, journald, and Log Locations](../linux/systemd-services-journal.md)
- [Volumes, Bind Mounts, and Ownership](../docker/volumes-bind-mounts-ownership.md)
