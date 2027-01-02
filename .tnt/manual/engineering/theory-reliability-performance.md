---
title: "Reliability, Capacity, and Performance Trade-offs"
domain: engineering
tags: [reliability, capacity-planning, performance, slo, error-budget, load-testing, profiling, caching, backpressure, resilience, queueing]
symptoms:
  - "service falls over at peak traffic"
  - "latency spikes at 70 percent CPU"
  - "retry storm or thundering herd"
  - "timeouts cascade across services"
  - "OOMKilled / exit code 137"
  - "p99 latency high while average looks fine"
  - "cache stampede when a hot key expires"
  - "queue backlog keeps growing"
  - "capacity planning for a launch or campaign"
  - "performance regression after a deploy"
risk: high
---

# Reliability, Capacity, and Performance Trade-offs

## When to use

Use this page when designing for reliability, planning capacity for a launch, investigating latency or saturation, tuning timeouts and retries, load testing, or weighing performance against cost and complexity. It gives the queueing math and trade-off models engineers actually use (Little's Law, utilization curves, Amdahl's law, tail amplification), plus concrete profiling, load-testing, caching, backpressure, and headroom practices.

## 30-second triage

1. **Read the user-facing signals first.** Error rate, throughput, and p50/p95/p99 latency (RED), plus saturation: CPU, memory, DB connections, queue depth, disk, file descriptors (USE). Compare against SLO and recent baseline. Example PromQL:

   ```promql
   sum(rate(http_requests_total{status=~"5.."}[5m])) / sum(rate(http_requests_total[5m]))
   histogram_quantile(0.99, sum by (le) (rate(http_request_duration_seconds_bucket[5m])))
   1 - avg by (instance) (rate(node_cpu_seconds_total{mode="idle"}[5m]))
   ```
2. **Correlate with change and traffic.** `git log --since="3 hours ago" --oneline`; `gh run list --limit 5`; check deploy time, feature flags, batch jobs, upstream retries, traffic spikes, and dependency latency. A latency jump with flat traffic usually follows a deploy, config change, data growth, or dependency slowdown.
3. **Classify the bottleneck.** CPU-bound: profile (`go tool pprof`, `perf`). Memory-bound: check heap/GC and `kubectl describe pod -n prod <pod>` for `Reason: OOMKilled` / `Exit Code: 137`. I/O or lock-bound: check DB slow queries (`SELECT pid, state, wait_event_type, wait_event, now() - query_start AS age, left(query, 80) FROM pg_stat_activity WHERE state <> 'idle' ORDER BY age DESC LIMIT 20;`), connection pools, and `ss -s`. External dependency: compare its latency/error rate with yours.
4. **Do the two-minute math.** Little's Law `L = λ × W`: 200 req/s at 0.3 s average means ~60 requests in flight; a pool of 20 threads/connections queues the rest. Utilization knee: at 80% utilization queueing delay is roughly 4× service time; at 90% it is ~9×. If you are above 70-80% sustained utilization, you have no failover headroom.
5. **Decide:** active outage or saturation -> Stop the bleeding; planning or regression -> Root cause and Safe default.

## Stop the bleeding

- **Shed load instead of collapsing.** Rate-limit at the ingress, return `429`/`503` with `Retry-After` for excess traffic, disable expensive non-critical features via flags (recommendations, exports, heavy search), and serve degraded responses (stale cache, smaller page size, async fallback). Protecting the core checkout path beats serving every feature slowly.
- **Break retry storms.** Retries multiply load on an already overloaded dependency. Temporarily cap or disable retries at the caller, shorten timeouts, open circuit breakers, and require jitter and a retry budget. Check for callers with unbounded retry loops (`rg -n 'for .*retry|maxRetries|WithMaxRetries' --glob '!vendor/**'`).
- **Scale the actual bottleneck.** For stateless saturation: `kubectl scale deployment/api --replicas=8 -n prod` and watch whether latency improves. If the database is saturated, adding app replicas makes it worse; limit app connections, shed load, add read capacity, or roll back the expensive query instead.
- **Roll back or switch off.** `kubectl rollout undo deployment/api -n prod && kubectl rollout status deployment/api -n prod -w`; disable a new cache/index/feature flag; revert config. Most sudden regressions are changes, not organic growth.
- **Capture profiles and evidence before restarting.** For Go services with an internal pprof port: `curl -fsS 'http://127.0.0.1:6060/debug/pprof/heap' -o /tmp/heap.out`, same for `profile?seconds=30` and `goroutine?debug=2`; save logs and metrics snapshots. **DANGER:** terminating database queries/backends (`pg_terminate_backend`) or failing over a database can roll back in-flight transactions or lose writes; require incident-commander approval, confirm backups, and record what was killed.
- **Avoid piling on unverified mitigations.** Change one lever at a time, note the time in UTC, and watch the same metric to see whether it helped before trying the next.

## Root cause and investigation

**Latency, throughput, and utilization are coupled.** Throughput is requests completed per second; latency is how long each takes; utilization is how busy the bottleneck is. As utilization approaches 100%, queueing delay grows non-linearly (for a simple single-server queue, wait ≈ `ρ/(1-ρ) × service_time`). This is why systems look fine at 50% CPU and fall over at 85%: the last 15% of capacity buys almost no throughput but huge latency. Plan to run peak at 60-70% utilization on the critical resource so bursts and failover have room.

**Little's Law is the capacity sanity check.** `L = λ × W`: concurrency equals arrival rate times time in system. Use it to size connection pools and worker counts: if 300 req/s each wait 0.25 s on a downstream, you need ~75 concurrent slots; a 30-connection pool will queue and inflate latency. Re-measure after changing W (faster queries reduce required concurrency).

**Amdahl's law and scaling limits.** Speedup from parallelism is capped by the serial fraction: with 20% serial work, maximum speedup is `1 / 0.2 = 5×` no matter how many cores or replicas. In distributed systems, shared locks, single-writer databases, and coordination (Universal Scalability Law contention/coherency) can make adding replicas reduce throughput. Find the serial or shared resource before buying more machines.

**Tail latency and fan-out amplification.** Averages hide the users who suffer. If a request fans out to 20 services and each has a 1% chance of being slow at p99, the chance the request hits at least one slow dependency is `1 - 0.99^20 ≈ 18%`. Mitigate with shorter per-call deadlines, parallel calls with hedging only for idempotent reads, caching, fallbacks, and avoiding unnecessary fan-out. Track p95/p99 per dependency, not just overall.

**Timeouts, retries, and deadlines.**
- Every network call needs a timeout, and a caller's timeout must exceed the downstream budget only when it intends to wait; otherwise the caller gives up while the server keeps working (wasted capacity). Propagate deadlines with request context (`context.WithTimeout`) instead of independent timers.
- Retries should be bounded, only for idempotent or idempotency-keyed operations, and use exponential backoff with jitter: `sleep = random(0, min(cap, base × 2^attempt))` (full jitter) so failed clients do not retry in lockstep. Add a retry budget (e.g., retries ≤ 10% of requests) and a circuit breaker that fails fast when the error rate crosses a threshold, probing with limited half-open requests.
- A retry storm is self-inflicted DDoS: when a dependency slows, every caller retries, multiplying load until the dependency dies. Budgets, jitter, breakers, and load shedding at the dependency are the defense.

**Caching trade-offs.** Cache-aside with a TTL and TTL jitter avoids synchronized expiry; protect hot keys with request coalescing/single-flight and serve stale data while revalidating (stale-while-revalidate) when business rules allow. Every cache needs an invalidation story (write-through, explicit purge, versioned keys) and must not cache errors or authorization decisions across users. Cache memory is a cost; measure hit rate, latency saved, and staleness risk. A cache stampede after a cold start or flush can take down the origin — warm gradually.

**Memory, GC, and limits.** In Go, the garbage collector trades CPU for memory (`GOGC`, `GOMEMLIMIT`); setting `GOMEMLIMIT` close to the container limit helps the GC work harder before OOM, but leaves less headroom for bursts and non-heap memory. A container OOM kill shows `Last State: Terminated`, `Reason: OOMKilled`, `Exit Code: 137` in `kubectl describe pod`; check heap profiles and allocation rate, not just live heap. Size connection pools, worker pools, and queues with explicit bounds; unbounded queues turn overload into memory exhaustion and unbounded latency.

**Profiling before optimizing.** Measure where time goes:

```bash
go test -bench=. -benchmem -cpuprofile=cpu.out -memprofile=mem.out ./pkg
go tool pprof -top -nodecount=20 cpu.out
go tool pprof -http=:8080 cpu.out
go tool pprof -top 'http://127.0.0.1:6060/debug/pprof/profile?seconds=30'
```
Expected: `pprof -top` lists functions by flat time and cumulative time; the hotspot should match your hypothesis before you change code. Use heap/allocs profiles for memory, block/mutex profiles for lock contention, `go test -bench` with `benchstat` for before/after comparisons, `hyperfine` for CLI tools, and `perf record -g` / flame graphs for native code. Never expose pprof on a public listener; keep it on localhost or an admin-only port.

**Load testing.** Test realistic mixes, auth, data sizes, and concurrency — not just a cached health endpoint. Useful tools: `k6 run --vus 50 --duration 30s load.js`, `hey -z 30s -c 50 http://127.0.0.1:8080/api/items`, `vegeta attack -targets=targets.txt -rate=100 -duration=30s | vegeta report`, `wrk -t4 -c100 -d30s http://127.0.0.1:8080/`. Run at expected peak, 2× peak, and a soak (1-2 hours) to catch leaks and queue growth. Run against staging or an isolated environment; load-testing production needs explicit approval and a stop plan.

## Solutions

### Safe default

**1. Define reliability targets and plan headroom.** Pick 1-3 SLIs and SLOs (availability, latency, freshness), compute the error budget (99.9% over 30 days ≈ 43 minutes), and alert on burn rate. Capacity plan: `required capacity = peak load × growth factor × headroom (1.5-2×)`, with N+1 or 2N redundancy for critical components so one zone/instance can fail without breaching SLO. Re-test capacity before launches, campaigns, and major releases.

**2. Put resilience defaults at every boundary.**
- Timeouts on connect, read, and total duration for every HTTP/gRPC/DB/queue call; propagate deadlines through context so work is cancelled when the caller gives up.
- Bounded retries with exponential backoff and full jitter, a retry budget, and idempotency keys for writes; circuit breakers around flaky dependencies; bulkheads (separate pools/queues per dependency) so one slow dependency does not starve all traffic.
- Graceful degradation: serve stale/cached data, skip non-critical enrichments, return partial results with clear status when downstreams fail.
- Backpressure and load shedding: bounded queues, consumer concurrency limits, admission control at ingress (concurrency caps, token buckets per tenant), and priority for critical endpoints. Reject early with 429/503 rather than accepting work you cannot finish.
- Graceful shutdown: stop accepting new requests, finish in-flight work within a deadline, close connections, and make deploys/restarts drain cleanly.

In Go, enforce deadlines through context and retry only bounded, idempotent calls:

```go
ctx, cancel := context.WithTimeout(r.Context(), 300*time.Millisecond)
defer cancel()
req, err := http.NewRequestWithContext(ctx, http.MethodGet, upstreamURL, nil)
if err != nil {
    return err
}
resp, err := client.Do(req)
if err != nil {
    return fmt.Errorf("upstream: %w", err) // caller decides whether retrying is safe
}
defer resp.Body.Close()

// Full jitter for an idempotent call; always respect the parent deadline.
for attempt := 0; attempt < maxAttempts; attempt++ {
    if ctx.Err() != nil {
        return ctx.Err()
    }
    if err = call(ctx); err == nil {
        return nil
    }
    delay := min(maxDelay, baseDelay<<attempt)
    select {
    case <-time.After(time.Duration(rand.Int63n(int64(delay) + 1))):
    case <-ctx.Done():
        return ctx.Err()
    }
}
```

Expected: slow upstreams fail within the request budget instead of stacking goroutines, and retries spread out rather than arriving in synchronized bursts.

**3. Measure and optimize the hot path.** Profile first, then choose the biggest lever: fix algorithmic complexity or N+1 queries, add/verify database indexes, paginate and batch, reduce allocations, pool connections, cache hot reads with single-flight, move non-critical work to async queues, and compress large payloads. Set a latency budget per request and per dependency (e.g., total 500 ms: auth 50 ms, DB 150 ms, downstream 200 ms, slack 100 ms). Re-measure with benchmarks (`benchstat`) and production p99 after each change; keep changes small and revert anything that does not move the metric.

**4. Size pools and queues explicitly.** Derive DB pool size from database connection limits and measured query time (Little's Law), not from a copied default of 100. Bound worker pools and queues; monitor queue depth and oldest-item age; scale consumers on queue depth rather than CPU. Set `GOMEMLIMIT` below the container memory limit (leaving 15-25% headroom for non-heap and bursts) and alert on memory usage and OOM restarts.

**5. Make capacity and cost visible.** Dashboard throughput, p99, saturation, error budget, and cost per request/tenant. Autoscale on a signal that leads demand (concurrency, RPS, queue depth) with enough minimum replicas and warm-up to cover scaling lag; pre-scale for known events. Review reserved vs on-demand capacity and data transfer/egress costs; overprovisioning everything is as much a failure as underprovisioning.

### Alternatives and trade-offs

- **Vertical vs horizontal scaling.** Vertical (bigger machines) is simple and works for stateful databases up to a point; horizontal (more replicas) gives redundancy and elastic capacity for stateless services but requires coordination, load balancing, and distributed data handling. Most systems scale app tiers horizontally and databases vertically plus read replicas/sharding.
- **Consistency vs latency vs availability.** Strong consistency (quorum writes, locks, synchronous replication) costs latency and reduces availability during partitions; eventual consistency improves latency/availability at the cost of stale reads and conflict handling. Choose per operation: money and inventory reservations may need strong guarantees; feeds and counters can be eventually consistent.
- **Overprovision vs autoscale vs load shedding.** Overprovisioning maximizes reliability and wastes money; autoscaling saves money but reacts slowly (metrics lag + boot time) and can thrash; load shedding preserves the core under overload but degrades some users. Combine a headroom floor, predictive/leading autoscaling, and shedding for extreme spikes.
- **Sync vs async and queue-based load leveling.** Async queues absorb spikes and decouple availability but add latency, duplicate delivery, ordering concerns, and operational surface (DLQ, replay). Use async for side effects and non-interactive work; keep user-facing reads synchronous with strict deadlines.
- **Caching layers.** Browser/CDN caches cut latency and origin load for public content; in-process caches are fastest but per-replica and hard to invalidate; distributed caches (Redis) share state but add a network hop and a new failure mode. Cache only what you can invalidate and afford to serve stale.
- **Rate-limiting algorithms.** Token bucket allows bursts up to bucket size; leaky bucket smooths output; sliding window counts recent requests. Choose based on whether burstiness is legitimate and whether fairness per tenant matters.
- **Multi-region strategies.** Active-active gives low latency and fast failover but requires conflict-free data or strict partitioning and doubles cost; active-passive (warm standby) is simpler with RTO/RPO trade-offs; single-region with backups is cheapest but may not meet the SLO. Match the strategy to the cost of downtime.
- **Micro-optimization vs architectural change.** Constant-factor tuning (allocations, serialization, pooling) is cheap and local; algorithmic, query, or architecture changes (batching, precomputation, removing synchronous fan-out) are larger but often 10-100×. Use profiles to know which you need.

## Verify the fix

```bash
go test -bench=. -benchmem -count=10 ./pkg > new.txt
benchstat old.txt new.txt
go tool pprof -top -nodecount=15 cpu.out
curl -sS -o /dev/null -w 'code=%{http_code} ttfb=%{time_starttransfer}s total=%{time_total}s\n' http://127.0.0.1:8080/api/items
kubectl top pods -n prod 2>/dev/null || true
kubectl get pods -n prod -o json | jq -r '.items[] | select(.status.containerStatuses[]?.lastState.terminated.reason=="OOMKilled") | .metadata.name'
k6 run --vus 50 --duration 30s load.js
```

Passing looks like: `benchstat` shows a statistically meaningful improvement (e.g., `sec/op` down, `allocs/op` down) or no regression; the pprof hotspot moved out of the top; under 2× peak load the error rate stays within SLO, p99 stays inside the latency target, CPU on the bottleneck stays below ~70%, queue depth returns to baseline after the spike, and no pod restarts/OOM kills occur; the soak test shows flat memory and no backlog growth; failover of one instance/zone does not breach SLO. `curl -w` gives a quick single-request sanity check for TTFB and total time.

## Rollback and aftercare

- Revert optimizations that increase errors, CPU, memory, or p99 even if a microbenchmark improved; keep the old code path behind a flag until production metrics confirm the win.
- Disable new caches, connection-pool sizes, or timeouts if they cause stale data, connection exhaustion, or premature failures; restore previous autoscaling limits to stop cost or stability surprises.
- Scale back temporary capacity after the incident to control cost, but keep enough headroom for the next peak; update the capacity model with observed peak and failover numbers.
- **DANGER:** rolling back a schema/index migration after data has been written in the new shape is not simply a code revert; use expand-contract, keep the old columns/indexes until the new path is proven, and back up before dropping anything.
- Aftercare: record the trade-off and capacity assumptions in an ADR or runbook, add a regression benchmark/load test to CI or a nightly job, tune alerts on the saturation signal that failed, and schedule a post-launch review of SLO, cost, and headroom.

## Common mistakes

- Optimizing without profiling; the slowest function is rarely where intuition points.
- Reporting average latency while p99 is timing out; ignoring tail amplification across fan-out.
- Load-testing only a cached health endpoint, or from the same laptop/network, or only at low concurrency.
- Unbounded retries, retries without jitter or budget, timeouts longer than the caller's deadline, and ignoring context cancellation.
- Caching without TTL jitter, invalidation, or stampede protection; caching errors or per-user data in shared keys.
- Scaling app replicas when the database is the bottleneck, or sizing connection pools larger than the database can handle.
- Unbounded queues and no backpressure; overload turns into memory exhaustion and unbounded latency.
- Setting container memory limits below the Go heap/GC needs without `GOMEMLIMIT` tuning; ignoring non-heap memory (mmap, cgo, page cache).
- Planning capacity for average traffic and forgetting failover headroom, autoscaling lag, and batch jobs.
- Not testing soak/failure behavior; systems that pass a 30-second burst leak memory or connections for hours.

## Official documentation

- [OWASP Top Ten](https://owasp.org/www-project-top-ten/) — security risk categories and mitigation guidance.
- [Semantic Versioning](https://semver.org/) — official SemVer specification.
- [Conventional Commits](https://www.conventionalcommits.org/en/v1.0.0/) — commit message convention and tooling interoperability.
- [RFC 2119](https://www.rfc-editor.org/rfc/rfc2119) — normative requirement keywords used in specifications.

## Related pages

- [Observability, Incident Response, and Postmortems](./norms-observability-incident.md)
- [Testing Strategy and Flaky Test Triage](./norms-testing-flaky-tests.md)
- [Architecture, Design Patterns, and Build-vs-Buy](./theory-architecture-patterns.md)
- [Coupling, Cohesion, Boundaries, and Complexity](./theory-coupling-cohesion.md)
- [CI/CD, SemVer Releases, and Supply-Chain Hygiene](./norms-ci-cd-release.md)
- [Engineering Manual Index](./INDEX.md)
