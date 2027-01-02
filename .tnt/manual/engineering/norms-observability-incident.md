---
title: "Observability, Incident Response, and Postmortems"
domain: engineering
tags: [observability, logging, metrics, tracing, opentelemetry, prometheus, slo, error-budget, incident-response, postmortem, on-call]
symptoms:
  - "production is slow and nobody knows why"
  - "alert storm, pager fatigue, alerts ignored"
  - "logs have no request or trace id to correlate"
  - "cannot follow a request across services"
  - "SEV1 declared but no incident commander"
  - "postmortem blames an engineer and action items never finish"
  - "average latency looks fine but users complain"
  - "dashboards show 500s but no context or timeline"
risk: high
---

# Observability, Incident Response, and Postmortems

## When to use

Use this page when instrumenting a service, debugging a production problem, running an incident, or writing and following up on a postmortem. Observability (logs, metrics, traces, SLOs) supplies the evidence; incident response turns that evidence into fast mitigation; postmortems convert the incident into durable fixes. Commands cover Go services, Prometheus/PromQL, OpenTelemetry, systemd, Docker, and Kubernetes; adapt paths and names to your stack.

## 30-second triage

1. **Scope the impact in UTC.** Note the time (`date -u +%FT%TZ`) and check the service dashboard: request rate, error rate, and p95/p99 latency (RED), plus CPU, memory, disk, and saturation (USE). Is this total outage, one endpoint, one tenant, or one region? Is data at risk (writes failing, corruption, security)?
2. **Correlate with recent change.** `git log --since="3 hours ago" --oneline` and `gh run list --limit 10`; check feature flags, config changes, DNS/cert expiry, and dependency status. Most sudden breakage follows a deploy, flag, traffic shift, or downstream failure.
3. **Check health and recent errors.** `curl -fsS -m 3 http://127.0.0.1:8080/healthz; echo " exit=$?"`; then `journalctl -u api --since "15 min ago" -o short-iso | tail -80`, `docker logs --since 15m --tail 200 api`, or `kubectl logs -l app=api --since=15m --tail=200 --prefix -n prod`.
4. **Find the failing hop.** Search logs for a failing request/trace ID, or open the trace in your tracing UI. If error rate is normal but latency is high, look for saturation, retries, lock contention, or a slow dependency.
5. **Decide the branch.** Customer impact, data loss, or security breach -> declare an incident and go to Stop the bleeding now. Localized degradation with a workaround -> mitigate, then investigate. No user impact -> normal investigation.

## Stop the bleeding

**Declare and organize early.** For SEV1/SEV2, name an Incident Commander (IC) who coordinates and decides rather than debugging, a Communications Lead for stakeholder updates, a Scribe for the timeline, and responders for mitigation. Open one incident channel/document with UTC timestamps. Example severity ladder: SEV1 = outage, data loss, or security breach with broad customer impact (page immediately, updates every 15 minutes, executive comms); SEV2 = major feature degraded with no workaround (updates every 30 minutes); SEV3 = limited impact or workaround exists (business hours); SEV4 = no customer impact.

**Mitigate before you diagnose.** Prefer reversible levers:
- Roll back the last deploy: `kubectl rollout undo deployment/api -n prod && kubectl rollout status deployment/api -n prod -w`; or redeploy the previous image digest. Verify `kubectl rollout history deployment/api -n prod`.
- Turn off the feature flag or route traffic away from the bad path; reduce load by rate-limiting or disabling non-critical features.
- Scale out if the bottleneck is stateless saturation: `kubectl scale deployment/api --replicas=6 -n prod`. If the database is the bottleneck, scaling app replicas makes it worse; limit connections or shed load instead.
- Fail over, drain a bad node (`kubectl cordon <node>`), or restart a stuck process only after capturing its state.
- **DANGER:** database failover, data backfills, deleting PVCs/stateful pods, or running ad-hoc writes in production can cause data loss. Require IC approval, take a snapshot/backup first, and record the exact command and time.

**Preserve evidence while mitigating.** Capture logs before pods restart (`kubectl logs <pod> --previous -n prod > /tmp/<pod>-prev.log`), events (`kubectl get events -n prod --sort-by=.lastTimestamp | tail -40`), pod description (`kubectl describe pod <pod> -n prod`), a metrics screenshot/export, and the IDs of affected requests. Do not delete pods, rotate logs, or roll back the only copy of a broken artifact until evidence is saved. Keep a timeline with `date -u +%FT%TZ` entries for every action.

**Communicate on a cadence.** Each update states: customer impact, current status, mitigation in progress, next update time. Even "still investigating, next update 15:45 UTC" beats silence. Close the incident only when metrics are stable, mitigation is confirmed, and follow-up ownership is assigned.

## Root cause and investigation

**Logs.** Emit structured JSON to stdout with timestamp, service, version, environment, level, message, request ID, trace/span ID, and stable error codes. Never log secrets, tokens, passwords, full card numbers, or unnecessary personal data. Query instead of scrolling:

```bash
journalctl -u api --since "30 min ago" -o json \
  | jq -r 'select((.PRIORITY // "6") <= "3") | "\(.__REALTIME_TIMESTAMP) \(.MESSAGE)"' | tail -50
kubectl logs -l app=api --since=30m -n prod --prefix | rg -i 'error|panic|timeout' | head -50
```
Expected: matching error lines with enough context to identify a request or dependency. If you cannot connect a user report to a log line, you are missing correlation IDs or log coverage.

**Metrics.** Use counters for events, gauges for current state, histograms for latency/size, and keep label values bounded (route template, status class, method — never user ID, email, raw URL, or request ID). Average latency hides tail pain; alert and investigate p95/p99. Example PromQL:

```promql
# error ratio over 5m
sum(rate(http_requests_total{status=~"5.."}[5m])) / sum(rate(http_requests_total[5m]))
# p95 latency from a classic histogram
histogram_quantile(0.95, sum by (le) (rate(http_request_duration_seconds_bucket[5m])))
# CPU utilization (USE)
1 - avg by (instance) (rate(node_cpu_seconds_total{mode="idle"}[5m]))
```
Interpretation: error ratio > SLO threshold and elevated p95 together indicate user impact; high CPU with normal p95 is headroom, not necessarily an incident. Native Prometheus histograms are an option, but classic `_bucket`/`le` queries remain portable.

**Traces.** Propagate W3C Trace Context across every HTTP/gRPC call and queue message: `traceparent: 00-<32-hex-trace-id>-<16-hex-parent-id>-<2-hex-flags>`, for example `00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01`. A trace should show the gateway span, service spans, database/queue spans, and error status. To test propagation end to end, send a known trace ID and find it in the downstream logs:

```bash
curl -sS -H 'traceparent: 00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01' http://127.0.0.1:8080/api/items
kubectl logs -l app=api --since=2m -n prod | rg '4bf92f3577b34da6a3ce929d0e0e4736'
```
Expected: at least one log line in each hop contains the same trace ID and its own span ID. Configure OpenTelemetry with standard environment variables so deployments do not hardcode exporters:

```bash
export OTEL_SERVICE_NAME=checkout-api
export OTEL_RESOURCE_ATTRIBUTES=deployment.environment=prod,service.version=1.4.0
export OTEL_EXPORTER_OTLP_ENDPOINT=http://otel-collector:4317
export OTEL_TRACES_SAMPLER=parentbased_traceidratio
export OTEL_TRACES_SAMPLER_ARG=0.1   # 10% head sampling; keep errors via tail sampling
```
Accepted `OTEL_TRACES_SAMPLER` values include `always_on`, `always_off`, `traceidratio`, and the `parentbased_*` variants; `OTEL_TRACES_SAMPLER_ARG` sets the ratio. High-volume systems should sample heads cheaply and use a collector with tail sampling to retain errors and slow traces.

**SLOs and error budgets.** Define SLIs from the user's perspective: availability = good requests / valid requests (e.g., non-5xx / all), latency = fraction of requests faster than threshold (e.g., p99 < 300 ms), plus freshness or correctness for pipelines. An SLO of 99.9% over 30 days allows about 43 minutes of downtime per month; error budget = 1 - SLO. Burn rate = observed error rate / allowed error rate. Example multi-window policy for a 99.9% SLO: page at 14.4x burn over 1h and 6x over 6h (short window confirms), ticket at 1x over 3d. Exhausted budget triggers a reliability freeze on risky launches.

**Root cause discipline.** Reconstruct the timeline from deploy events, alerts, logs, and metrics. Ask why the failure was possible (missing timeout, shared bottleneck, unsafe rollout), why it was not caught earlier (test gap, alert gap, canary gap), and why recovery took as long as it did. "Human error" is a stopping point, not a root cause; identify the system conditions that made the mistake easy and the detection slow.

## Solutions

### Safe default

**Instrument every service with the three pillars plus health endpoints.**
- Structured JSON logs with stable fields (`time`, `level`, `service`, `version`, `trace_id`, `span_id`, `request_id`, `msg`, `error_code`), log levels used consistently, and secret/PII redaction at the logger.
- Metrics with bounded labels: request count by route template/status, request duration histogram, in-flight requests, dependency call duration/errors, queue depth, plus runtime metrics (GC, goroutines, memory, CPU). Add business metrics (orders placed, payments failed) for symptom alerts.
- OpenTelemetry traces with context propagation through HTTP headers, gRPC metadata, and queue attributes; span names based on route/operation, not raw URLs; record errors and key attributes (status code, retry count, dependency).
- Health and readiness endpoints (`/healthz` liveness, `/readyz` readiness that checks critical dependencies) with short timeouts, never exposing secrets or expensive diagnostics; expose `net/http/pprof` only on an internal admin port.

**Make alerts actionable and few.** Alert on user-visible symptoms (SLO burn rate, error budget, queue age, failed synthetic check) rather than every CPU blip. Every page must have a runbook link, an owner, and a clear first action; route tickets separately from pages. Deduplicate and group alerts by service and symptom, inhibit downstream alerts when the upstream cause is firing, and review alert volume monthly. Delete or downgrade alerts that never lead to action.

**Run incidents with roles and a written timeline.** Use a single incident doc with: summary, severity, IC/comms/scribe names, impact (who, what, since when), timeline in UTC, mitigations tried, current status, next update time. Update stakeholders on schedule even when nothing changed. Prefer "mitigate first, diagnose second"; keep a rollback path for every mitigation. Hand off IC explicitly across time zones; close with a written summary and owners for follow-ups.

**Write blameless postmortems for every SEV1/SEV2 and repeated SEV3.** Publish within 5 business days, review in a short meeting, and track action items in the normal issue tracker:

```markdown
# Postmortem: Checkout 5xx spike on 2027-01-12
Impact: 18% of checkout attempts failed for 42 minutes; ~2,400 orders delayed.
Detection: SLO burn alert fired 6 minutes after first error.
Timeline (UTC): 14:02 deploy v1.4.1 -> 14:09 alert -> 14:16 rollback -> 14:51 recovered.
Contributing factors: connection pool exhausted after retry change; canary ran with low traffic.
What went well / what went badly: ...
Action items: [owner, due date, issue link, priority] ...
```
- Action items must be specific, owned, dated, and prioritized (prevent recurrence, improve detection, shorten mitigation). Track completion rate; a postmortem without completed actions is just a story.
- Keep the language blameless: describe what people saw and why the action seemed reasonable at the time, then fix systems (defaults, guardrails, alerts, runbooks).
- Share postmortems widely (internal wiki or repo `docs/postmortems/`), and link them from ADRs and runbooks they change.

**Runbooks and drills.** For each alert, write a runbook: symptoms, dashboards, first three checks, mitigation commands (copy-pasteable with safety notes), escalation contacts, rollback steps. Test alerts with a staging fault injection or a synthetic error before relying on them.

**Platform notes for log commands.** `journalctl` applies to systemd Linux only. On macOS use `log show --last 15m --predicate 'process == "api"' --style compact` (or the app's log files); on Windows use `Get-WinEvent -FilterHashtable @{LogName='Application'; StartTime=(Get-Date).AddMinutes(-15)}` in PowerShell or Event Viewer. Docker and Kubernetes log commands work the same on all three platforms. Track postmortem follow-ups with a label query such as `gh issue list --label postmortem --state open`.

### Alternatives and trade-offs

- **Vendor APM vs OpenTelemetry + Prometheus/Grafana/Loki/Tempo.** A managed APM gives fast setup and integrated UI at per-host/per-GB cost and some lock-in. OTel plus open backends keeps portability and control but costs engineering time and storage tuning. Many teams use OTel instrumentation with a managed or self-hosted collector tier so the backend can change.
- **Logs vs metrics vs traces for cost control.** Logs are rich and expensive at volume; metrics are cheap to store but lose per-request detail; traces bridge the gap but sampling is mandatory at scale. Sample verbose logs, keep all errors and audit logs, and use tail sampling to keep slow/error traces while dropping routine ones.
- **Alerting strategies:** static threshold alerts are simple but noisy for variable traffic; SLO burn-rate alerts are more precise and tie paging to user impact but need SLO definitions and enough traffic; anomaly detection adapts to patterns but is hard to explain during incidents. Prefer burn-rate + synthetic checks; keep a few hard thresholds for resources (disk full, cert expiry).
- **On-call models:** follow-the-sun rotation improves sleep but requires handoff discipline; single-time-zone primary/secondary is simpler; a dedicated incident response team helps large organizations but can disconnect responders from the systems they fix. Whatever the model, compensate on-call fairly and limit consecutive pages.
- **Postmortem process:** async review is faster and inclusive; a live review meeting builds shared understanding for complex incidents. Lightweight postmortems for SEV3 keep the habit alive; reserve full templates for SEV1/SEV2.
- **Tracing sampling:** head sampling is cheap and consistent but misses rare errors; tail sampling in a collector retains errors/slow traces at higher collector cost. Use head sampling at the edge plus tail sampling in the collector.

## Verify the fix

```bash
date -u +%FT%TZ
promtool check rules alerts.yml
promtool test rules alert_tests.yml
curl -fsS -m 3 http://127.0.0.1:8080/healthz && echo " healthy"
curl -sS -o /dev/null -w 'code=%{http_code} ttfb=%{time_starttransfer}s total=%{time_total}s\n' http://127.0.0.1:8080/checkout
kubectl rollout status deployment/api -n prod
```

Passing looks like: `promtool` reports `SUCCESS` for rules and unit tests; a synthetic failure in staging produces the expected error log with a trace ID, increments the error metric, appears as an error span, and triggers the alert within the expected window; `/healthz` returns 200 quickly; rollout status shows the expected revision ready; dashboards show error ratio and p99 back inside SLO. For a postmortem, verify every action item has an owner, due date, and issue link, and that at least the prevent-recurrence items have linked PRs or a scheduled date.

## Rollback and aftercare

- If a mitigation causes new harm (e.g., scaling out overloads the database, a flag change breaks another tenant), reverse it immediately with the same mechanism, record the time, and try the next lever; never stack unverified mitigations without tracking them.
- Keep temporary dashboards, alerts, and debug logging only if they are useful; remove verbose debug logs and ad-hoc production access after recovery.
- Restore normal on-call load: silence or tune noisy alerts that fired during the incident, and remove stale inhibits.
- Publish the postmortem, link it from the incident channel and relevant runbooks, review action items at the next team review, and check completion at 30 days. If error budget is exhausted, apply the agreed reliability policy (freeze risky launches until budget recovers).
- Update this page's runbooks or ADRs when the incident reveals a missing timeout, retry storm, or rollout gap.

## Common mistakes

- Debugging the root cause while customers are down; mitigate first, investigate with evidence afterward.
- Waiting for certainty before declaring an incident or notifying stakeholders.
- The incident commander debugging alone while nobody coordinates, communicates, or writes the timeline.
- High-cardinality metric labels (`user_id`, `request_id`, full URL) blowing up memory and cost.
- Logging secrets, tokens, passwords, or personal data, or letting logs lack trace/request IDs.
- Paging on causes (CPU > 80%) instead of symptoms; alert fatigue makes real pages ignored.
- Looking only at average latency while p99 is timing out.
- Writing "engineer forgot to..." as a root cause and closing without systemic fixes.
- Action items without owner or due date, or postmortems that are never reviewed again.
- Preserving no evidence before deleting pods or restarting processes.

## Official documentation

- [OWASP Top Ten](https://owasp.org/www-project-top-ten/) — security risk categories and mitigation guidance.
- [Semantic Versioning](https://semver.org/) — official SemVer specification.
- [Conventional Commits](https://www.conventionalcommits.org/en/v1.0.0/) — commit message convention and tooling interoperability.
- [RFC 2119](https://www.rfc-editor.org/rfc/rfc2119) — normative requirement keywords used in specifications.

## Related pages

- [CI/CD, SemVer Releases, and Supply-Chain Hygiene](./norms-ci-cd-release.md)
- [Testing Strategy and Flaky Test Triage](./norms-testing-flaky-tests.md)
- [Reliability, Capacity, and Performance Trade-offs](./theory-reliability-performance.md)
- [Code Review, Commit/PR Flow, and ADRs](./norms-code-review.md)
- [Refactoring, Legacy Code, and Technical Debt](./theory-refactoring-legacy-debt.md)
- [Engineering Manual Index](./INDEX.md)
