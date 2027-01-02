---
title: "Database connections: auth, TLS, and charset errors"
domain: data
tags: [postgresql, mysql, connection, authentication, tls, ssl, charset, collation, pg_hba, utf8mb4, too-many-connections]
symptoms:
  - "psql: error: connection to server at ... port 5432 failed: Connection refused"
  - "FATAL: password authentication failed for user"
  - "FATAL: no pg_hba.conf entry for host ..., no encryption"
  - "FATAL: sorry, too many clients already"
  - "server does not support SSL, but SSL was required"
  - "ERROR 1045 (28000): Access denied for user"
  - "ERROR 2002 (HY000): Can't connect to local MySQL server through socket"
  - "ERROR 1040 (08004): Too many connections"
  - "ERROR 1524 (HY000): Plugin 'mysql_native_password' is not loaded"
  - "ERROR 2061 (HY000): Authentication plugin 'caching_sha2_password' reported error: Authentication requires secure connection"
  - "ERROR 3159 (HY000): Connections using insecure transport are prohibited while --require_secure_transport=ON"
  - "ERROR: invalid byte sequence for encoding UTF8"
risk: high
---

# Database connections: auth, TLS, and charset errors

## When to use

Use this page when a client cannot reach PostgreSQL (15 through 19) or MySQL (8.4 LTS, 9.7 LTS, or older 8.0), when one host or driver connects and another does not, when TLS verification fails, or when text and emoji writes fail with encoding or collation errors. It covers the full path from TCP/socket reachability through authentication, `pg_hba.conf`/grants, TLS modes, connection limits, and `utf8mb4`/UTF-8 handling. Backup, restore, and lock problems live on separate pages linked at the end.

## 30-second triage

1. Read the exact error text and classify the layer before changing anything:
   - `Connection refused`, `No such file or directory`, `ERROR 2002`, `ERROR 2003` → network, socket, or server-down problem (Investigation A).
   - `password authentication failed`, `no pg_hba.conf entry`, `ERROR 1045`, `ERROR 1524`, `ERROR 2061` → identity or transport-security problem (Investigation B).
   - `SSL`/`TLS` wording, `ERROR 3159`, `ERROR 2026` → TLS negotiation or certificate problem (Investigation C).
   - `Incorrect string value`, `Illegal mix of collations`, `invalid byte sequence` → charset or collation problem (Investigation D).
   - `too many clients` / `ERROR 1040` → connection exhaustion (Investigation E).
2. Prove the network path first: `nc -vz db.example.com 5432` (or `3306`) and, on the server, `sudo ss -ltnp | grep -E ':(5432|3306)\b'`. A successful check prints `succeeded`; a listener shows `LISTEN` with the `postgres`/`mysqld` process.
3. Confirm which identity and transport the server actually sees:
   ```bash
   psql "host=db.example.com port=5432 dbname=appdb user=app sslmode=require" \
     -c "SELECT current_user, current_database(), inet_server_addr(), ssl, version FROM pg_stat_ssl WHERE pid = pg_backend_pid();"
   ```
   ```bash
   mysql -h db.example.com -P 3306 -u app -p --ssl-mode=REQUIRED appdb \
     -e "SELECT USER(), CURRENT_USER(), @@hostname, @@port, VERSION(); SHOW SESSION STATUS LIKE 'Ssl_cipher';"
   ```
   `psql` and `mysql -p` prompt for the password interactively; never paste a password into the command line on a shared host. Then follow the matching investigation.

## Stop the bleeding

- Do **not** "fix" a production login by editing `pg_hba.conf` to `trust`, adding a wildcard `'app'@'%'` with a weak password, turning `ssl = off`, setting `require_secure_transport = OFF`, or forcing `--ssl-mode=DISABLED`. **DANGER:** these changes expose credentials and data on the wire and can turn one broken client into a full compromise. Revert any such change immediately.
- Do not restart the database to apply an auth or TLS fix until you have checked that the config parses. On PostgreSQL a bad `pg_hba.conf` line blocks reload or start; on MySQL a missing or mismatched certificate makes the server start without TLS if `ssl_cert` cannot be loaded. Back up the config first: `sudo cp -p /etc/postgresql/17/main/pg_hba.conf /etc/postgresql/17/main/pg_hba.conf.bak-$(date +%F)` (Debian/Ubuntu path; use `SHOW hba_file;` to find the real one).
- For an expiring or expired certificate, check the dates before touching config:
  ```bash
  openssl s_client -connect db.example.com:5432 -starttls postgres -servername db.example.com </dev/null 2>/dev/null \
    | openssl x509 -noout -subject -issuer -dates
  ```
  Replace the file with the matching key/cert pair, then reload without dropping existing sessions (PostgreSQL: `SELECT pg_reload_conf();`; MySQL: `ALTER INSTANCE RELOAD TLS;`). A failed reload keeps the old working TLS context on both engines.
- For connection exhaustion, free a few slots by terminating only clearly idle sessions from a misbehaving client (see Investigation E). Do not restart the database: a restart drops every live transaction and triggers crash recovery.

## Root cause and investigation

#### A. Connection refused, socket missing, or wrong endpoint

**PostgreSQL**

- `psql: error: connection to server on socket "/var/run/postgresql/.s.PGSQL.5432" failed: No such file or directory` followed by `Is the server running locally and accepting connections on that socket?` means the local socket is absent: the server is stopped, runs another cluster/port, or uses a different `unix_socket_directories`. Check:
  ```bash
  pg_lsclusters                 # Debian/Ubuntu only: status, port, data dir, socket dir
  systemctl status postgresql
  sudo ss -ltnp | grep 5432
  sudo -u postgres psql -c "SHOW port; SHOW listen_addresses; SHOW unix_socket_directories;"
  ```
  Remember that `-h localhost` uses TCP while omitting `-h` uses the Unix socket. On macOS Homebrew builds the socket is often under `/tmp`.
- `connection to server at "127.0.0.1", port 5432 failed: Connection refused` means nothing accepts TCP there: `listen_addresses` excludes the interface, the port differs, a container port is not published, or a firewall/security group drops traffic. Test from the client with `pg_isready -h db.example.com -p 5432` (expect `accepting connections`) and from the server with `ss -ltnp`.

**MySQL**

- `ERROR 2002 (HY000): Can't connect to local MySQL server through socket '/var/run/mysqld/mysqld.sock' (2)` means the client chose the Unix socket and it is missing. Check `systemctl status mysql`, `mysqladmin -u root -p ping`, and `mysql -e "SHOW VARIABLES LIKE 'socket';"`. Debian/Ubuntu uses `/var/run/mysqld/mysqld.sock`; RHEL-family packages often use `/var/lib/mysql/mysql.sock`. Force TCP to separate the paths: `mysql -h 127.0.0.1 --protocol=TCP -u app -p`.
- `ERROR 2003 (HY000): Can't connect to MySQL server on '127.0.0.1:3306' (111)` means TCP was refused: `bind-address` is `127.0.0.1` only, the port is different, the container does not publish 3306, or a firewall blocks it. Check `ss -ltnp | grep 3306` on the server and `nc -vz db.example.com 3306` on the client.
- In MySQL, `-h localhost` means Unix socket and `-h 127.0.0.1` means TCP. That also changes which grant row matches: `'app'@'localhost'` does not match a TCP connection from `127.0.0.1` or from the Docker bridge address.

#### B. Authentication and host-based access

**PostgreSQL**

- `FATAL: no pg_hba.conf entry for host "10.0.0.5", user "app", database "appdb", no encryption` means the server was reached but no `pg_hba.conf` line matched. The tail describes the client's transport: `no encryption` on PostgreSQL 14+ (older servers print `SSL off`) means the rule that would have matched is probably `hostssl`, so connect with TLS. Inspect the live rules:
  ```sql
  SELECT line_number, type, database, user_name, address, auth_method, error
  FROM pg_hba_file_rules ORDER BY line_number;
  ```
  `SHOW hba_file;` prints the file path. The address the server checks is the client IP it actually sees (Docker NAT gateway, pod IP, load balancer), not the hostname you typed. Rules are first-match; a broad `host all all 0.0.0.0/0 scram-sha-256` above a `hostssl` line will accept plaintext for everyone. After editing, reload and confirm there are no parse errors:
  Then run `SELECT pg_reload_conf();` and `SELECT line_number, error FROM pg_hba_file_rules WHERE error IS NOT NULL;`.
- `FATAL: password authentication failed for user "app"` is returned for a wrong password, a missing role, or a method mismatch; PostgreSQL deliberately does not reveal which. Check:
  ```sql
  SELECT rolname, rolcanlogin, rolvaliduntil FROM pg_roles WHERE rolname = 'app';
  SHOW password_encryption;            -- scram-sha-256 is the default since PostgreSQL 14
  SELECT type, auth_method FROM pg_hba_file_rules WHERE 'app' = ANY(user_name);
  ```
  Reset with `ALTER ROLE app PASSWORD 'new-secret';`. Frequent causes: an unencoded `@`, `#`, `:`, `/`, or `?` in a `postgresql://` URL password (percent-encode it, or use keyword form `psql "host=... user=... dbname=..."`); a stale `PGPASSWORD`; connecting to a different cluster or port; a pooler such as PgBouncer whose `auth_type`/`userlist.txt` differs from the backend. PostgreSQL 19 logs a warning after successful MD5 authentication (`md5_password_warnings`); move accounts to SCRAM: `SET password_encryption = 'scram-sha-256'; ALTER ROLE app PASSWORD 'new-secret';` and use `scram-sha-256` in `pg_hba.conf`.
- `FATAL: role "app" does not exist` or `FATAL: database "appdb" does not exist` means the connection reached a server that does not have that object: wrong port/cluster, wrong database name, or the role/database was never created (`\du`, `\l`).

**MySQL**

- `ERROR 1045 (28000): Access denied for user 'app'@'10.0.0.5' (using password: YES)` means the server was reached and the login failed. The host part is the client address as the server sees it. `using password: NO` means the client sent no password (missing `-p` or empty environment variable). Diagnose as an administrator:
  ```sql
  SELECT user, host, plugin FROM mysql.user WHERE user = 'app';
  SHOW CREATE USER 'app'@'10.0.0.%';
  SHOW GRANTS FOR 'app'@'10.0.0.%';
  ```
  Create or repair the account for the host the server actually sees:
  For example: `CREATE USER 'app'@'10.0.0.%' IDENTIFIED WITH caching_sha2_password BY 'change-me';` then `GRANT SELECT, INSERT, UPDATE, DELETE ON appdb.* TO 'app'@'10.0.0.%';`.
  Check `skip_name_resolve` and whether the app connects through a proxy or NAT that rewrites the source IP. `REQUIRE SSL` accounts fail with 1045 when the client connects in plaintext, even with the right password.
- `ERROR 1524 (HY000): Plugin 'mysql_native_password' is not loaded` means the account uses a plugin that MySQL 8.4 disables by default and MySQL 9.x removes. List affected accounts with `SELECT user, host FROM mysql.user WHERE plugin = 'mysql_native_password';` and migrate them: `ALTER USER 'app'@'10.0.0.%' IDENTIFIED WITH caching_sha2_password BY 'change-me';`. On 8.4 only, `mysql_native_password=ON` under `[mysqld]` is a short-lived bridge; it does not exist on 9.x and weakens password storage.
- `ERROR 2061 (HY000): Authentication plugin 'caching_sha2_password' reported error: Authentication requires secure connection.` means a `caching_sha2_password` account's first login after a restart or cache flush used plaintext TCP and the client had no RSA public key. Use TLS (`--ssl-mode=REQUIRED`) or a Unix socket. `--get-server-public-key` works but trusts whatever key the network hands you; avoid it outside a trusted network. JDBC users see `Public Key Retrieval is not allowed` until `allowPublicKeyRetrieval=true` or TLS is enabled.

#### C. TLS and certificate errors

**PostgreSQL `sslmode` values (libpq):** `disable` (plaintext), `allow` (try plaintext, then TLS), `prefer` (default; try TLS, fall back to plaintext), `require` (TLS only, **no certificate verification**), `verify-ca` (verify chain, not hostname), `verify-full` (verify chain and hostname). For production use `verify-full` with an explicit CA:

```bash
psql "host=db.example.com port=5432 dbname=appdb user=app sslmode=verify-full sslrootcert=/etc/ssl/certs/corp-root.crt" \
  -c "SELECT ssl, version, cipher FROM pg_stat_ssl WHERE pid = pg_backend_pid();"
```

`ssl = t` proves encryption; `version` and `cipher` show what negotiated. Default root certificate locations are `~/.postgresql/root.crt` on Linux/macOS and `%APPDATA%\postgresql\root.crt` on Windows. `server does not support SSL, but SSL was required` means the server has `ssl = off` or its certificate failed to load (check `SHOW ssl;` and the server log; the server keeps the previous TLS context if a reload fails). `SSL error: certificate verify failed` means a missing/wrong CA, a self-signed certificate, or an expired one; a hostname mismatch reports `server certificate for "..." does not match host name "..."`. Node `pg` and some drivers treat `sslmode=require` as full verification, so copy connection strings deliberately.

**MySQL `--ssl-mode` values:** `DISABLED`, `PREFERRED` (default; opportunistic TLS), `REQUIRED` (encrypted, no verification), `VERIFY_CA`, `VERIFY_IDENTITY`. Verify with `SHOW SESSION STATUS LIKE 'Ssl_cipher';` — a non-empty value such as `TLS_AES_256_GCM_SHA384` means TLS is active; an empty value means plaintext.

- `ERROR 3159 (HY000): Connections using insecure transport are prohibited while --require_secure_transport=ON.` means the server refuses plaintext. MySQL 9.7 defaults `require_secure_transport=ON` on managed services such as RDS, and many operators enable it on 8.4. A Unix socket counts as secure; an SSH tunnel does **not**, because the hop from the tunnel endpoint to MySQL is still plain TCP. Add `--ssl-mode=REQUIRED` (or `VERIFY_IDENTITY` with `--ssl-ca`).
- `ERROR 2026 (HY000): SSL connection error: ...` usually means the client cannot read the CA/cert/key file, the file is not valid PEM, or the server offers no TLS (or incompatible `tls_version`). Check on the server: `SHOW VARIABLES LIKE 'ssl_cert'; SHOW VARIABLES LIKE 'ssl_ca'; SHOW VARIABLES LIKE 'tls_version'; SHOW GLOBAL STATUS LIKE 'Ssl_server_not_after';`. Do not use `SHOW VARIABLES LIKE 'have_ssl'`; it is gone in MySQL 8.4 and 9.x. After replacing certificate files, run `ALTER INSTANCE RELOAD TLS;`; if the files are mismatched the statement fails and the old TLS context stays active. Verify the chain from the client:
  ```bash
  openssl s_client -connect db.example.com:3306 -starttls mysql -servername db.example.com \
    -CAfile /etc/ssl/certs/corp-ca.pem -verify_hostname db.example.com </dev/null 2>/dev/null \
    | openssl x509 -noout -subject -issuer -dates
  ```
  Look for `Verify return code: 0 (ok)` and a future `notAfter`.

#### D. Charset and collation errors

**PostgreSQL**

- `SHOW server_encoding; SHOW client_encoding;` show the database encoding (fixed at `initdb`/`CREATE DATABASE`) and the per-session conversion. `SELECT datname, pg_encoding_to_char(encoding) AS encoding, datcollate, datctype FROM pg_database WHERE datname = current_database();` shows the database settings.
- `ERROR: invalid byte sequence for encoding "UTF8": 0xe4 0xb8` means the client sent bytes that are not valid UTF-8 (for example a GBK or Latin-1 file loaded while `client_encoding` is `UTF8`). Fix the data at the source (see [CSV, JSON, and encoding pipelines](./csv-json-encoding-pipelines.md)) or load with the correct encoding (`COPY ... FROM ... WITH (FORMAT csv, ENCODING 'GB18030')` converts on input).
- `ERROR: character with byte sequence 0x... in encoding "UTF8" has no equivalent in encoding "LATIN1"` means `client_encoding` is narrower than the data. Set `PGCLIENTENCODING=UTF8` for the client or `SET client_encoding = 'UTF8';` for the session; check that the driver does not force `SQL_ASCII`.
- `ERROR: new encoding (UTF8) is incompatible with the encoding of the template database (SQL_ASCII)` appears when creating a database from `template1`, which inherited a non-UTF8 encoding. Create from `template0` instead:
  ```sql
  CREATE DATABASE appdb WITH ENCODING 'UTF8' TEMPLATE template0;
  ```
  Database encoding cannot be altered in place; dump with `pg_dump --encoding=UTF8`, create a new database, and restore.

**MySQL**

- Check the whole chain with `SHOW VARIABLES LIKE 'character_set%'; SHOW VARIABLES LIKE 'collation%';`. Expect `utf8mb4` everywhere and `utf8mb4_0900_ai_ci` on MySQL 8.x.
- `ERROR 1366 (HY000): Incorrect string value: '\xF0\x9F\x98\x80' for column 'name' at row 1` means a 4-byte character (emoji) reached a `utf8mb3` column or a connection whose `character_set_client` is not `utf8mb4`. Check `SHOW CREATE TABLE users\G` for `CHARSET=` and `SHOW VARIABLES LIKE 'character_set_client';`. Fix the session (`SET NAMES utf8mb4;` or client `--default-character-set=utf8mb4`) and convert the table:
  Run `ALTER TABLE users CONVERT TO CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;`.
  That statement rebuilds the table and blocks writes while it runs; schedule it or use online schema change tooling for large tables. `ALTER DATABASE appdb CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;` only changes the default for new tables. Avoid the legacy `utf8` alias; it means `utf8mb3`.
- `ERROR 1267 (HY000): Illegal mix of collations (utf8mb4_0900_ai_ci,IMPLICIT) and (utf8mb4_general_ci,IMPLICIT) for operation '='` means a comparison or join mixes collations, usually after migrating only some tables. Find stragglers:
  ```sql
  SELECT TABLE_NAME, COLUMN_NAME, COLLATION_NAME
  FROM information_schema.COLUMNS
  WHERE TABLE_SCHEMA = 'appdb' AND COLLATION_NAME IS NOT NULL
    AND COLLATION_NAME <> 'utf8mb4_0900_ai_ci';
  ```
  Convert those tables, or add an explicit `COLLATE` in the query (this usually prevents index use on the cast column). Remember `_ai_ci` is accent-insensitive and case-insensitive, so `'a' = 'A'` and `'e' = 'é'` in unique keys; use `utf8mb4_0900_as_cs` where that matters.
- `ERROR 1071 (42000): Specified key was too long; max key length is 3072 bytes` means a composite index exceeds the InnoDB limit (768 `utf8mb4` characters on the default 16 KiB page). Shorten columns, use a prefix index (`INDEX idx_url (url(255))`), or index a generated hash column:
  Or add `url_hash BINARY(32) GENERATED ALWAYS AS (UNHEX(SHA2(url, 256))) STORED` and index that column.

#### E. Too many connections

**PostgreSQL**

- `FATAL: sorry, too many clients already` means `max_connections` is full. `FATAL: remaining connection slots are reserved for non-replication superuser connections` means only the `superuser_reserved_connections` slots remain (default 3). Check `SHOW max_connections; SHOW superuser_reserved_connections;` and group the sessions:
  ```sql
  SELECT state, count(*) FROM pg_stat_activity GROUP BY state ORDER BY count(*) DESC;
  SELECT usename, application_name, client_addr, count(*)
  FROM pg_stat_activity GROUP BY 1, 2, 3 ORDER BY 4 DESC;
  ```
  Connect as a superuser or over the local socket to get in. To free slots, preview first, then terminate only clearly idle sessions:
  ```sql
  -- Preview first with SELECT pid, usename, client_addr, state, now() - state_change AS idle_for
  -- DANGER: terminates the matching sessions and rolls back any open transaction on them
  SELECT pg_terminate_backend(pid)
  FROM pg_stat_activity
  WHERE state = 'idle' AND now() - state_change > interval '10 minutes' AND pid <> pg_backend_pid();
  ```
  Root fixes: budget pool sizes across all app replicas against `max_connections`; put PgBouncer in transaction mode in front (disable server-side prepared statements or set `pgbouncer=true` where the driver supports it); set `idle_in_transaction_session_timeout` and `idle_session_timeout` (PostgreSQL 14+), for example `ALTER ROLE app SET idle_in_transaction_session_timeout = '30s';`; add `statement_timeout`; fix connection leaks in code. Raising `max_connections` needs a restart and costs memory per backend; it is a stopgap, not a fix.

**MySQL**

- `ERROR 1040 (08004): Too many connections` means `max_connections` (default 151) is full. Accounts with `CONNECTION_ADMIN` (or the deprecated `SUPER`) get one extra slot (`max_connections + 1`); a dedicated `admin_address`/`admin_port` interface is an alternative for MySQL 8.0+. Inspect:
  ```sql
  SHOW GLOBAL STATUS WHERE Variable_name IN
    ('Threads_connected', 'Max_used_connections', 'Connection_errors_max_connections');
  SELECT user, SUBSTRING_INDEX(host, ':', 1) AS client, command,
         COUNT(*) AS conns, MAX(time) AS longest_s
  FROM information_schema.processlist
  GROUP BY 1, 2, 3 ORDER BY conns DESC;
  ```
  Many rows in `Sleep` with large `longest_s` point to leaked or oversized pools; many `Query` rows point to slow queries or lock waits holding connections. From an admin session, `KILL <id>;` closes a connection and `KILL QUERY <id>;` cancels its current statement; **DANGER:** killing a connection rolls back its transaction. Root fixes: pool `maximumPoolSize` × replica count below `max_connections`; pool `maxLifetime` shorter than `wait_timeout` (default 28800 s); connection proxy (ProxySQL, MySQL Router); `SET PERSIST max_connections = 300;` persists a larger limit in `mysqld-auto.cnf` (verify with `SELECT @@max_connections;` after reconnect) while `SET GLOBAL` is lost on restart.

## Solutions

### Safe default

1. Fix the layer named by the error, one change at a time, with a backup of the config file and a reload rather than a restart where possible.
2. PostgreSQL: connect with `sslmode=verify-full` and an explicit `sslrootcert`; allow only `hostssl` lines with `scram-sha-256` for TCP; keep `local peer` or `local scram-sha-256` for administration. Verify with the `pg_hba_file_rules` query and a successful `psql` login.
3. MySQL: use `caching_sha2_password` accounts scoped to the real client subnets, `--ssl-mode=VERIFY_IDENTITY --ssl-ca=...` on clients, `require_secure_transport=ON` on 9.7 and on 8.4 where all clients support TLS, and `utf8mb4` / `utf8mb4_0900_ai_ci` for new schemas.
4. Fix the connection budget: sum every pool's maximum across replicas, add admin headroom, and keep the total below `max_connections`. Add timeouts (`statement_timeout`, `idle_in_transaction_session_timeout` on PostgreSQL; `max_execution_time`, `wait_timeout` on MySQL) so leaked or stuck sessions cannot exhaust slots.
5. For charset problems, fix connection charset first, then convert tables, then run a round-trip test with Chinese text and an emoji.

### Alternatives and trade-offs

- **Managed database TLS**: providers often terminate TLS at a proxy and expose a CA bundle to download; use `verify-full`/`VERIFY_IDENTITY` with that CA. Their `require`/`PREFERRED` defaults may not verify anything, and some poolers (PgBouncer in transaction mode) do not support prepared statements. Trade-off: verifying identity costs one CA file per client image and breaks when the provider rotates the CA.
- **PgBouncer or ProxySQL in front of the database**: dramatically lowers backend connections and centralizes TLS, but adds a hop, its own auth configuration, and transaction-mode caveats (no session state or prepared statements across transactions in PgBouncer).
- **Unix socket or private network instead of public TCP**: removes TLS certificate management inside a trusted host/network, but is unavailable to remote clients and container networks without shared volumes; still enable TLS for anything crossing a network boundary.
- **MySQL 8.4 `mysql_native_password=ON` bridge**: lets legacy clients connect while drivers are upgraded, but it is removed in 9.x and uses a weaker hash. Prefer upgrading clients and switching accounts to `caching_sha2_password`.
- **Converting a large table to `utf8mb4` online**: `ALTER TABLE ... CONVERT TO CHARACTER SET` rebuilds the table and blocks writes; `pt-online-schema-change` or `gh-ost` avoid the long block at the cost of triggers, disk space, and a more complex failure mode. Test on a copy and watch replication lag.

## Verify the fix

- PostgreSQL login and TLS: the `psql` command in triage returns `ssl = t`, the expected `current_user`, and `inet_server_addr()`; a plaintext attempt (`sslmode=disable`) is rejected when TLS is enforced.
- MySQL login and TLS: `SHOW SESSION STATUS LIKE 'Ssl_cipher';` returns a non-empty cipher, `CURRENT_USER()` matches the intended grant row, and a plaintext attempt (`--ssl-mode=DISABLED`) fails with 3159 when `require_secure_transport=ON`.
- Charset round trip on either engine: `SELECT '中文 😀' AS roundtrip;` returns the same text through the application's driver, and writing/reading the same value in a test row succeeds.
- Connection headroom: PostgreSQL `SELECT count(*) FROM pg_stat_activity;` stays well below `max_connections - superuser_reserved_connections`; MySQL `Threads_connected` stays below `max_connections`, and `Connection_errors_max_connections` stops increasing.
- Certificate health: `openssl s_client` reports `Verify return code: 0 (ok)` and `notAfter` is comfortably in the future; `SELECT ssl, version FROM pg_stat_ssl WHERE pid = pg_backend_pid();` or `SHOW GLOBAL STATUS LIKE 'Ssl_server_not_after';` shows the new certificate after reload.

## Rollback and aftercare

- Restore the saved `pg_hba.conf`/`my.cnf` copy and reload (`SELECT pg_reload_conf();` or `systemctl reload postgresql`; MySQL restart or `ALTER INSTANCE RELOAD TLS;`). Existing sessions keep the old rules until they reconnect, so test with a fresh connection and remember that open sessions are not cut off by a rollback.
- Roll back a charset conversion only from a backup or by converting back with `ALTER TABLE ... CONVERT TO CHARACTER SET <old>`, which is lossy if characters outside the old charset were written. Always snapshot or dump before converting.
- Aftercare: monitor certificate expiry with an alert at least 30 days ahead; check `pg_hba_file_rules` for `error IS NOT NULL` and `pg_hba_file_rules` coverage in monitoring; alert at 80% of connection limits; keep `utf8mb4` in schema review; rotate credentials and remove unused accounts; verify backups of role/grant definitions (`pg_dumpall --globals-only`).

## Common mistakes

- Setting `trust` in `pg_hba.conf`, opening `'app'@'%'`, or disabling TLS/`require_secure_transport` on production to make an error disappear.
- Editing `pg_hba.conf` and forgetting to reload, or appending the new rule after a broader first-match rule.
- Believing `sslmode=require` or `--ssl-mode=REQUIRED` verifies the server certificate; it only encrypts.
- Treating MySQL `localhost` and `127.0.0.1` as interchangeable: one uses the socket and matches `'user'@'localhost'`, the other uses TCP and matches the client IP.
- Putting a password with `@`, `#`, or `:` unencoded into a `postgresql://` URL, or leaving `PGPASSWORD` in a shell profile or CI log.
- Changing `character_set_server` and assuming existing columns changed; existing tables need `ALTER TABLE ... CONVERT TO CHARACTER SET utf8mb4`.
- Mixing `utf8mb4_general_ci` and `utf8mb4_0900_ai_ci` across joined tables, or relying on case-sensitive uniqueness under a `_ci` collation.
- Raising `max_connections` or restarting the database to clear `too many clients` instead of fixing pool sizing and leaks.

## Official documentation

- [PostgreSQL documentation](https://www.postgresql.org/docs/) — official SQL, server configuration, backup and locking reference.
- [MySQL documentation](https://dev.mysql.com/doc/) — official MySQL server, client and replication guides.
- [Redis documentation](https://redis.io/docs/latest/) — official Redis commands, persistence and memory guidance.

## Related pages

- [Slow queries, EXPLAIN, and indexes](./slow-queries-explain-indexes.md)
- [Transactions, locks, and deadlocks](./transactions-locks-deadlocks.md)
- [Backups and restore verification](./backups-restore-verification.md)
- [CSV, JSON, and encoding pipelines](./csv-json-encoding-pipelines.md)
- [Data safety rules](./data-safety-rules.md)
