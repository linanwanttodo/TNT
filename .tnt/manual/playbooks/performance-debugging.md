---
title: Performance Debugging
domain: playbooks
tags: [performance, slow, latency, cpu, memory, io, profiling, database, flamegraph, load]
symptoms:
  - "system or service is slow"
  - "high CPU or 100% CPU"
  - "memory usage keeps growing or OOM kills"
  - "high disk I/O wait or slow disk"
  - "request latency / p99 too high, timeouts"
  - "database slow query or connection pool exhausted"
  - "卡顿 / 变慢 / 内存泄漏 / 性能分析 / 接口超时"
risk: medium
---

# Performance Debugging

## When to use

Use this page when a service, host, database, or request path is slow, when CPU or memory is saturated, when latency spikes or times out, or when you need to prove that a performance fix worked. The method is always the same: define the symptom with numbers, measure where time or resources go, change one thing, and re-measure under the same conditions. For an active outage, mitigate first via [Incident First 15 Minutes, Escalation, and Asking for Help](./incident-and-escalation.md); for a correctness bug, use [Scientific Debugging Method](./scientific-debugging.md).

## 30-second triage

1. **Write down the symptom with numbers:** which endpoint or operation, p50/p95/p99 latency vs baseline, throughput, error rate, which hosts/regions, and since when. "Slow" is not a symptom; "`GET /orders` p99 went from 120 ms to 2.4 s at 14:00 UTC" is.
2. **Check host saturation and pressure** (read-only):

```sh
uptime; nproc; free -h
vmstat 1 5
iostat -xz 1 5 2>/dev/null | head -40
ss -s
```

Healthy: load average below `nproc`, `%id` (idle CPU) not near 0 with high `%wa`, `si`/`so` near 0 (no swap thrash), `r` run queue small, and memory `available` not near zero. `iostat` showing high `%util` and `await` points to disk; high `%iowait` with idle CPU means I/O is the bottleneck.

3. **Find the hot process:**

```sh
ps -eo pid,user,stat,%cpu,%mem,rss,etime,cmd --sort=-%cpu | head -15
ps -eo pid,user,stat,%cpu,%mem,rss,etime,cmd --sort=-rss | head -10
```

4. **Pick a branch:** CPU-bound (one process at 100%) → profiler; memory growth → heap/leak/GC; disk I/O → `iostat`/`iotop`/`lsof`; network → `curl -w` timing/`ss`/`mtr`; only one endpoint slow → app/database; everything slow on one host → host/infra; all hosts slow after a deploy → rollback candidate.

## Stop the bleeding

- **Capture before restarting.** Restarting clears the very state that explains the slowdown:

```sh
top -b -n 1 > /tmp/perf-top.txt
ps -eo pid,ppid,user,stat,%cpu,%mem,rss,etime,cmd --sort=-%cpu | head -30 > /tmp/perf-ps.txt
journalctl -u <service> --since "30 min ago" --no-pager > /tmp/perf-journal.txt
# JVM only: jcmd <pid> Thread.print > /tmp/threads.txt; jstat -gcutil <pid> 1000 10 > /tmp/gc.txt
```

- **Reduce load safely:** shed non-critical traffic, enable rate limiting, scale out replicas, disable an expensive feature flag, pause batch jobs (`kill -STOP <PID>` or `systemctl stop` if safe), or roll back the recent release.
- **Lower priority instead of killing:** `renice +10 -p <PID>` and `ionice -c3 -p <PID>` reduce impact on other work without losing state.
- **For memory pressure:** confirm OOM kills (`dmesg -T | grep -i 'killed process'`), add headroom or restart the leaking worker in a controlled way, and cap test runs with `systemd-run --user --scope -p MemoryMax=2G -p MemorySwapMax=0 -- <cmd>`.
- **DANGER:** `kill -9` loses in-flight work and can corrupt data; `strace -f` on a busy process can slow it 2-10x; `perf record` adds overhead; `jcmd GC.heap_dump` and `jmap -dump` pause the JVM (stop-the-world); `echo 3 > /proc/sys/vm/drop_caches` hurts performance and hides the real memory picture; load tests against production can take it down. Never leave `/debug/pprof` or a profiler endpoint exposed publicly.

## Root cause and investigation

### Host resources

```sh
uptime; nproc
vmstat 1 10
mpstat -P ALL 1 5 2>/dev/null
pidstat -u -r -d 1 10
iostat -xz 1 10 2>/dev/null
free -h
cat /proc/pressure/cpu /proc/pressure/memory /proc/pressure/io 2>/dev/null
dmesg -T | grep -iE 'oom|killed process|throttl' | tail -20
```

Interpretation: `r` consistently above `nproc` means CPU queueing; `b` (blocked) and high `wa` mean I/O; `si`/`so` non-zero means swap thrashing; `%steal` in `mpstat` means the hypervisor is starving the VM; `some avg10` rising in `/proc/pressure/*` means tasks are stalling on that resource.

### CPU profiling

```sh
perf top -p <pid>
perf stat -p <pid> -- sleep 10
perf record -F 99 -g --call-graph dwarf -p <pid> -- sleep 30
perf report --stdio | head -60
```

`perf stat` shows cycles, instructions, cache misses, and context switches. `perf record` + `perf report` (or a flame graph from the recorded `perf.data`) shows the functions consuming CPU. For a quick thread view: `top -H -p <pid>`. Use `pidstat -w 1 -p <pid>` for context-switch storms and `pidstat -u 1 -p <pid>` for per-process CPU over time.

### Memory

```sh
free -h
grep -E 'VmRSS|VmSwap|Threads|State' /proc/<pid>/status
pmap -x <pid> | tail -5
lsof -p <pid> | wc -l
```

Distinguish "memory used" from "memory available": Linux uses free RAM for page cache, so read `available` in `free -h`. A leak shows steady `VmRSS` growth that does not drop after GC; a cache is bounded and reclaimable. Check for deleted-but-open files holding space (`lsof +L1`), huge page tables, or an unbounded queue. For OOM analysis: `dmesg -T | grep -i -A2 'killed process'` gives the killed process and RSS.

### Disk and I/O

```sh
iostat -xz 1 5
iotop -oP 2>/dev/null        # root; top I/O processes
df -hT; df -i
lsof +L1 2>/dev/null | head
findmnt -o TARGET,FSTYPE,OPTIONS /
```

High `await` with high `%util` means the disk is the bottleneck; high `%util` with low throughput can be many small random writes (fsync-heavy databases, logs). Check `noatime`, swap on disk, full disk, and log volume (`du -xhd1 /var/log`). `dmesg -T | tail` may show I/O errors or link resets.

### Network and latency breakdown

```sh
curl -sS -o /dev/null -w 'code=%{http_code} dns=%{time_namelookup} connect=%{time_connect} tls=%{time_appconnect} ttfb=%{time_starttransfer} total=%{time_total}\n' https://host/path
mtr -rwbc 20 host
ss -ti | head -20
ss -s
ethtool -S eth0 2>/dev/null | grep -iE 'drop|error|miss' | head
```

`curl -w` splits DNS, TCP connect, TLS, time-to-first-byte, and total: high DNS → resolver; high connect → network/firewall; high TTFB → server or database; high total with low TTFB → slow response body/streaming. `ss -ti` shows retransmits and congestion windows. `mtr` separates local network loss from upstream.

### Application profilers

- **Go:** expose `net/http/pprof` on localhost only, then `go tool pprof -http=:8080 http://127.0.0.1:6060/debug/pprof/profile?seconds=30`; also `/debug/pprof/heap`, `/allocs`, `/block`, `/mutex`, and `go test -bench=. -benchmem -cpuprofile=cpu.out`.
- **Python:** `py-spy top --pid <pid>` and `py-spy record -o profile.svg --pid <pid>` (no restart needed); `py-spy dump --pid <pid>` for stacks; `cProfile` for offline scripts.
- **Node.js:** `node --cpu-prof --cpu-prof-dir=./prof app.js`, then inspect the `.cpuprofile` in Chrome DevTools; `node --inspect` for live debugging; check event-loop lag and `--max-old-space-size`.
- **JVM:** `jcmd <pid> GC.heap_info`, `jstat -gcutil <pid> 1000 10` (GC pause frequency and old-gen growth), `jcmd <pid> Thread.print > /tmp/threads.txt` (look for `BLOCKED` threads and lock owners), `jcmd <pid> JFR.start duration=60s filename=/tmp/app.jfr` for Java Flight Recorder, and `jcmd <pid> GC.heap_dump /tmp/heap.hprof` (DANGER: pauses the JVM; heap dump contains secrets/PII) for leak analysis.
- **Locks and contention:** look for threads blocked on a monitor, pool exhaustion (HikariCP/connection pool metrics), or single-threaded sections. `jcmd Thread.print | grep -B2 -A12 BLOCKED` shows Java lock owners.

### Database

- **PostgreSQL:**

```sql
SELECT pid, state, wait_event_type, wait_event, now() - query_start AS age, left(query, 100) AS query
FROM pg_stat_activity WHERE state <> 'idle' ORDER BY age DESC LIMIT 20;

SELECT pid, pg_blocking_pids(pid) AS blockers, left(query, 80) AS query
FROM pg_stat_activity WHERE cardinality(pg_blocking_pids(pid)) > 0;

EXPLAIN (ANALYZE, BUFFERS) SELECT ...;
```

`pg_stat_statements` (if enabled) ranks queries by `total_exec_time` (PostgreSQL 13+) or `mean_exec_time`. Look for sequential scans on large tables, missing indexes, N+1 queries, over-fetching (`SELECT *`), lock waits, idle-in-transaction sessions, and connection pool exhaustion. `EXPLAIN` without `ANALYZE` only guesses; `ANALYZE, BUFFERS` shows actual rows and buffer reads. Creating an index: `CREATE INDEX CONCURRENTLY idx_orders_user_created ON orders (user_id, created_at);` (cannot run inside a transaction block; takes time and I/O on large tables).

- **MySQL/MariaDB:** `SHOW FULL PROCESSLIST;`, `EXPLAIN ANALYZE SELECT ...;`, slow query log, `SHOW ENGINE INNODB STATUS\G` for lock waits and deadlocks.
- **SQLite:** `EXPLAIN QUERY PLAN SELECT ...;`, `PRAGMA journal_mode;`, `PRAGMA synchronous;`; watch for long write transactions blocking readers (`SQLITE_BUSY`) and missing indexes.

### Containers and Kubernetes

```sh
docker stats --no-stream
docker inspect --format '{{.State.OOMKilled}} {{.State.ExitCode}} {{.RestartCount}}' <container>
kubectl top pods 2>/dev/null | head -20
kubectl describe pod <pod> | sed -n '/Limits/,/Events/p'
kubectl logs --previous <pod> | tail -50
```

CPU limits cause CFS throttling even when the node has spare CPU; memory limits cause `OOMKilled` (exit code 137). Check requests/limits, probe timeouts, node pressure (`kubectl describe node`), and noisy neighbors. `kubectl top` needs metrics-server.

### Frontend and clients

Use browser DevTools Performance and Network panels: slow TTFB vs slow rendering, large bundles, uncompressed assets, missing cache headers, render-blocking scripts, and Core Web Vitals (LCP, INP, CLS). Check whether the slowdown is server-side (compare `curl` TTFB with browser timing) or client-side.

### Usual suspects

N+1 queries, missing or unused indexes, full table scans, unbounded result sets, synchronous I/O in the request path, lock contention, thread/connection pool exhaustion, GC pauses, memory leaks, excessive logging, retry storms, cache stampede, DNS timeouts, chatty downstream calls, serialization overhead, catastrophic regex backtracking, compression on a CPU-bound path, swap thrashing, and cold caches right after deploy.

**macOS / Windows notes:** macOS lacks `free`/`iostat -xz`/`pidstat`; use `vm_stat`, `top -l 1 -o cpu`, `sample <pid> 5 -file /tmp/sample.txt`, `fs_usage`, and `powermetrics` (sudo). On Windows use Task Manager/Resource Monitor, `Get-Counter '\Processor(_Total)\% Processor Time'`, `Get-Process | Sort-Object CPU -Descending`, `wpr`/WPA, and `dotnet-trace` for .NET; `kubectl` and Docker commands are identical.

## Solutions

### Safe default

1. **Record a baseline** before changing anything: p50/p95/p99 latency, throughput, CPU/memory/IO, and the exact workload or benchmark command.
2. **Fix the dominant bottleneck first.** A 10x improvement in the hot path beats ten 5% micro-optimizations. Typical fixes: add the missing index, remove the N+1 query, bound result sets, raise or lower pool sizes to match downstream capacity, batch writes, add a cache with explicit invalidation, or offload work to a queue.
3. **Change one thing and re-measure** under the same conditions. Compare distributions (p95/p99), not just averages, and watch for regressions in other metrics.
4. **Add guardrails:** a benchmark (`hyperfine --warmup 3 './cmd'` for CLI tools, `k6`/`wrk`/`hey` against staging), a load test at expected peak, a query-plan assertion, or a latency SLO alert.
5. **Document the new baseline** and the remaining bottleneck so the next person starts from data.

Example: an orders endpoint slows down as data grows. `EXPLAIN (ANALYZE, BUFFERS)` shows a sequential scan on `orders` with 2M rows; adding `CREATE INDEX CONCURRENTLY idx_orders_user_created ON orders (user_id, created_at);` changes the plan to an index scan, buffers drop, p99 returns to baseline, and the migration is checked in.

### Alternatives and trade-offs

- **Scale up vs scale out:** a bigger host is fast to apply and simple, but has a ceiling and cost; more replicas add capacity and availability but require statelessness, shared cache/DB capacity, and load balancing.
- **Caching (in-memory, Redis, CDN):** large latency win for repeated reads; adds staleness, invalidation bugs, and cache-stampede risk on expiry. Cache only after fixing obvious query problems.
- **Async/queueing:** smooths spikes and shortens request latency; adds operational complexity, eventual consistency, and retry/idempotency concerns.
- **Query optimization vs denormalization vs read replicas:** optimize the query first; denormalize when joins are the proven cost (write amplification, consistency); read replicas offload reads but lag behind writes and can break read-after-write.
- **Rate limiting/load shedding:** protects availability under overload by rejecting or queuing excess work; must be communicated and tuned so important traffic survives.
- **Increasing timeouts/retries:** hides the symptom and can cause retry storms that make the incident worse. Prefer fixing the bottleneck, with bounded retries and jittered backoff.
- **Runtime tuning (JVM heap/GC, Go `GOMEMLIMIT`/`GOGC`, Node heap):** can reduce pauses and OOMs, but only after profiling shows GC or heap is the bottleneck.

## Verify the fix

- Re-run the same benchmark or load test at the same load: p50/p95/p99 and throughput improve; report before/after numbers.
- Resource graphs return to normal (CPU, memory, IO wait, GC pauses, DB buffers) and stay stable over a soak test (hours, not minutes).
- The original slow path passes with production-like data volume, not an empty test database.
- No new errors, timeouts, or memory growth; database query plans show the expected index usage.
- Production dashboards and SLO alerts confirm the improvement for at least 24 hours.

## Rollback and aftercare

- Revert ineffective or harmful tuning: config changes via `git revert`, a new index via `DROP INDEX CONCURRENTLY idx_name;` (verify it is unused first), cache layer off via flag.
- Remove temporary profilers, debug endpoints, heap dumps, and trace files; heap dumps and traces often contain secrets or customer data, so delete them securely and never commit them.
- Keep the benchmark and load test in the repository or runbook; add alerts for the bottleneck (latency SLO, GC pause, pool saturation, disk await).
- Record the before/after baseline, the remaining bottleneck, and the next capacity limit in the service notes.

## Common mistakes

- **Optimizing without measuring.** You cannot know what helped, and intuition about bottlenecks is often wrong.
- **Using averages instead of p95/p99.** Averages hide the slow tail users actually feel.
- **Benchmarking against an empty database or debug build.** Results do not transfer to production.
- **Comparing runs under different load or cache warmth.** Control the conditions.
- **Changing several things at once.** Attribution becomes impossible.
- **Reading `EXPLAIN` without `ANALYZE`.** The planner's estimate is not the actual cost.
- **Adding an index without checking write cost and disk space.** Indexes slow writes and consume storage.
- **Adding cache or raising timeouts before fixing the query.** It postpones the problem.
- **Leaving `/debug/pprof`, JFR, or profiler endpoints public.** They leak memory contents and allow DoS.
- **Blaming the language or framework before profiling.** Usually the bottleneck is a query, lock, or I/O pattern.

## Official documentation

- [Google SRE Book](https://sre.google/sre-book/table-of-contents/) — incident response, postmortems, monitoring and capacity practice.
- [OWASP Top Ten](https://owasp.org/www-project-top-ten/) — security incident and vulnerability context.
- [RFC 2119](https://www.rfc-editor.org/rfc/rfc2119) — normative requirement keywords for runbooks and specs.
- [Official documentation hub](../official-docs/INDEX.md) — curated official links for every domain.

## Related pages

- [Scientific Debugging Method](./scientific-debugging.md)
- [Incident First 15 Minutes, Escalation, and Asking for Help](./incident-and-escalation.md)
- [Nothing Works: Universal Triage and Error Finder](./nothing-works-triage.md)
- [linux manual](../linux/INDEX.md) · [jdk manual](../jdk/INDEX.md) · [data manual](../data/INDEX.md) · [dev manual](../dev/INDEX.md) · [network manual](../network/INDEX.md) · [docker manual](../docker/INDEX.md)
