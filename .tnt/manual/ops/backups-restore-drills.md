---
title: Backup Operations and Restore Drills
domain: ops
tags: [backup, restore, restic, rclone, pg_dump, sqlite, systemd-timer, rpo, rto, encryption, prune, offsite, drill]
symptoms:
  - "backup job failed silently / no recent snapshot"
  - "how do I back up a Linux server and PostgreSQL database"
  - "restic lock or prune questions"
  - "restore drill / how to test backups"
  - "backup disk full / backup credentials expired"
  - "database backup consistent copy (pg_dump, sqlite .backup)"
  - "3-2-1 backup rule / offsite backup"
  - "备份失败 / 恢复演练 / 数据备份 / 定时备份 / 备份验证 / 异地备份"
risk: high
---

# Backup Operations and Restore Drills

## When to use

Use this page to design, run, and audit scheduled backups, and to prove them with restore drills: files, configuration, PostgreSQL/MySQL/SQLite databases, and offsite copies. It covers the operational side (jobs, encryption keys, retention, verification, alerting) and complements [Data-Loss Prevention and Backup/Restore Drills](../playbooks/data-loss-and-backup-drills.md), which handles emergency recovery after deletion or corruption. Rule of thumb: a backup is only real after you have restored from it on a machine that is not the original.

## 30-second triage

1. Find out when the last backup actually succeeded and how big it was:
   ```sh
   systemctl list-timers --all --no-pager | grep -i backup
   journalctl -u backup.service -n 50 --no-pager
   restic snapshots --latest 3            # if using restic
   ls -lh /var/backups /mnt/backup 2>/dev/null | tail -15
   ```
   Expected: a recent `LAST` time, exit status 0 in the log, a snapshot or file from today, and a size close to the previous runs. A 0-byte file, a missing day, or `FAILURE` means you currently have no usable recent backup.
2. Check the backup target and the encryption key location:
   ```sh
   df -h /mnt/backup /var/backups 2>/dev/null
   restic check                        # repository structure check
   restic snapshots --latest 1 --json | head -c 400
   ```
   Expected: free space on the target, `check` reports no errors, and the password/key is stored somewhere other than the machine being backed up (password manager, sealed escrow, CI secret).
3. Quick restore proof — restore one small file to a temporary directory and compare checksums:
   ```sh
   restic restore latest --target /tmp/restore-test --include /etc/hostname
   diff -u /etc/hostname /tmp/restore-test/etc/hostname && echo "restore OK"
   ```
   Expected: `restore OK`. For database dumps, check the archive is readable: `pg_restore --list /var/backups/appdb.dump | head`.
4. Decision: no recent backup → fix the job and run it now; backup exists but never restored → schedule a drill; designing from scratch → **Safe default**; repository locked or full → investigation.

## Stop the bleeding

- **Data still being modified while you plan recovery:** stop writes first (maintenance mode, stop the app, pause workers). A backup taken while writes continue may be inconsistent unless it uses a snapshot or `pg_dump --single-transaction`.
- **Stuck restic lock (`repository is already locked`):** confirm no backup/restore/prune process is running, then clear the stale lock:
  ```sh
  ps aux | grep '[r]estic'
  restic unlock            # removes stale locks; never run while another restic process is active
  ```
- **Backup target full:** stop the backup timer, expand the volume or free space by pruning old snapshots after confirming the latest snapshot is good (`restic snapshots`, `restic check`), then re-enable. Do not delete the newest snapshot to make room.
- **One bad snapshot policy destroying history:** **DANGER** do not run `restic forget --prune` or `rm` old dumps until you have verified a newer restore works. `--prune` deletes unreferenced data and is irreversible; run `restic forget --dry-run` first and keep at least one known-good snapshot until the next drill passes.
- **DANGER:** never test a restore over the live database or application directory. Restore to a scratch directory or scratch instance, verify, then swap with the service stopped. Never store the only copy of the repository password on the server being backed up — if the server is lost, the backup is unreadable. Never upload unencrypted database dumps to object storage.

## Root cause and investigation

### What must be backed up

Inventory every dataset and write down RPO (how much data loss is acceptable) and RTO (how long restore may take):

| Data | Method | Typical cadence |
| --- | --- | --- |
| PostgreSQL / MySQL | `pg_dump -Fc` (or `mysqldump --single-transaction`), plus WAL/binlog archiving for PITR | Daily dump + continuous WAL if RPO < 24h |
| SQLite | `sqlite3 db ".backup 'out.db'"` (online safe); never `cp` a live DB | Hourly or daily depending on writes |
| Uploads / object storage | restic/rclone sync to a second location; enable bucket versioning | Daily or continuous |
| Configs (`/etc`, app env) | restic or `tar` archive, encrypted; secrets separately in a vault | On change + daily |
| CI/IaC state, DNS zones, repos | Provider export or remote backend versioning | On change |
| The backup system itself | Export timer/unit/script config and repo password to escrow | On change |

Snapshots on the same disk (LVM, btrfs, cloud volume snapshots) protect against fat fingers and some corruption, but not against losing the account, region, or disk. Keep at least one copy offsite: 3 copies, 2 different media, 1 offsite (3-2-1).

### Why backup jobs fail silently

- **Cron/systemd output goes nowhere:** the script fails at line 1 (`set -e` missing or command not found in minimal `PATH`) and the unit still exits 0 because the last command succeeded.
- **Expired credentials:** S3 keys, rclone remote tokens, or database passwords rotated without updating the backup environment file.
- **Disk full or quota exceeded:** the dump is truncated or restic cannot write new packs.
- **Wrong target or mount missing:** an unmounted `/mnt/backup` means the job writes to the root disk, filling it, and the data is lost with the host.
- **Host was off at schedule time:** plain cron skips the run; systemd timers need `Persistent=true` to catch up.
- **No alerting:** nobody notices until a restore is needed. Add `OnFailure=` and a dead-man's-switch (healthchecks-style ping that alerts when no success arrives).
- **Password lost:** repository exists but nobody can decrypt it. Test decryption from a second machine during the drill.

### Confirm a backup is usable

```sh
restic snapshots
restic stats latest
restic check
restic check --read-data-subset=5%          # reads a sample of actual data blocks; run weekly
pg_restore --list /var/backups/appdb.dump | head -20
gzip -t /var/backups/config-latest.tar.gz && echo "archive intact"
sqlite3 /var/backups/app.db "PRAGMA integrity_check;"
```
A snapshot listing alone is not proof: check size, check structure, and periodically read data blocks. For databases, restore into a scratch instance and run a row-count query.

## Solutions

### Safe default

**1. Database dump script with strict error handling** (`/usr/local/sbin/backup-db.sh`):
```bash
#!/usr/bin/env bash
set -euo pipefail
umask 077
ts=$(date -u +%Y%m%dT%H%M%SZ)
dir=/var/backups/appdb
mkdir -p "$dir"
tmp="$dir/appdb-$ts.dump.part"
pg_dump -Fc --no-owner --dbname=app > "$tmp"
pg_restore --list "$tmp" >/dev/null          # fail if archive is unreadable
mv "$tmp" "$dir/appdb-$ts.dump"
find "$dir" -name 'appdb-*.dump' -mtime +14 -delete
echo "backup ok: $dir/appdb-$ts.dump ($(stat -c%s "$dir/appdb-$ts.dump") bytes)"
```
Run it as a user that can read the database, with credentials in `~/.pgpass` (mode 0600) or a `PGPASSFILE` environment file (mode 0600), never on the command line. For SQLite use `sqlite3 /var/lib/app/app.db ".backup '/var/backups/app-$(date -u +%F).db'"`; for MySQL use `mysqldump --single-transaction --routines --triggers --events app`. Test the script by hand first: `sudo -u backup /usr/local/sbin/backup-db.sh`.

**2. Offsite file backup with restic** (deduplicated, encrypted, snapshots with retention):
```sh
sudo install -d -m 700 /etc/restic
sudo tee /etc/restic/env >/dev/null <<'EOF'
RESTIC_REPOSITORY=s3:https://s3.example.com/my-backup-bucket/restic
RESTIC_PASSWORD_FILE=/etc/restic/password
AWS_ACCESS_KEY_ID=replace-me
AWS_SECRET_ACCESS_KEY=replace-me
EOF
sudo chmod 600 /etc/restic/env
sudo sh -c 'head -c 32 /dev/urandom | base64 > /etc/restic/password && chmod 600 /etc/restic/password'
sudo cp /etc/restic/password /root/restic-password.escrow   # then move this copy to a password manager/offline escrow
sudo set -a; . /etc/restic/env; set +a
sudo -E restic init
```
Store the repository password in at least two places that do not depend on the backed-up server. Then back up, prune, and verify:
```sh
sudo -E restic backup /etc /opt/app /var/lib/app \
  --exclude-file=/etc/restic/excludes.txt --tag daily
sudo -E restic forget --keep-daily 7 --keep-weekly 4 --keep-monthly 6 --dry-run
sudo -E restic forget --keep-daily 7 --keep-weekly 4 --keep-monthly 6 --prune
sudo -E restic check
```
`excludes.txt` should skip caches, sockets, temporary files, and any directory containing the backup credentials themselves. Restore drills:
```sh
sudo -E restic restore latest --target /tmp/restore-test
sudo -E restic restore latest --target /tmp/restore-test --include /var/lib/app/uploads
diff -qr /var/lib/app/uploads /tmp/restore-test/var/lib/app/uploads | head
```

**3. Schedule it with a systemd service and timer** (cron works too, but timers give logs and `Persistent=true`):
```ini
# /etc/systemd/system/backup.service
[Unit]
Description=Nightly database and file backup
After=network-online.target
Wants=network-online.target
OnFailure=backup-alert@%n.service

[Service]
Type=oneshot
EnvironmentFile=/etc/restic/env
ExecStart=/usr/local/sbin/backup-db.sh
ExecStart=/usr/bin/restic backup /etc /opt/app /var/lib/app --exclude-file=/etc/restic/excludes.txt --tag daily
ExecStart=/usr/bin/restic forget --keep-daily 7 --keep-weekly 4 --keep-monthly 6 --prune
ExecStart=/usr/bin/restic check
Nice=10
IOSchedulingClass=idle
```
```ini
# /etc/systemd/system/backup.timer
[Unit]
Description=Run backup nightly at 02:30

[Timer]
OnCalendar=*-*-* 02:30:00
Persistent=true
RandomizedDelaySec=10m

[Install]
WantedBy=timers.target
```
```sh
sudo systemctl daemon-reload && sudo systemctl enable --now backup.timer
sudo systemctl start backup.service && journalctl -u backup.service -n 30 --no-pager
```
`OnFailure=` should notify you (email/webhook/chat). Even better, have the script ping a dead-man's-switch URL after success so silence itself alerts you.

**4. Offsite copy of the backup** — protect against losing the backup account or region:
- Enable bucket versioning and object lock/immutability on the backup bucket, and restrict delete permissions so ransomware or a bad script cannot wipe history.
- Copy the repository to a second provider or account periodically: `rclone sync` between buckets or a second `restic copy` target (different credentials and region).
- Keep an offline/air-gapped copy of the most critical data if the threat model includes account compromise.

**5. Restore drill (monthly for critical data, quarterly minimum):**
1. Pick a snapshot from at least a week ago and restore it to a scratch directory or scratch host.
2. For databases: restore the dump into a scratch PostgreSQL/MySQL instance (`createdb app_restore && pg_restore -d app_restore appdb-<ts>.dump`), run `ANALYZE`, compare row counts on key tables with production, and start the app pointed at the scratch DB for a smoke test.
3. For files: compare file counts and a sample of checksums (`sha256sum`), verify permissions/ownership.
4. Record: snapshot used, restore start/end time (RTO), newest recoverable timestamp (RPO), what was verified, problems found. Fix the script/runbook immediately if the drill exposes a gap.
5. Once a year, rebuild a whole host from backups + IaC to prove the disaster path, not just the data path.

### Alternatives and trade-offs

- **restic vs borg vs rclone:** restic is single-binary, supports S3/SFTP/local and encryption with snapshots; borg is excellent over SSH with append-only mode and compression, but usually needs a repo host with borg installed; rclone sync is simple mirroring with no dedup or encryption by default — use `rclone sync --backup-dir` or crypt remote if you rely on it for versioning.
- **Cloud volume/database snapshots (EBS, RDS automated backups, managed PITR):** fast restores and low effort within one provider, but tied to the account/region and often lack cross-account protection unless copied. Combine with an offsite copy.
- **pgBackRest / WAL-G / managed PITR:** needed when RPO must be minutes rather than a day; more setup (WAL archive, retention) than a nightly dump.
- **`tar` + rsync to a NAS:** simple and transparent for configs and small file sets; lacks dedup, encryption, and reliable retention unless you build them.
- **Backup appliance/agent (Veeam, Proxmox Backup Server, commercial SaaS):** good for many VMs and compliance reporting; adds cost and a dependency. Check that restore works without the appliance.

## Verify the fix

```sh
systemctl list-timers backup.timer --no-pager
journalctl -u backup.service -n 40 --no-pager
sudo -E restic snapshots --latest 2
sudo -E restic check
ls -lh /var/backups/appdb | tail -5
pg_restore --list "$(ls -t /var/backups/appdb/appdb-*.dump | head -1)" | head -5
```
Passing state: the timer shows a next run, the latest run exited 0, a snapshot/dump exists from the last cycle with a plausible size, `restic check` passes, and the drill restore produced matching data. A backup that has not been restored in the last quarter should be treated as unverified, not as done.

## Rollback and aftercare

- **Restoring files:** `restic restore <snapshot> --target /var/lib/app-restored`, then stop the app, move the broken directory aside (`mv /var/lib/app /var/lib/app.broken`), move the restored copy into place, fix ownership (`chown -R app:app /var/lib/app`), start the app, and verify. Keep the broken copy until the restore is confirmed.
- **Restoring a database:** restore into a new database name first, verify, then switch the app connection string (or `pg_restore --clean --if-exists` into the target during a maintenance window with writes stopped). If the restore follows data corruption or a security incident, do not overwrite the only forensic copy; keep the broken instance's data directory/snapshot.
- **Undo a bad backup policy change:** restore the previous unit/script from `/etc` backups, `daemon-reload`, run the job manually once, and check the snapshot appears.
- **Aftercare:** review retention against storage cost and compliance; rotate backup credentials and re-test; remove scratch restore directories (`/tmp/restore-test`) that may contain production data; update the drill log and RPO/RTO numbers; ensure alerting covers backup failure and missing-success (dead-man's switch).

## Common mistakes

- Never testing a restore until the day production data is lost.
- Storing the restic/borg password or encryption key only on the server being backed up.
- Copying a live SQLite or database file with `cp` instead of `.backup`/`pg_dump`/snapshot.
- Letting a dump command fail while the script continues and exits 0 (missing `set -euo pipefail` and output validation).
- Keeping all backups in the same account/region/disk as the primary data.
- Running `restic forget --prune` before verifying the remaining snapshots, or using `--prune` on every run with a short retention.
- Cron job output sent to `/dev/null`, with no alert on failure or missing success.
- Backing up to `/mnt/backup` that is not mounted, silently filling the root filesystem.
- Leaving unencrypted dumps with user data or credentials on a shared backup host.
- Restoring directly over a live database or application directory without stopping writes.
- Assuming volume snapshots are a complete backup strategy and never copying them offsite.

## Official documentation

- [restic documentation](https://restic.readthedocs.io/en/stable/) — repository setup, `backup`, `forget`/`prune`, `check --read-data-subset`, and `restore` behavior.
- [PostgreSQL: Backup and Restore](https://www.postgresql.org/docs/current/backup.html) — `pg_dump` formats, `--single-transaction`, and continuous archiving/PITR options.
- [SQLite Online Backup API](https://sqlite.org/backup.html) — why and how to take a consistent copy of a live SQLite database (the `.backup` command uses it).

## Related pages

- [Data-Loss Prevention and Backup/Restore Drills](../playbooks/data-loss-and-backup-drills.md)
- [Emergency Stop-Loss](../playbooks/emergency-stop-loss.md)
- [systemd Services and Timers, and Cron Jobs](./systemd-services-timers-cron.md)
- [Monitoring and Alerting](./monitoring-alerting.md)
- [Logs: journald, rsyslog, and logrotate](./logs-journald-logrotate.md)
- [Incident Runbooks, Common Outage Patterns, and Postmortems](./incident-runbooks-postmortems.md)
