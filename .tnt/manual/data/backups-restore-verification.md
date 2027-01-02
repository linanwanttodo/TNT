---
title: "Backups and restore verification"
domain: data
tags: [postgresql, mysql, redis, backup, restore, pg_dump, pg_restore, pg_basebackup, mysqldump, pitr, disaster-recovery, verification, disk-full]
symptoms:
  - "Need a backup before a risky migration or data change"
  - "pg_dump: error: aborting because of server version mismatch"
  - "pg_restore finished but tables or rows are missing"
  - "Restore failed halfway and left a half-loaded database"
  - "Backup file exists but has never been restored"
  - "No space left on device while taking a dump or during WAL/binlog growth"
  - "mysqldump: Error 3: Error writing file ... (OS errno 28 - No space left on device)"
  - "mysqldump access denied or missing routines, triggers, events"
  - "Redis MISCONF or RDB snapshot failed; need to restore dump.rdb"
  - "How do I restore to a point in time (PITR)?"
risk: high
---

# Backups and restore verification

## When to use

Use this page to take backups of PostgreSQL (15 through 19), MySQL (8.4 LTS, 9.7 LTS), and Redis (7.x and 8.x), to restore them into an isolated target, and to prove the restore is complete before you rely on it. It also covers point-in-time recovery (PITR), restore drills, disk-full problems caused by WAL, binlogs, or dump files, and common restore mistakes. A backup you have never restored is only a hypothesis; every procedure here ends with verification.

## 30-second triage

1. Decide which restore you need:
   - **Logical**: one database or a few tables, schema and data (`pg_dump`/`pg_restore`, `mysqldump`/`mysql`).
   - **Physical or PITR**: the whole cluster to a consistent point, including "undo a bad DELETE at 14:32" (`pg_basebackup` plus WAL archive, MySQL binlogs, managed automated PITR).
   - **Redis**: RDB snapshot (`dump.rdb`) or AOF (`appendonlydir/`).
   Write down RPO (how much data you may lose) and RTO (how long restore may take) before choosing tools.
2. Check the latest backup file is fresh, non-empty, and intact:
   ```bash
   ls -lh /backups/pg/ /backups/mysql/ 2>/dev/null | tail -20
   sha256sum -c /backups/pg/<timestamp>/SHA256SUMS
   gzip -t /backups/mysql/appdb-<timestamp>.sql.gz && echo "gzip ok"
   pg_restore -l /backups/pg/<timestamp>/appdb.dump >/dev/null && echo "dump TOC ok"
   ```
   A healthy backup prints `OK`/`ok`, has a size consistent with previous runs, and lists its tables in the TOC.
3. Never restore over production to test a backup. Restore into a new database name or a separate instance/port first, run the verification checklist under "Verify the fix", and only then plan a switch.

## Stop the bleeding

- If you discover data loss or corruption, stop application writes before anything else (maintenance page, stop workers and cron jobs, or set the service read-only). Keep reads available if possible so people can report what is missing.
- Do **not** restore over the damaged database in place, and do not run `pg_restore --clean` or a `mysqldump` file (which contains `DROP TABLE IF EXISTS`) against production. **DANGER:** a failed in-place restore destroys the evidence and can leave you with neither the old data nor the new. Restore to a new database or instance, verify, then switch traffic.
- Preserve recovery material: keep `pg_wal/` (PostgreSQL) and binary logs (MySQL) untouched; PITR and binlog replay depend on them. Snapshot the damaged volume or copy the data directory before dropping or recreating anything. **DANGER:** never `rm` files inside `pg_wal`, the MySQL data directory, or Redis's data directory to free space.
- If the disk is full right now, free space from things that are not the database first:
  ```bash
  df -h
  sudo du -xh / --max-depth=2 2>/dev/null | sort -h | tail -20
  ```
  Safe candidates are rotated logs, old verified-and-expired backups, package caches, and core dumps. Grow the volume or move backups off the database host. For PostgreSQL WAL growth, check replication slots and archiving before deleting anything:
  ```sql
  SELECT slot_name, active, pg_size_pretty(pg_wal_lsn_diff(pg_current_wal_lsn(), restart_lsn)) AS retained
  FROM pg_replication_slots ORDER BY 2, 3 DESC;
  ```
  An inactive slot or a failing `archive_command` keeps every WAL segment; fix the consumer or drop the unused slot (`pg_drop_replication_slot('name')`), then `CHECKPOINT;`. For MySQL, `SHOW BINARY LOGS;` and expire old logs with `PURGE BINARY LOGS BEFORE '2027-01-01 00:00:00';` only after confirming backups and replicas no longer need them.

## Root cause and investigation

#### PostgreSQL backups

- **Logical**: `pg_dump` dumps one database consistently (tables, indexes, triggers, functions, large objects); `pg_dumpall --globals-only` adds roles and tablespaces. Use a `pg_dump` binary from the same or a newer major version than the server; an older client fails with `pg_dump: error: server version: 17.12; pg_dump version: 16.6` and `pg_dump: error: aborting because of server version mismatch`. On Debian/Ubuntu install `postgresql-client-17` and call `/usr/lib/postgresql/17/bin/pg_dump` or use `pg_wrapper`.
- **Physical**: `pg_basebackup` copies the whole cluster and a `backup_manifest`; with WAL archiving (`archive_mode = on` plus `archive_command` or `archive_library`) it enables PITR. `pgBackRest`, `wal-g`, and Barman wrap this for production. Managed services (RDS, Cloud SQL, Azure Database) provide automated backups and PITR; verify retention and restore them via the provider console/CLI on a schedule.
- A streaming replica is **not** a backup: it replays `DROP` and `DELETE` immediately and gives no PITR unless it is deliberately delayed. Keep independent backups off the primary host.
- Logical dump example:
  ```bash
  set -euo pipefail
  ts=$(date +%Y%m%d-%H%M%S)
  mkdir -p "/backups/pg/$ts"
  pg_dump "$DATABASE_URL" -Fc -Z 6 --no-owner --no-privileges -f "/backups/pg/$ts/appdb.dump"
  pg_dumpall --globals-only --no-role-passwords -f "/backups/pg/$ts/globals.sql"
  pg_restore -l "/backups/pg/$ts/appdb.dump" > "/backups/pg/$ts/appdb.toc"
  sha256sum "/backups/pg/$ts/"* > "/backups/pg/$ts/SHA256SUMS"
  ```
  `--no-owner --no-privileges` makes the dump portable to a different role layout; drop those flags if the target must keep original ownership and grants. `--no-role-passwords` keeps password hashes out of `globals.sql`; set passwords separately when recreating roles. `-Fc` allows selective and parallel restore with `pg_restore`.
- Physical backup and verification example:
  ```bash
  pg_basebackup -h db-primary -D /backups/pg/base -Fp -X stream -c fast -P --manifest-checksums=SHA256
  pg_verifybackup /backups/pg/base
  ```
  A passing check ends with `backup successfully verified`. Keep the backup directory's permissions restricted (`0700`) because it contains all data.

#### MySQL backups

- `mysqldump` is single-threaded but universal. `--single-transaction` gives a consistent snapshot for InnoDB tables only; MyISAM and other engines are not covered consistently (use `--lock-tables` or convert the tables). `mysqlpump` was removed in MySQL 8.4; use `mysqldump` or MySQL Shell `util.dumpSchemas`/`util.dumpInstance` (parallel, chunked, with `checksum: true` on 8.3+ and `util.loadDump` to restore).
- MySQL Shell alternative (8.3+):
  ```bash
  mysqlsh --uri backup@db-primary --js -e \
    "util.dumpSchemas(['appdb'], '/backups/mysql/appdb-dump', {threads: 4, checksum: true})"
  ```
  `util.loadDump('/backups/mysql/appdb-dump', {threads: 4, checksum: true})` restores it; the target must allow `local_infile=ON` because load uses `LOAD DATA LOCAL INFILE`.
- Dump example with credentials kept out of process lists:
  ```bash
  set -euo pipefail
  ts=$(date +%Y%m%d-%H%M%S)
  mysqldump --defaults-extra-file=/etc/mysql/backup.cnf \
    --single-transaction --quick --routines --triggers --events \
    --hex-blob --set-gtid-purged=OFF --default-character-set=utf8mb4 \
    appdb | gzip -c > "/backups/mysql/appdb-$ts.sql.gz"
  gzip -t "/backups/mysql/appdb-$ts.sql.gz"
  sha256sum "/backups/mysql/appdb-$ts.sql.gz" >> /backups/mysql/SHA256SUMS
  ```
  `/etc/mysql/backup.cnf` is mode `0600` with a `[client]` section. `--set-gtid-purged=OFF` avoids GTID statements that fail on a target with different GTID state; if you need replication coordinates, add `--source-data=2` (MySQL 8.0.26+; `--master-data` is deprecated) and grant the extra privileges. `--routines --triggers --events` are not included by default. The backup user needs `SELECT`, `SHOW VIEW`, `TRIGGER`, `EVENT`, and `LOCK TABLES`; add `SHOW_ROUTINE` (or `SELECT` on `mysql.proc` on older versions) for `--routines`, and `RELOAD`/`FLUSH_TABLES` plus `REPLICATION CLIENT` for `--source-data`.
- **Physical / PITR**: Percona XtraBackup or MySQL Enterprise Backup for hot physical copies, plus binary logs (`binlog_expire_logs_seconds`, default 30 days in MySQL 8.x) for point-in-time replay with `mysqlbinlog --start-datetime=... --stop-datetime=... binlog.000123 | mysql ...`. Ensure binlogs are archived off the host before they expire.

#### Redis backups

- RDB is a point-in-time snapshot written by `BGSAVE` (Redis forks, writes a temp file, renames it to `dbfilename` in `dir`). AOF (`appendonly yes`, default `appendfsync everysec`) loses at most about one second on crash and lives in `appendonlydir/` (multi-part AOF since Redis 7). Check the live state with `INFO persistence` (`rdb_last_bgsave_status:ok`, `rdb_bgsave_in_progress:0`, `aof_last_write_status:ok`) and `CONFIG GET dir dbfilename appendonly`.
- Safe RDB copy without touching the live data directory:
  ```bash
  redis-cli --user backup --askpass BGSAVE
  redis-cli --user backup --askpass INFO persistence | grep -E 'rdb_bgsave_in_progress|rdb_last_bgsave_status|rdb_last_save_time'
  redis-cli --user backup --askpass --rdb /backups/redis/dump.rdb
  redis-check-rdb /backups/redis/dump.rdb
  ```
  Wait until `rdb_bgsave_in_progress:0` and `rdb_last_bgsave_status:ok` before copying the file; copying `dump.rdb` while a save or rewrite is running can capture a partial file. `redis-cli --rdb` streams a fresh RDB over the connection (it triggers a save on the server) and is convenient for moderate datasets. Restore by placing the RDB in an isolated directory and starting a throwaway server on another port (see Verify the fix); never overwrite the live data directory while Redis is running.

#### Restore procedure

**PostgreSQL logical restore into a fresh database:**
```bash
createdb -h localhost -U postgres appdb_restore
pg_restore -h localhost -U postgres -d appdb_restore --no-owner --exit-on-error -j 4 \
  "/backups/pg/<timestamp>/appdb.dump"
psql -h localhost -U postgres -d appdb_restore -c "ANALYZE;"
```
`-j 4` parallel restore requires the custom or directory format. `--exit-on-error` is important: without it `pg_restore` reports errors and keeps going, leaving a partially restored database. For plain SQL dumps use `psql "$TARGET_URL" -v ON_ERROR_STOP=1 -1 -f appdb.sql` (`-1` wraps the restore in one transaction, which works for ordinary dumps but fails if the dump contains `CREATE INDEX CONCURRENTLY` or `CREATE DATABASE`). If roles are missing, review `globals.sql` and apply it first (`psql -f globals.sql`), then restore.

**PostgreSQL PITR outline:**
1. Stop the server. Move the old data directory aside (do not delete it).
2. Restore the base backup into the data directory with owner `postgres` and mode `0700`.
3. Create an empty `recovery.signal` file in the data directory; set in `postgresql.conf` or `postgresql.auto.conf`:
   ```conf
   restore_command = 'cp /archive/%f %p'
   recovery_target_time = '2027-01-02 14:30:00+08'
   recovery_target_action = 'promote'
   ```
4. Start the server and watch the log for `recovery stopping before commit ...` and `database system is ready to accept connections`. Confirm `SELECT pg_is_in_recovery();` returns `f`, then run the verification checklist. Remove `recovery.signal` before the next normal restart.

**MySQL restore into a fresh database:**
```bash
mysql --defaults-extra-file=/etc/mysql/restore.cnf \
  -e "CREATE DATABASE appdb_restore CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;"
gunzip -c /backups/mysql/appdb-<timestamp>.sql.gz | \
  mysql --defaults-extra-file=/etc/mysql/restore.cnf --default-character-set=utf8mb4 appdb_restore
```
In batch mode `mysql` stops at the first error unless `--force` is given; check the exit status and stderr. The dump contains `DROP TABLE IF EXISTS` for every table, so restoring into an existing database drops those tables first. After restore, run `ANALYZE TABLE` on large tables (or let `mysqlsh` analyze) so the optimizer has fresh statistics.

**Redis restore test:**
```bash
mkdir -p /backups/redis-restore && chown redis:redis /backups/redis-restore
cp /backups/redis/dump.rdb /backups/redis-restore/dump.rdb
redis-server --port 6390 --bind 127.0.0.1 --dir /backups/redis-restore \
  --dbfilename dump.rdb --appendonly no --save "" --daemonize no &
sleep 1
redis-cli -p 6390 DBSIZE
redis-cli -p 6390 INFO keyspace
redis-cli -p 6390 --scan --pattern '*' --count 100 | head -20
```
`DBSIZE` should match the source at backup time; `INFO keyspace` shows keys and expiry counts per database. Stop the test server with `redis-cli -p 6390 SHUTDOWN NOSAVE` afterwards.

## Solutions

### Safe default

1. Follow 3-2-1: at least three copies, on two different media or systems, with one offsite or immutable. Encrypt backups at rest because dumps contain personal data and password hashes.
2. Automate backups on a schedule, write checksums, verify the file (`gzip -t`, `pg_restore -l`, `pg_verifybackup`, `redis-check-rdb`), and alert when the newest successful backup is older than your RPO.
3. Keep WAL archives or binlogs in a separate location with retention longer than the oldest base backup, so PITR covers the full window.
4. Run a restore drill on a schedule (monthly for critical systems): restore the latest backup into an isolated instance, time it, and run the full verification checklist below. Record the date, backup ID, restore duration, row counts, and who verified it.
5. Take an on-demand backup or volume snapshot before every destructive change (migrations, bulk deletes, data repairs) and verify that snapshot/backup restores before proceeding.
6. Keep backups off the database host: stream to object storage instead of filling the database disk:
   ```bash
   pg_dump "$DATABASE_URL" -Fc -Z 6 | aws s3 cp - "s3://company-backups/pg/appdb-$(date +%F-%H%M%S).dump"
   mysqldump --defaults-extra-file=/etc/mysql/backup.cnf --single-transaction --quick \
     --routines --triggers --events --hex-blob --set-gtid-purged=OFF appdb \
     | gzip -c | aws s3 cp - "s3://company-backups/mysql/appdb-$(date +%F-%H%M%S).sql.gz"
   ```
   Use `set -o pipefail` so a failed dump or upload fails the whole pipeline instead of producing a truncated file with exit code 0.
7. Store role/grant definitions, extension lists, scheduled events, and configuration files alongside the data backup; a data dump alone will not rebuild the server.

### Alternatives and trade-offs

- **Logical dumps**: portable across versions and platforms, selective per table/database, easy to inspect; slow for terabyte databases and restore takes as long as or longer than dump. Best for small/medium databases and pre-migration checkpoints.
- **Physical backups plus WAL/binlog archiving**: fast backup and restore, enables PITR, but ties the backup to the same major version, architecture, and filesystem layout. Best for large production databases.
- **Volume snapshots (LVM, EBS, cloud disks)**: near-instant and cheap to take, but crash consistency depends on the database flushing; freeze or use the database's backup mode (`pg_backup_start`/`pg_backup_stop` or a brief `FLUSH TABLES WITH READ LOCK` plus `FLUSH BINARY LOGS` for MySQL), and snapshots in the same account/region are not offsite. Snapshots plus archived logs can give PITR.
- **Delayed replica**: a replica configured to lag hours behind gives a quick "oops" recovery window for logical mistakes, but it is not a substitute for backups (hardware loss, corruption, or DROP on the primary replicates to it eventually).
- **Managed automated backups and PITR**: least operational effort; verify retention, encryption, cross-region copies, and actually test a restore — provider defaults may keep fewer days than your RPO requires.
- **MySQL Shell `util.dumpSchemas` / `util.loadDump`**: parallel and faster than `mysqldump` for large schemas, with checksums in 8.3+, but needs MySQL Shell on both ends and `local_infile=ON` on the target; `mysqldump` remains simpler for small databases and older environments.

## Verify the fix

A restore is verified only when all of these pass on the isolated target:

- **Exact row counts** for every table match the source at backup time. In PostgreSQL, `SELECT count(*)` per table (or a generated count script); in MySQL, `SELECT COUNT(*)` or `CHECKSUM TABLE appdb_restore.orders;`. `information_schema.tables.table_rows` and `pg_stat_user_tables.n_live_tup` are estimates; do not rely on them for verification.
- **Recent data is present**: `SELECT max(created_at) FROM orders;` is close to the backup timestamp, and a known recent row exists. For PITR, data exists up to `recovery_target_time` and the bad change is absent.
- **Sequences and auto-increment** are at or above the maximum IDs: PostgreSQL `SELECT sequencename, last_value FROM pg_sequences;` (if a sequence is behind, `SELECT setval(pg_get_serial_sequence('orders','id'), (SELECT max(id) FROM orders));`); MySQL `SELECT AUTO_INCREMENT FROM information_schema.tables WHERE table_schema='appdb_restore' AND table_name='orders';`.
- **Schema objects and constraints** are intact: PostgreSQL `\dt`, `\dx`, `SELECT conname, convalidated FROM pg_constraint WHERE NOT convalidated;` (expect no rows), `SELECT count(*) FROM pg_index WHERE NOT indisvalid;` (expect `0`); MySQL `SHOW FULL TABLES`, `SHOW TRIGGERS`, `SHOW PROCEDURE STATUS WHERE Db='appdb_restore'`, `SHOW EVENTS`.
- **Encoding and data sanity**: `SELECT '中文 😀' AS roundtrip;` works; JSON columns parse; no truncated text columns (a restore into a narrower charset would show this).
- **Application smoke test** against the restored copy: read-only health endpoint, login, a couple of key queries, and for Redis `DBSIZE`, `INFO keyspace`, and sample `GET`/`HGETALL`/`TTL` calls.
- **Timing and evidence**: record restore duration (proves RTO) and the verified backup checksum; a restore that takes longer than your RTO is a finding, not a pass.
- **Backup job health**: the newest backup is within RPO, its checksum matches, and the next scheduled drill is on the calendar.

## Rollback and aftercare

- If verification fails, do not delete the backup or the damaged database. Try the previous backup, check whether the failure is corruption (bad checksum, truncated gzip), version mismatch, missing roles, or missing WAL/binlog segments. Fix the backup pipeline before the next incident.
- To switch to a restored database in PostgreSQL: stop the app, terminate remaining sessions, rename databases while no one is connected (`ALTER DATABASE appdb RENAME TO appdb_broken_20270102; ALTER DATABASE appdb_restore RENAME TO appdb;`), or change the application connection string to the restored instance. Keep the old database until the new one is verified in production. MySQL: point the app at the restored schema or instance; `RENAME TABLE` can swap tables atomically if both schemas are on the same server.
- After switching: run `ANALYZE` (PostgreSQL) or `ANALYZE TABLE` (MySQL), confirm cron jobs, queues, and replication are reconnected, and verify writes work. If credentials or PII may have leaked through a backup file, rotate credentials and review who accessed the backup.
- Aftercare: update the runbook with the real restore time and any surprises; review backup retention against RPO; fix the root cause of the data loss (missing guardrails, `sql_safe_updates`, review process); monitor backup age, backup size anomalies, disk usage, WAL/binlog growth, and replication slot retention; repeat restore drills on schedule.

## Common mistakes

- Never testing restores; a green backup job says nothing about restorability.
- Restoring over production with `pg_restore --clean` or a `mysqldump` file that drops tables, and failing halfway.
- Ignoring errors during restore: missing `--exit-on-error` in `pg_restore`, missing `ON_ERROR_STOP=1` in `psql`, or `--force` in `mysql`, then trusting a partial restore.
- Using `pg_dump` older than the server major version (`server version mismatch`) or restoring a dump from a newer server into an older one.
- Truncated dumps caused by a full disk or a killed pipeline without `set -o pipefail`; always test gzip/checksum/TOC.
- Taking a MySQL dump with `--single-transaction` while MyISAM tables are in use, or forgetting `--routines --triggers --events`.
- Relying on a replica as the only backup, or keeping backups only on the same host, disk, or cloud account.
- Deleting `pg_wal` files or binlogs by hand to free disk, which breaks recovery and PITR.
- Copying a Redis `dump.rdb` while a save or AOF rewrite is running, or overwriting the live data directory while Redis is up.
- Forgetting roles, grants, sequences, extensions, or scheduled events in the restore plan, then discovering them missing after the switch.
- Leaving backups unencrypted or world-readable on a shared backup host.

## Official documentation

- [PostgreSQL documentation](https://www.postgresql.org/docs/) — official SQL, server configuration, backup and locking reference.
- [MySQL documentation](https://dev.mysql.com/doc/) — official MySQL server, client and replication guides.
- [Redis documentation](https://redis.io/docs/latest/) — official Redis commands, persistence and memory guidance.

## Related pages

- [Migrations and safe rollback](./migrations-safe-rollback.md)
- [Database connections: auth, TLS, and charset errors](./connection-auth-tls-charset.md)
- [Redis operations and memory issues](./redis-operations-memory.md)
- [Data safety rules](./data-safety-rules.md)
- [CSV, JSON, and encoding pipelines](./csv-json-encoding-pipelines.md)
