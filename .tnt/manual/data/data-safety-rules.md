---
title: "Data safety rules"
domain: data
tags: [data-safety, production, sql, guardrails, least-privilege, backups, privacy, pii, audit, transactions, delete, update, disk-full]
symptoms:
  - "About to run an UPDATE or DELETE on production"
  - "Accidentally deleted or updated the wrong rows"
  - "Script connected to production instead of staging"
  - "Need rules for safe production data access"
  - "Exporting or sharing production data containing PII"
  - "Disk full from logs, dumps, WAL, or binlogs"
  - "No backup before a destructive change"
  - "TRUNCATE or DROP cannot be rolled back"
  - "ERROR 1175 (HY000): You are using safe update mode and you tried to update a table without a WHERE that uses a KEY column"
risk: high
---

# Data safety rules

## When to use

Read this page before touching production data, writing a runbook or one-off SQL script, reviewing a change that includes SQL, granting database access, or exporting data out of a production system. The rules apply to PostgreSQL, MySQL, Redis, and file exports (CSV/JSON), and they are written for teams that want mistakes to be boring: caught by a transaction, a permission check, or a restore, not by a customer. Each rule names the concrete command or setting that enforces it.

## 30-second triage

Run this preflight before any production write, DDL statement, or data export:

1. **Confirm the target.** Print the server, database, and user and compare them with what you intended:
   ```sql
   -- PostgreSQL
   SELECT current_database(), current_user, inet_server_addr(), inet_server_port(), version();
   ```
   ```sql
   -- MySQL
   SELECT DATABASE(), CURRENT_USER(), @@hostname, @@port, VERSION();
   ```
   For Redis: `redis-cli --user ops --askpass INFO server | grep -E '^(tcp_port|config_file|run_id)'`. If the host, port, database, or user is not what you expected, stop and fix the connection before doing anything else.
2. **Confirm the backup.** When was the last successful backup, and when was a restore last verified? If the answer is "unknown" or the backup is older than your RPO, take one now and verify it (see [Backups and restore verification](./backups-restore-verification.md)).
3. **Measure the blast radius.** Run `SELECT count(*)` with the exact `WHERE` clause, preview up to 50 rows, and check `EXPLAIN` for unexpected sequential scans or joins. Check foreign keys with `ON DELETE CASCADE` and triggers before deleting from a parent table.
4. **Name the undo.** Decide before running: open transaction to roll back, soft delete, rename-back, compensating write, or restore from backup/PITR. If there is no undo, get a second reviewer or explicit approval.

## Stop the bleeding

- **The statement is still in an open transaction** (`BEGIN` without `COMMIT`): run `ROLLBACK;` immediately in the same session. Nothing is lost.
- **The statement is still running** in another session: cancel it, then terminate the session if needed:
  ```sql
  -- PostgreSQL: cancel statement, then DANGER: terminate session and roll back its transaction
  SELECT pg_cancel_backend(12345);
  SELECT pg_terminate_backend(12345);
  ```
  ```sql
  -- MySQL: cancel statement, then DANGER: kill connection and roll back its transaction
  KILL QUERY 12345;
  KILL 12345;
  ```
- **The change already committed**: stop application writes to the affected tables first (maintenance mode or disable the relevant workers). Do not run more writes, and do not `TRUNCATE` a damaged table "to start clean". Preserve the current state: copy the data directory or volume snapshot, keep WAL/binlogs, and export the affected rows if the database is still readable.
- Then recover in this order:
  1. If you have the before-image (audit table, soft-delete copy, application event log), write a reviewed compensating statement inside a transaction and verify row counts.
  2. Otherwise restore the latest backup or PITR image into a **new** database or instance, verify it against the checklist, and switch traffic. **DANGER:** never restore over the damaged production in place; a failed restore leaves neither the old data nor the new.
  3. MySQL: `TRUNCATE TABLE`, `DROP TABLE`, `RENAME TABLE`, and other DDL commit implicitly and cannot be rolled back. Recovery is backup/PITR only. PostgreSQL `TRUNCATE` is transactional but takes `ACCESS EXCLUSIVE` and blocks the table.
  4. Redis: stop writers, preserve the RDB/AOF files, and restore into an isolated instance. `FLUSHALL` and `FLUSHDB` cannot be undone.
- **Disk full**: free space outside the database first (rotated logs, old verified backups, package caches, core dumps) or grow the volume. **DANGER:** never delete files inside `pg_wal`, the MySQL data directory, or the Redis data directory to make room. Fix WAL archiving and replication slots (PostgreSQL) or expire binlogs with `PURGE BINARY LOGS` (MySQL) only after confirming backups and replicas do not need them.

## Root cause and investigation

Data incidents are rarely one bad person; they come from missing speed bumps. The usual causes and how to spot them:

- **Wrong environment.** A connection string copied from the wrong terminal, a `.env` pointing at production, a tunnel that lands on production while you think it is staging. Distinct database names, read-only default roles, and a printed target check catch this.
- **Missing or wrong `WHERE`.** `DELETE FROM t;` with no `WHERE`; operator precedence (`WHERE id = 1 OR id = 2 AND status = 'paid'` groups as `id = 1 OR (id = 2 AND status = 'paid')`); filtering on a non-unique column and updating far more rows than expected; `UPDATE ... FROM` or `UPDATE ... JOIN` that duplicates rows. Preview with `SELECT count(*)` using the same predicate.
- **Cascades and triggers.** `ON DELETE CASCADE` removes child rows silently; `ON UPDATE CASCADE` rewrites keys; triggers can insert, delete, or call external systems. Inspect dependents before deleting from a parent table:
  ```sql
  SELECT conname, conrelid::regclass AS child, confdeltype
  FROM pg_constraint
  WHERE confrelid = 'customers'::regclass AND contype = 'f';
  ```
  `confdeltype` values: `a` = no action, `r` = restrict, `c` = cascade, `n` = set null, `d` = set default. MySQL: `SELECT CONSTRAINT_NAME, TABLE_NAME, DELETE_RULE FROM information_schema.REFERENTIAL_CONSTRAINTS WHERE REFERENCED_TABLE_NAME = 'customers';`.
- **Implicit commits and non-transactional effects.** MySQL DDL commits implicitly. Sequences (`nextval`) and `AUTO_INCREMENT` counters do not roll back. `CREATE DATABASE`/`DROP DATABASE` cannot run inside a transaction block on PostgreSQL. Files written by `COPY TO`/`SELECT ... INTO OUTFILE` stay on disk even if the transaction rolls back.
- **Unbounded bulk operations.** One `UPDATE` or `DELETE` over millions of rows holds locks, spikes WAL/binlog/undo, fills disk, and lags replicas. Scripts without `ON_ERROR_STOP` or `--single-transaction` continue after an error; retry loops without idempotency double-apply changes.
- **Automation pointed at the wrong place.** Migrations run from every application replica, cron jobs with production credentials, test fixtures seeded into the wrong database, scripts with a hardcoded URL and no environment assertion.
- **Access and secrets sprawl.** Shared superuser or DBA accounts (no attribution), wildcard `'app'@'%'` or `0.0.0.0/0` grants, credentials in git, CI logs, or shell history, no TLS, no audit log, no removal of departed users.
- **Data handling and privacy.** Production dumps on laptops, attached to tickets, pasted into chat or AI tools, or loaded into unmasked analytics tables; PII in application logs; unencrypted backups; no retention limit. Treat personal data as a liability: collect only what is needed, limit who can read it, encrypt it, and delete it when no longer needed or when asked.
- **Disk-full patterns.** Append-only log/event tables without retention; PostgreSQL WAL retained by an inactive replication slot or a failing `archive_command`; MySQL binary logs without expiry; temp files from large sorts spilling to `/tmp` or `base/pgsql_tmp`; `VACUUM FULL`/`OPTIMIZE TABLE` needing roughly twice the table size; dumps written to the database disk; Redis RDB/AOF rewrites; container logs. Monitor `df -h`, `pg_database_size`, `pg_total_relation_size`, `pg_ls_waldir()`, `SHOW BINARY LOGS`, and disk usage per volume.

## Solutions

### Safe default

Treat these as rules, not suggestions:

1. **Least privilege by default.** Application roles get only the DML they need on their own schema, never `SUPER`/`CREATE`/`DROP`; migrations use a separate role; people use named accounts, never a shared superuser. PostgreSQL 14+ has `pg_read_all_data` for read-only roles:
   ```sql
   CREATE ROLE analyst LOGIN PASSWORD 'change-me';
   GRANT pg_read_all_data TO analyst;
   ALTER ROLE analyst SET default_transaction_read_only = on;
   ```
   MySQL: `CREATE USER 'analyst'@'10.0.0.%' IDENTIFIED WITH caching_sha2_password BY 'change-me'; GRANT SELECT ON appdb.* TO 'analyst'@'10.0.0.%';`. Grant `FILE`, `PROCESS`, `SUPER`, or `ALL` only where a documented task requires it.
2. **Make ad-hoc production sessions read-only by default.** PostgreSQL: the role setting above makes every new session read-only until the user deliberately runs `SET default_transaction_read_only = off;` or `BEGIN READ WRITE;`. MySQL: `SET SESSION TRANSACTION READ ONLY;` or `START TRANSACTION READ ONLY;`, and enable safe updates (`SET SESSION sql_safe_updates = 1;` or `mysql --safe-updates`) so `UPDATE`/`DELETE` without a key in the `WHERE` clause (or without `LIMIT`) fail with `ERROR 1175 (HY000)`.
3. **Preview, then rehearse in a transaction.** Run the same `WHERE` with `SELECT count(*)`, then run the write inside `BEGIN; ... ROLLBACK;` and compare the affected-row count with the preview:
   ```sql
   BEGIN;
   SELECT count(*) AS affected FROM orders WHERE status = 'pending' AND created_at < '2027-01-01';
   UPDATE orders SET status = 'cancelled' WHERE status = 'pending' AND created_at < '2027-01-01';
   -- psql prints "UPDATE 37": it must equal the preview count
   ROLLBACK;   -- replace with COMMIT only for the approved run
   ```
   MySQL equivalent:
   ```sql
   SET SESSION sql_safe_updates = 1;
   START TRANSACTION;
   SELECT count(*) AS affected FROM orders WHERE status = 'pending' AND created_at < '2027-01-01';
   UPDATE orders SET status = 'cancelled'
   WHERE status = 'pending' AND created_at < '2027-01-01' ORDER BY id LIMIT 1000;
   -- check ROW_COUNT() equals the preview (or the batch size)
   ROLLBACK;
   ```
   `sql_safe_updates` is a speed bump against forgotten `WHERE` clauses, not protection against a wrong-but-indexed predicate. Add `ORDER BY` to every `UPDATE ... LIMIT`.
4. **Scripts fail closed.** PostgreSQL: `psql -v ON_ERROR_STOP=1 --single-transaction -f fix.sql` (the `-1` flag rolls back the whole script on any error; it cannot be combined with `CREATE INDEX CONCURRENTLY`, `VACUUM`, or `CREATE DATABASE`). MySQL batch mode stops at the first error unless `--force` is passed; never use `--force` for data fixes. Shell scripts start with `set -euo pipefail` and check exit codes. Add an environment guard so a script refuses to run against the wrong database:
   ```sql
   -- PostgreSQL: abort unless connected to the intended database
   DO $$
   BEGIN
     IF current_database() <> 'appdb_staging' THEN
       RAISE EXCEPTION 'refusing to run in database %', current_database();
     END IF;
   END $$;
   ```
5. **Bound destructive statements.** Delete and update in batches (1,000 to 5,000 rows) by primary key, committing between batches and watching replication lag. PostgreSQL does not accept `LIMIT` directly in `DELETE`/`UPDATE`; use a key subquery:
   ```sql
   DELETE FROM sessions
   WHERE id IN (
     SELECT id FROM sessions WHERE expires_at < now() ORDER BY id LIMIT 2000
   );
   ```
6. **Prefer soft delete and rename before drop.** Add `deleted_at` and filter live rows with partial indexes (PostgreSQL `WHERE deleted_at IS NULL`); for tables and columns, rename to `..._deprecated_YYYYMMDD` and drop only after a retention window and a fresh backup. Never combine "code stops using it" and "drop it" in the same release.
7. **Backup before anything destructive, and verify the restore.** A dump that has never been restored is not a backup. Take a fresh backup after significant changes. For destructive DDL (`DROP`, `TRUNCATE`, type narrowing) require an explicit backup, approval, and documented rollback.
8. **Protect credentials and transport.** TLS for database connections (`sslmode=verify-full` with a CA; MySQL `--ssl-mode=VERIFY_IDENTITY --ssl-ca=...`), encrypted backups, restricted backup storage, credentials in a secret manager or mode-`0600` files (`~/.pgpass`, `--defaults-extra-file`), never in git, command lines, or CI logs. Rotate a credential the moment it leaks.
9. **Minimize, mask, and expire exported data.** Export only the columns and rows needed; mask or hash PII in non-production copies (for example `pg_dump` excluding sensitive tables, or an anonymization extension/tool); never paste production dumps into tickets, chat, or AI tools; set a retention date and delete exports when done. Test data should be generated or masked, not copied raw from production.
10. **Audit and monitor.** Log DDL and privileged activity (`log_statement = 'ddl'`, `pgaudit`, MySQL general/audit logs), record who ran which change with a change ticket, and alert on schema changes, mass deletes or updates, long transactions, disk usage above 80 percent, WAL/binlog growth, failed backups, and replication slots retaining WAL.
11. **Cap resources and retain data deliberately.** Set `statement_timeout` (PostgreSQL) and `max_execution_time` (MySQL) on application and analyst roles, `idle_in_transaction_session_timeout`, `lock_timeout` for DDL, and sane `work_mem`/`tmp_table_size`. Add retention jobs for logs, events, sessions, and partitions; drop old partitions instead of deleting millions of rows; keep backups on separate storage from the database.
12. **Make SQL changes reviewable.** SQL pull requests include the exact statements, expected row counts, the rollback plan, and a second reviewer for production; high-risk work is paired. Test on a restored copy or staging first, never directly on production.

### Alternatives and trade-offs

- **Read-only replica for analytics and ad-hoc queries**: removes write risk on the primary and spreads load, but lags behind (stale answers) and still needs PII controls. A replica is not a backup.
- **Manual runbook with peer review vs migration tool vs approval workflow**: manual is flexible but error-prone; a migration tool with versioned files and review adds repeatability; an approval/break-glass workflow (time-boxed elevated role, ticket reference, audit trail) adds the strongest guardrails at the cost of speed. Match the process to the blast radius.
- **Soft delete vs hard delete**: soft delete makes mistakes reversible, but every query must filter `deleted_at IS NULL`, indexes grow, and privacy erasure still requires a real hard delete or anonymization job.
- **Database-enforced guardrails vs client-side habits**: read-only roles, `sql_safe_updates`, and timeouts are enforced by the server and survive any client; `ROLLBACK` rehearsals and previews depend on discipline. Use both, and remember a superuser bypasses most guardrails.
- **Masked exports vs a masked staging database**: per-export masking is quick and targeted; a dedicated masked staging refresh pipeline is safer for whole teams but costs tooling and maintenance.
- **Partitioned tables for retention**: dropping an old partition is instant and avoids mass `DELETE`, but queries must include the partition key and new partitions must be created ahead of time.

## Verify the fix

- **After a write**: the affected-row count matches the preview (`UPDATE 37` / `ROW_COUNT()`); a follow-up `SELECT count(*)` of the expected state matches; constraints are valid (`SELECT conname, convalidated FROM pg_constraint WHERE NOT convalidated;` returns nothing); no orphaned children (`SELECT count(*) FROM orders o LEFT JOIN customers c ON c.id = o.customer_id WHERE c.id IS NULL;` returns `0`); the application smoke test passes.
- **Guardrails actually work**: attempt a `DELETE` without `WHERE` as the application or analyst role and confirm it is rejected (permission denied, read-only transaction, or MySQL error 1175); confirm a plaintext connection is refused when TLS is enforced; confirm the latest backup restores into a scratch database and passes the verification checklist.
- **Disk and retention**: `df -h` stays below the alert threshold; the retention job drops or archives old partitions/logs on schedule; `pg_ls_waldir()` or `SHOW BINARY LOGS` shows bounded growth; no inactive replication slots retain WAL indefinitely.
- **Audit trail**: a test change appears in the audit log with the correct user and timestamp, and alerts fire for mass updates/deletes and schema changes.

## Rollback and aftercare

- Open transaction → `ROLLBACK`. Running statement → cancel it. Committed mistake → stop writes, restore to a new instance, verify, switch, and keep the damaged copy until the new instance is confirmed.
- If personal data was exposed or lost, follow the incident and breach-notification process; preserve logs and evidence, and do not delete the affected systems.
- Run a blameless postmortem focused on which guardrail was missing: environment check, read-only default, preview and transaction rehearsal, backup freshness, review, or alerting. Add the concrete guardrail or test that would have caught the mistake, update the runbook, and share the lesson with the team.
- Rotate any credential that appeared in a script, log, screenshot, or ticket. Delete exports that are past their retention date. Re-run a restore drill after changing backup tooling.

## Common mistakes

- Running `UPDATE`/`DELETE` without a `WHERE`, or trusting an `OR`/`AND` precedence you did not parenthesize.
- Using a shared superuser for day-to-day queries, or leaving the app role with `ALL PRIVILEGES` because it was convenient once.
- Testing a write with `COMMIT` instead of `ROLLBACK`, or leaving `autocommit` on for a multi-statement fix.
- Running one giant `DELETE`/`UPDATE` in a single transaction to "finish quickly"; locks, WAL/binlog spikes, and replica lag follow.
- Running `TRUNCATE` or `DROP` on MySQL expecting it to roll back, or restoring over production in place.
- Treating `sql_safe_updates` as full protection; it only checks for a key in the `WHERE` clause.
- Copying production dumps to a laptop or pasting rows into chat, tickets, or an AI assistant.
- Writing dumps to the database disk and filling it; deleting `pg_wal` or binlogs by hand to recover space.
- Skipping the backup because "it's a small change", or never testing that the backup restores.
- Letting every app replica run migrations at startup, or leaving a script with a hardcoded production URL and no environment check.
- Ignoring `ON DELETE CASCADE` and triggers until child data disappears.

## Official documentation

- [PostgreSQL documentation](https://www.postgresql.org/docs/) — official SQL, server configuration, backup and locking reference.
- [MySQL documentation](https://dev.mysql.com/doc/) — official MySQL server, client and replication guides.
- [Redis documentation](https://redis.io/docs/latest/) — official Redis commands, persistence and memory guidance.

## Related pages

- [Backups and restore verification](./backups-restore-verification.md)
- [Migrations and safe rollback](./migrations-safe-rollback.md)
- [Transactions, locks, and deadlocks](./transactions-locks-deadlocks.md)
- [Database connections: auth, TLS, and charset errors](./connection-auth-tls-charset.md)
- [Redis operations and memory issues](./redis-operations-memory.md)
- [CSV, JSON, and encoding pipelines](./csv-json-encoding-pipelines.md)
