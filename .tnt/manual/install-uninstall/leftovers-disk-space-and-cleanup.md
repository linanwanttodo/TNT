---
title: "Leftover Config, Caches, and Disk Space Cleanup"
domain: install-uninstall
tags: [cleanup, disk-space, leftovers, cache, config, journald, docker-prune, snap, flatpak, homebrew, appdata, inodes]
symptoms:
  - "disk is full, No space left on device, or df shows 100% while files look small"
  - "uninstalled an app but its config, cache, or data directory is still on disk"
  - "find the largest directories and files on Linux, macOS, or Windows"
  - "old kernels, snap revisions, Flatpak runtimes, Homebrew cache, or Docker data fill the disk"
  - "dpkg shows rc packages, or AppData and ~/Library still hold data after uninstall"
risk: high
---

# Leftover Config, Caches, and Disk Space Cleanup

## When to use

You need to reclaim disk space, find what is using a partition, or remove configuration, cache, and data left behind after uninstalling software. This page maps where installers and apps leave files on Linux, macOS, and Windows, gives the safe cleanup command for each package manager and runtime, and marks the deletions that destroy data or break future installs.

## 30-second triage

1. Check free blocks and free inodes on every relevant filesystem:
   ```sh
   df -hT -x tmpfs -x devtmpfs 2>/dev/null || df -h
   df -i
   ```
   Healthy: at least 10–15% free blocks and low inode use. `IUse%` at 100% causes `No space left on device` even with gigabytes free. On Debian/Ubuntu also check `df -h /boot`.
2. Find the largest directories without crossing filesystems:
   ```sh
   sudo du -xh -d 1 / 2>/dev/null | sort -h | tail -15
   du -xh -d 1 "$HOME" 2>/dev/null | sort -h | tail -15
   ```
   Common winners: `/var/lib/docker`, `/var/log/journal`, `/var/cache`, `/home`, snap revisions, Flatpak runtimes, language caches, `~/Library/Caches` on macOS.
3. Check for deleted files still held open (`sudo lsof +L1 2>/dev/null | head -20`): space is not freed until the holding process restarts.
4. Decide the branch: uninstall leftovers → **Root cause → Leftover locations by platform**; caches, kernels, snap/Flatpak, Docker → **Solutions → Safe default**; volume ownership details → [Volumes, Bind Mounts, and Ownership](../docker/volumes-bind-mounts-ownership.md).

## Stop the bleeding

Free space safely before doing anything else, starting with the commands that cannot delete user data:

```sh
sudo journalctl --vacuum-size=500M
sudo apt clean                         # Debian/Ubuntu: clears /var/cache/apt/archives
sudo dnf clean all                     # Fedora/RHEL
brew cleanup --prune=all               # macOS Homebrew
uv cache prune                         # Python uv cache
go clean -cache                        # Go build cache
```

Close applications before deleting their caches or data directories. For any directory you are unsure about, move it to a staging folder first and delete after a week:

```sh
mkdir -p ~/cleanup-staging
mv ~/.cache/<app> ~/cleanup-staging/ 2>/dev/null
```

**DANGER:** These delete data that cannot be recovered, not just caches:

- `docker system prune --volumes`, `docker volume prune`, `docker volume prune -a`, `docker compose down -v`: remove volumes and their data.
- `sudo rm -rf /var/lib/docker` or `/var/cache/*` or `/var/lib/*`: destroys Docker data or breaks databases and daemons; use the owning tool's clean command.
- `rm -rf ~/Library/Application Support`, `~/.config`, `~/.local/share`, `%APPDATA%`, or `%LOCALAPPDATA%` wholesale: wipes settings, license files, browser profiles, SSH keys, and app databases.
- `C:\Windows\Installer` and `C:\ProgramData\Package Cache`: required for MSI repair and uninstall.
- `pacman -Scc`, `apt purge` on packages you still use, and `snap remove --purge` / `flatpak uninstall --delete-data`: remove configuration and user data.

## Root cause and investigation

### Leftover locations by platform

| Platform | Config | Cache | App data / state | Logs |
| --- | --- | --- | --- | --- |
| Linux (XDG) | `~/.config/<app>`, `/etc/<app>` | `~/.cache/<app>`, `/var/cache/<app>` | `~/.local/share/<app>`, `/var/lib/<app>`, `/opt/<app>` | `~/.local/state/<app>`, `/var/log/<app>` |
| Flatpak | `~/.var/app/<app-id>/config` | `~/.var/app/<app-id>/cache` | `~/.var/app/<app-id>/data` | inside `~/.var/app/<app-id>` |
| snap | `~/snap/<snap>/current`, `/var/snap/<snap>/common` | `/var/lib/snapd/cache` (system) | `~/snap/<snap>/common`, `/var/snap/<snap>/common` | `journalctl` |
| macOS user | `~/Library/Preferences/<bundle-id>.plist` | `~/Library/Caches/<bundle-id>` | `~/Library/Application Support/<App>`, `~/Library/Containers/<bundle-id>`, `~/Library/Group Containers/*` | `~/Library/Logs/<App>` |
| macOS system | `/Library/Preferences` | `/Library/Caches` | `/Library/Application Support` | `/Library/Logs` |
| Windows user | Registry `HKCU\Software\<Vendor>` | `%LOCALAPPDATA%\<Vendor>` | `%APPDATA%\<Vendor>`, `%LOCALAPPDATA%\Programs\<Vendor>`, `%LOCALAPPDATA%\Packages\<pkg>` | `%LOCALAPPDATA%\Temp` |
| Windows system | Registry `HKLM\SOFTWARE\<Vendor>` | `C:\Windows\Temp` | `%PROGRAMDATA%\<Vendor>`, `C:\Program Files*\<Vendor>` | Event Viewer |

Before deleting a file, check whether a package owns it: `dpkg -S <path>`, `rpm -qf <path>`, or `pacman -Qo <path>`. If a package owns it, remove or purge the package through the package manager instead of deleting files by hand.

### Package-manager leftovers and caches

**Debian/Ubuntu**
```sh
dpkg -l | awk '$1=="rc"{print $2}'                  # preview residual-config packages
sudo apt purge $(dpkg -l | awk '$1=="rc"{print $2}') # DANGER: deletes their /etc conffiles
sudo apt autoremove --purge                          # unused dependencies + their config
du -sh /var/cache/apt/archives
sudo apt clean                                       # all downloaded .deb files
sudo apt autoclean                                   # only obsolete .deb files
```

`rc` means "removed, config remains". Purging it deletes the conffiles listed by `dpkg -L <pkg>`, which is what you want before a clean reinstall or after abandoning an app.

**Fedora/RHEL**
```sh
sudo dnf autoremove
sudo dnf clean all
rpm -q kernel; uname -r      # remove only old kernels, never the running or newest one
```

`dnf autoremove` respects `installonly_limit` (default 3 kernels) in `/etc/dnf/dnf.conf`. On Debian/Ubuntu, `sudo apt autoremove --purge` removes kernels that are neither running nor the latest meta-package target; check `/boot` space with `df -h /boot` and never purge `linux-image-$(uname -r)`.

**Arch**
```sh
pacman -Qdtq                                         # preview orphaned dependencies
sudo pacman -Rns $(pacman -Qdtq)                     # remove them (run only if list is non-empty)
du -sh /var/cache/pacman/pkg
sudo pacman -Sc                                      # remove cached packages not currently installed
sudo paccache -r -k 2                                # keep 2 versions of each package (pacman-contrib)
sudo pacman -Scc                                     # DANGER: removes all cached packages; no offline downgrade
```

`paccache -r -k 2` (from `pacman-contrib`) is the safer default: it keeps recent versions so you can downgrade after a bad update. `pacman -Scc` removes every cached package, including the current ones.

**openSUSE**: `zypper packages --orphaned`, then `sudo zypper rm -u <orphan-pkg>`; clear caches with `sudo zypper clean -a`.

**snap**
```sh
snap list --all | awk '/disabled/{print $1, $3}'     # preview old revisions
sudo snap set system refresh.retain=2
sudo snap remove --revision=<rev> <snap-name>
snap saved                                           # snapshots kept after snap remove
sudo snap forget <id> <snap-name>                    # DANGER: deletes snapshot data permanently
```

Snap keeps old revisions for rollback; removing disabled revisions is safe once the current revision works. `snap saved` lists automatic snapshots from `snap remove`; `snap restore <id> <snap>` restores one.

**Flatpak**
```sh
flatpak list --runtime --columns=application,size,installation
flatpak uninstall --unused                           # remove runtimes no installed app needs
flatpak uninstall --delete-data <app-id>             # remove app + ~/.var/app/<app-id>
du -sh ~/.var/app/* 2>/dev/null | sort -h | tail
```

`flatpak uninstall --unused` is safe: runtimes are re-downloaded if a future app needs them. `--delete-data` is not; it deletes app configuration and user data.

**Homebrew (macOS/Linuxbrew)**
```sh
brew cleanup -n                                      # dry run: shows what would be removed
brew cleanup                                         # old versions and downloads
brew cleanup --prune=all                             # all cached downloads
brew autoremove                                      # unused dependencies
du -sh "$(brew --prefix)/Cellar" ~/Library/Caches/Homebrew 2>/dev/null
```

**Language and build caches**
```sh
npm cache verify && npm cache clean --force          # ~/.npm
pnpm store prune
yarn cache clean
pip cache info && pip cache purge                    # ~/.cache/pip
uv cache size && uv cache prune                      # uv cache clean clears everything
conda clean --all
go env GOCACHE GOMODCACHE && go clean -cache         # go clean -modcache re-downloads all modules
du -sh ~/.cargo/registry ~/.cargo/git 2>/dev/null    # safe to delete; re-downloaded on next build
```

**journald and logs**
```sh
journalctl --disk-usage
sudo journalctl --vacuum-size=500M
sudo journalctl --vacuum-time=14d
sudo du -sh /var/log/* 2>/dev/null | sort -h | tail
```

Set a permanent cap in `/etc/systemd/journald.conf` (`SystemMaxUse=500M`) and restart `systemd-journald`; see [systemd Services, journald, and Log Locations](../linux/systemd-services-journal.md).

**Docker**
```sh
docker system df
docker system prune              # stopped containers, unused networks, dangling images, build cache; no volumes
docker image prune -a            # all images not used by a container
docker builder prune             # build cache
docker volume ls
docker volume prune              # DANGER: removes unused anonymous volumes
docker volume prune -a           # DANGER: removes all unused volumes, including named ones
```

Always run `docker system df` and `docker volume ls` first. `docker system prune` does not delete volumes unless you add `--volumes`; named volumes hold database and upload data and must be backed up before any volume prune.

### macOS and Windows leftovers

- **macOS**: preview `~/Library/Caches` with `du -xh -d 1 ~/Library/Caches | sort -h | tail`. Caches rebuild, but quit apps first. Time Machine local snapshots also consume disk: `tmutil listlocalsnapshots /` lists them, and `sudo tmutil deletelocalsnapshots <date>` removes one (they are not backups you restore from the UI). Do not delete `/Library/Application Support` or `~/Library/Application Support` wholesale.
- **Windows**: Settings → System → Storage → Temporary files and `cleanmgr` cover Temp, update caches, and thumbnails. Component store cleanup: `Dism.exe /Online /Cleanup-Image /AnalyzeComponentStore`, then `Dism.exe /Online /Cleanup-Image /StartComponentCleanup` in an elevated terminal (slow; `/ResetBase` prevents uninstalling existing updates, so avoid it unless you accept that). Check `%LOCALAPPDATA%\Temp`, `%LOCALAPPDATA%\Packages` (Store app data; deleting resets apps), and old per-user installs under `%LOCALAPPDATA%\Programs`. Never delete `C:\Windows\Installer` or `C:\ProgramData\Package Cache`.

### Inode exhaustion and deleted-but-open files

`df -i` at 100% with free blocks usually means millions of tiny files: session files, npm/pip caches, mail queues, container layers, or log directories. Find them with `sudo find / -xdev -type f 2>/dev/null | cut -d/ -f1-4 | sort | uniq -c | sort -n | tail -20` (slow) or `ncdu -x /` if installed. For `lsof +L1` results, restart the process holding the deleted file; do not truncate `/proc/<pid>/fd/*`.

## Solutions

### Safe default

1. Measure first: `df -h`, `df -i`, `du -xh -d 1 / | sort -h | tail`, `docker system df`, `journalctl --disk-usage`.
2. Run the read-only previews: `brew cleanup -n`, `dpkg -l | awk '$1=="rc"{print $2}'`, `pacman -Qdtq`, `snap list --all`, `flatpak list --runtime`, `docker volume ls`.
3. Reclaim space in order of safety: vacuum journald (`sudo journalctl --vacuum-size=500M`); clear package caches (`sudo apt clean`, `sudo dnf clean all`, `sudo pacman -Sc`, `sudo zypper clean -a`, `brew cleanup --prune=all`); remove unused dependencies (`sudo apt autoremove --purge`, `sudo dnf autoremove`, `sudo pacman -Rns $(pacman -Qdtq)`); drop old revisions and runtimes (`sudo snap remove --revision=<rev> <snap>`, `flatpak uninstall --unused`); prune build caches (`uv cache prune`, `npm cache clean --force`, `pip cache purge`, `go clean -cache`, `pnpm store prune`, `yarn cache clean`); and run `docker system prune` after checking `docker system df`, leaving volumes alone unless backed up.
4. Clean leftovers from uninstalled apps: confirm the app is gone and the path is not package-owned (`dpkg -S`, `rpm -qf`, `pacman -Qo`), then move it to staging and delete after a retention window.
5. Re-check `df -h`, `df -i`, and that installed apps still start.

### Alternatives and trade-offs

- **Aggressive vs conservative package cache cleanup**: `apt clean`, `pacman -Scc`, and `brew cleanup --prune=all` free the most space but remove cached installers you may need offline or for downgrades. `apt autoclean`, `paccache -r -k 2`, and plain `brew cleanup` keep recent versions.
- **Delete app data vs keep it for reinstall**: moving `~/.config/<app>` or `%APPDATA%\<Vendor>` to staging costs a little disk but preserves settings and licenses. Purging immediately frees space and loses configuration.
- **Docker prune vs rebuild**: pruning unused images and build cache is safe if you can re-pull and rebuild; it costs download and build time. Keep volumes and bind mounts unless you have verified backups.
- **Graphical disk analyzers**: `ncdu`, `dust`, `baobab` (Linux), `OmniDiskSweeper`/`GrandPerspective` (macOS), WizTree/TreeSize (Windows) make large directories obvious. They still require the same ownership checks before deleting.
- **Filesystem snapshots and quotas**: Btrfs/ZFS snapshots and APFS local snapshots can hold large amounts of deleted data. Check `btrfs filesystem usage /`, `zfs list -t snapshot`, or `tmutil listlocalsnapshots /` before blaming installed software.

## Verify the fix

```sh
df -h; df -i
journalctl --disk-usage; docker system df
du -sh <cleaned-directory>
command -v <tool> && <tool> --version
flatpak list --app; snap list; brew list --versions | head
```

Passing result: target filesystems have comfortable free blocks and inodes, the cleaned directories shrank, and installed applications still launch. For uninstalled apps, `dpkg -l <pkg>` shows no `rc` state, `flatpak list` / `snap list` / `brew list` no longer show the app, and the leftover config paths no longer exist.

## Rollback and aftercare

- Caches and package downloads rebuild automatically; if an app starts slower after cache cleanup, that is expected.
- Restore staged directories from `~/cleanup-staging/` with `mv`. Restore purged configuration from your backup tarball (`~/pkg-backup/<pkg>-etc-*.tgz`) or reinstall and reconfigure.
- Snap restore: `snap restore <id> <snap>` if the snapshot still exists (`snap saved`). Docker volumes: restore from the backup made before prune; pruned images are re-pulled or rebuilt. If you removed the wrong package during autoremove, reinstall it from the saved list and mark it manual (`sudo apt-mark manual <pkg>`, `sudo pacman -D --asexplicit <pkg>`).
- Prevention: cap journald size, set `refresh.retain=2`, schedule `flatpak uninstall --unused`, `brew cleanup`, and cache prunes, and monitor disk usage with alerts before partitions hit 90%.

## Common mistakes

- Deleting `C:\Windows\Installer` or `C:\ProgramData\Package Cache` to reclaim space, breaking MSI repair and uninstall.
- Manually deleting `/var/lib/snapd/snaps/*` or `~/.local/share/flatpak` instead of using `snap remove --revision` and `flatpak uninstall`.
- Running `docker system prune -a --volumes` on a shared or production machine without checking `docker volume ls` and backups.
- Running `sudo rm -rf /var/cache/*` or `/var/lib/*`; daemons lose required directory layouts and databases.
- Purging the running kernel (`uname -r`) or the newest kernel to free `/boot`.
- Ignoring inode exhaustion (`df -i`) and deleting large files when the problem is millions of small files.

## Official documentation

- [Flatpak documentation: Using Flatpak](https://docs.flatpak.org/en/latest/using-flatpak.html) — uninstalling apps, deleting app data, and removing unused runtimes.
- [Arch Wiki: pacman/Tips and tricks](https://wiki.archlinux.org/title/Pacman/Tips_and_tricks) — orphan removal, cache cleaning with `paccache`, and package list maintenance.
- [Docker Docs: docker system prune](https://docs.docker.com/reference/cli/docker/system/prune/) — exactly what prune removes, `--all`, `--volumes`, and filters.

## Related pages

- [Linux Package Managers: Install, Repair, and Remove](./linux-package-managers.md)
- [macOS: Homebrew, App Bundles, Launch Agents, and Clean Removal](./macos-homebrew-and-apps.md)
- [Windows: WinGet, Chocolatey, Scoop, and Uninstall Entries](./windows-winget-choco-scoop.md)
- [Disk Space, Inodes, and Mounts](../linux/disk-space-inodes-mounts.md)
- [Volumes, Bind Mounts, and Ownership](../docker/volumes-bind-mounts-ownership.md)
