# Data Manual Index

This domain covers data, SQL, and databases: PostgreSQL and MySQL connections, authentication, TLS, charset and collation errors, slow query investigation with EXPLAIN and indexes, transactions, locks, deadlocks and duplicate keys, migrations and safe rollback, backups and restore verification, Redis operations and memory problems, data safety rules, and CSV/JSON/encoding pipelines. Start with the page whose symptoms match, run its **30-second triage**, and follow **Stop the bleeding** before changing anything in production. Commands assume Linux; notes call out macOS/Windows differences where they matter.

## Pages

| Page | Title | Use when / symptoms |
| --- | --- | --- |
| [connection-auth-tls-charset](./connection-auth-tls-charset.md) | Database connections: auth, TLS, and charset errors | Cannot connect to PostgreSQL or MySQL; `Connection refused`, `No such file or directory`, `FATAL: password authentication failed`, `no pg_hba.conf entry ... no encryption`, `ERROR 1045`, `ERROR 1524 Plugin 'mysql_native_password' is not loaded`, `ERROR 2061`, `ERROR 3159`, `server does not support SSL`, `SSL error: certificate verify failed`, `ERROR 1366 Incorrect string value`, `ERROR 1267 Illegal mix of collations`, `ERROR 1071`, `invalid byte sequence for encoding UTF8`, `too many clients`, `ERROR 1040 Too many connections` |
| [slow-queries-explain-indexes](./slow-queries-explain-indexes.md) | Slow queries: EXPLAIN, query plans, and indexes | A query or endpoint is slow; `Seq Scan` on a big table; MySQL `type=ALL`, `Using filesort`, `Using temporary`; nested loop with huge `loops`; estimates far from actual rows; new index ignored; need `pg_stat_statements` or digest analysis; `CREATE INDEX CONCURRENTLY`; `ALGORITHM=INPLACE, LOCK=NONE`; unused indexes; N+1 queries |
| [transactions-locks-deadlocks](./transactions-locks-deadlocks.md) | Transactions, locks, deadlocks, and duplicate keys | `ERROR: deadlock detected`; `ERROR 1213 Deadlock found`; `ERROR 1205 Lock wait timeout exceeded`; `could not serialize access`; `ERROR: duplicate key value violates unique constraint`; `ERROR 1062 Duplicate entry`; queries hang on locks; `idle in transaction`; `ALTER TABLE` stuck; `SELECT ... FOR UPDATE`; `SKIP LOCKED`; upsert race |
| [migrations-safe-rollback](./migrations-safe-rollback.md) | Migrations and safe rollback | Planning or recovering a schema/data migration; DDL blocks traffic; `ALTER TABLE` waiting behind a long transaction; failed migration halfway; Flyway checksum mismatch or failed state; Liquibase lock; Alembic/Django/Rails/golang-migrate dirty state; adding NOT NULL columns or indexes online; backfill millions of rows; rollback vs forward fix |
| [backups-restore-verification](./backups-restore-verification.md) | Backups and restore verification | Taking backups before risky changes; `pg_dump`/`pg_restore`, `pg_basebackup`, `pg_verifybackup`, PITR; `mysqldump`, MySQL Shell `util.dumpSchemas`; `pg_dump: error: aborting because of server version mismatch`; restore missing rows or half-loaded database; disk full during dump or from WAL/binlog growth; Redis RDB/AOF backup and restore; restore drills and verification checklist |
| [redis-operations-memory](./redis-operations-memory.md) | Redis operations and memory issues | `NOAUTH Authentication required`; `WRONGPASS`; `OOM command not allowed when used memory > 'maxmemory'`; `MISCONF Redis is configured to save RDB snapshots`; `LOADING Redis is loading the dataset`; `READONLY You can't write against a read only replica`; `CROSSSLOT`; `CLUSTERDOWN`; Redis latency spikes; big keys and hot keys; eviction policies; slowlog; ACL and TLS; RDB/AOF persistence |
| [data-safety-rules](./data-safety-rules.md) | Data safety rules | Before running UPDATE/DELETE/DDL on production; accidental deletion or wrong rows; script hit production instead of staging; `sql_safe_updates`; `ERROR 1175`; read-only roles; least privilege; PII exports and masking; audit logging; disk-full prevention; backups before destructive changes; `TRUNCATE`/`DROP` cannot be rolled back |
| [csv-json-encoding-pipelines](./csv-json-encoding-pipelines.md) | CSV, JSON, and encoding pipelines | CSV import fails with `Incorrect string value` or `invalid byte sequence`; Excel mojibake or garbled Chinese; UTF-8 BOM breaks first column; CRLF issues; quoted commas, doubled quotes, embedded newlines; `jq: parse error`; large JSON integers lose precision; `COPY` / `\copy` / `LOAD DATA` options; NULL vs empty string; JSONB/JSON indexing; `iconv`, `file -bi`, SQLite `.import` |

## Symptoms and keywords

### Connections, authentication, and connection limits

- Connection refused, timeout, cannot connect, server not running, wrong port, wrong host, firewall, security group, Docker port not published, `nc -vz`, `ss -ltnp`, `pg_isready`
- Unix socket missing, `/var/run/postgresql/.s.PGSQL.5432`, `/var/run/mysqld/mysqld.sock`, `/tmp/mysql.sock`, `-h localhost` vs `-h 127.0.0.1`, `--protocol=TCP`
- PostgreSQL: `FATAL: password authentication failed for user`, `FATAL: role does not exist`, `FATAL: database does not exist`, `no pg_hba.conf entry for host`, `no encryption`, `SSL off`, `pg_hba.conf`, `pg_hba_file_rules`, `pg_reload_conf`, `hostssl`, `scram-sha-256`, `md5_password_warnings`, `password_encryption`, `PGPASSWORD`, `.pgpass`, `postgresql://` URL encoding
- MySQL: `ERROR 1045 (28000): Access denied for user`, `using password: YES/NO`, `ERROR 2002`, `ERROR 2003`, `mysql.user`, `SHOW CREATE USER`, `SHOW GRANTS`, `caching_sha2_password`, `mysql_native_password`, `ERROR 1524`, `ERROR 2061`, `Public Key Retrieval is not allowed`, `REQUIRE SSL`, `skip_name_resolve`
- Too many connections: `FATAL: sorry, too many clients already`, `remaining connection slots are reserved for non-replication superuser connections`, `max_connections`, `superuser_reserved_connections`, `idle_in_transaction_session_timeout`, `idle_session_timeout`, PgBouncer, `pgbouncer=true`, `ERROR 1040 (08004): Too many connections`, `Threads_connected`, `Max_used_connections`, `Connection_errors_max_connections`, `KILL`, `KILL QUERY`, `admin_port`, connection pool, HikariCP `maximumPoolSize`, `wait_timeout`

### TLS / SSL and certificates

- PostgreSQL `sslmode`: `disable`, `allow`, `prefer`, `require`, `verify-ca`, `verify-full`, `sslrootcert`, `~/.postgresql/root.crt`, `%APPDATA%\postgresql\root.crt`, `pg_stat_ssl`, `SHOW ssl`, `ssl_cert_file`, `ssl_key_file`
- MySQL `--ssl-mode`: `DISABLED`, `PREFERRED`, `REQUIRED`, `VERIFY_CA`, `VERIFY_IDENTITY`, `--ssl-ca`, `--ssl-cert`, `--ssl-key`, `Ssl_cipher`, `Ssl_server_not_after`, `require_secure_transport`, `ALTER INSTANCE RELOAD TLS`, `tls_version`
- Errors: `server does not support SSL, but SSL was required`, `SSL error: certificate verify failed`, `server certificate for ... does not match host name`, `ERROR 2026 (HY000): SSL connection error`, `ERROR 3159 (HY000): Connections using insecure transport are prohibited`, `ERROR 2061`
- Certificate checks: `openssl s_client -starttls postgres`, `openssl s_client -starttls mysql`, expired certificate, wrong CA, self-signed, hostname mismatch, renew cert, reload TLS

### Charset, collation, and encoding

- PostgreSQL: `ERROR: invalid byte sequence for encoding "UTF8"`, `ERROR: character with byte sequence ... has no equivalent in encoding`, `ERROR: new encoding (UTF8) is incompatible with the encoding of the template database`, `TEMPLATE template0`, `server_encoding`, `client_encoding`, `PGCLIENTENCODING`, `SQL_ASCII`, `LATIN1`
- MySQL: `ERROR 1366 (HY000): Incorrect string value`, `ERROR 1267 (HY000): Illegal mix of collations`, `ERROR 1071 (42000): Specified key was too long; max key length is 3072 bytes`, `utf8mb4`, `utf8mb4_0900_ai_ci`, `utf8mb4_general_ci`, `utf8mb4_unicode_ci`, `utf8mb3`, emoji, `SET NAMES utf8mb4`, `character_set_server`, `collation_server`, `CONVERT TO CHARACTER SET`
- Files: UTF-8, UTF-8 BOM (`EF BB BF`), UTF-16, GBK, GB18030, Latin-1, Windows-1252, mojibake, garbled Chinese, `???`, `U+FFFD`, `Ã¤Â¸Â­`, `ÖÐÎÄ`, `iconv`, `file -bi`, `sed` BOM strip, `tail -c +4`, CRLF, `utf-8-sig`
- 中文关键词：乱码、中文乱码、编码、字符集、排序规则、表情符号、emoji 存不进去、非法字符、BOM、回车换行、GBK 转 UTF-8

### Slow queries, EXPLAIN, indexes, and statistics

- Finding slow SQL: `pg_stat_statements`, `pg_stat_statements_reset`, `total_exec_time`, `mean_exec_time`, `shared_blks_hit`, `shared_blks_read`, `log_min_duration_statement`, `auto_explain`, MySQL `performance_schema.events_statements_summary_by_digest`, `SUM_TIMER_WAIT`, `SUM_ROWS_EXAMINED`, `slow_query_log`, `long_query_time`, `mysqldumpslow`, `pt-query-digest`
- Plans: `EXPLAIN`, `EXPLAIN ANALYZE`, `EXPLAIN (ANALYZE, BUFFERS)`, `EXPLAIN FORMAT=TREE`, `EXPLAIN FORMAT=JSON`, `Seq Scan`, `Index Scan`, `Index Only Scan`, `Bitmap Heap Scan`, `Nested Loop`, `Hash Join`, `Rows Removed by Filter`, `Heap Fetches`, `Buffers`, `Sort Method: external merge`, `work_mem`, `Planning Time`, `Execution Time`, MySQL `type=ALL`, `type=index`, `Using filesort`, `Using temporary`, `Using index`, `Using index condition`, `Using join buffer`, `filtered`, `key_len`
- Indexes: composite index order, leftmost prefix, covering index, `INCLUDE`, partial index, expression index, functional index, generated column, `CREATE INDEX CONCURRENTLY`, invalid index, `pg_index.indisvalid`, `DROP INDEX CONCURRENTLY`, `REINDEX INDEX CONCURRENTLY`, `pg_stat_progress_create_index`, `ALGORITHM=INPLACE`, `LOCK=NONE`, `ALGORITHM=INSTANT`, `ERROR 1846`, `ERROR 1799`, `innodb_online_alter_log_max_size`, unused index, `sys.schema_unused_indexes`, `sys.schema_redundant_indexes`, `pg_stat_user_indexes`
- Query patterns: sargable, leading wildcard `LIKE '%x%'`, `pg_trgm`, full-text search, keyset pagination, deep `OFFSET`, `SELECT *`, N+1 queries, stale statistics, `ANALYZE`, `ANALYZE TABLE`, `VACUUM`, bloat, `n_dead_tup`, `Innodb_buffer_pool_read%`, `Created_tmp_disk_tables`
- 中文关键词：慢查询、执行计划、索引失效、全表扫描、回表、覆盖索引、联合索引、最左前缀、分页慢、统计信息过期

### Transactions, locks, deadlocks, and duplicate keys

- Errors: `ERROR: deadlock detected` (40P01), `ERROR: could not serialize access due to concurrent update` (40001), `ERROR 1213 (40001): Deadlock found when trying to get lock; try restarting transaction`, `ERROR 1205 (HY000): Lock wait timeout exceeded; try restarting transaction`, `ERROR: duplicate key value violates unique constraint` (23505), `ERROR 1062 (23000): Duplicate entry ... for key`, `ERROR 1175` safe update mode
- Lock diagnosis: `pg_blocking_pids`, `pg_locks`, `pg_stat_activity`, `idle in transaction`, `pg_cancel_backend`, `pg_terminate_backend`, `log_lock_waits`, `deadlock_timeout`, `pg_stat_database.deadlocks`, `SHOW ENGINE INNODB STATUS`, `LATEST DETECTED DEADLOCK`, `innodb_print_all_deadlocks`, `sys.innodb_lock_waits`, `sys.schema_table_lock_waits`, `performance_schema.data_locks`, `data_lock_waits`, `information_schema.innodb_trx`, `metadata_locks`, `innodb_lock_wait_timeout`, `lock_wait_timeout`, `innodb_rollback_on_timeout`
- Locking patterns: `SELECT ... FOR UPDATE`, `FOR UPDATE NOWAIT`, `FOR UPDATE SKIP LOCKED`, `FOR SHARE`, `FOR NO KEY UPDATE`, `LOCK TABLE`, `ACCESS EXCLUSIVE`, gap lock, next-key lock, metadata lock, isolation level, `READ COMMITTED`, `REPEATABLE READ`, `SERIALIZABLE`, `transaction_isolation`
- Duplicate keys and upserts: `ON CONFLICT DO NOTHING`, `ON CONFLICT DO UPDATE`, `EXCLUDED`, `ON DUPLICATE KEY UPDATE`, `INSERT IGNORE`, `ROW_COUNT()`, `INSERT ... AS new`, soft delete unique index, partial unique index, generated column unique key, sequence out of sync, `setval`, `AUTO_INCREMENT`
- Retries: deadlock retry, serialization failure retry, exponential backoff, idempotency, `pg_advisory_xact_lock`, `GET_LOCK`, `RELEASE_LOCK`, optimistic locking, version column
- 中文关键词：死锁、锁等待、事务隔离、行锁、表锁、间隙锁、元数据锁、唯一约束冲突、重复键、并发插入、重试、幂等、乐观锁

### Migrations, DDL, and rollback

- Planning: migration, schema change, DDL, expand/contract, parallel change, dual write, backfill, batched backfill, zero downtime, maintenance window, rename column, drop column, add NOT NULL column, `ADD CONSTRAINT ... NOT VALID`, `VALIDATE CONSTRAINT`, `SET NOT NULL`, `CREATE UNIQUE INDEX CONCURRENTLY`, `UNIQUE USING INDEX`
- MySQL DDL: `ALGORITHM=INSTANT`, `ALGORITHM=INPLACE`, `ALGORITHM=COPY`, `LOCK=NONE`, `LOCK=SHARED`, `ERROR 1846`, `ERROR 1799`, `ERROR 4092`, `pt-online-schema-change`, `gh-ost`, `lock_wait_timeout`, implicit commit, `TRUNCATE`, `RENAME TABLE`
- Lock safety: `lock_timeout`, `statement_timeout`, `pg_stat_progress_create_index`, `pg_stat_activity`, blocking DDL, long transaction blocking migration, lock queue
- Tool state: Flyway `flyway_schema_history`, `flyway repair`, checksum mismatch, `flyway info`; Liquibase `DATABASECHANGELOG`, `DATABASECHANGELOGLOCK`, `release-locks`; Alembic `alembic current`, `downgrade`, `stamp`; Django `showmigrations`, `migrate app 0001`, `--fake`; Rails `db:migrate:status`, `db:rollback`; golang-migrate dirty `schema_migrations`, `migrate force`; Prisma `_prisma_migrations`, `migrate resolve`
- Migration locking: `pg_advisory_lock`, `GET_LOCK`, single migration job, two replicas migrating, CI migration step
- 中文关键词：数据库迁移、表结构变更、加字段、加索引、锁表、在线 DDL、回滚、回填、数据迁移、灰度、迁移失败、版本冲突

### Backups, restore, PITR, and disk full

- PostgreSQL: `pg_dump`, `pg_dumpall --globals-only`, `--no-role-passwords`, `pg_restore`, `-Fc`, `-j`, `--clean --if-exists`, `--exit-on-error`, `pg_restore -l`, `pg_basebackup`, `pg_verifybackup`, `backup_manifest`, WAL archive, `archive_mode`, `archive_command`, `restore_command`, `recovery.signal`, `recovery_target_time`, `recovery_target_action`, `pg_is_in_recovery`, `pgBackRest`, `wal-g`, `Barman`, `server version mismatch`, `pg_restore` partial restore, sequences after restore, `ANALYZE`
- MySQL: `mysqldump`, `--single-transaction`, `--quick`, `--routines`, `--triggers`, `--events`, `--hex-blob`, `--set-gtid-purged=OFF`, `--source-data=2`, `mysqlpump` removed in 8.4, MySQL Shell `util.dumpSchemas`, `util.loadDump`, `local_infile`, `mysqlbinlog`, binary logs, `binlog_expire_logs_seconds`, `PURGE BINARY LOGS`, `SHOW BINARY LOGS`, XtraBackup, `Seconds_Behind_Source`, `SHOW REPLICA STATUS`
- Redis: RDB, `dump.rdb`, `BGSAVE`, `LASTSAVE`, `redis-cli --rdb`, `redis-check-rdb`, AOF, `appendonly`, `appendfsync`, `appendonlydir`, `redis-check-aof`, `INFO persistence`, `rdb_last_bgsave_status`, `aof_last_write_status`, `MISCONF`, `dir`, `dbfilename`
- Restore discipline: 3-2-1, restore drill, RPO, RTO, isolated restore, row count verification, `CHECKSUM TABLE`, checksum, `sha256sum`, `gzip -t`, `set -o pipefail`, truncated dump, restore over production, `DROP TABLE IF EXISTS` in dump, `--force`, `ON_ERROR_STOP`, missing roles/grants/triggers/events
- Disk full: `No space left on device`, `could not extend file`, `PANIC: could not write to file "pg_wal/..."`, `ERROR 1114`, `ERROR 3 (HY000): Error writing file ... (OS errno 28)`, `pg_wal` growth, replication slot retaining WAL, `pg_replication_slots`, failing archive command, binlog growth, `/tmp` full from sorts, `VACUUM FULL` space, `OPTIMIZE TABLE`, `df -h`, `du -xh`
- 中文关键词：备份、恢复、还原、时间点恢复、误删恢复、数据丢失、磁盘满、空间不足、WAL 堆积、binlog 清理、恢复演练

### Redis operations

- Connections and auth: `redis-cli`, `PING`, `NOAUTH Authentication required`, `WRONGPASS`, `AUTH`, ACL, `ACL SETUSER`, `ACL GETUSER`, `ACL WHOAMI`, `ACL LOG`, `ACL SAVE`, `REDISCLI_AUTH`, `--askpass`, `--user`, `--tls`, `--cacert`, `protected-mode`, `bind`, `Connection refused`, `LOADING Redis is loading the dataset`, `READONLY You can't write against a read only replica`, `INFO replication`
- Memory: `INFO memory`, `used_memory`, `used_memory_rss`, `used_memory_peak`, `maxmemory`, `maxmemory_policy`, `mem_fragmentation_ratio`, `allocator_frag_ratio`, `MEMORY DOCTOR`, `MEMORY STATS`, `MEMORY USAGE`, `MEMORY PURGE`, `OOM command not allowed when used memory > 'maxmemory'`, `noeviction`, `allkeys-lru`, `allkeys-lfu`, `volatile-lru`, `volatile-lfu`, `volatile-ttl`, `evicted_keys`, `maxmemory-clients`, `INFO clients`, `blocked_clients`, `maxclients`, `rejected_connections`, `rdb_last_cow_size`, `vm.overcommit_memory`
- Keys and performance: `--bigkeys`, `--memkeys`, `--hotkeys`, `OBJECT FREQ`, `SCAN`, `HSCAN`, `SSCAN`, `ZSCAN`, `KEYS *`, `UNLINK`, `DEL`, `SLOWLOG GET`, `slowlog-log-slower-than`, `slowlog-max-len`, `--latency`, `--latency-history`, `--intrinsic-latency`, `LATENCY LATEST`, `LATENCY DOCTOR`, `INFO commandstats`, `TTL`, `EXPIRE`, `INFO keyspace`, LFU, hot key, big key
- Persistence and cluster: `BGSAVE`, `BGREWRITEAOF`, `SAVE`, `MISCONF`, `stop-writes-on-bgsave-error`, `fork: Cannot allocate memory`, `CLUSTER INFO`, `CLUSTER NODES`, `CLUSTER SHARDS`, `MOVED`, `ASK`, `CROSSSLOT Keys in request don't hash to the same slot`, `CLUSTERDOWN`, hash tags, `{user:42}:profile`, `cluster-require-full-coverage`, `CLUSTER FAILOVER`, `-c`
- 中文关键词：缓存、内存溢出、内存满、淘汰策略、大 key、热 key、慢日志、持久化、快照、主从、集群、槽位、连接不上、密码错误、过期时间

### Data safety, privacy, and access control

- Safe SQL: preview with `SELECT count(*)`, `BEGIN ... ROLLBACK`, `RETURNING`, `ROW_COUNT()`, `sql_safe_updates`, `ERROR 1175`, `--safe-updates`, `ON_ERROR_STOP`, `--single-transaction`, `-1`, environment guard, `RAISE EXCEPTION`, `default_transaction_read_only`, `START TRANSACTION READ ONLY`, batch delete/update, `DELETE` without `WHERE`, `UPDATE` without `WHERE`, `ON DELETE CASCADE`, trigger side effects, implicit commit, sequence not rolled back
- Access: least privilege, `pg_read_all_data`, read-only role, migration role, named accounts, shared superuser, `GRANT`, `REVOKE`, `ALTER ROLE ... SET`, `'app'@'%'`, `0.0.0.0/0`, `pg_hba.conf`, `trust`, `pgaudit`, `log_statement`, general log, audit log
- Privacy and secrets: PII, personal data, masking, anonymization, `pg_anonymizer`, export retention, production dump on laptop, `.pgpass`, `--defaults-extra-file`, `PGPASSWORD`, secret manager, credential rotation, encrypted backups, TLS, formula injection
- Disk and retention: retention job, partition drop, log table growth, `statement_timeout`, `max_execution_time`, `idle_in_transaction_session_timeout`, `lock_timeout`, `work_mem`, `tmp_table_size`, monitoring, alerting
- 中文关键词：生产安全、误删、误更新、删库、跑路、备份、权限、最小权限、只读账号、敏感数据、脱敏、个人信息、审计、回滚、事务、批量更新、磁盘满

### CSV, JSON, and file pipelines

- CSV: RFC 4180, quoted comma, doubled quote, embedded newline, CRLF, LF, delimiter, semicolon, tab, header, BOM, `\ufeffid`, ragged rows, duplicate header, NULL vs empty string, `NULL ''`, `FORCE_NULL`, `FORCE_NOT_NULL`, `NULLIF`, decimal comma, leading zeros, formula injection, `awk -F,`, `cut -d,`, `wc -l`, `csv.field_size_limit`, Python `csv`, `csv.reader`, `DictReader`, `utf-8-sig`, `newline=''`
- Tools: `iconv`, `file -bi`, `od`, `sed '1s/^\xEF\xBB\xBF//'`, `tail -c +4`, `sed 's/\r$//'`, `jq -e`, `jq -r`, `@csv`, `@tsv`, `jq -c`, `jq -s`, `jq --stream`, `python3 -m json.tool`, `sqlite3 .import --csv`, `--skip`, `.mode csv`, `sqlite3 -json`
- Databases: PostgreSQL `COPY`, `\copy`, `WITH (FORMAT csv, HEADER true, ENCODING 'UTF8')`, `ON_ERROR ignore`, `REJECT_LIMIT`, `COPY TO STDOUT`, `row_to_json`, `json_agg`, `jsonb`, `json`, `jsonb_path_ops`, GIN, expression index, `jsonb_typeof`; MySQL `LOAD DATA LOCAL INFILE`, `LOAD DATA INFILE`, `local_infile`, `secure_file_priv`, `FIELDS TERMINATED BY`, `OPTIONALLY ENCLOSED BY`, `ESCAPED BY`, `LINES TERMINATED BY`, `IGNORE 1 LINES`, `SHOW WARNINGS`, `REPLACE`, `JSON`, `JSON_VALID`, `JSON_EXTRACT`, `->>`, `JSON_TABLE`, generated column
- 中文关键词：CSV 导入、CSV 导出、Excel 乱码、BOM、逗号、引号、换行、字段错位、空值、NULL、JSON 解析失败、大整数精度、JSONL、批量导入、数据清洗、编码转换

### Tools and synonyms quick list

- `psql`, `pg_dump`, `pg_dumpall`, `pg_restore`, `pg_basebackup`, `pg_verifybackup`, `pg_isready`, `pg_lsclusters`, `pg_ctl`, `pgbouncer`, `pgBackRest`, `wal-g`, `Barman`, `pgaudit`, `pg_trgm`, `pg_repack`
- `mysql`, `mysqldump`, `mysqladmin`, `mysqlsh`, `mysqlbinlog`, `mysqlcheck`, `XtraBackup`, `pt-query-digest`, `pt-online-schema-change`, `gh-ost`, `ProxySQL`, `MySQL Router`
- `redis-cli`, `redis-server`, `redis-check-rdb`, `redis-check-aof`, `redis-benchmark`, Sentinel, Redis Cluster
- `jq`, `iconv`, `file`, `sqlite3`, `openssl s_client`, `df`, `du`, `ss`, `lsof`, `nc`, `sha256sum`, `gzip`, `zstd`, `python3`
- Synonyms: DB, database, SQL, RDBMS, schema, table, index, query, slow SQL, lock, deadlock, transaction, migration, backup, restore, dump, snapshot, replica, primary, failover, charset, collation, encoding, CSV, TSV, JSON, JSONL, NDJSON, Redis cache, OOM, disk full
