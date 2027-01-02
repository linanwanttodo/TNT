---
title: "Redis operations and memory issues"
domain: data
tags: [redis, redis-cli, memory, maxmemory, eviction, bigkeys, hotkeys, persistence, rdb, aof, slowlog, cluster, acl, oom]
symptoms:
  - "NOAUTH Authentication required"
  - "WRONGPASS invalid username-password pair or user is disabled"
  - "OOM command not allowed when used memory > 'maxmemory'"
  - "MISCONF Redis is configured to save RDB snapshots, but it is currently not able to persist on disk"
  - "LOADING Redis is loading the dataset in memory"
  - "READONLY You can't write against a read only replica"
  - "CROSSSLOT Keys in request don't hash to the same slot"
  - "CLUSTERDOWN The cluster is down"
  - "Redis latency spikes, client timeouts, or blocked clients"
  - "Memory grows until the host OOM killer fires"
  - "Cache keys never expire and hit rate drops"
risk: high
---

# Redis operations and memory issues

## When to use

Use this page when Redis (7.x or 8.x) refuses connections or commands, hits its memory limit, evicts keys unexpectedly, shows latency spikes, fails background saves (`MISCONF`), or returns cluster errors. It covers authentication and ACLs, `maxmemory` and eviction policies, big-key and hot-key diagnosis, slowlog and latency checks, RDB/AOF persistence, and cluster basics. Backup and restore drills for Redis live in [Backups and restore verification](./backups-restore-verification.md); this page focuses on day-two operations.

## 30-second triage

1. Check reachability and the first error the server returns:
   ```bash
   redis-cli -h redis.example.com -p 6379 PING
   ```
   `PONG` means the server is up and unauthenticated access is allowed. `NOAUTH Authentication required.` → Investigation A. `Could not connect ... Connection refused` → server down, wrong port, `bind` address, or firewall. `LOADING ...` → wait for dataset load. `READONLY ...` → you reached a replica.
2. Check memory headroom and eviction state:
   ```bash
   redis-cli --user ops --askpass INFO memory | grep -E '^(used_memory:|used_memory_rss:|used_memory_peak:|maxmemory:|maxmemory_policy:|mem_fragmentation_ratio:)'
   redis-cli --user ops --askpass INFO stats | grep -E '^(evicted_keys|rejected_connections|keyspace_hits|keyspace_misses|expired_keys)'
   redis-cli --user ops --askpass INFO clients | grep -E '^(connected_clients|blocked_clients|maxclients)'
   ```
   `maxmemory:0` means no limit: Redis grows until the host runs out of RAM. `used_memory` near `maxmemory` explains `OOM` errors or heavy eviction. `rejected_connections` above zero means `maxclients` was hit.
3. Decide the branch: auth/TLS/replica → A; memory/OOM/eviction → B; latency/slow commands/big keys → C; persistence/`MISCONF` → D; cluster errors → E.

## Stop the bleeding

- **`OOM command not allowed when used memory > 'maxmemory'.`** Reads still work; memory-allocating writes fail. Free memory safely by scanning and unlinking clearly stale keys:
  ```bash
  # Preview the matching keys first
  redis-cli --user ops --askpass --scan --pattern 'cache:tmp:*' --count 500 | head -50
  # Delete in batches with UNLINK (non-blocking free)
  redis-cli --user ops --askpass --scan --pattern 'cache:tmp:*' --count 500 | head -5000 \
    | xargs -r -n 50 redis-cli --user ops --askpass UNLINK
  ```
  `DEL` blocks the single-threaded event loop while freeing a large value; `UNLINK` frees asynchronously. Never use `KEYS *` or `FLUSHALL` as a quick fix: **DANGER:** `FLUSHALL` deletes every key in every database immediately, and `KEYS *` blocks Redis while scanning the whole keyspace.
- If the host has genuine free RAM, raising the limit buys time: `redis-cli CONFIG SET maxmemory 6gb`, then `CONFIG REWRITE` to persist it (only works when Redis was started with a config file; otherwise edit `redis.conf`). **DANGER:** check `free -h` first; raising `maxmemory` beyond available RAM invites the kernel OOM killer, which can kill Redis or another process.
- Switching to an eviction policy is a deliberate design choice, not first aid: `CONFIG SET maxmemory-policy allkeys-lru` evicts **any** key, including locks, queues, and sessions. If the instance stores more than disposable cache, split instances or use `volatile-lru` and make sure cache keys carry TTLs.
- **`MISCONF Redis is configured to save RDB snapshots, but it is currently not able to persist on disk...`** means background saving failed and `stop-writes-on-bgsave-error yes` (default) blocked writes. Find the cause (disk full, permissions on `dir`, fork failure) and fix it. `CONFIG SET stop-writes-on-bgsave-error no` lets writes continue, but **DANGER:** you are now running with no working snapshot; restore the setting to `yes` as soon as the save succeeds.
- **Latency spike**: find the offending command with `SLOWLOG GET 10` and stop it. Usual suspects are `KEYS *`, `HGETALL`/`LRANGE`/`SMEMBERS` on large keys, huge `DEL`, `FLUSHALL`/`FLUSHDB`, synchronous `SAVE`, slow Lua scripts, and `BGSAVE`/AOF rewrite forks. `CLIENT LIST` shows clients and their last command; `CLIENT KILL ID <id>` disconnects a runaway client if necessary.
- **`LOADING Redis is loading the dataset in memory`**: wait. `INFO persistence` shows `loading:1`. Restarting restarts the load and prolongs the outage; `SHUTDOWN NOSAVE` is **DANGER** and loses data written since the last save.

## Root cause and investigation

#### A. Connections, authentication, ACLs, and replicas

- `Could not connect to Redis at host:6379: Connection refused` → Redis is not running, listens on another port, or `bind 127.0.0.1 ::1` only. Check `systemctl status redis-server`, `sudo ss -ltnp | grep 6379`, `redis-cli -h 127.0.0.1 PING` on the server, and the firewall or container port mapping.
- `DENIED Redis is running in protected mode because protected mode is enabled and no password is set for the default user...` → Redis accepts only loopback connections until you set a password/ACL user, bind to trusted interfaces, or (not recommended) set `protected-mode no`. Keep protected mode on and configure authentication.
- `NOAUTH Authentication required.` → no credentials were sent. Use `redis-cli --user app --askpass` (prompts without echoing), or export `REDISCLI_AUTH` in the environment (refer to the variable by name; never commit its value). Avoid `-a <password>` on shared hosts because it appears in `ps` output and shell history. Raw protocol: `AUTH <password>` for the default user or `AUTH <user> <password>`.
- `WRONGPASS invalid username-password pair or user is disabled.` → wrong password, wrong username, or the user is `off`. As an admin, inspect `ACL GETUSER app` (look at `on`/`off` and `passwords`) and `ACL LIST`. `ACL LOG` shows recent denied commands and the reason (`-NOAUTH`, `-NOPERM`, `-WRONGPASS`).
- ACL basics (Redis 6+): create one least-privilege user per application instead of sharing the default user:
  ```text
  ACL SETUSER app on >replace-with-a-strong-password ~cache:* +get +set +del +unlink +expire +ttl +scan
  ACL SAVE
  ```
  Run `ACL SETUSER` interactively or through a secret manager so the password is not logged. `ACL SAVE` writes the users to the configured `aclfile`; without an `aclfile`, put `user app ...` lines in `redis.conf` and call `ACL LOAD`. Verify with `ACL GETUSER app` and a test login: `redis-cli --user app --askpass ACL WHOAMI`.
- TLS: start the server with `tls-port 6380`, `tls-cert-file`, `tls-key-file`, `tls-ca-cert-file`, and `tls-auth-clients yes|no`; connect with `redis-cli --tls --cacert /etc/ssl/certs/ca.crt --user app --askpass -h redis.example.com -p 6380 PING`. Check certificate dates like any TLS service:
  ```bash
  openssl s_client -connect redis.example.com:6380 -CAfile /etc/ssl/certs/ca.crt -verify_hostname redis.example.com </dev/null 2>/dev/null \
    | openssl x509 -noout -subject -issuer -dates
  ```
- `READONLY You can't write against a read only replica.` → the client connected to a replica. Check `INFO replication` (`role:master` or `role:slave`, `master_link_status:up`, `connected_slaves`). Send writes to the primary; in Redis Cluster, a cluster-aware client follows `MOVED` redirects to the owning primary automatically. A standalone replica can be made writable with `READWRITE`, but those writes never reach the primary and are lost on failover — avoid it.
- `LOADING Redis is loading the dataset in memory` during startup is normal for a large RDB or AOF; `INFO persistence` (`loading:1`), `INFO server` (`uptime_in_seconds`), and the Redis log show progress. If it never finishes, check disk I/O, RDB/AOF integrity (`redis-check-rdb`, `redis-check-aof`), and free memory.

#### B. Memory, `maxmemory`, and eviction

- `INFO memory` is the primary view:
  - `used_memory`: bytes allocated for the dataset plus internal overhead; this is what `maxmemory` compares against.
  - `used_memory_rss`: resident memory reported by the OS (includes fragmentation and allocator overhead).
  - `used_memory_peak`: high-water mark since start (reset on restart).
  - `maxmemory`: configured limit; `0` means unlimited.
  - `maxmemory_policy`: what happens when the limit is reached.
  - `mem_fragmentation_ratio`: RSS divided by `used_memory`. Above roughly 1.5 means significant fragmentation; below 1 means part of Redis has been swapped or the OS reclaimed pages, which is dangerous for latency. `allocator_frag_ratio` and `mem_fragmentation_bytes` give more detail. `MEMORY DOCTOR` prints a short diagnosis; `MEMORY STATS` shows the full breakdown; `MEMORY PURGE` asks jemalloc to return free pages (best effort).
- `OOM command not allowed when used memory > 'maxmemory'.` happens when `used_memory` exceeds `maxmemory` and no key can be evicted: the policy is `noeviction` (the default), or it is a `volatile-*` policy and no keys with a TTL exist. Reads, `DEL`, `UNLINK`, and TTL inspection still work; writes that allocate memory fail.
- Eviction policies:
  - `noeviction`: reject writes when full. Correct for queues, locks, and primary data; requires capacity planning and alerts.
  - `allkeys-lru` / `allkeys-lfu`: evict any key; the standard choice for a pure cache. LFU keeps frequently used keys when a scan touches many cold keys once.
  - `volatile-lru` / `volatile-lfu` / `volatile-ttl` / `volatile-random`: evict only keys that have a TTL. If cache keys have no TTL, this behaves like `noeviction` and produces `OOM` errors.
  - `allkeys-random`: evict a random key; rarely appropriate.
- Memory growth without eviction usually comes from: keys without TTL (`INFO keyspace` shows `keys` and `expires` per database; `TTL key` returns `-1` for no expiry), unbounded collections (hashes, lists, sets, streams, sorted sets), client output buffers (`INFO clients`: `client_recent_max_output_buffer`, `CLIENT LIST` fields `omem`/`tot-mem`, and `maxmemory-clients` in Redis 7+), the replication backlog (`repl-backlog-size`), Lua script cache, and allocator fragmentation. `INFO stats` `evicted_keys` climbing means the cache is undersized or TTLs are too long; hit rate is `keyspace_hits / (keyspace_hits + keyspace_misses)`.
- Fork memory: `BGSAVE` and AOF rewrite fork the process; copy-on-write can push memory toward double the dataset size on write-heavy workloads. `INFO persistence` `rdb_last_cow_size` shows the last fork's extra memory. Keep host headroom or set `vm.overcommit_memory = 1` on Linux, and alert before memory is exhausted.

#### C. Big keys, hot keys, slowlog, and latency

- Find big keys without blocking the server:
  ```bash
  redis-cli --user ops --askpass --bigkeys -i 0.1
  redis-cli --user ops --askpass --memkeys --memkeys-samples 5 -i 0.1
  redis-cli --user ops --askpass MEMORY USAGE user:42:profile SAMPLES 5
  ```
  `--bigkeys` scans with `SCAN` and reports the largest key per type; `-i 0.1` sleeps 0.1 seconds per 100 scan cycles to limit load. `MEMORY USAGE key SAMPLES 0` samples every element for an exact answer, which can block on a huge key — start with the default sampling.
- Why big keys hurt: Redis executes commands on one thread, so `DEL` on a million-element hash, `HGETALL`, `LRANGE 0 -1`, `SMEMBERS`, or `ZRANGE 0 -1` blocks every other client for the duration. Big keys also skew cluster slot sizes and slow AOF rewrites and replication. Use `HSCAN`/`SSCAN`/`ZSCAN`/`SCAN` for iteration, `UNLINK` for deletion, and split huge collections into buckets (`user:42:bucket:7`) at the application level.
- Hot keys: a single key taking most traffic is limited by one CPU core. `redis-cli --hotkeys` requires an LFU policy (`allkeys-lfu` or `volatile-lfu`) and samples `OBJECT FREQ key`. Mitigations: RESP3 client-side caching (client tracking), key splitting (`hot:{0..N}`), or read replicas for read-heavy traffic (accepting replication lag). `INFO commandstats` (`cmdstat_get:calls=...,usec=...`) shows which commands dominate.
- Slowlog:
  ```bash
  redis-cli --user ops --askpass SLOWLOG GET 10
  redis-cli --user ops --askpass SLOWLOG LEN
  redis-cli --user ops --askpass CONFIG GET slowlog-log-slower-than slowlog-max-len
  ```
  Entries show command id, Unix timestamp, duration in microseconds, and arguments. Arguments can contain personal data or secrets, so do not paste slowlog output into tickets without redaction. `slowlog-log-slower-than` is in microseconds (`10000` = 10 ms; `0` logs every command, negative disables), `slowlog-max-len` defaults to 128. The slowlog measures execution time, not queueing or network time.
- Latency:
  ```bash
  redis-cli --user ops --askpass --latency -h redis.example.com
  redis-cli --user ops --askpass --latency-history -i 5 -h redis.example.com
  redis-cli --user ops --askpass LATENCY LATEST
  redis-cli --user ops --askpass LATENCY DOCTOR
  ```
  `--latency` samples `PING` continuously; `--latency-history` prints per-interval summaries. `--intrinsic-latency 5` run on the Redis host measures kernel scheduling latency without touching the dataset. Common causes of spikes: `KEYS *`, big `DEL`, `FLUSHALL`/`FLUSHDB`, `SAVE` (synchronous; use `BGSAVE`), AOF `appendfsync always`, transparent huge pages, swapping, fork pauses during `BGSAVE`/AOF rewrite, long Lua scripts, huge `MGET`/pipelines, and network saturation.
- Never use `KEYS pattern` in production. Iterate with `SCAN` (`redis-cli --scan --pattern 'session:*' --count 500`) or `HSCAN`/`SSCAN`/`ZSCAN`; `SCAN` is incremental and may return duplicates, which is fine for cleanup jobs.

#### D. Persistence and `MISCONF`

- Inspect the configuration: `CONFIG GET save` (RDB save points, for example `3600 1 300 100 60 10000`), `CONFIG GET appendonly` (`yes`/`no`), `CONFIG GET appendfsync` (`everysec` default, `always`, `no`), `CONFIG GET dir dbfilename`, and `CONFIG GET appenddirname`.
- Background operations: `BGSAVE` writes an RDB snapshot; `BGREWRITEAOF` compacts the AOF. Check `INFO persistence` for `rdb_bgsave_in_progress`, `rdb_last_bgsave_status:ok`, `rdb_last_bgsave_time_sec`, `aof_enabled`, `aof_rewrite_in_progress`, `aof_last_bgrewrite_status:ok`, `aof_last_write_status:ok`. `LASTSAVE` returns the Unix time of the last successful RDB save.
- `MISCONF Redis is configured to save RDB snapshots, but it is currently not able to persist on disk. Commands that may modify the data set are disabled...` means the last `BGSAVE` failed while `stop-writes-on-bgsave-error yes` is active. Diagnose in this order:
  1. Redis log (`journalctl -u redis-server`, `/var/log/redis/redis-server.log`, or the configured `logfile`) — look for `Background saving error`, `fork: Cannot allocate memory`, `Permission denied`, or `No space left on device`.
  2. Disk space on `dir`: `df -h "$(redis-cli --user ops --askpass CONFIG GET dir | tail -1)"`.
  3. Ownership and permissions of `dir` and `dbfilename` (the Redis user must be able to write).
  4. Host memory and overcommit for fork: `free -h`, `sysctl vm.overcommit_memory` (recommended `1` for Redis hosts with BGSAVE).
  After fixing the cause, run `BGSAVE` and confirm `rdb_last_bgsave_status:ok` before re-enabling `stop-writes-on-bgsave-error yes`.
- Replication is not a backup: a replica applies `FLUSHALL`, `DEL`, and bad writes from the primary. `INFO replication` shows `role`, `connected_slaves`, `master_link_status`, and `master_repl_offset`. `WAIT numreplicas timeout` waits for replica acknowledgment on critical writes at the cost of latency. See [Backups and restore verification](./backups-restore-verification.md) for `redis-cli --rdb`, `redis-check-rdb`, and isolated restore tests.

#### E. Cluster basics

- Always connect with `-c` for ad-hoc commands (`redis-cli -c -h redis.example.com -p 7000`); without it, keys owned by another node return `MOVED 12345 10.0.0.2:7001`. Production clients must be cluster-aware.
- Health: `CLUSTER INFO` should show `cluster_state:ok` and `cluster_slots_assigned:16384`; `CLUSTER NODES` (or `CLUSTER SHARDS` in newer versions) lists each node, its slots, master/replica role, and flags (`fail?`, `fail`, `myself,master`).
- `CROSSSLOT Keys in request don't hash to the same slot` → a multi-key command (`MGET`, `MSET`, `SUNION`, `MULTI`/`EXEC`, Lua `EVAL` with several keys) touched keys in different hash slots. Use hash tags so related keys share a slot: `{user:42}:profile` and `{user:42}:sessions` hash only the text inside the braces. Every key in a Lua script or transaction must be in the same slot.
- `CLUSTERDOWN The cluster is down` or `CLUSTERDOWN Hash slot not served` → not all 16384 slots are assigned, or a primary failed without a replica taking over. Check `CLUSTER INFO`, `CLUSTER NODES`, and node logs. `cluster-require-full-coverage no` lets the cluster serve covered slots when others are down, at the cost of partial availability.
- During resharding, clients can see `ASK` redirects and `TRYAGAIN Multiple keys request during rehashing of slot`; a cluster-aware client retries automatically. Manual `CLUSTER FAILOVER` is **DANGER** on production; test failover in staging and rely on replicas plus `cluster-node-timeout` for automatic promotion.

## Solutions

### Safe default

1. **Authentication**: one ACL user per application with a key-prefix and command allowlist (`~prefix:* +@read +@write ...`), strong passwords stored in a secret manager, `--askpass`/`REDISCLI_AUTH` instead of `-a`, TLS on any untrusted network, `protected-mode yes`, and `bind` on private interfaces only.
2. **Memory**: set `maxmemory` explicitly (commonly 60 to 75 percent of host RAM, leaving room for fork and fragmentation). Choose the policy by role: `allkeys-lru` or `allkeys-lfu` for pure caches, `noeviction` for queues/locks/state with alerts. Ensure every cache key has a TTL. Alert at 80 percent `used_memory/maxmemory`, on `evicted_keys` spikes, `rejected_connections`, `mem_fragmentation_ratio` above 1.5, and on host memory pressure.
3. **Separate workloads**: keep cache instances separate from locks/queues/state, or use separate instances/clusters. Logical databases inside one Redis instance share the same `maxmemory` and eviction policy, so they are not isolation.
4. **Command hygiene**: no `KEYS *`, `FLUSHALL`, `FLUSHDB`, `SAVE`, or `DEBUG` in production; iterate with `SCAN`/`HSCAN`/`SSCAN`/`ZSCAN`; delete large keys with `UNLINK`; bound every collection with a TTL or an explicit trim (`LTRIM`, `XADD MAXLEN`, `ZREMRANGEBYRANK`).
5. **Persistence**: decide RPO per use case. Caches may use RDB only or none; stateful data should use AOF `everysec` plus RDB. Monitor `rdb_last_bgsave_status`, `aof_last_write_status`, disk space, fork memory (`rdb_last_cow_size`), and `MISCONF` errors.
6. **Observe**: run `--bigkeys -i 0.1` and review `SLOWLOG GET` periodically off-peak; watch `INFO commandstats`; monitor `--latency-history`, `connected_clients`, `blocked_clients`, `evicted_keys`, and hit rate.
7. **Cluster**: use hash tags for related keys, a cluster-aware client, and alert on `cluster_state:fail`, unassigned slots, and node flags.

### Alternatives and trade-offs

- **Eviction policy choice**: `allkeys-lru` is simple and effective for uniform caches; `allkeys-lfu` protects a small hot set against occasional scans but needs LFU counters (`OBJECT FREQ`); `volatile-lru` protects non-TTL keys but fails with `OOM` if cache keys lack TTLs; `noeviction` is safest for state and needs capacity alerts.
- **Scaling**: vertical scaling keeps one instance and all commands simple; Redis Cluster shards data across primaries but imposes hash-slot rules on multi-key operations; managed Redis adds automated failover, backups, and monitoring at a higher cost.
- **Hot-key mitigation**: client-side caching or read replicas offload reads with some staleness; splitting a hot key (`hot:{0..15}`) distributes writes but requires the application to aggregate reads.
- **Big-key remediation**: splitting a large hash into buckets or chunking a large value into multiple keys fixes latency, but existing keys need a migration path (write new format, read both, delete old).
- **Persistence modes**: RDB only (fast restarts, minutes of data loss possible), AOF `everysec` (about one second of loss, larger files and rewrite I/O), both (recommended for stateful data), or replication only (no local copy; a `FLUSHALL` replicates). Choose based on how much data loss the use case tolerates.
- **Sentinel vs Cluster**: Sentinel provides failover for a single primary/replica set without slot constraints; Cluster adds horizontal scaling and requires hash-tag discipline.

## Verify the fix

- Connectivity and auth: `redis-cli --user app --askpass PING` returns `PONG`; `ACL WHOAMI` returns `app`; `ACL LOG` shows no unexpected `NOPERM` entries; TLS connections show the expected certificate dates.
- Memory: `INFO memory` shows `used_memory` comfortably below `maxmemory` (or `maxmemory:0` is intentional and host memory has headroom); `INFO stats` `evicted_keys` is flat under `noeviction` or stable under a cache policy; `MEMORY DOCTOR` reports no critical problem; `used_memory_rss` is within the host budget.
- Persistence: `BGSAVE` completes with `rdb_last_bgsave_status:ok`; `INFO persistence` shows `aof_last_write_status:ok` and `aof_last_bgrewrite_status:ok`; `MISCONF` errors stop; `redis-check-rdb` on a copied snapshot passes and the isolated restore test `DBSIZE` matches.
- Performance: `SLOWLOG GET 5` shows no new entries above the configured threshold; `--latency-history -i 5` is stable without spikes; `INFO clients` `blocked_clients` is near zero; `INFO stats` `instantaneous_ops_per_sec` is normal.
- Cluster: `CLUSTER INFO` shows `cluster_state:ok` and `cluster_slots_assigned:16384`; `CLUSTER NODES` shows every primary and replica healthy; `CROSSSLOT`/`MOVED` errors disappear from application logs.

## Rollback and aftercare

- Revert configuration changes with `CONFIG SET` back to the previous value plus `CONFIG REWRITE`, or restore the saved `redis.conf` and restart. Keep a copy before editing: `cp -p /etc/redis/redis.conf /etc/redis/redis.conf.bak-$(date +%F)`. **DANGER:** a restart reloads the last RDB/AOF; if persistence was off or failing, in-memory-only data is lost.
- After an accidental `FLUSHALL`/`FLUSHDB` or mass delete, stop application writes first, then restore the latest RDB/AOF into an isolated instance, verify, and switch. Do not assume the live AOF still has the deleted keys: a rewrite may already have compacted them away.
- Aftercare: alert on memory ratio, evictions, `MISCONF`, rejected connections, `connected_clients` against `maxclients`, replication link down, cluster state, slowlog growth, disk space, and fork failures. Schedule periodic `--bigkeys` reviews and restore drills; review TTL coverage (`INFO keyspace` `expires` versus `keys`); pin Redis versions deliberately (LTS lines such as 8.2 versus short-lived intermediate releases) and read release notes before upgrading.

## Common mistakes

- Running `KEYS *`, `FLUSHALL`, `FLUSHDB`, `SAVE`, or `DEBUG` commands on production.
- Leaving `maxmemory 0` and discovering the limit only when the kernel OOM killer fires.
- Using `volatile-lru` on cache keys that have no TTL, which behaves like `noeviction` and returns `OOM` errors.
- Sharing one instance between a cache (`allkeys-lru`) and locks or queues, so eviction silently drops locks and jobs.
- Deleting huge keys with `DEL`; use `UNLINK` to free memory asynchronously.
- Treating a replica or an RDB file on the same host as a backup.
- Setting `stop-writes-on-bgsave-error no` permanently and ignoring failed snapshots.
- Passing `-a <password>` on the command line, exposing it in `ps` and shell history, instead of `--askpass` or `REDISCLI_AUTH`.
- Running multi-key commands in a cluster without hash tags, or relying on `-c` for a client that cannot follow redirects.
- Disabling protected mode on a public interface without authentication and TLS.
- Assuming `CONFIG SET` survives a restart without `CONFIG REWRITE`, or that `CONFIG REWRITE` works when Redis was started without a config file.
- Running `--bigkeys`/`--scan` at peak on a huge dataset without `-i` throttling.

## Official documentation

- [PostgreSQL documentation](https://www.postgresql.org/docs/) — official SQL, server configuration, backup and locking reference.
- [MySQL documentation](https://dev.mysql.com/doc/) — official MySQL server, client and replication guides.
- [Redis documentation](https://redis.io/docs/latest/) — official Redis commands, persistence and memory guidance.

## Related pages

- [Backups and restore verification](./backups-restore-verification.md)
- [Slow queries: EXPLAIN, query plans, and indexes](./slow-queries-explain-indexes.md)
- [Database connections: auth, TLS, and charset errors](./connection-auth-tls-charset.md)
- [Data safety rules](./data-safety-rules.md)
