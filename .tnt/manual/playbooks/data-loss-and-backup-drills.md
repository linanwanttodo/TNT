---
title: Data-Loss Prevention and Backup/Restore Drills
domain: playbooks
tags: [backup, restore, data-loss, snapshot, postgres, sqlite, rsync, restic, rpo, rto, drill]
symptoms:
  - "accidentally deleted files or dropped a table"
  - "need to back up a database or server"
  - "backup job says success but restore was never tested"
  - "disk failure, corrupted filesystem, or failing drive"
  - "recover deleted files or a deleted git branch"
  - "need a restore drill and RPO/RTO numbers"
  - "备份 / 恢复 / 误删 / 数据丢失 / 删库 / 快照"
risk: high
---

# Data-Loss Prevention and Backup/Restore Drills

## When to use

Use this page before risky operations (migrations, bulk edits, disk changes, `rsync --delete`), when designing backups, and after accidental deletion or corruption. The goal is simple: prevent avoidable loss, keep at least one copy you can actually restore from, and prove it with a drill. Define two numbers for every dataset: **RPO** (how much recent data you can afford to lose) and **RTO** (how long a restore may take). A backup that has never been restored is only a hope.

## 30-second triage

1. **Stop writing immediately.** Do not run more commands that write to the affected filesystem or database; each write can overwrite recoverable data. If a service is writing, stop or pause it.
2. **Identify what is lost and where the copies are:**

```sh
lsblk -f; findmnt; df -hT
git status --short
ls -la ~/.local/share/Trash/files 2>/dev/null | head
```

Check in this order: filesystem/volume snapshot (btrfs, ZFS, LVM, VM, cloud), backup repository (`restic snapshots`, backup directory), database backups/dumps, version control (`git reflog`, `git fsck --lost-found`), cloud versioning/trash, and open file handles (`lsof +L1`).

3. **Choose the recovery path:** deleted files → snapshot or backup first, undelete tools last; dropped table → point-in-time recovery or dump; corrupted DB → restore to scratch and compare; failing disk → image with `ddrescue` before any repair.
4. **Restore to a scratch location first.** Never restore directly over production until the restored copy is verified.

## Stop the bleeding

- **Files deleted on a live filesystem:** stop the process that uses that filesystem (or `kill -STOP <PID>`), unmount it read-only if possible (`mount -o remount,ro /mnt/data`), or take a snapshot now if LVM/btrfs/ZFS/VM snapshots exist. Do not install recovery software on the same disk; write recovered files to a different disk.
- **Database damage:** stop application writes (read-only mode, stop the app, or block the port with a firewall). Do not restart the database repeatedly; each crash recovery attempt can write more. Copy the data directory, WAL/transaction logs, and config aside before touching anything.
- **Failing disk:** image the whole device to a healthy disk before attempting any repair. `ddrescue` reads the failing source and writes only to the destination:

```sh
sudo ddrescue -d -r3 /dev/sdX /mnt/healthy/disk.img /mnt/healthy/disk.map
```

- **Git mistakes:** recover commits and branches from the reflog before they expire; do not run `git gc --prune=now` or delete `.git`:

```sh
git reflog --date=iso | head -20
git branch rescue "HEAD@{1}"      # or any commit shown by reflog
git fsck --lost-found
```

- **DANGER:** do not run `fsck`, `mkfs`, `fdisk`, or `dd` on the affected device, and do not mount it read-write. Do not `rm -rf` the broken database directory or overwrite the only copy of a backup. Do not restore a backup over the live database before verifying the backup on a scratch instance.
- **DANGER:** for a failing disk, do not run `smartctl -t short` or other self-tests before imaging if the drive is unstable; a self-test can finish off a dying drive. Read SMART health (`smartctl -H`) and image first.

## Root cause and investigation

### Inventory what must be backed up

List every dataset and its owner: application databases, object storage buckets, uploads and user files, configuration (`/etc`, app config, secrets encrypted separately), CI/CD and IaC state, DNS zones, git repositories, cron/systemd timers, and cloud IAM configuration. For each one record: where the primary lives, where the backup lives, how often it runs, retention, encryption, and who can restore it.

### Verify existing backups are real

```sh
ls -lh /mnt/backup/ | tail -20
sha256sum -c /mnt/backup/manifest.sha256
restic -r "$RESTIC_REPOSITORY" snapshots
restic -r "$RESTIC_REPOSITORY" check
pg_restore --list /mnt/backup/appdb.dump | head -20
tar -tzf /mnt/backup/config-$(date -u +%F).tar.gz | head
```

If `ls` shows zero-byte files, the newest snapshot is missing, or `restic check` reports missing packs, you have no backup. Check the job history too: `systemctl list-timers --all`, `journalctl -u backup.service --since "7 days ago"`, `crontab -l`.

### Common reasons backups fail when needed

| Failure | Why it happens | Check |
| --- | --- | --- |
| Empty or partial backup | Wrong path, permissions, disk full, job aborted | File size, `tar -tzf`, restore drill |
| Corrupt database dump | Raw `cp` of a live database instead of a consistent dump | Use `pg_dump`, `mysqldump --single-transaction`, SQLite `.backup` |
| Backup on the same disk/host | Disk or ransomware takes both copies | Off-host/offsite copy, immutable storage |
| Restore fails | Missing encryption key/password, wrong version, missing permissions | Restore drill on a clean host |
| Retention deleted the good copy | Short retention, prune ran before new backup verified | Verify new backup first, then prune |
| Silent job failure | Cron mail unread, no alert on failure | Alert on backup age and job exit code |
| Snapshots treated as backups | Same disk, same controller, same host | Offsite copy independent of snapshots |

Snapshots (btrfs/ZFS/LVM/VM/cloud) are fast rollback points, not backups: they live on the same storage, vanish with the host, and replicate mistakes if mounted read-write. RAID and replication are availability, not backup: a `DROP TABLE` or ransomware encrypts every replica.

## Solutions

### Safe default

1. **Follow 3-2-1:** at least 3 copies, on 2 different media or providers, with 1 offsite and ideally immutable/offline. Encrypt offsite backups and store the key somewhere the backup does not contain it.
2. **Take a pre-flight copy before risky work:**

```sh
# File tree copy (keeps ownership, ACLs, xattrs, hardlinks; trailing slash matters)
sudo rsync -aHAX --numeric-ids /srv/app/ /mnt/backup/app-$(date -u +%F)/

# SQLite: consistent online copy of a live database
sqlite3 -bail -readonly /var/lib/app/app.db ".backup '/mnt/backup/app-$(date -u +%F).db'"
# or a compacted snapshot (destination must not exist)
sqlite3 -bail -readonly /var/lib/app/app.db "VACUUM INTO '/mnt/backup/app-$(date -u +%F)-compact.db'"

# PostgreSQL: custom-format dump plus roles/globals
pg_dump -Fc -d appdb -f /mnt/backup/appdb-$(date -u +%F).dump
pg_dumpall --globals-only -f /mnt/backup/globals-$(date -u +%F).sql

# MySQL/MariaDB: consistent InnoDB dump
mysqldump --single-transaction --routines --triggers --events appdb > /mnt/backup/appdb-$(date -u +%F).sql
```

3. **Push an offsite copy** with a repository tool such as restic (credentials from env or a password file, never on the command line):

```sh
export RESTIC_REPOSITORY="s3:https://storage.example.com/bucket"
export RESTIC_PASSWORD_FILE=/etc/restic/password
restic backup /srv/app /etc/app
restic snapshots --latest 1
restic check --read-data-subset=5%
```

4. **Restore into a scratch location and verify.** This is the drill, not an optional extra:

```sh
mkdir -p /tmp/restore-drill
restic restore latest --target /tmp/restore-drill --verify
sha256sum -c /tmp/restore-drill/srv/app/manifest.sha256
```

```sh
createdb appdb_restore_test
pg_restore -d appdb_restore_test --no-owner --exit-on-error /mnt/backup/appdb.dump
psql -d appdb_restore_test -c "SELECT count(*) FROM users;"
# Parallel restore is faster for large dumps, but cannot be combined with --single-transaction:
# pg_restore -j 4 -d appdb_restore_test --no-owner /mnt/backup/appdb.dump
```

For a clean overwrite into an existing scratch database, add `--clean --if-exists`; for an all-or-nothing restore, add `--single-transaction` (no `-j` with it). SQLite verification:

```sh
sqlite3 -readonly /tmp/restore-drill/app.db "PRAGMA integrity_check; SELECT count(*) FROM users;"
```

5. **Record the drill:** date, dataset, snapshot ID, restore duration (actual RTO), newest restored row/commit (actual RPO), who verified, and what failed. Fix every failure before the next drill. Run drills quarterly for critical data and after any backup configuration change.
6. **Automate and monitor:** schedule backups with systemd timers or cron, exit non-zero on failure, alert when the newest backup is older than your RPO, and keep at least one immutable/offline copy. Protect backup directories from accidental deletion with separate credentials and, where supported, `chattr +i` on completed archives.

### Alternatives and trade-offs

- **Filesystem/VM/cloud snapshots:** seconds to create, instant rollback, cheap locally; not independent (same disk/account) and not a substitute for offsite backup. Best as a pre-flight safety net before upgrades or migrations.
- **`rsync` mirror:** simple and fast for files; not versioned, and `--delete` can wipe the destination if source or destination path is wrong. Always run with `--dry-run` first and verify the trailing slash semantics: `rsync -a /src/ /dst/` copies contents, `rsync -a /src /dst/` creates `/dst/src`.
- **`tar` archives:** portable and easy to encrypt with `gpg` or `age`; slow for large trees and awkward for incremental restores. Verify with `tar -tzf` after writing.
- **restic/borg (deduplicating, encrypted, versioned):** best default for offsite and retention policies; requires protecting the repository password and running `check`/`prune` correctly. Losing the password loses the data.
- **Logical DB dumps (`pg_dump`, `mysqldump`):** portable across versions and hosts, easy to inspect; slow for terabyte databases and not point-in-time. Use `--format=custom` / directory format for parallel restore.
- **Physical backup + WAL archiving (`pg_basebackup` + WAL, PITR):** fast recovery and point-in-time restore for large PostgreSQL; stricter version/architecture requirements and more operational setup.
- **Managed cloud backups/versioning:** low effort, often immutable/offsite; watch retention, cost, cross-region copies, and restore permissions. Test restore through the same IAM path a real incident would use.
- **RAID/replication:** keeps service up when a disk fails, but replicates deletes, corruption, and ransomware. Never count it as a backup.

**macOS / Windows notes:** macOS uses Time Machine (`tmutil listbackups`, `tmutil localsnapshot`) and APFS snapshots (`diskutil apfs listSnapshots /`); immutable flags use `chflags uchg` instead of `chattr +i`. Windows uses File History, Volume Shadow Copy (`vssadmin list shadows`, Previous Versions) and `wbadmin` (`wbadmin get status`). `pg_dump`, `pg_restore`, `mysqldump`, and `sqlite3 .backup`/`VACUUM INTO` work the same on both; restore to a scratch database and verify row counts exactly as on Linux.

## Verify the fix

- The restore drill completes on a clean host or scratch directory without manual hacks.
- Checksums, file ownership/permissions, and row counts match expectations; the application starts against the restored data and a smoke test passes.
- RPO and RTO are measured and meet the target; if not, change backup frequency, restore parallelism, or retention.
- The next scheduled backup succeeds and the alert fires when a backup is intentionally skipped in a test.
- The previous good backup still exists; retention did not delete it before the new one was verified.

## Rollback and aftercare

- Restoring over production is destructive: snapshot the current broken state first, restore to scratch, then cut over during a controlled window with the team ready. Record the data-loss window (between last backup and failure) and tell affected users if required.
- Undo accidental changes with the smallest tool: `git revert <bad-commit>` for tracked config, snapshot rollback for filesystems, `pg_restore --clean --if-exists` only into a verified scratch database first.
- Fix the root cause: add `set -euo pipefail` and `: "${DIR:?}"` guards to scripts, use `trash-cli` or a staging directory instead of direct `rm -rf`, restrict delete permissions, and separate backup credentials from production credentials.
- Keep backup encryption keys and repository passwords in a separate secure store with break-glass access; test that a second administrator can retrieve them.
- Re-run the drill after any change to backup tooling, retention, or encryption.

## Common mistakes

- **Never testing a restore.** The most common reason backups fail when needed.
- **Backing up to the same disk or host.** Disk failure, theft, or ransomware removes both copies.
- **Copying a live database file with `cp`.** SQLite and PostgreSQL data files can be inconsistent while being written; use `.backup`, `VACUUM INTO`, `pg_dump`, or a snapshot.
- **`rsync --delete` with the wrong path.** A missing trailing slash or wrong destination wipes the wrong tree; test with `--dry-run`.
- **Forgetting permissions, ownership, ACLs, and SELinux contexts.** A restore that loses `600` on a key or `xattr` on a binary can fail silently.
- **Storing the backup password only on the backed-up host.** When the host dies, the backup is unreadable.
- **Assuming snapshots, RAID, or replication are backups.** They replicate mistakes.
- **Deleting old backups before verifying the new one.** Keep at least two generations until a restore drill passes.
- **`rm -rf "$DIR"/` with an empty variable.** Use `set -u`, `${DIR:?}`, and a case guard before destructive commands.

## Official documentation

- [Google SRE Book](https://sre.google/sre-book/table-of-contents/) — incident response, postmortems, monitoring and capacity practice.
- [OWASP Top Ten](https://owasp.org/www-project-top-ten/) — security incident and vulnerability context.
- [RFC 2119](https://www.rfc-editor.org/rfc/rfc2119) — normative requirement keywords for runbooks and specs.
- [Official documentation hub](../official-docs/INDEX.md) — curated official links for every domain.

## Related pages

- [Emergency Stop-Loss Checklist](./emergency-stop-loss.md)
- [Incident First 15 Minutes, Escalation, and Asking for Help](./incident-and-escalation.md)
- [Security Incident Response](./security-incident-response.md)
- [data manual](../data/INDEX.md) · [linux manual](../linux/INDEX.md) · [git manual](../git/INDEX.md)
