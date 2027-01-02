---
title: "Migrations and safe rollback"
domain: data
tags: [postgresql, mysql, migration, ddl, schema-change, rollback, expand-contract, zero-downtime, backfill, lock-timeout, flyway, alembic, liquibase]
symptoms:
  - "Migration takes a table lock and blocks traffic"
  - "ALTER TABLE or CREATE INDEX stuck behind a long transaction"
  - "Migration failed halfway and the database is in an unknown state"
  - "Flyway checksum mismatch or Liquibase validation failed"
  - "Adding a NOT NULL column or an index causes downtime"
  - "Need to roll back a migration without losing data"
  - "Backfill updates millions of rows and bloats WAL or binlog"
  - "Two app replicas ran migrations at the same time"
  - "schema_migrations is dirty and migrations will not run"
risk: high
---

# Migrations and safe rollback

## When to use

Use this page when planning a schema or data change on PostgreSQL (15 through 19) or MySQL (8.4 LTS, 9.7 LTS), when a migration is blocking traffic, when a migration failed partway and the database state is unclear, or when you need a rollback plan that does not lose data. It covers expand/contract releases, online DDL options, batched backfills, migration locking, tool recovery steps, and when to prefer a forward fix over a down migration.

## 30-second triage

1. Check whether the migration is blocking live traffic right now:
   ```sql
   -- PostgreSQL: blocked sessions and the PIDs blocking them
   SELECT pid, state, wait_event_type, wait_event, pg_blocking_pids(pid) AS blocked_by,
          now() - xact_start AS xact_age, left(query, 80) AS query
   FROM pg_stat_activity
   WHERE cardinality(pg_blocking_pids(pid)) > 0;
   ```
   ```sql
   -- MySQL: metadata lock waits (DDL vs open transactions)
   SELECT waiting_pid, waiting_query, blocking_pid, blocking_query, waiting_lock_duration
   FROM sys.schema_table_lock_waits;
   ```
   A waiting `ALTER TABLE`/`CREATE INDEX` on PostgreSQL queues an `ACCESS EXCLUSIVE` request, and new queries queue behind it, so a busy table can freeze even before the DDL starts. On MySQL the same happens with metadata locks.
2. Decide whether to cancel the migration statement or let it finish. Cancel the statement, not the database:
   ```sql
   -- PostgreSQL: cancels the statement; inside a transaction, the transaction rolls back
   SELECT pg_cancel_backend(12345);
   -- MySQL: cancels the running statement (prefer KILL QUERY over KILL for DDL)
   KILL QUERY 12345;
   ```
   **DANGER:** `KILL <id>` on MySQL during an `ALGORITHM=COPY` rebuild can leave cleanup work; prefer `KILL QUERY` and watch the error log. On PostgreSQL, `CREATE INDEX CONCURRENTLY` is not transactional and leaves an INVALID index when cancelled or failed.
3. Establish the real state before retrying anything:
   - What does the migration history table say? Flyway `flyway_schema_history`, Liquibase `DATABASECHANGELOG`, Alembic `alembic_version`, Rails/Django `schema_migrations`/`django_migrations`, golang-migrate `schema_migrations`, Prisma `_prisma_migrations`.
   - What does the actual schema say? `\d+ table` (PostgreSQL) or `SHOW CREATE TABLE table\G` (MySQL).
   - Never rerun a migration until those two agree. PostgreSQL DDL is transactional and rolls back cleanly inside a transaction; MySQL DDL causes an implicit commit and does **not** roll back.

## Stop the bleeding

- If a DDL is waiting in the lock queue behind a long transaction, terminate the **blocking transaction**, not the DDL, so traffic can move again. Preview first, then:
  ```sql
  -- PostgreSQL: DANGER: terminates the blocking session and rolls back its transaction
  SELECT pg_terminate_backend(pid)
  FROM pg_stat_activity
  WHERE pid = ANY (pg_blocking_pids(<waiting_ddl_pid>));
  ```
  MySQL: identify `blocking_pid` in `sys.schema_table_lock_waits`, then `KILL <blocking_pid>;` (**DANGER:** rolls back that transaction).
- If the migration itself is the problem and is still running, cancel it with `pg_cancel_backend` / `KILL QUERY` and set a short lock timeout before retrying: PostgreSQL `SET lock_timeout = '3s';`, MySQL `SET SESSION lock_wait_timeout = 5;`.
- If a migration failed partway:
  - **PostgreSQL**: if the migration ran inside a transaction (most tools do), the whole migration rolled back; confirm with `\d` and the history table. If it ran outside a transaction (for example `CREATE INDEX CONCURRENTLY`), look for leftover objects and invalid indexes.
  - **MySQL**: inspect every statement's effect with `SHOW CREATE TABLE`; a multi-statement migration file can be half applied. Apply the missing pieces manually or restore the pre-migration snapshot; do not rerun the file blindly.
  - If data was deleted or corrupted, stop application writes and follow the restore runbook in [Backups and restore verification](./backups-restore-verification.md) instead of making more changes.
- Before any destructive migration (`DROP`, `TRUNCATE`, type narrowing), take and verify a backup or snapshot. If you skipped that, stop and take one now before continuing.

## Root cause and investigation

#### PostgreSQL DDL locking

- Most `ALTER TABLE` forms take `ACCESS EXCLUSIVE` and block reads and writes: `ALTER COLUMN TYPE` (rewrites the table unless the type change is binary-coercible, such as `varchar(50)` to `varchar(100)` or `varchar(n)` to `text`), adding a column with a volatile default, `ADD CONSTRAINT ... CHECK`/`FOREIGN KEY` without `NOT VALID`, and `SET NOT NULL` when no validated `CHECK (col IS NOT NULL)` exists.
- Fast or lighter forms: `ADD COLUMN` with no default or a non-volatile default is metadata-only since PostgreSQL 11; `DROP COLUMN` is metadata-only; `ADD CONSTRAINT ... NOT VALID` takes a brief lock and `VALIDATE CONSTRAINT` scans with `SHARE UPDATE EXCLUSIVE` (reads and writes continue); `CREATE INDEX CONCURRENTLY` allows reads and writes but cannot run inside a transaction block and leaves an invalid index if it fails.
- Check index build progress and invalid indexes:
  ```sql
  SELECT pid, phase, tuples_done, tuples_total
  FROM pg_stat_progress_create_index;
  SELECT c.relname AS index_name
  FROM pg_index i JOIN pg_class c ON c.oid = i.indexrelid
  WHERE NOT i.indisvalid;
  ```
- Lock queue: always set `SET lock_timeout = '3s';` (or `'5s'`) in the same session before DDL, so the statement fails fast and can be retried instead of sitting in the queue and blocking every new query on the table. Set it per session or per role (`ALTER ROLE app SET lock_timeout = '3s';`), not per table.

#### MySQL DDL locking

- Always write `ALGORITHM` and `LOCK` explicitly so MySQL fails loudly instead of silently choosing a blocking copy: `ALTER TABLE t ..., ALGORITHM=INSTANT` or `ALGORITHM=INPLACE, LOCK=NONE`. Unsupported changes return `ERROR 1846 (0A000): ALGORITHM=INPLACE is not supported. Reason: ... Try ALGORITHM=COPY.`
- `ALGORITHM=INSTANT` (MySQL 8.0.12+ for adding a column, 8.0.29+ for adding or dropping columns in any position) changes only metadata and does not rebuild the table. The table has a limit on instant row versions; when it is reached, MySQL returns an error telling you to use `COPY`/`INPLACE`.
- `ALGORITHM=INPLACE, LOCK=NONE` supports creating and dropping secondary indexes and some column changes (for example extending `VARCHAR` without crossing the 255-byte length-prefix boundary) while concurrent DML continues. Concurrent changes are buffered up to `innodb_online_alter_log_max_size`; overflow fails with `ERROR 1799 (HY000): Creating index ... required more than 'innodb_online_alter_log_max_size' bytes of modification log.`
- `ALGORITHM=COPY` rebuilds the table and blocks writes (reads usually continue). Avoid it on large busy tables; use `pt-online-schema-change` or `gh-ost` when native DDL cannot run online.
- Metadata locks: DDL waits for every open transaction that touched the table, limited by `lock_wait_timeout` (default one year). Set `SET SESSION lock_wait_timeout = 5;` before DDL. MySQL DDL commits implicitly and cannot be rolled back, so keep each migration small and verify the schema after a failure.

#### Expand/contract (parallel change)

Never let code and schema deploys break each other in either order. Use a sequence:

1. **Expand**: add the new nullable column or new table; keep the old one. On PostgreSQL this is metadata-only (`ALTER TABLE users ADD COLUMN email_address text;`); on MySQL use `ALGORITHM=INSTANT`.
2. **Dual write**: deploy code that writes both old and new columns and reads the new one with a fallback to the old one. If code cannot dual-write during backfill, add a temporary trigger to keep the new column in sync.
3. **Backfill**: copy old values into the new column in batches (see below) and verify that no rows are left (`SELECT count(*) FROM users WHERE email_address IS NULL;` returns `0` or the expected exceptions).
4. **Constrain**: add indexes and constraints. For `NOT NULL`, first add and validate a check constraint, then set the column `NOT NULL` (PostgreSQL 12+ can use the validated check without a full scan); for uniqueness, build the index concurrently, then attach it:
   ```sql
   CREATE UNIQUE INDEX CONCURRENTLY users_email_address_uq ON users (email_address);
   ALTER TABLE users ADD CONSTRAINT users_email_address_uq UNIQUE USING INDEX users_email_address_uq;
   ```
5. **Switch**: deploy code that reads and writes only the new column.
6. **Contract**: in a later release, rename the old column or table (`ALTER TABLE users RENAME COLUMN email TO email_deprecated_20270102;`, MySQL `RENAME TABLE`), wait a retention window, then drop it after a fresh backup.

#### Batched backfills

A single `UPDATE` over millions of rows holds locks, generates a huge WAL/binlog burst, bloats undo logs (MySQL) or dead tuples (PostgreSQL), and delays replication. Backfill in primary-key order, one small transaction per batch, and throttle:

```bash
while true; do
  rows=$(psql "$DATABASE_URL" -v ON_ERROR_STOP=1 -Atc "
    WITH batch AS (
      SELECT id FROM users WHERE email_address IS NULL ORDER BY id LIMIT 5000 FOR UPDATE SKIP LOCKED
    )
    UPDATE users u SET email_address = u.email
    FROM batch WHERE u.id = batch.id
    RETURNING 1" | wc -l)
  echo "updated $rows rows"
  [ "$rows" -eq 0 ] && break
  sleep 0.2
done
```

For MySQL, repeat a bounded single-table update from the application or shell: `UPDATE users SET email_address = email WHERE email_address IS NULL ORDER BY id LIMIT 5000;` until `ROW_COUNT()` is 0. Watch replication lag during the backfill: PostgreSQL `SELECT now() - pg_last_xact_replay_timestamp() AS lag FROM pg_stat_replication;` on the primary or replica; MySQL `SHOW REPLICA STATUS\G` (`Seconds_Behind_Source`; MySQL 8.0.22+). Pause or reduce batch size if lag grows.

#### Migration locking and tool state

- Run migrations from exactly one place (a release job, a Kubernetes Job, a CI step), not from every application replica at boot. Two concurrent migrators can both see "pending" and race.
- Database-level locks help when the tool does not provide one: PostgreSQL `SELECT pg_advisory_lock(987654321);` held on the migration connection (released at disconnect); MySQL `SELECT GET_LOCK('app_migrate', 10);` (session-scoped, release with `RELEASE_LOCK`). Flyway and Liquibase take their own lock tables (`flyway_schema_history` uses a table lock; Liquibase uses `DATABASECHANGELOGLOCK`).
- Tool-specific recovery:
  - **Flyway**: `flyway info` shows state. A failed migration blocks `migrate`; fix the schema manually and run `flyway repair` (it updates checksums and removes failed history entries; **DANGER:** it does not repair the database, so only run it after you have verified the schema). A checksum mismatch means an applied migration file was edited: restore the original file and add a new migration instead.
  - **Liquibase**: `liquibase status`; a stuck lock is cleared with `liquibase release-locks` (or by resetting `DATABASECHANGELOGLOCK` after confirming no migration is running).
  - **Alembic**: `alembic current`, `alembic history`, `alembic downgrade -1`, `alembic upgrade head`. Use `alembic stamp <rev>` only when the schema already matches that revision.
  - **Django**: `python manage.py showmigrations`; roll back to a named migration with `python manage.py migrate app 0001`; `--fake` only when the schema is already in sync.
  - **Rails**: `bin/rails db:migrate:status`, `bin/rails db:rollback STEP=1` or `bin/rails db:migrate VERSION=20261231000000`.
  - **golang-migrate**: a dirty `schema_migrations` row blocks migrations; after fixing the database manually, `migrate force <version>` (**DANGER:** marks the version clean without changing the schema).
  - **Prisma**: `prisma migrate status`; after manual repair, `prisma migrate resolve --rolled-back <name>` or `--applied <name>`.

#### Rollback strategy

- Prefer a **forward fix** (a new migration) when the original migration dropped, truncated, or transformed data. Down migrations are safe only when lossless and tested.
- Every migration PR should name its rollback path: down script, rename-back, snapshot restore, or compensating migration. Rehearse `up`, `down`, and `up` again on a production-sized copy in staging.
- Destructive changes need two releases: stop reading/writing the object first, rename it (reversible), wait a retention window, and only then drop it. Keep a verified backup until the retention window ends.
- PostgreSQL: keep each migration in a transaction when possible; put `CREATE INDEX CONCURRENTLY` and `VACUUM` in separate, non-transactional migrations. MySQL: no transactional DDL, so make migrations small and inspect the schema after any failure.

## Solutions

### Safe default

1. Write the migration as expand/contract phases; separate schema DDL from data backfill into different migrations.
2. Rehearse on a production-sized copy restored from the latest backup; measure lock duration, total duration, replication lag, and disk growth.
3. Take a verified backup or snapshot and record the current migration version before touching production.
4. Set timeouts on the migration session: PostgreSQL `SET lock_timeout = '3s'; SET statement_timeout = '0';` (allow the DDL itself to finish once it gets the lock); MySQL `SET SESSION lock_wait_timeout = 5;`.
5. Use online DDL: PostgreSQL `CREATE INDEX CONCURRENTLY`, `ADD CONSTRAINT ... NOT VALID` then `VALIDATE CONSTRAINT`; MySQL `ALGORITHM=INSTANT` for column metadata changes and `ALGORITHM=INPLACE, LOCK=NONE` for secondary indexes.
6. Run the migration once, from one job, while watching lock waits and replication lag. Pause and cancel if traffic stalls or lag spikes.
7. Backfill in batches; verify `count(*)` of unconverted rows is zero and spot-check values.
8. Deploy code in the order the expand/contract plan requires, verify with smoke tests, then contract in a later release.
9. After the migration succeeds, take a fresh backup so the latest restore point matches the new schema.

### Alternatives and trade-offs

- **Maintenance window**: the simplest option for small applications or tables; no online DDL complexity, but users see downtime and a failed migration still needs a rollback plan.
- **External online schema-change tools** (`pt-online-schema-change`, `gh-ost`): copy the table, replay changes, and cut over with throttling; `pt-osc` uses triggers and needs free disk roughly the table size plus a swap of table names; `gh-ost` reads the binlog (requires row-based logging and a replica) and is triggerless. Both are extra moving parts with cleanup needed after a failure.
- **Logical replication / blue-green rewrite**: build a new table or database with the target schema, copy data and stream changes (PostgreSQL logical replication, Debezium), verify, then switch reads and writes. Highest effort and time, lowest risk for large table rewrites and type changes.
- **Temporary triggers during backfill**: keep the new column updated for rows modified after the backfill passes them; correct and native, but adds write overhead and must be dropped afterwards.
- **`pg_repack` / `OPTIMIZE TABLE` / `VACUUM FULL`**: reclaim bloat after big changes. `VACUUM FULL` takes `ACCESS EXCLUSIVE` and blocks the table; `pg_repack` works online but needs space and triggers; MySQL `OPTIMIZE TABLE` rebuilds and blocks writes.
- **Versioned views for renames**: keep the old column name as a view or generated column while clients migrate; adds indirection and must be cleaned up later.

## Verify the fix

- Migration tool reports success: `flyway info` / `liquibase status` / `alembic current` shows the new version with no failed or pending entries; `schema_migrations` has no dirty flag.
- Schema matches the intent: `\d+ table` or `SHOW CREATE TABLE table\G`; PostgreSQL `SELECT conname, convalidated FROM pg_constraint WHERE NOT convalidated;` returns no rows; `SELECT count(*) FROM pg_index WHERE NOT indisvalid;` returns `0`.
- No migration still running or waiting: PostgreSQL `SELECT pid, state, wait_event_type, left(query, 60) AS query FROM pg_stat_activity WHERE query ILIKE 'ALTER TABLE%' OR query ILIKE 'CREATE INDEX%';`; MySQL `SHOW FULL PROCESSLIST;` shows no `Waiting for table metadata lock`.
- Data checks: `SELECT count(*) FROM users WHERE email_address IS NULL;` returns `0` (or the expected exceptions); row counts match before and after; application smoke tests pass; PostgreSQL replication lag and MySQL `Seconds_Behind_Source` return to baseline.
- Backup freshness: the post-migration backup exists, its checksum matches, and a test restore of it succeeds.

## Rollback and aftercare

- **Failed inside a transaction (PostgreSQL)**: the migration rolled back automatically. Fix the migration file in a new migration (do not edit applied files), cancel any leftover lock, and rerun. For a failed `CREATE INDEX CONCURRENTLY`, drop the invalid index with `DROP INDEX CONCURRENTLY` and retry.
- **Failed with partial effects (MySQL, or non-transactional PostgreSQL migrations)**: compare the history table with `SHOW CREATE TABLE` / `\d`, repair the missing or extra objects manually, then tell the tool the state is resolved (`flyway repair`, `prisma migrate resolve`, `migrate force`, or a manual history row update). Restore the snapshot if the state is uncertain.
- **Code rollback order**: deploy the previous application version first (it must still work against the expanded schema), then roll back the data/schema with a down migration, rename-back, or snapshot restore. Rolling back the schema while new code is live causes errors.
- **Aftercare**: treat applied migration files as immutable; add the migration checklist (backup, lock timeouts, online DDL, rollback path, rehearsal) to the PR template; test restore plus migrations in CI; monitor lock waits during deploys; remove temporary triggers and deprecated columns after the retention window; take a fresh backup after every schema change.

## Common mistakes

- Letting every application replica run migrations at startup; concurrent migrators race and duplicate DDL.
- Editing an already-applied migration file, causing checksum or validation failures in Flyway and Liquibase.
- Backfilling millions of rows in one `UPDATE` transaction; locks, WAL/binlog spikes, undo bloat, and replication lag follow.
- Running `ALTER TABLE` without `lock_timeout` (PostgreSQL) or `lock_wait_timeout` (MySQL), so the DDL sits in the lock queue and blocks the whole table.
- Adding a `NOT NULL` column with a volatile default, or adding a `CHECK`/foreign key constraint without `NOT VALID`, on a large table.
- Plain `CREATE INDEX` on a busy PostgreSQL table, or `CREATE INDEX CONCURRENTLY` inside a transaction block.
- Running `flyway repair`, `migrate force`, or `--fake` without fixing the actual schema; the history table then lies.
- Assuming MySQL DDL rolls back: it commits implicitly, including `TRUNCATE`, `DROP`, and `RENAME TABLE`.
- Dropping a column or table in the same release that stopped using it, with no rename phase, no backup, and no tested restore.
- Forgetting to resync sequences after a data migration: PostgreSQL `SELECT setval(pg_get_serial_sequence('users','id'), (SELECT max(id) FROM users));`, MySQL `ALTER TABLE users AUTO_INCREMENT = <max+1>;`.

## Official documentation

- [PostgreSQL documentation](https://www.postgresql.org/docs/) — official SQL, server configuration, backup and locking reference.
- [MySQL documentation](https://dev.mysql.com/doc/) — official MySQL server, client and replication guides.
- [Redis documentation](https://redis.io/docs/latest/) — official Redis commands, persistence and memory guidance.

## Related pages

- [Slow queries: EXPLAIN, query plans, and indexes](./slow-queries-explain-indexes.md)
- [Transactions, locks, and deadlocks](./transactions-locks-deadlocks.md)
- [Backups and restore verification](./backups-restore-verification.md)
- [Data safety rules](./data-safety-rules.md)
