---
title: Disk Space, Inodes, Mounts, and fstab
domain: linux
tags: [disk, df, du, inodes, mount, fstab, findmnt, lsblk, enospc, erofs, lsof, deleted-files, read-only, inotify]
symptoms:
  - "No space left on device"
  - "ENOSPC: no space left on device, write"
  - "df says 100% but du shows much less"
  - "No space left on device while df shows free space (inode exhaustion)"
  - "Read-only file system"
  - "EROFS: read-only file system, open '/path'"
  - "EXT4-fs error ... Remounting filesystem read-only"
  - "cannot create temp file for here-document: No space left on device"
  - "ENOSPC: System limit for number of file watchers reached"
  - "mount: wrong fs type, bad option, bad superblock"
  - "target is busy (umount)"
risk: high
---

# Disk Space, Inodes, Mounts, and fstab

## When to use

Use this page when writes fail with "No space left on device" or "Read-only file system", when `df` and `du` disagree, when the disk is full but bytes look fine (inodes), or when you are adding, repairing, or troubleshooting a mount and `/etc/fstab`. fstab and filesystem-repair mistakes can prevent a host from booting or destroy data, so treat those steps with the DANGER warnings below.

## 30-second triage

1. Check bytes and inodes on the filesystem that holds the failing path:
   ```sh
   df -hT /path/to/failing/dir
   df -i /path/to/failing/dir
   findmnt -T /path/to/failing/dir
   ```
   Expected: `Use%` below about 85% and `IUse%` well below 100%; `findmnt` shows mount point, source, type, and options. `Use%` 100% means space; `IUse%` 100% means inodes; options starting with `ro` mean read-only.

2. Find deleted files still held open (a classic cause of `df` full / `du` small) with `sudo lsof +L1`. Expected: empty, or lines whose `NAME` ends in `(deleted)` and whose `SIZE` is large. Restart the holding service or truncate the descriptor (see investigation).

3. Check kernel storage errors before touching anything:
   ```sh
   sudo journalctl -k -b --no-pager | grep -iE 'EXT4-fs error|XFS.*error|remounting filesystem read-only|I/O error' | tail -20
   ```
   Expected: no output. Any `EXT4-fs error` or `Remounting filesystem read-only` means the kernel forced the filesystem read-only to limit corruption; do not remount it read-write until the cause is checked.

4. Decision: free space safely, clean inodes, fix inotify limits, or repair the filesystem/mount offline. Back up `/etc/fstab` before any mount change.

## Stop the bleeding

- Full root filesystem: free emergency space in this safe order, checking `df -h /` after each step:
  ```sh
  sudo journalctl --disk-usage
  sudo journalctl --rotate && sudo journalctl --vacuum-size=200M   # drops old archived logs
  sudo apt clean                                                    # Debian/Ubuntu .deb cache
  ```
  Then find big consumers with `sudo du -xh --max-depth=1 / 2>/dev/null | sort -h | tail -15`. **DANGER** Do not delete files under `/var/lib/docker`, `/var/lib/mysql`, `/var/lib/postgresql`, or `/var/lib/apt/lists` directly; stop the service or use its own cleanup command.
- A runaway log: save the tail as evidence, then truncate in place (keeps the inode and the writer's handle valid): `sudo tail -n 2000 /var/log/huge.log > /tmp/huge.tail && sudo truncate -s 0 /var/log/huge.log`. Then fix rotation or the log level so it does not refill.
- Deleted-but-open file: restart the service that holds it. If you cannot restart, `sudo truncate -s 0 /proc/<pid>/fd/<fd>` frees the blocks immediately, but the writer keeps its old offset; never do this to a database descriptor.
- Read-only root caused by a filesystem error: stop write attempts, copy important data off first, and do not run `fsck` on a mounted read-write filesystem (**DANGER** that can corrupt it). Schedule an offline check from rescue media.
- Before any mount or fstab edit, back up: `sudo cp -a /etc/fstab /etc/fstab.bak.$(date +%F)`. Never use `umount -l` (lazy) while writers are active; it hides the busy error and can lose data. **DANGER**

## Root cause and investigation

### Why `df` and `du` disagree

- **Deleted files held open.** The blocks stay allocated until the last descriptor closes. `sudo lsof +L1` shows them; restart the holder. `du` cannot see them because the name is gone.
- **Reserved blocks on ext4.** By default 5% of an ext4 filesystem is reserved for root. `df` counts reserved blocks in `Use%`, so non-root users can see `Avail 0` while root can still write. Check `sudo tune2fs -l /dev/nvme0n1p2 | grep -iE 'Block count|Reserved block count'`.
- **A mount shadowing files.** Mounting over a non-empty directory hides the files underneath; `du -x` on the parent will not count the mounted filesystem, while the old files still consume space on the parent. Check `findmnt` and `ls -la` before and after unmounting.
- **Snapshots, sparse files, and overhead.** btrfs/ZFS snapshots hold deleted data; `ls -ls` shows sparse files (allocated size vs logical size); filesystem metadata and journals consume space not visible in `du`. `du -x` stays on one filesystem while `df -hT` shows each mount; confirm with `findmnt -T /path`.

### Deleted-but-open files

```text
$ sudo lsof +L1
COMMAND   PID USER  FD  TYPE DEVICE   SIZE/OFF NLINK NODE NAME
java    12345 app   42w  REG  259,2 2147483648     0 1234 /var/log/app.log (deleted)
```

The `(deleted)` marker and `NLINK 0` confirm it. Restart the service (`sudo systemctl restart app`) so it closes the old descriptor and reopens a fresh log. If restarting is not possible, `sudo truncate -s 0 /proc/12345/fd/42` frees the blocks; note the process keeps writing at its previous offset, which can create a sparse file until it is restarted.

### Inode exhaustion (`df -i`)

Every file needs an inode; ext4 allocates a fixed inode count at `mkfs` time, while XFS allocates dynamically. Millions of small files (sessions, mail queues, caches, `node_modules`, container layers, temp files) can exhaust inodes while bytes remain free.

```sh
df -i
sudo du --inodes -x --max-depth=2 /var 2>/dev/null | sort -n | tail -15
```

Expected: `IUse%` near 100% and one directory with a huge inode count. Count files with `sudo find /path -xdev -type f -printf '.' | wc -c`. Delete only after reviewing the same `find` without `-delete`:

```sh
sudo find /var/spool/mail -xdev -type f -mtime +30 -print | head -50   # review first
sudo find /var/spool/mail -xdev -type f -mtime +30 -delete            # DANGER: irreversible
```

**DANGER** `-delete` is irreversible and has no trash. Run the same `find` without `-delete` first, confirm the scope, and check for services that expect those files. If inode count is structurally too low, recreating the filesystem with a higher `-N` (ext4 `mkfs.ext4 -N`) is a destructive offline operation requiring backup.

### Log, cache, and container growth

- journald: `sudo journalctl --disk-usage`; cap it permanently in `/etc/systemd/journald.conf.d/99-retention.conf`:
  ```ini
  [Journal]
  SystemMaxUse=1G
  SystemKeepFree=2G
  MaxRetentionSec=30day
  ```
  Then `sudo systemctl restart systemd-journald`. Defaults allow the journal up to 10% of the filesystem (capped at 4 GiB) and keep 15% free.
- `/var/log`: `sudo du -xh /var/log | sort -h | tail -15`; inspect `/etc/logrotate.d/`; dry-run with `sudo logrotate -d /etc/logrotate.d/myapp`; force rotation with `sudo logrotate -f /etc/logrotate.d/myapp`.
- Package caches: `sudo apt clean`; `sudo dnf clean all`; `sudo pacman -Sc` (Arch: removes cached packages needed for downgrades).
- snap: `snap list --all` shows disabled revisions; `sudo snap remove <name> --revision=<rev>` removes old ones; `sudo snap set system refresh.retain=2`.
- Docker: `docker system df`; prune targeted first (`docker image prune`, `docker builder prune`). `docker system prune` **DANGER** removes stopped containers, unused networks, dangling images, and build cache; add `--volumes` only when no volume holds data. For a full `/var/lib/docker`, move the data root via `"data-root": "/mnt/docker"` in `/etc/docker/daemon.json` rather than symlinking a live directory.
- `/tmp`, `/run`, `/dev/shm`: tmpfs filesystems consume RAM/swap. `df -h /tmp /run /dev/shm`; "cannot create temp file for here-document: No space left on device" usually means `/tmp` is full. Clear stale files or set `TMPDIR` to a disk-backed directory.

### "No space left" from inotify (not disk)

Development tools (file watchers, IDEs, webpack/vite, test runners) fail with:

```text
ENOSPC: System limit for number of file watchers reached, watch '/home/dev/app/src'
```

Check and raise the per-user limits permanently:

```sh
sysctl fs.inotify.max_user_watches fs.inotify.max_user_instances
printf '%s\n' 'fs.inotify.max_user_watches=524288' 'fs.inotify.max_user_instances=1024' | sudo tee /etc/sysctl.d/60-inotify.conf
sudo sysctl --system
```

Expected: `sysctl` prints the new values; restart the watcher process. Raising `max_user_instances` fixes `EMFILE` errors from inotify; raising `max_user_watches` fixes `ENOSPC` from watchers. These are per-user limits, so a single user running many watchers can hit them even when `df` is empty.

### Read-only filesystem (`EROFS`)

```sh
findmnt -no TARGET,SOURCE,FSTYPE,OPTIONS -T /path
```

If `OPTIONS` contains `ro`, identify which cause applies:

1. **Kernel remount after a filesystem error.** Look for `EXT4-fs error` and `Remounting filesystem read-only` in `sudo dmesg -T` or `sudo journalctl -k -b`. Check the disk (`sudo smartctl -a /dev/nvme0n1`; look for `Reallocated_Sector_Ct`, `Media and Data Integrity Errors`, SMART overall-health) and the filesystem state (`sudo tune2fs -l /dev/nvme0n1p2 | grep -i 'Filesystem state'`). Back up data; run `sudo fsck -f /dev/nvme0n1p2` only from rescue/live media with the filesystem unmounted. **DANGER** Running `fsck` on a mounted filesystem can corrupt it.
2. **Mount option `ro`.** Check `/etc/fstab` and the mount command. If the filesystem is healthy, remount read-write: `sudo mount -o remount,rw /path`. If errors are still being logged, do not remount rw.
3. **Unclean shutdown or failed boot check.** The filesystem may be marked dirty and mounted read-only until checked; boot rescue media and fsck offline.
4. **Inherently read-only media or bind mounts.** squashfs (snap packages), ISO9660, or an NFS export mounted `ro` always fail writes with `EROFS`; copy to a writable filesystem. A bind mount with `-o ro` or a container rootfs is read-only by design; fix the mount or volume.

### Mounts, fstab, and mount errors

- Inspect before editing: `lsblk -f` (tree with FSTYPE, UUID, MOUNTPOINT), `blkid`, `findmnt --verify`. `findmnt --verify` prints `[W]` warnings and `[E]` errors; fix every `[E]` before rebooting.
- fstab fields: `<device> <mountpoint> <type> <options> <dump> <pass>`. Use `UUID=` from `blkid` instead of kernel device names like `/dev/sdb1`, which can change. For non-critical disks add `nofail` and a timeout so a missing disk does not drop the boot into emergency mode:
  ```text
  UUID=1234abcd-56ef-7890-abcd-1234567890ef /mnt/data ext4 defaults,nofail,x-systemd.device-timeout=10s 0 2
  ```
- Apply safely: `sudo systemctl daemon-reload` (systemd generates mount units from fstab), then `sudo mount -a` to mount everything missing, then `findmnt /mnt/data`. A mount unit for `/mnt/data` is named `mnt-data.mount` (`systemctl status mnt-data.mount`).
- `mount: wrong fs type, bad option, bad superblock on /dev/sdb1`: the kernel lacks the filesystem driver (install `nfs-common` for NFS, `exfatprogs` for exFAT, `ntfs-3g` for NTFS via FUSE), the device is not the one you think (`blkid`, `lsblk -f`), the filesystem is damaged, or the mount point does not exist (`sudo mkdir -p /mnt/data`). Reproduce with `sudo mount -t ext4 /dev/sdb1 /mnt/test` and read `sudo dmesg | tail -20`.
- `umount: /mnt/data: target is busy`: find the users with `sudo lsof +f -- /mnt/data` or `sudo fuser -vm /mnt/data`, stop those services, then `sudo umount /mnt/data`. For nested mounts use `sudo umount -R /mnt/data`. Avoid `umount -l` while writers exist.
- Bad fstab at boot: the host drops to emergency mode. Remount root read-write (`mount -o remount,rw /`), restore `/etc/fstab` from the backup or add `nofail`, then `systemctl default` or reboot. Keep a console or out-of-band access when editing fstab remotely.

## Solutions

### Safe default

1. **Free space cleanly**, rechecking `df -h` after each step: `sudo journalctl --rotate && sudo journalctl --vacuum-size=200M`, `sudo apt clean`, then `sudo du -xh --max-depth=1 / 2>/dev/null | sort -h | tail -15` and `sudo du -xh /var/log 2>/dev/null | sort -h | tail -10`. Fix the biggest legitimate consumer (enable logrotate, cap journald, clean caches, restart the service holding a deleted file); do not remove files you cannot identify.

2. **Clean inode hogs** after locating them:
   ```sh
   sudo du --inodes -x --max-depth=2 /var 2>/dev/null | sort -n | tail -15
   sudo find /var/lib/php/sessions -xdev -type f -mtime +7 -print | head -50   # review
   sudo find /var/lib/php/sessions -xdev -type f -mtime +7 -delete            # DANGER: irreversible
   ```

3. **Remount read-write** only when the kernel log is clean:
   ```sh
   findmnt -no OPTIONS -T /
   sudo mount -o remount,rw /
   ```
   If `EXT4-fs error` or I/O errors appear in `dmesg`, stop: back up and schedule an offline `fsck` from rescue media.

4. **Add or fix an fstab entry** with UUID and `nofail`:
   ```sh
   sudo cp -a /etc/fstab /etc/fstab.bak.$(date +%F)
   blkid /dev/sdb1                                  # copy the UUID
   # edit /etc/fstab with visudo-style care (sudoedit /etc/fstab)
   sudo findmnt --verify
   sudo systemctl daemon-reload
   sudo mount -a
   findmnt /mnt/data
   ```
   Expected: `findmnt --verify` has no `[E]` lines; `findmnt /mnt/data` shows the new mount; `lsblk -f` shows the mountpoint.

5. **Fix inotify limits** with the sysctl drop-in shown above; verify with `sysctl fs.inotify.max_user_watches` and restart the failing tool.

### Alternatives and trade-offs

- **Grow a filesystem.** For LVM: `sudo lvextend -r -L +10G /dev/vg0/root` (the `-r` resizes the filesystem online). For partitions: `sudo growpart /dev/nvme0n1 2`, then `sudo resize2fs /dev/nvme0n1p2` (ext4, online) or `sudo xfs_growfs /` (XFS, mounted). **DANGER** Partition edits can destroy data if the wrong device is chosen; back up and confirm with `lsblk` first. Shrinking a mounted ext4 filesystem is not supported.
- **Move a heavy directory to another disk.** Stop the service, copy with `sudo rsync -aHAX /var/lib/app/ /mnt/data/app/`, add a bind mount in fstab (`/mnt/data/app /var/lib/app none bind 0 0`), or configure the application's own data-directory option (preferred; for Docker use `data-root` in `/etc/docker/daemon.json`). Symlinking a live directory works for some apps but breaks others and confuses backups.
- **Reduce ext4 reserved blocks.** `sudo tune2fs -m 1 /dev/nvme0n1p2` frees about 4% for non-root use on a large data disk. Trade-off: root loses its emergency reserve and fragmentation can increase; keep 5% on `/`.
- **Permanent log caps and separate partitions.** journald drop-in (`SystemMaxUse=`, `SystemKeepFree=`) plus logrotate `maxsize`/`rotate`/`compress` in `/etc/logrotate.d/` prevents recurrence but drops old logs (check retention first). Separate `/var/log` or `/var/lib/docker` partitions keep a log or image flood from filling `/`, at the cost of planning and disk space.
- **XFS vs ext4.** XFS allocates inodes dynamically (rarely exhausts them), grows online with `xfs_growfs`, and repairs offline with `xfs_repair` (unmounted only). ext4 supports online growth with `resize2fs` and has fixed inode count.
- **macOS/Windows differences.** macOS APFS shares free space across volumes; `diskutil list`/`df -h` show containers. Windows uses `Get-PSDrive`, `dir /a`, and `chkdsk`; deleted-open files are found with Resource Monitor or `handle.exe`.

## Verify the fix

```sh
df -hT /path && df -i /path
findmnt -no TARGET,FSTYPE,OPTIONS -T /path
sudo -u <user> touch /path/.space-probe && rm /path/.space-probe && echo "write ok"
sudo lsof +L1
sudo journalctl -k -b --no-pager | grep -iE 'EXT4-fs error|remounting filesystem read-only|I/O error' | tail
sudo findmnt --verify
```

Passing means `Use%` and `IUse%` are comfortably below 100%, `findmnt` options contain `rw`, the write probe succeeds as the real user, `lsof +L1` shows no large deleted files, the kernel log has no new filesystem errors, and `findmnt --verify` prints no `[E]` lines. For a new fstab mount, `findmnt /mnt/data` and `systemctl status mnt-data.mount` show it active; for inotify, `sysctl fs.inotify.max_user_watches` shows the new value and the watcher starts without `ENOSPC`.

## Rollback and aftercare

- Restore fstab from the timestamped backup:
  ```sh
  sudo cp -a /etc/fstab.bak.$(date +%F) /etc/fstab
  sudo systemctl daemon-reload
  sudo findmnt --verify
  ```
  If a bad entry prevents boot, use the emergency shell: `mount -o remount,rw /`, restore the backup, then reboot.
- Journal vacuum and `find -delete` are irreversible; deleted logs and files are gone unless backed up. Confirm retention and backup requirements before running them.
- Undo an inotify sysctl drop-in by removing `/etc/sysctl.d/60-inotify.conf` and running `sudo sysctl --system`.
- Filesystem resize is effectively one-way: do not shrink a mounted ext4 filesystem. Keep a backup or snapshot before partition/LVM changes.
- Aftercare: cap journald and configure logrotate for every custom log; monitor both `df -h` and `df -i` (alert at 80%); avoid writing unbounded files under `/var`; keep `nofail` on non-essential mounts and a console/out-of-band path for remote fstab edits.

## Common mistakes

- Deleting files under `/var/lib/docker`, `/var/lib/mysql`, or `/var/lib/postgresql` directly instead of using service-aware cleanup.
- Running `rm -rf /var/log/*` and breaking services, logrotate, or audit requirements.
- Checking only `df -h` and missing inode exhaustion (`df -i`) or inotify limits.
- Forcing `mount -o remount,rw` on a filesystem that the kernel remounted read-only after errors.
- Running `fsck` on a mounted read-write filesystem.
- Editing `/etc/fstab` without a backup, without `findmnt --verify`, or without `nofail` for an external disk.
- Using `umount -l` while processes still write to the mount.
- Assuming `du` should equal `df`: deleted-open files, reserved blocks, and shadowed mounts explain the gap.
- Truncating a database file or descriptor instead of restarting the service cleanly, or forgetting that `/tmp`, `/run`, and `/dev/shm` are tmpfs backed by RAM and swap (filling `/tmp` can trigger OOM kills).

## Official documentation

- [Linux man-pages](https://www.kernel.org/doc/man-pages/) — official manual pages for system calls, files and tools.
- [Linux kernel documentation](https://docs.kernel.org/) — kernel, cgroup, memory and filesystem reference.
- [systemd documentation](https://systemd.io/) — official systemd units, journal and service documentation.

## Related pages

- [Memory, CPU, Load Average, Swap, and OOM Kills](./memory-cpu-load-swap.md)
- [systemd Services, journald, and Log Locations](./systemd-services-journal.md)
- [Processes, Signals, Jobs, and Open Ports](./processes-signals-ports.md)
- [Files, Permissions, ACLs, and Ownership](./files-permissions-acl.md)
