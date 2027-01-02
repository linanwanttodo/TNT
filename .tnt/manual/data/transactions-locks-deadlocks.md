---
title: "Transactions, locks, deadlocks, and duplicate keys"
domain: data
tags: [postgresql, mysql, transactions, locking, deadlock, duplicate-key, isolation, mvcc, upsert, lock-wait, skip-locked]
symptoms:
  - "ERROR: deadlock detected"
  - "ERROR 1213 (40001): Deadlock found when trying to get lock; try restarting transaction"
  - "ERROR 1205 (HY000): Lock wait timeout exceeded; try restarting transaction"
  - "ERROR: could not serialize access due to concurrent update"
  - "ERROR: duplicate key value violates unique constraint"
  - "ERROR 1062 (23000): Duplicate entry ... for key ..."
  - "Queries hang waiting for a lock and requests pile up"
  - "idle in transaction sessions holding locks"
  - "ALTER TABLE or CREATE INDEX never finishes while the app runs"
  - "Duplicate rows appear under concurrent requests despite a SELECT check"
risk: high
---

# Transactions, locks, deadlocks, and duplicate keys

## When to use

Use this page when queries block each other on PostgreSQL (15 through 19) or MySQL (8.4 LTS, 9.7 LTS), when you see deadlock or lock-wait errors, when `idle in transaction` sessions hold locks, when `ALTER TABLE` or `CREATE INDEX` stalls behind application traffic, or when concurrent requests create duplicate rows. It explains how to find the blocking session, read deadlock evidence, choose the right lock or isolation setting, and add a retry wrapper. Queries that are slow without contention are covered in [Slow queries, EXPLAIN, and indexes](./slow-queries-explain-indexes.md).

## 30-second triage

1. Classify the failure from the error text:
   - `deadlock detected` (PostgreSQL, SQLSTATE `40P01`) or `ERROR 1213 (40001)` (MySQL) → two transactions waited on each other; one was rolled back. Go to Investigation A/B and add retries.
   - `Lock wait timeout` / `ERROR 1205` or a query that hangs with no error → one transaction is waiting on another. Find the blocker now.
   - `duplicate key` (SQLSTATE `23505`) or `ERROR 1062` → a unique constraint caught a race or bad data. Go to Investigation D.
   - `could not serialize access` (SQLSTATE `40001`) → serialization failure under `REPEATABLE READ`/`SERIALIZABLE`; retry the transaction.
2. Find who is waiting on whom:
   ```sql
   -- PostgreSQL: waiting sessions and the PIDs blocking them
   SELECT pid, usename, state, wait_event_type, wait_event,
          pg_blocking_pids(pid) AS blocked_by,
          now() - xact_start AS xact_age, left(query, 80) AS query
   FROM pg_stat_activity
   WHERE cardinality(pg_blocking_pids(pid)) > 0;
   ```
   ```sql
   -- MySQL: InnoDB row lock waits
   SELECT waiting_pid, waiting_query, blocking_pid, blocking_query,
          wait_age, locked_table, waiting_lock_mode, blocking_lock_mode
   FROM sys.innodb_lock_waits;
   ```
3. Follow `blocked_by` / `blocking_pid` to the root blocker (a session that is not itself waiting). Usually it is `idle in transaction`, a long batch update, or a DDL statement waiting on an open transaction. Check the blocker's `state`, `xact_age`, and last query before acting.

## Stop the bleeding

- Fix the **blocker**, not the waiting sessions. Cancelling waiters leaves the lock held and the next request simply queues in the same place.
- Cancel the blocker's statement, then end its transaction if it stays open:
  ```sql
  -- PostgreSQL: cancel the current statement only
  SELECT pg_cancel_backend(12345);
  -- DANGER: terminates the session and rolls back its open transaction
  SELECT pg_terminate_backend(12345);
  ```
  ```sql
  -- MySQL: cancel the current statement, then the connection if needed
  KILL QUERY 12345;
  -- DANGER: kills the connection and rolls back its transaction
  KILL 12345;
  ```
  Preview the target PID in `pg_stat_activity` or `information_schema.processlist` first. `sys.innodb_lock_waits` includes ready-made `sql_kill_blocking_query` and `sql_kill_blocking_connection` columns; read them before running them.
- Clear `idle in transaction` sessions that are stuck past a threshold (for example 5 minutes) after confirming they are not an expected batch:
  ```sql
  -- PostgreSQL: preview first, then terminate with the same WHERE clause
  SELECT pid, usename, application_name, now() - state_change AS idle_for, left(query, 60) AS last_query
  FROM pg_stat_activity
  WHERE state = 'idle in transaction' AND now() - state_change > interval '5 minutes';
  ```
- Do **not** restart the database to clear a lock wait: that rolls back every live transaction and triggers crash recovery. Do **not** disable InnoDB deadlock detection (`innodb_deadlock_detect = OFF`): deadlocks then hang until `innodb_lock_wait_timeout` instead of failing fast. **DANGER:** both turn a local slowdown into a wider outage.
- Preserve evidence before it rotates: copy the PostgreSQL log lines around `deadlock detected`, and run `SHOW ENGINE INNODB STATUS\G` on MySQL to capture `LATEST DETECTED DEADLOCK`.

## Root cause and investigation

#### How the two engines lock

- **PostgreSQL** takes row-level locks for `UPDATE`, `DELETE`, and `SELECT ... FOR UPDATE`/`FOR SHARE`. Table-level locks come from DDL (`ALTER TABLE`, `CREATE INDEX`, `VACUUM`, `LOCK TABLE`). A waiting `ALTER TABLE` queues an `ACCESS EXCLUSIVE` request; new readers and writers then queue behind it, so one long transaction can freeze a whole table's traffic even though the DDL has not started. Inspect locks with `pg_locks` and `pg_blocking_pids()`:
  ```sql
  SELECT l.pid, l.locktype, l.relation::regclass AS relation, l.mode, l.granted,
         a.state, now() - a.xact_start AS xact_age, left(a.query, 70) AS query
  FROM pg_locks l
  JOIN pg_stat_activity a USING (pid)
  WHERE NOT l.granted
     OR a.pid IN (SELECT unnest(pg_blocking_pids(p.pid)) FROM pg_stat_activity p)
  ORDER BY l.granted, xact_age DESC;
  ```
  Rows with `locktype = 'transactionid'` and a null `relation` are row-lock waits on a specific transaction; the `pg_blocking_pids` query above is usually easier to read.
- **MySQL InnoDB** takes row locks for `UPDATE`, `DELETE`, and `SELECT ... FOR UPDATE`/`FOR SHARE`. Under the default `REPEATABLE READ`, locking reads and range DML also take gap and next-key locks, which can block inserts into ranges that do not exist yet. Metadata locks (MDL) protect table definitions: DDL waits for every open transaction that touched the table, and new queries wait behind the DDL. Row lock waits are limited by `innodb_lock_wait_timeout` (default 50 seconds); metadata lock waits are limited by `lock_wait_timeout` (default 31536000 seconds, one year), which is why an `ALTER TABLE` can hang forever behind an idle transaction. Inspect current waits with:
  ```sql
  SELECT * FROM sys.innodb_lock_waits\G
  SELECT * FROM performance_schema.data_lock_waits;
  SELECT * FROM performance_schema.data_locks WHERE lock_status = 'WAITING';
  SELECT * FROM information_schema.innodb_trx ORDER BY trx_started;
  SELECT * FROM sys.schema_table_lock_waits;
  ```
  In `data_locks`, `LOCK_TYPE = 'RECORD'` is a row-level lock; `LOCK_MODE` shows `X,REC_NOT_GAP` (record only), `X,GAP` (gap lock), `X` (next-key lock), and `X,INSERT_INTENTION` (an insert waiting on a gap lock held by someone else).

#### Isolation levels and what they change

- **PostgreSQL** defaults to `READ COMMITTED`: each statement gets a fresh snapshot. If an `UPDATE` waits on a concurrent update, it re-evaluates the `WHERE` clause against the latest row version after the wait (safe for `SET counter = counter + 1`, surprising for conditional updates). `REPEATABLE READ` uses one snapshot per transaction and raises `could not serialize access due to concurrent update` (`40001`) when a row changed; `SERIALIZABLE` adds predicate locking and also aborts with `40001`. Check with `SHOW transaction_isolation;`.
- **MySQL** defaults to `REPEATABLE READ`: plain `SELECT` reads a consistent MVCC snapshot, while locking reads and DML use next-key locks to prevent phantoms. `READ COMMITTED` removes gap locks for most locking reads (fewer deadlocks, better concurrency), requires row-based binary logging, and can break statement-based replication. Check with `SELECT @@transaction_isolation;`.
- Set isolation per session or transaction when needed: `SET SESSION CHARACTERISTICS AS TRANSACTION ISOLATION LEVEL READ COMMITTED;` (PostgreSQL), `SET SESSION TRANSACTION ISOLATION LEVEL READ COMMITTED;` (MySQL). Prefer `READ COMMITTED` plus explicit locks and retries for high-contention OLTP; keep `SERIALIZABLE` for invariants that are hard to express with locks.

#### A. PostgreSQL deadlocks

- The server logs `ERROR: deadlock detected` with `DETAIL: Process 123 waits for ShareLock on transaction 456; blocked by process 789.` plus both statements. `deadlock_timeout` (default `1s`) is how long a lock wait is allowed to run before the deadlock detector checks; `log_lock_waits = ON` logs waits longer than that even when no deadlock occurs. Count deadlocks since the last statistics reset:
  ```sql
  SELECT deadlocks FROM pg_stat_database WHERE datname = current_database();
  ```
- Typical causes: transactions touching rows in opposite order; a missing index on a `WHERE` or join column so a locking scan locks far more rows than intended; foreign key checks on unindexed columns; concurrent `INSERT ... ON CONFLICT DO UPDATE` on overlapping keys; `SELECT ... FOR UPDATE` followed by a long application step; DDL mixed with DML.
- Reconstruct the two transactions from the log and make them acquire locks in the same order, shorten them, or add the missing index.

#### B. MySQL deadlocks and lock waits

- `SHOW ENGINE INNODB STATUS\G` prints `LATEST DETECTED DEADLOCK`: the two transactions, the SQL each ran, the locks each held and waited for, and which one InnoDB chose to roll back. The output is overwritten by the next deadlock, so enable persistent logging:
  ```sql
  SET GLOBAL innodb_print_all_deadlocks = ON;   -- every deadlock goes to the error log
  ```
  Add `innodb_print_all_deadlocks = ON` to `my.cnf` to keep it across restarts.
- Common causes: opposite update order; gap-lock deadlocks from concurrent `INSERT`/`DELETE` ranges under `REPEATABLE READ`; concurrent `INSERT ... ON DUPLICATE KEY UPDATE` on the same key when the table has more than one unique index; `SELECT ... FOR UPDATE` on a non-indexed column locking every scanned row; FK checks; long transactions; DDL blocked behind open transactions (metadata lock wait, not an InnoDB deadlock).
- For a `1205` lock wait timeout, the error message names only the last statement; remember that by default (`innodb_rollback_on_timeout = OFF`) InnoDB rolls back only that statement, not the whole transaction. The application must issue `ROLLBACK` explicitly before retrying, otherwise earlier statements stay pending and keep holding locks.

#### C. Duplicate keys and upsert races

- PostgreSQL: `ERROR: duplicate key value violates unique constraint "users_email_key"` with `DETAIL: Key (email)=(a@b.com) already exists.` MySQL: `ERROR 1062 (23000): Duplicate entry 'a@b.com' for key 'users.uq_email'` (MySQL 8.0+ includes the table name in the key name).
- Causes: check-then-insert races between concurrent requests; retries of a non-idempotent request; a unique index that still includes soft-deleted rows; a case- or accent-insensitive collation where `'A@B.com'` collides with `'a@b.com'`; duplicate rows inside a bulk load; an out-of-sync auto-increment or sequence after a restore.
- The unique constraint is the only race-free guard. Keep it and handle the conflict explicitly instead of pre-checking with `SELECT`.

#### D. Retryable errors

| Engine | Error | SQLSTATE | Retry? |
| --- | --- | --- | --- |
| PostgreSQL | `deadlock detected` | `40P01` | Yes, from the start of the transaction |
| PostgreSQL | `could not serialize access` | `40001` | Yes, from the start of the transaction |
| MySQL | `Deadlock found when trying to get lock` (1213) | `40001` | Yes, from the start of the transaction |
| MySQL | `Lock wait timeout exceeded` (1205) | `HY000` | Yes, after an explicit `ROLLBACK` |

In PostgreSQL any error aborts the whole transaction until `ROLLBACK` (or a `ROLLBACK TO SAVEPOINT`), so a retry loop must roll back first. Retry the entire transaction body, not the single statement, with a bounded number of attempts (3 to 5), exponential backoff with jitter, and an idempotent body so a retry cannot double-apply side effects.

## Solutions

### Safe default

1. **Keep transactions short and deterministic.** Do not call external services, send email, or wait for user input inside a transaction. Keep one transaction to one logical unit of work.
2. **Lock rows in a consistent order.** Lock explicitly in primary-key order, then update:
   ```sql
   -- PostgreSQL: lock both rows in a stable order before changing them
   BEGIN;
   SELECT id FROM accounts WHERE id IN (101, 202) ORDER BY id FOR UPDATE;
   UPDATE accounts SET balance = balance - 50 WHERE id = 101;
   UPDATE accounts SET balance = balance + 50 WHERE id = 202;
   COMMIT;
   ```
   MySQL accepts `SELECT id FROM accounts WHERE id IN (101, 202) ORDER BY id FOR UPDATE;` too; a single `UPDATE ... WHERE id IN (...) ORDER BY id` also locks in index order. For batch work, always sort by the primary key.
3. **Index every column used by locking predicates and joins.** InnoDB locks every scanned row, and PostgreSQL foreign key checks and `FOR UPDATE` scans benefit from an index; unindexed predicates turn row locks into near-table locks.
4. **Set timeouts so waits fail fast instead of hanging.** PostgreSQL: `SET LOCAL lock_timeout = '3s'; SET LOCAL statement_timeout = '5s';` before risky work. MySQL: `SET SESSION innodb_lock_wait_timeout = 5; SET SESSION lock_wait_timeout = 5;` before DDL or batch jobs. Add `idle_in_transaction_session_timeout` to application roles on PostgreSQL: `ALTER ROLE app SET idle_in_transaction_session_timeout = '30s';`.
5. **Use upserts for create-or-update paths.**
   ```sql
   -- PostgreSQL
   INSERT INTO users (email, name) VALUES ($1, $2)
   ON CONFLICT (email) DO UPDATE SET name = EXCLUDED.name
   RETURNING id;
   ```
   `ON CONFLICT (email) DO NOTHING` returns zero rows when the row exists; check the row count instead of assuming success.
   ```sql
   -- MySQL 8.0.19+: row alias; VALUES() is deprecated
   INSERT INTO users (email, name) VALUES (?, ?) AS new
   ON DUPLICATE KEY UPDATE name = new.name;
   ```
   On MySQL, `INSERT IGNORE` downgrades duplicate key, foreign key, `NOT NULL`, and truncation errors to warnings; use it only when skipping duplicates is truly intended and inspect `SHOW WARNINGS` afterwards.
6. **Handle soft deletes without blocking reuse.** PostgreSQL: `CREATE UNIQUE INDEX users_active_email_uq ON users (email) WHERE deleted_at IS NULL;`. MySQL has no partial indexes: add `active_email VARCHAR(255) GENERATED ALWAYS AS (IF(deleted_at IS NULL, email, NULL)) STORED` and `UNIQUE KEY users_active_email_uq (active_email)`; unique indexes allow multiple `NULL` values.
7. **Retry deadlocks and serialization failures in one shared helper.** Roll back, sleep with jitter, and rerun the whole transaction:
   ```text
   for attempt in 1..5:
       try:
           BEGIN; ... work ...; COMMIT; break
       catch Deadlock | SerializationFailure | LockWaitTimeout:
           ROLLBACK
           sleep((0.05 * 2^attempt) seconds + random(0..50ms))
   else: raise the last error
   ```
8. **Process queues with `FOR UPDATE SKIP LOCKED`** (PostgreSQL 9.5+, MySQL 8.0+): `SELECT id FROM jobs WHERE status = 'queued' ORDER BY id LIMIT 10 FOR UPDATE SKIP LOCKED;` lets workers claim different rows without blocking each other. Trade-off: rows locked by another worker are skipped, which is right for queues and wrong when you must see every row.
9. **Batch large updates and deletes.** Chunk by primary key (1,000 to 5,000 rows per transaction), commit between chunks, and throttle when replication lag grows.

### Alternatives and trade-offs

- **`FOR UPDATE NOWAIT`**: fails immediately with a lock error instead of waiting; good for interactive requests that should return "busy" fast, but the caller needs a retry or fallback path.
- **Optimistic concurrency**: read a `version` column, then `UPDATE ... SET version = version + 1 WHERE id = ? AND version = ?;` and treat zero affected rows as a conflict. Avoids long-held locks across read-modify-write, but requires retries and schema support.
- **Advisory locks**: PostgreSQL `SELECT pg_advisory_xact_lock(42);` serializes a critical section and releases automatically at transaction end; MySQL `SELECT GET_LOCK('job_name', 5);` is session-scoped and is **not** released by `ROLLBACK`, only by `RELEASE_LOCK()` or disconnect. Both are coarse and easy to leak; use only for singleton jobs or global coordination.
- **`FOR NO KEY UPDATE` (PostgreSQL) or `FOR SHARE`**: weaker locks that do not block foreign key checks or concurrent readers; choose the weakest lock that still protects the invariant.
- **`READ COMMITTED` on MySQL**: removes most gap locks and reduces deadlocks for high-contention OLTP, at the cost of requiring row-based binary logging and losing phantom protection that gap locks provided. Test replication and consistency-sensitive queries before switching globally.
- **`SERIALIZABLE` isolation**: protects complex invariants without hand-written locks, but aborts more transactions under contention; pair it with the same retry helper.
- **A dedicated queue (Redis Streams, a broker) instead of `SKIP LOCKED`**: cleaner for long-running jobs, because a long job no longer holds database locks; adds another system to operate.

## Verify the fix

- Re-run the concurrency scenario or wait for a traffic window: PostgreSQL `SELECT deadlocks FROM pg_stat_database WHERE datname = current_database();` stays flat; `SELECT pid, pg_blocking_pids(pid) FROM pg_stat_activity WHERE cardinality(pg_blocking_pids(pid)) > 0;` returns no rows.
- MySQL: `SELECT * FROM sys.innodb_lock_waits;` is empty, `sys.schema_table_lock_waits` is empty, and `SHOW ENGINE INNODB STATUS\G` shows no new `LATEST DETECTED DEADLOCK` after the change.
- No stuck transactions: PostgreSQL `SELECT pid, now() - state_change AS idle_for FROM pg_stat_activity WHERE state = 'idle in transaction' ORDER BY idle_for DESC LIMIT 5;` shows nothing above the timeout; MySQL `information_schema.innodb_trx` has no long-running `trx_started`.
- Upsert and duplicate-key tests pass: concurrent create requests produce exactly one row, retries return the same row, and application logs show expected conflict handling instead of 1062/23505 errors.
- Retry metrics show bounded attempts and eventual success; lock wait timeouts stay under the alert threshold.

## Rollback and aftercare

- A terminated or deadlocked transaction was rolled back by the server. Re-run the request or job through the normal retry path, and confirm idempotency (no double charge, no duplicate insert) before replaying it manually.
- Revert isolation-level or timeout changes by resetting the session/role setting; if you switched MySQL to `READ COMMITTED`, confirm `binlog_format = ROW` and check replicas before rolling back to `REPEATABLE READ`.
- Aftercare: keep deadlock evidence on (`log_lock_waits = ON` on PostgreSQL, `innodb_print_all_deadlocks = ON` on MySQL); alert on deadlock count and lock wait timeouts; keep the retry helper as the single shared implementation; review new transactions for external calls and missing indexes; add a concurrency test for every critical flow (payments, bookings, upserts).

## Common mistakes

- Retrying without rolling back first. PostgreSQL leaves the transaction aborted; MySQL `1205` may have rolled back only the last statement while earlier statements still hold locks.
- Terminating the waiting sessions instead of the blocker, or restarting the database to "clear" a lock wait.
- Holding a transaction open while calling an HTTP API, waiting on a user, or sleeping in a job.
- Using `SELECT` then `INSERT` without a unique constraint, then treating the resulting duplicate key error as unexpected.
- Using `INSERT IGNORE` to silence every error, including foreign key and `NOT NULL` violations.
- Disabling `innodb_deadlock_detect` or setting `innodb_lock_wait_timeout` to hours.
- Running `ALTER TABLE` while long transactions are open, so the DDL lock queue freezes the table.
- Assuming MySQL `REPEATABLE READ` means reads never lock: `FOR UPDATE`, `UPDATE`, `DELETE`, and range DML take next-key and gap locks.
- Using `SKIP LOCKED` for reconciliation or batch jobs where every row must be processed.

## Official documentation

- [PostgreSQL documentation](https://www.postgresql.org/docs/) — official SQL, server configuration, backup and locking reference.
- [MySQL documentation](https://dev.mysql.com/doc/) — official MySQL server, client and replication guides.
- [Redis documentation](https://redis.io/docs/latest/) — official Redis commands, persistence and memory guidance.

## Related pages

- [Slow queries: EXPLAIN, query plans, and indexes](./slow-queries-explain-indexes.md)
- [Migrations and safe rollback](./migrations-safe-rollback.md)
- [Database connections: auth, TLS, and charset errors](./connection-auth-tls-charset.md)
- [Data safety rules](./data-safety-rules.md)
