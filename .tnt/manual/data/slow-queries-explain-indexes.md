---
title: "Slow queries: EXPLAIN, query plans, and indexes"
domain: data
tags: [postgresql, mysql, slow-query, explain, explain-analyze, index, query-plan, pg_stat_statements, performance]
symptoms:
  - "API latency spikes and one SQL statement is slow"
  - "EXPLAIN shows Seq Scan on a large table"
  - "MySQL EXPLAIN shows type ALL, Using filesort, or Using temporary"
  - "Nested Loop with high loops count or estimated rows far from actual rows"
  - "CPU, disk read, or temp files spike while queries run"
  - "A new index is not used by the planner"
  - "pg_stat_statements or slow query log shows high total execution time"
  - "Query is fast for one tenant or value and slow for another"
  - "Query plan regressed after a deploy or bulk load"
risk: medium
---

# Slow queries: EXPLAIN, query plans, and indexes

## When to use

Use this page when a specific query or a general request path is slow on PostgreSQL (15 through 19) or MySQL (8.4 LTS, 9.7 LTS), when a plan shows a full scan or a bad row estimate, when an index is ignored, or when you need to prove a query change actually helped. It covers finding the worst statements, reading `EXPLAIN` and `EXPLAIN ANALYZE` output, index design, and safe online index creation. If sessions are waiting on each other rather than doing work, go to [Transactions, locks, and deadlocks](./transactions-locks-deadlocks.md) instead.

## 30-second triage

1. Separate "slow query" from "waiting query". Check what active sessions are doing right now:
   ```sql
   -- PostgreSQL
   SELECT pid, state, wait_event_type, wait_event, now() - query_start AS query_age, left(query, 80) AS query
   FROM pg_stat_activity
   WHERE state <> 'idle'
   ORDER BY query_age DESC NULLS LAST
   LIMIT 10;
   ```
   ```sql
   -- MySQL
   SELECT id, user, host, db, command, time, state, LEFT(info, 80) AS query
   FROM information_schema.processlist
   WHERE command <> 'Sleep'
   ORDER BY time DESC
   LIMIT 10;
   ```
   A long `wait_event_type = 'Lock'` (PostgreSQL) or `Waiting for ... lock` in `state` (MySQL) means the query is blocked, not slow. Continue here only when sessions are actually executing.
2. Find the worst statements by total time, not by a single slow run: run the `pg_stat_statements` or `events_statements_summary_by_digest` query in Investigation below. A 5 ms query called 2 million times costs more than one 20-second report.
3. Reproduce the query with `EXPLAIN` (estimate only, does not run it), then `EXPLAIN ANALYZE` on a read-only statement or inside a transaction you roll back. Compare estimated rows against actual rows and look at the node with the largest actual time or row count.

## Stop the bleeding

- Cancel the one offending statement instead of restarting anything:
  ```sql
  -- PostgreSQL: cancel the current statement, keep the connection
  SELECT pg_cancel_backend(12345);
  -- DANGER: terminates the session and rolls back its open transaction
  SELECT pg_terminate_backend(12345);
  ```
  ```sql
  -- MySQL: cancel the statement, then the connection if needed
  KILL QUERY 12345;
  -- DANGER: kills the connection and rolls back its transaction
  KILL 12345;
  ```
  Replace `12345` with the `pid` or `id` from the triage query. Check the `WHERE` clause and preview before running a bulk `pg_terminate_backend`.
- Put a ceiling on runaway statements so a bad plan cannot pin the database:
  ```sql
  -- PostgreSQL: applies to new sessions of the app role
  ALTER ROLE app SET statement_timeout = '5s';
  -- MySQL: milliseconds, SELECT statements only (per session)
  SET SESSION max_execution_time = 5000;
  ```
  Per-query alternatives: PostgreSQL `SET LOCAL statement_timeout = '5s';` inside a transaction; MySQL optimizer hint `SELECT /*+ MAX_EXECUTION_TIME(5000) */ ...`.
- If a plan changed right after a bulk load, restore, or big data migration, refresh statistics before changing SQL: `ANALYZE orders;` on PostgreSQL, `ANALYZE TABLE orders;` on MySQL.
- Do not add indexes at peak traffic or run `CREATE INDEX` (without `CONCURRENTLY`) on a busy PostgreSQL table: the build blocks writes for its full duration and competes for I/O. Route heavy reporting queries to a replica and keep the slow query text, plan output, and timings as evidence.

## Root cause and investigation

#### Find the expensive statements

**PostgreSQL** — `pg_stat_statements` must be enabled with `shared_preload_libraries = 'pg_stat_statements'` in `postgresql.conf` (requires restart), then `CREATE EXTENSION IF NOT EXISTS pg_stat_statements;` in each database you query:

```sql
SELECT queryid, calls,
       round(total_exec_time::numeric, 1) AS total_ms,
       round(mean_exec_time::numeric, 2) AS mean_ms,
       rows,
       round(100.0 * shared_blks_hit / NULLIF(shared_blks_hit + shared_blks_read, 0), 1) AS hit_pct,
       left(query, 90) AS query
FROM pg_stat_statements
ORDER BY total_exec_time DESC
LIMIT 10;
```

High `total_ms` with many `calls` is the best fix target; low `hit_pct` means the query reads from disk or the cache is too small; a huge `rows` count per call means it scans far more than it returns. `pg_stat_statements_reset()` clears the stats, so do not call it casually. For one-off plans, `log_min_duration_statement = '500ms'` logs slow statements and `auto_explain` logs their plans. Always add `ORDER BY total_exec_time DESC` and inspect `mean_exec_time`, not just the worst single call.

**MySQL** — the `performance_schema` digest table is enabled by default:

```sql
SELECT LEFT(DIGEST_TEXT, 90) AS query, COUNT_STAR AS calls,
       ROUND(SUM_TIMER_WAIT / 1e12, 2) AS total_s,
       ROUND(AVG_TIMER_WAIT / 1e9, 2) AS avg_ms,
       SUM_ROWS_EXAMINED AS rows_examined,
       SUM_ROWS_SENT AS rows_sent,
       SUM_NO_INDEX_USED AS no_index
FROM performance_schema.events_statements_summary_by_digest
ORDER BY SUM_TIMER_WAIT DESC
LIMIT 10;
```

A high `rows_examined / rows_sent` ratio or `no_index > 0` points to a missing or unusable index. Timers in `performance_schema` are picoseconds: divide by `1e12` for seconds and `1e9` for milliseconds. For statement history, `SET GLOBAL slow_query_log = ON; SET GLOBAL long_query_time = 1;` writes to `slow_query_log_file`; summarize with `mysqldumpslow -s t /var/log/mysql/slow.log | head -40` or `pt-query-digest`. Avoid `log_queries_not_using_indexes = ON` on busy servers; it logs tiny table scans and floods the log.

#### Read a PostgreSQL plan

```sql
EXPLAIN (ANALYZE, BUFFERS)
SELECT o.id, o.total, c.email
FROM orders o
JOIN customers c ON c.id = o.customer_id
WHERE o.status = 'paid' AND o.created_at >= now() - interval '7 days'
ORDER BY o.created_at DESC
LIMIT 50;
```

Read the plan from the most expensive nodes outward and compare `rows=` (estimated) with `rows=` in `(actual ...)`:

- `Seq Scan on orders ... (cost=0.00..18334.00 rows=1024 width=...) (actual time=0.03..142.10 rows=48 loops=1)` — full table scan. If only 48 rows qualify out of a large table, an index is missing or unusable. If the estimate is 1024 and actual is 48, statistics are stale or columns are correlated (`ANALYZE orders;`; `CREATE STATISTICS` for correlated columns).
- `Index Scan using orders_created_at_idx` and `Index Only Scan` — index used. High `Heap Fetches` on an index-only scan means the visibility map is stale; run `VACUUM`.
- `Bitmap Heap Scan` with `Bitmap Index Scan` — many rows match; watch `Rows Removed by Filter` to see how much of the index result was discarded.
- `Nested Loop` with `loops=10000` and an inner `Seq Scan` — missing index on the join column or a bad row estimate. Large inputs usually want `Hash Join` or `Merge Join`.
- `Filter: (status = 'paid')` with `Rows Removed by Filter: 50000` — the index does not cover the predicate, or the column order is wrong.
- `Buffers: shared hit=... read=...` — high `read` means disk I/O or a small cache; `temp read=... written=...` means a sort or hash spilled to disk.
- `Sort Method: external merge Disk: 24MB` — sorting more data than `work_mem` allows. Fix the query or index first; raise `work_mem` only deliberately (it is per sort/hash node, so many concurrent sorts multiply memory).
- `Planning Time` and `Execution Time` show where time went; a long planning time on a prepared statement can be fixed by simplifying dynamic SQL or reducing partition count.

`EXPLAIN` without `ANALYZE` only estimates and is safe. `EXPLAIN ANALYZE` executes the statement, so for `UPDATE`/`DELETE`/`INSERT` run it inside `BEGIN; ... ROLLBACK;` and remember that it still takes locks and writes WAL/tuples. Plans on a replica can differ from the primary because of cache state and statistics.

#### Read a MySQL plan

- `EXPLAIN SELECT ...;` — look at `type`, `key`, `key_len`, `rows`, `filtered`, and `Extra`:
  - `type=ALL` is a full table scan; `index` is a full index scan; `range`, `ref`, `eq_ref`, `const` are progressively better.
  - `key` is the index actually chosen (`NULL` means none); `key_len` shows how many bytes of a composite index are used (short `key_len` often means only the first column matched).
  - `rows` is the estimated rows examined; `filtered` is the estimated percentage left after the `WHERE`.
  - `Extra`: `Using where` (rows filtered after read), `Using index` (covering index), `Using index condition` (index condition pushdown), `Using filesort` (sort not provided by an index), `Using temporary` (temporary table for `GROUP BY`/`DISTINCT`/`UNION`), `Using join buffer (hash join)` (no index for the join).
- `EXPLAIN ANALYZE SELECT ...;` (MySQL 8.0.18+) runs the query and prints a tree with actual time, actual rows, and `loops`, alongside estimates. It executes the statement, so use plain `EXPLAIN` or a rolled-back transaction for DML.
- `EXPLAIN FORMAT=JSON SELECT ...;` adds cost estimates and `used_columns`; useful when comparing two candidate plans.

#### Usual root causes and how to confirm each

1. **Missing index on a filter or join column.** Confirmed by `Seq Scan` (PostgreSQL) or `type=ALL` (MySQL) with many rows examined. Add the index as described in Solutions.
2. **Wrong composite index order.** B-tree indexes serve a leftmost prefix. For `WHERE status = ? AND created_at > ? ORDER BY created_at DESC`, index `(status, created_at)` works; `(created_at, status)` cannot use `status` efficiently. Put equality columns first, then range and sort columns.
3. **A function or cast wraps the indexed column.** `WHERE lower(email) = 'a@b.com'` or `WHERE date(created_at) = '2027-01-01'` prevents a plain index scan. Rewrite as a sargable range (`created_at >= '2027-01-01' AND created_at < '2027-01-02'`) or add an expression index: PostgreSQL `CREATE INDEX users_lower_email_idx ON users (lower(email));`; MySQL 8.0.13+ `ALTER TABLE users ADD INDEX users_lower_email_idx ((lower(email)));` or index a stored generated column.
4. **Type mismatch.** Comparing a `varchar` column with a number in MySQL casts the column and forces a scan; PostgreSQL may also fail to use an index across incompatible types. Match literal types to column types.
5. **Leading wildcard or low-selectivity predicates.** `LIKE '%foo%'` cannot use a B-tree. Use prefix search `LIKE 'foo%'`, a trigram index (PostgreSQL `pg_trgm` with GIN or GiST), or full-text search. `OR` across different columns, `!=`, and `IS NOT NULL` often scan; rewrite with `UNION ALL` or use a partial index (PostgreSQL).
6. **Sorting or grouping without a matching index.** `ORDER BY ... LIMIT` with no index sorts every matching row; `GROUP BY` on an unindexed column creates a temporary table or filesort. Add an index matching filter plus order, or pre-aggregate.
7. **Deep `OFFSET` pagination.** `OFFSET 100000 LIMIT 20` reads and discards 100,000 rows every time. Use keyset pagination: `WHERE (created_at, id) < ($1, $2) ORDER BY created_at DESC, id DESC LIMIT 20`.
8. **`SELECT *` and wide rows.** Fetch only needed columns; a covering index (PostgreSQL `INCLUDE (email)`, or a MySQL index that contains all selected columns) avoids heap lookups. On PostgreSQL, index-only scans still depend on VACUUM.
9. **Stale statistics.** Check `last_analyze`/`last_autoanalyze` in `pg_stat_user_tables` (PostgreSQL) or `mysql.innodb_table_stats.last_update` (MySQL). Refresh with `ANALYZE` / `ANALYZE TABLE` after large loads.
10. **N+1 queries from the application.** Each query is 2 ms, but 1,000 calls per request take 2 seconds. High `calls`/`COUNT_STAR` with a trivial query text exposes it; fix with joins, `IN (...)` batching, or a dataloader.
11. **Too many indexes.** Every index slows writes and consumes cache. Find unused ones (after a full business cycle; PostgreSQL statistics reset on restart):
    ```sql
    SELECT relname AS table, indexrelname AS index, idx_scan,
           pg_size_pretty(pg_relation_size(indexrelid)) AS size
    FROM pg_stat_user_indexes
    WHERE idx_scan = 0
      AND indexrelid NOT IN (SELECT conindid FROM pg_constraint WHERE contype IN ('p', 'u'))
    ORDER BY pg_relation_size(indexrelid) DESC;
    ```
    MySQL: `SELECT * FROM sys.schema_unused_indexes;` and `SELECT * FROM sys.schema_redundant_indexes;`.
12. **Bloat and vacuum lag.** PostgreSQL: many dead tuples in `pg_stat_user_tables` (`n_dead_tup`, `last_autovacuum`), often held back by a long-running transaction. Run `VACUUM (ANALYZE, VERBOSE) orders;`; find long transactions in `pg_stat_activity`. MySQL InnoDB: check `SHOW GLOBAL STATUS LIKE 'Innodb_buffer_pool_read%';` and `Created_tmp_disk_tables`; `OPTIMIZE TABLE` rebuilds and locks, so avoid it as a routine fix.

## Solutions

### Safe default

1. Pick the top statement by total time from the digest view and capture its plan on a copy, a replica, or inside a rolled-back transaction.
2. Fix in this order: rewrite the query (remove `SELECT *`, functions on columns, deep `OFFSET`, N+1), add or adjust one composite index, refresh statistics, and only then tune memory settings for that query.
3. Create the index without blocking writes.
   - **PostgreSQL**: `CREATE INDEX CONCURRENTLY idx_orders_status_created_at ON orders (status, created_at DESC);`
     - It cannot run inside a transaction block, takes longer, and leaves an invalid index if it fails or is cancelled. Set `SET lock_timeout = '5s';` first so it fails fast instead of waiting behind a long transaction; retry after the blocker ends.
     - Check for invalid indexes and rebuild or drop them:
       ```sql
       SELECT c.relname AS index_name, i.indisvalid, i.indisready
       FROM pg_index i JOIN pg_class c ON c.oid = i.indexrelid
       WHERE NOT i.indisvalid;
       -- DANGER: dropping an index; recreate it afterwards
       DROP INDEX CONCURRENTLY idx_orders_status_created_at;
       ```
     - `REINDEX INDEX CONCURRENTLY idx;` rebuilds a bloated index without blocking writes.
   - **MySQL**: `ALTER TABLE orders ADD INDEX idx_orders_status_created_at (status, created_at), ALGORITHM=INPLACE, LOCK=NONE;`
     - Always name `ALGORITHM` and `LOCK` so MySQL fails loudly instead of silently choosing a blocking copy. An unsupported change returns `ERROR 1846 (0A000): ALGORITHM=INPLACE is not supported. Reason: ... Try ALGORITHM=COPY.`
     - Concurrent DML during the build is logged in memory up to `innodb_online_alter_log_max_size`; overflow fails with `ERROR 1799 (HY000): Creating index ... required more than 'innodb_online_alter_log_max_size' bytes of modification log.` Retry with a larger log or in a quieter window.
     - Check progress with `SHOW PROCESSLIST` or `SELECT * FROM performance_schema.events_stages_current;`.
4. Index design rules:
   - Composite order: equality columns first, then range/sort columns. One index can serve several queries that share the leftmost prefix.
   - PostgreSQL partial index for hot subsets: `CREATE INDEX ... ON orders (created_at DESC) WHERE status = 'pending';` — the query must include the same predicate.
   - PostgreSQL covering index: `CREATE INDEX ... ON orders (customer_id) INCLUDE (total);`; MySQL InnoDB secondary indexes already include the primary key columns.
   - Index foreign key columns in PostgreSQL; it does not create them automatically, and unindexed FK checks slow deletes and lock more rows.
   - Keep the index count lean: each index adds write cost and WAL/binlog volume.
5. Verify with the same `EXPLAIN` call: `Index Scan`/`Index Only Scan` (PostgreSQL) or `ref`/`range` with the expected `key` (MySQL), actual rows close to estimates, fewer buffer reads, and lower execution time. Run the query several times so caches warm up, then compare mean time in `pg_stat_statements` or the MySQL digest view.

### Alternatives and trade-offs

- **Covering indexes**: remove heap lookups and speed hot reads, but widen the index and slow every write. PostgreSQL index-only scans also need VACUUM to keep the visibility map current.
- **Materialized views, summary tables, and Redis caching**: big wins for dashboards and reports; the cost is staleness and invalidation logic. PostgreSQL `REFRESH MATERIALIZED VIEW CONCURRENTLY` requires a unique index on the view and still scans the base data.
- **Partitioning** (range by month, for example): prunes old data, makes retention deletes cheap, and can reduce index size; queries must include the partition key or they scan every partition. Adds DDL and migration complexity.
- **Memory tuning (`work_mem`, `tmp_table_size`, `max_heap_table_size`)**: fixes a specific spill or temporary table, but memory is per node or per connection, so a global increase multiplied by concurrency can exhaust RAM. Prefer fixing the query or index.
- **Optimizer hints** (`pg_hint_plan` on PostgreSQL, `/*+ INDEX(t idx) */` on MySQL): a short-term workaround for a bad plan; hints become wrong as data grows and should be removed after the root fix.
- **Read replicas for analytics**: isolate heavy queries from the primary, but tolerate replication lag, and remember DDL and index builds replicate to every replica.
- **Online schema-change tools** (`pg_repack`, `pt-online-schema-change`, `gh-ost`): avoid long locks when native DDL blocks too long; they add triggers or binlog processing, disk space, and a more complex failure mode.

## Verify the fix

- Re-run `EXPLAIN (ANALYZE, BUFFERS)` (PostgreSQL) or `EXPLAIN ANALYZE` (MySQL): the plan uses the new index, estimated and actual rows are within roughly an order of magnitude, and execution time and buffer reads drop.
- Production evidence after a measurement window: `pg_stat_statements` `mean_exec_time` and `calls` for the `queryid`, or MySQL digest `AVG_TIMER_WAIT`; the API p95 latency and database CPU/IO move in the right direction.
- Index is actually used: PostgreSQL `SELECT idx_scan, idx_tup_read, idx_tup_fetch FROM pg_stat_user_indexes WHERE indexrelname = 'idx_orders_status_created_at';` shows `idx_scan > 0`; MySQL `EXPLAIN` shows the index name in `key`.
- No collateral damage: write throughput, WAL/binlog growth, and replication lag stay normal; PostgreSQL `SELECT count(*) FROM pg_index WHERE NOT indisvalid;` returns `0`; no long-running `CREATE INDEX CONCURRENTLY` remains in `pg_stat_activity`.

## Rollback and aftercare

- Drop an index that hurts writes or was built by mistake: PostgreSQL `DROP INDEX CONCURRENTLY idx_orders_status_created_at;` (cannot run inside a transaction block); MySQL `ALTER TABLE orders DROP INDEX idx_orders_status_created_at, ALGORITHM=INPLACE, LOCK=NONE;`. **DANGER:** dropping a unique index that backs a constraint removes the constraint; drop the constraint instead.
- Revert query rewrites with the normal code deploy and keep the old query text and plan output for comparison.
- Aftercare: keep `statement_timeout` (PostgreSQL) and `max_execution_time` (MySQL) guardrails on application roles; enable the slow query log with a sensible threshold; run `ANALYZE` after bulk loads and restores; alert on slow-query count and on `pg_stat_statements` mean time regressions; review unused indexes once a quarter; upgrade to the latest minor release for planner fixes.

## Common mistakes

- Running `EXPLAIN ANALYZE` on `UPDATE`/`DELETE` in production outside a rolled-back transaction; it executes the statement and takes locks.
- Adding an index on every column, or on a low-cardinality boolean column alone; writes slow down and the planner may ignore the index anyway.
- Judging a plan by estimated `cost` alone instead of actual rows, loops, and buffers from `EXPLAIN ANALYZE`.
- Ordering a composite index wrong (`(created_at, status)` for `WHERE status = ? AND created_at > ?`), or expecting a leading-wildcard `LIKE '%x%'` to use a B-tree.
- Running plain `CREATE INDEX` on a busy PostgreSQL table; it blocks writes for the entire build.
- Forgetting `ANALYZE` after a bulk load or restore, then blaming the planner.
- Raising `work_mem` globally to hide a missing index; concurrent sorts multiply the memory and can trigger the OOM killer.
- Using `SELECT *` on hot paths and deep `OFFSET` pagination instead of keyset pagination.
- Ignoring N+1 queries because each individual query looks fast.
- Killing every session or restarting the database to "clear" one slow query.

## Official documentation

- [PostgreSQL documentation](https://www.postgresql.org/docs/) — official SQL, server configuration, backup and locking reference.
- [MySQL documentation](https://dev.mysql.com/doc/) — official MySQL server, client and replication guides.
- [Redis documentation](https://redis.io/docs/latest/) — official Redis commands, persistence and memory guidance.

## Related pages

- [Database connections: auth, TLS, and charset errors](./connection-auth-tls-charset.md)
- [Transactions, locks, and deadlocks](./transactions-locks-deadlocks.md)
- [Migrations and safe rollback](./migrations-safe-rollback.md)
- [Redis operations and memory issues](./redis-operations-memory.md)
- [Data safety rules](./data-safety-rules.md)
