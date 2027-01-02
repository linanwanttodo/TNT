---
title: "Disk, APFS, Uninstall Leftovers, and Performance Cleanup"
domain: macos
tags: [macos, disk, apfs, snapshots, time-machine, purgeable, cleanup, uninstall, leftovers, performance, docker, xcode]
symptoms:
  - "No space left on device or df shows the disk is full"
  - "Finder and df disagree about free space or purgeable space is not reclaimed"
  - "a removed app still has a login item, launch agent, daemon, or helper running"
  - "caches, Xcode data, or Docker/OrbStack data consume tens of gigabytes"
  - "Mac is slow, memory pressure is high, or swap is heavily used"
risk: high
---

# Disk, APFS, Uninstall Leftovers, and Performance Cleanup

## When to use

The startup disk is full, Finder storage numbers look wrong, an uninstalled app left background services or files behind, or the Mac is slow under memory and disk pressure. This page covers APFS space accounting, local snapshots, safe cache cleanup, app removal, and performance checks. For launchd details, see [ports-processes-launchd.md](./ports-processes-launchd.md).

## 30-second triage

1. Check real free space at the data volume:
   ```sh
   df -h / /System/Volumes/Data
   diskutil info / | grep -E 'File System|Container (Total|Free) Space|Volume (Used|Free) Space'
   ```
   Expected: APFS shows one container with shared free space; `/System/Volumes/Data` is the writable data volume. Low `Avail` on `/System/Volumes/Data` means the container is genuinely full.
2. Find the largest directories and snapshots:
   ```sh
   du -xh -d 1 ~/Library 2>/dev/null | sort -h | tail -15
   diskutil apfs listSnapshots / 2>/dev/null | head -30
   tmutil listlocalsnapshots / 2>/dev/null | head -20
   ```
   Expected: `du` lists the largest top-level folders under `~/Library`; `listSnapshots`/`tmutil` show APFS and Time Machine local snapshots when present.
3. Decide the branch:
   - Full disk: stop writes, reclaim snapshots/containers/caches, then investigate with `du`.
   - Purgeable space or `df` mismatch: read the APFS and snapshot sections.
   - Leftover app files: use the uninstall checklist below.
   - Slow machine: check `top`, `vm_stat`, and `sysctl vm.swapusage` before deleting anything.

## Stop the bleeding

Free space without deleting system internals:

```sh
# Thin Time Machine local snapshots only (not backups on the Time Machine disk):
sudo tmutil thinlocalsnapshots / 10000000000 4
df -h /System/Volumes/Data
```

Expected: `Thinned local snapshots:` followed by dates, or `No local snapshots to thin.`; `Avail` increases as purgeable snapshot space is released. This does not delete your Time Machine backup on an external disk.

Stop large consumers before cleanup:

```sh
brew cleanup -n
docker system df
du -sh ~/Library/Caches ~/Library/Developer ~/Library/Containers ~/.orbstack 2>/dev/null
```

Expected: dry-run sizes only. **DANGER**: Do not delete `/System/Volumes/Data`, `/private/var/vm`, `.Spotlight-V100`, `/System/Library`, or entire `~/Library` directories. Do not run `sudo rm -rf` on a path you have not confirmed. **DANGER**: `diskutil eraseDisk`, `diskutil apfs deleteVolume`, and `diskutil apfs deleteSnapshot` destroy volumes or recovery points; they are never disk-cleanup shortcuts.

## Root cause and investigation

### APFS, purgeable space, and snapshots

```sh
diskutil apfs list
diskutil apfs listSnapshots / 2>/dev/null
tmutil listlocalsnapshots / 2>/dev/null
df -h /System/Volumes/Data
```

APFS volumes in the same container share free space. Finder may show "purgeable" space that includes Time Machine local snapshots, caches, iCloud optimized files, and cloned blocks. `df` and `du` disagree because `du` counts visible files while snapshots retain deleted blocks. `diskutil apfs list` shows the container's true free space; snapshots explain why deleting files does not immediately increase `Avail`.

Check deleted-but-open files (space is held until the process closes them):

```sh
lsof +L1 2>/dev/null | head -20
```

Expected: entries with `(deleted)` or link count `0`; restart the owning app to release the space. Do not kill a process unless you identify it as yours.

### Largest directories

```sh
du -xh -d 1 ~/Library 2>/dev/null | sort -h | tail -20
du -xh -d 1 ~/Library/Developer 2>/dev/null | sort -h | tail -10
du -xh -d 1 ~/Library/Containers 2>/dev/null | sort -h | tail -10
du -xh -d 1 ~/Downloads ~/Desktop 2>/dev/null | sort -h | tail -10
```

Expected: sorted directory sizes. Common large paths:

- `~/Library/Caches`: app caches; safe only per-app after quitting that app.
- `~/Library/Developer/Xcode/DerivedData`: generated build output, safe to rebuild.
- `~/Library/Developer/CoreSimulator`: simulator runtimes/devices; use `xcrun simctl delete unavailable`.
- `~/Library/Containers` and `~/Library/Group Containers`: app sandbox data; deleting removes app data, not just cache.
- `~/Library/CloudStorage`: iCloud/Dropbox/OneDrive files; deleting local copies can trigger re-download or data loss depending on sync state. Use the provider's settings.
- `~/Library/Containers/com.docker.docker` and `~/.orbstack`: VM/container disk images. Clean through Docker/OrbStack commands, never by deleting these folders while the app runs.

### Uninstall leftovers

```sh
brew list --cask 2>/dev/null | grep -i '<app>' || true
mdfind "kMDItemCFBundleIdentifier == 'com.example.app'" 2>/dev/null
mdfind "kMDItemDisplayName == 'AppName'" 2>/dev/null
pkgutil --pkgs | grep -i '<vendor|app>' || true
launchctl list | grep -i '<vendor|app>' || true
ls ~/Library/LaunchAgents /Library/LaunchAgents /Library/LaunchDaemons 2>/dev/null
```

Leftovers usually live in:

- `~/Library/Application Support/<Vendor|BundleID>`, `~/Library/Caches/<BundleID>`, `~/Library/Preferences/<BundleID>.plist`, `~/Library/Saved Application State/<BundleID>.savedState`
- `~/Library/Containers/<BundleID>`, `~/Library/Group Containers/<TeamID>.<name>`, `~/Library/HTTPStorages/<BundleID>`, `~/Library/WebKit/<BundleID>`
- `~/Library/LaunchAgents/*.plist`, `/Library/LaunchAgents/*.plist`, `/Library/LaunchDaemons/*.plist`, `/Library/PrivilegedHelperTools/*`, `/Library/Application Support/<Vendor>`
- Installer receipts: `pkgutil --pkgs` and `pkgutil --files <pkgid>` list package IDs and installed paths. `pkgutil --forget <pkgid>` removes only the receipt record, not files, and is **DANGER**-adjacent because future installers/uninstallers lose the record; only forget a receipt after removing the app and confirming the ID.

### Performance and memory pressure

```sh
top -l 1 -o cpu -n 10
ps -Ao pid,ppid,%cpu,%mem,etime,command | sort -k3 -nr | head -15
vm_stat
sysctl vm.swapusage
memory_pressure | tail -10
pmset -g therm
```

Expected: `top` shows top CPU consumers; `vm_stat` reports page counts; `vm.swapusage` shows used/total swap; `memory_pressure` ends with a percentage (high percentage free is healthy); `pmset -g therm` shows `CPU_Speed_Limit` below 100 when thermally throttled. Sustained high swap with low free memory indicates too many apps/VMs (Docker/OrbStack VMs are common culprits), not a cache problem. Check System Settings → General → **Login Items & Extensions** for unnecessary startup items.

## Solutions

### Safe default

Reclaim space in order of lowest risk:

```sh
# 1. Local snapshots (non-destructive; backups on external disks are untouched)
sudo tmutil thinlocalsnapshots / 10000000000 4

# 2. Homebrew old versions and stale cache (preview first)
brew cleanup -n
brew cleanup

# 3. Xcode generated data (close Xcode first; project sources are not touched)
# DANGER: removes all DerivedData; Xcode rebuilds it, first build will be slower.
rm -rf ~/Library/Developer/Xcode/DerivedData/*
xcrun simctl delete unavailable

# 4. Docker build/image cache (review docker system df first)
docker system df
docker image prune -f
docker builder prune -f
df -h /System/Volumes/Data
```

Expected: `Avail` increases; `docker system df` shows reduced `RECLAIMABLE`; `brew cleanup` reports freed cache/old versions. `docker image prune -f` removes only dangling images; `docker builder prune -f` clears build cache (next builds are slower). **DANGER**: `docker system prune -a --volumes` deletes all unused images, stopped containers, networks, and named volumes—never use it as routine cleanup.

For uninstalling an app:

1. Quit the app and stop its background jobs:
   ```sh
   launchctl bootout gui/$(id -u)/<label> 2>/dev/null || true
   sudo launchctl bootout system/<label> 2>/dev/null || true
   ```
2. Prefer the vendor uninstaller if one exists. For Homebrew casks: `brew uninstall --cask <token>` removes the app; **DANGER**: add `--zap` only if you want to delete its preferences, caches, and user data too.
3. Back up data you want to keep, then remove only the verified leftover paths you found above. **DANGER**: deleting `~/Library/Application Support/<Vendor>`, `~/Library/Containers/<BundleID>`, or `/Library/Application Support/<Vendor>` permanently removes app data; verify the exact path first.
4. Remove leftover launch agent/daemon plists only if they belong to the removed app; then `launchctl list | grep -i <vendor>` should be empty.

### Alternatives and trade-offs

- **Use Finder/System Settings storage tools**: System Settings → General → Storage shows categories and lets apps manage documents/caches; safer for non-technical cleanup, less precise than `du`.
- **Clean specific app caches instead of all of `~/Library/Caches`**: quit the app, remove only `~/Library/Caches/<BundleID>`, and relaunch. Trade-off: manual per-app work; safer than wiping all caches while apps run.
- **`sudo du -xh -d 1 /`**: finds large system-wide directories but is slow, noisy with permission errors, and needs Full Disk Access for some paths. Use only when `~/Library` and containers do not explain the usage.
- **Uninstall via vendor uninstaller vs manual deletion**: vendor uninstallers remove helpers, receipts, and kernel/system extensions correctly. Manual deletion is needed when no uninstaller exists; always remove launchd jobs first and keep backups.
- **Docker/OrbStack VM disk cleanup**: run `docker system df` and prune inside the active context; for OrbStack/Docker Desktop, use their settings to reduce disk image size or reset VM data only after backing up volumes. Trade-off: resetting VM data deletes all containers/volumes; never delete `~/.orbstack` or Docker VM files directly.
- **Time Machine local snapshot removal**: `tmutil thinlocalsnapshots` frees purgeable space without touching external backups; `sudo tmutil deletelocalsnapshots <date>` targets one snapshot but is **DANGER** for recovery points—only use when you need immediate space and have a current external backup.

## Verify the fix

```sh
df -h /System/Volumes/Data
diskutil apfs listSnapshots / 2>/dev/null | head -20
du -sh ~/Library/Caches ~/Library/Developer/Xcode/DerivedData 2>/dev/null
launchctl list | grep -i '<vendor>' || echo "no leftover launchd jobs"
docker system df 2>/dev/null || true
top -l 1 -o cpu -n 5
sysctl vm.swapusage
```

Expected: `Avail` reflects the space you reclaimed; unwanted snapshots are gone; cache sizes dropped; no leftover launchd jobs for the removed app; Docker disk usage dropped; CPU and swap return to normal after closing the heavy consumer or VM. If `df` still shows no free space, revisit `lsof +L1` and snapshot output before deleting more.

## Rollback and aftercare

- Before removing app data, copy it to a backup disk (`ditto <source> <backup-destination>`) or archive it. Restore with `ditto` to preserve metadata.
- `DerivedData` and Docker build cache regenerate automatically; the cost is slower first builds. `brew cleanup` removes old versions; reinstall a specific version with `brew install <formula>@<version>` if still available.
- Thinned local snapshots cannot be restored; external Time Machine backups remain. Confirm backups with `tmutil destinationinfo` and by browsing the backup disk.
- Reinstall a removed `.pkg` app from its original installer; `pkgutil --forget` does not remove files and cannot be undone except by reinstalling the package.
- Re-enable any login item or launch agent you disabled; `launchctl bootstrap` the original plist if you kept a backup.
- Schedule periodic checks: `df -h /System/Volumes/Data`, `brew cleanup -n`, `docker system df`, and a review of Login Items.

## Common mistakes

- Deleting `/private/var/vm` swap files, `.Spotlight-V100`, or `/System/Volumes/Data` contents to "free space"; this can crash the Mac or corrupt Spotlight.
- Trusting Finder's purgeable number as immediately available space; snapshots and clones release space only after thinning or file changes.
- Running `rm -rf ~/Library/Caches/*` while apps are open, or deleting `~/Library/Containers` thinking it is cache.
- Using `docker system prune -a --volumes` or deleting OrbStack/Docker VM disk images manually.
- Removing an app bundle but leaving its LaunchAgent/LaunchDaemon running; launchd keeps restarting a missing helper.
- Deleting `~/Library/CloudStorage` files to free space and losing unsynced local changes.
- Running `diskutil eraseDisk` or deleting APFS snapshots while troubleshooting; both are destructive and unrelated to normal cleanup.
- Using `sudo rm -rf` on broad paths when a targeted `du` check and vendor uninstaller would suffice.

## Official documentation

- [Apple: Disk Utility User Guide](https://support.apple.com/guide/disk-utility/welcome/mac) — First Aid, APFS volumes, snapshots, and safe disk management in Disk Utility.
- [Apple man page: diskutil(8)](https://developer.apple.com/library/archive/documentation/Darwin/Reference/ManPages/man8/diskutil.8.html) — `diskutil info`, `apfs list`, snapshot, verify, and repair commands.
- [Apple man page: tmutil(8)](https://developer.apple.com/library/archive/documentation/Darwin/Reference/ManPages/man8/tmutil.8.html) — Time Machine backups, local snapshots, thinning, and destination checks.

## Related pages

- [Homebrew and Apple Silicon vs Rosetta](./homebrew-and-architecture.md)
- [Ports, Processes, launchd, and Docker/OrbStack](./ports-processes-launchd.md)
- [Permissions, Privacy (TCC), Gatekeeper, and Quarantine](./permissions-privacy-gatekeeper.md)
- [macOS Manual Index](./INDEX.md)
