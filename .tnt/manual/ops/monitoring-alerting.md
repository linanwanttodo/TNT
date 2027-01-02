---
title: "Monitoring and Alerting: Prometheus, Grafana, Uptime Kuma, and Simple Checks"
domain: ops
tags: [prometheus, grafana, alertmanager, uptime-kuma, node_exporter, blackbox_exporter, alerts, healthchecks, synthetic, on-call, slo]
symptoms:
  - "how do I set up server and service monitoring"
  - "Prometheus target is down / node_exporter has no data"
  - "alert rule not firing / alerts not arriving in Slack or email"
  - "alert fatigue / too many noisy alerts"
  - "TLS certificate expiry or domain expiry alert"
  - "Grafana dashboard shows No data"
  - "Uptime Kuma monitor down / notification not sent"
  - "need external uptime checks and status page"
  - "监控搭建 / 告警不触发 / 证书过期告警 / 服务宕机通知 / 告警太多"
risk: medium
---

# Monitoring and Alerting: Prometheus, Grafana, Uptime Kuma, and Simple Checks

## When to use

Use this page to set up practical monitoring for servers and services, write alerts that page only when users are affected, debug alerts that never arrive, and add external uptime checks. It covers a small self-hosted stack (Prometheus, node_exporter, blackbox_exporter, Alertmanager, Grafana, Uptime Kuma), simple no-stack checks, and alert hygiene. Incident response once an alert fires is covered in [Incident Runbooks, Common Outage Patterns, and Postmortems](./incident-runbooks-postmortems.md).

## 30-second triage

1. Is the service actually down, or is monitoring broken? Check from outside the host first:
   ```sh
   curl -fsS -m 5 https://app.example.com/healthz && echo "service OK"
   ```
   Expected: HTTP 200 and a healthy body. If this fails, treat it as a real outage; if it succeeds while alerts fire, debug monitoring.
2. Check whether Prometheus sees its targets, rules, and alerts:
   ```sh
   curl -s http://localhost:9090/api/v1/targets | jq -r '.data.activeTargets[] | "\(.labels.job) \(.health) \(.lastError)"'
   curl -s http://localhost:9090/api/v1/alerts | jq -r '.data.alerts[] | "\(.labels.alertname) \(.state)"'
   ```
   Expected: all targets `up` with no `lastError`; active alerts matching what Alertmanager shows. Any target `down` explains missing metrics.
3. Check the notification path and the monitor host itself:
   ```sh
   amtool alert query 2>/dev/null | head -20
   docker ps --format '{{.Names}}\t{{.Status}}' | grep -E 'prometheus|alertmanager|grafana|uptime-kuma|exporter'
   df -h /; free -h; timedatectl | grep synchronized
   ```
   Expected: containers up, alerts present in Alertmanager, monitor host has disk/memory and a synchronized clock. A full disk or wrong clock on the monitor breaks alerting itself.
4. Decision: real outage → incident page; target down → fix exporter/scrape config; alert not delivered → Alertmanager route/receiver; too noisy → tune rules and routing; no monitoring at all → **Safe default**.

## Stop the bleeding

- **Paging storm during a known incident or maintenance:** silence the specific alerts instead of disabling notifications:
  ```sh
  amtool silence add alertname=InstanceDown --duration=1h --comment="planned maintenance CHG-123"
  amtool silence query
  ```
  Expire silences when done (`amtool silence expire <silence-id>`), or the next real outage is silent too.
- **Monitoring host down or overloaded:** restore the monitor first, or announce the blind spot and fall back to manual checks (`curl`, `systemctl status`, cloud status page). Never read "no alerts" as "healthy" while the monitor is offline.
- **DANGER:** never expose Prometheus (9090), Alertmanager (9093), node_exporter (9100), blackbox_exporter (9115), Grafana (3000), or Uptime Kuma (3001) directly to the public internet. They have weak or no auth by default and leak infrastructure details. Bind to `127.0.0.1`/VPN or put behind a reverse proxy with TLS, auth, and firewall rules. Change Grafana's default `admin` password immediately.
- **DANGER:** do not "fix" noisy alerts by deleting the rule or routing everything to an unread channel; fix the threshold, add `for:`, or make it ticket-only.

## Root cause and investigation

### What to monitor

Alert on symptoms users feel, not every cause:

- **Availability and latency/errors:** external HTTP/TCP checks (`probe_success == 0`), `up == 0` for internal targets, 5xx rate, p95 latency, queue backlog, DB connections near max.
- **Exhaustion with lead time:** disk available below 10-15%, memory available below 10%, inodes, `/boot` full, certificate/domain/API-key expiry (`probe_ssl_earliest_cert_expiry - time() < 14 * 86400`), and dead-man's switches for backups, cron/timers, renewals, and restore drills (alert when the success signal is missing, not only on failure).
- **Dashboards/tickets, not pages:** high CPU, high load, single container restarts, disk temperature. If nobody can act at 3 a.m., it should not page.

### Why an alert does not fire or arrive

- **Rule not loaded or expression wrong:** the file is not matched by `rule_files:` or Prometheus was not reloaded; a metric/label changed (for example `mountpoint="/"`); `for:` is longer than the incident; `severity` is missing. Validate with `promtool check rules` and reload with `curl -X POST http://localhost:9090/-/reload` (requires `--web.enable-lifecycle`).
- **Alertmanager route mismatch or silence:** check `route:` matchers (`severity`, `team`), `receiver:`, `amtool check-config`, `amtool silence query`, and `inhibit_rules` (a parent `InstanceDown` can hide disk alerts).
- **Receiver broken or timing/vantage point wrong:** expired webhook/Slack token, SMTP blocked on port 25 (use 587/465), wrong channel; short blips never satisfy `for: 5m` while `for: 0m` flaps; Prometheus inside the same network cannot detect DNS/LB/network outages users see. Add external probes and test with a synthetic alert.
- **Scrape basics:** `node_exporter` listens on `:9100` (CPU, memory, disk, filesystem, network) and must be scraped on every host; `blackbox_exporter` listens on `:9115` and probes externally via `/probe?target=https://app.example.com&module=http_2xx` (`http_2xx`, `tcp_connect`, `icmp`).
- **Alertmanager grouping:** `group_by`, `group_wait`, `group_interval`, and `repeat_interval` decide notification volume. Tune these before blaming the chat channel.

## Solutions

### Safe default

**1. Start with simple checks that need no platform:**
- External uptime monitor (Uptime Kuma, hosted check, or cloud synthetic) hitting `https://app.example.com/healthz` every 60s from outside your network, notifying chat/email/SMS.
- A real health endpoint that checks critical dependencies (DB ping, disk writable) and returns non-200 when unhealthy; keep it lightweight.
- Dead-man's-switch for scheduled jobs: `curl -fsS -m 10 https://hc-ping.com/<uuid>` at the end of backup/cron scripts; the service alerts when the ping is missing.
- systemd `OnFailure=` on critical services/timers to a notifier script or template unit.

**2. Deploy a small Prometheus + Grafana + Alertmanager stack** on a dedicated small host (or one VM per environment), bound to localhost/VPN. Minimal `docker-compose.yml`:
```yaml
services:
  prometheus:
    image: prom/prometheus:latest
    volumes: ["./prometheus.yml:/etc/prometheus/prometheus.yml:ro", "./alerts.yml:/etc/prometheus/alerts.yml:ro", "prom-data:/prometheus"]
    command: ["--config.file=/etc/prometheus/prometheus.yml", "--storage.tsdb.retention.time=30d", "--web.enable-lifecycle"]
    ports: ["127.0.0.1:9090:9090"]
  alertmanager:
    image: prom/alertmanager:latest
    volumes: ["./alertmanager.yml:/etc/alertmanager/alertmanager.yml:ro"]
    ports: ["127.0.0.1:9093:9093"]
  grafana:
    image: grafana/grafana:latest
    volumes: ["grafana-data:/var/lib/grafana"]
    ports: ["127.0.0.1:3000:3000"]
  node-exporter:
    image: prom/node-exporter:latest
    pid: host
    volumes: ["/:/host:ro,rslave"]
    command: ["--path.rootfs=/host"]
    ports: ["127.0.0.1:9100:9100"]
  blackbox:
    image: prom/blackbox-exporter:latest
    ports: ["127.0.0.1:9115:9115"]
volumes: { prom-data: {}, grafana-data: {} }
```
`prometheus.yml` minimum:
```yaml
global:
  scrape_interval: 30s
rule_files: ["/etc/prometheus/alerts.yml"]
alerting:
  alertmanagers:
    - static_configs:
        - targets: ["alertmanager:9093"]
scrape_configs:
  - job_name: node
    static_configs:
      - targets: ["node-exporter:9100", "10.0.0.5:9100"]
  - job_name: blackbox
    metrics_path: /probe
    params: { module: [http_2xx] }
    static_configs:
      - targets: ["https://app.example.com/healthz"]
    relabel_configs:
      - source_labels: [__address__]
        target_label: __param_target
      - target_label: __address__
        replacement: blackbox:9115
```
`alerts.yml` examples:
```yaml
groups:
  - name: availability
    rules:
      - alert: InstanceDown
        expr: up == 0
        for: 2m
        labels: { severity: critical }
        annotations:
          summary: "Target {{ $labels.instance }} is down"
          runbook_url: "https://wiki.example.com/runbooks/instance-down"
      - alert: ProbeFailing
        expr: probe_success == 0
        for: 1m
        labels: { severity: critical }
        annotations:
          summary: "External probe failing for {{ $labels.instance }}"
      - alert: TLSCertExpiringSoon
        expr: probe_ssl_earliest_cert_expiry - time() < 14 * 86400
        for: 10m
        labels: { severity: warning }
        annotations:
          summary: "TLS certificate for {{ $labels.instance }} expires in under 14 days"
```
For disk space, alert on `node_filesystem_avail_bytes / node_filesystem_size_bytes < 0.10` with `for: 10m` (add `fstype!~"tmpfs|overlay"` to avoid tmpfs noise).
Alertmanager route (webhook/email/Slack receivers go under `receivers:`):
```yaml
route:
  receiver: default
  group_by: [alertname, instance]
  group_wait: 30s
  group_interval: 5m
  repeat_interval: 4h
  routes:
    - matchers: ['severity="critical"']
      receiver: oncall
receivers:
  - name: default
    webhook_configs:
      - url: "https://chat.example.com/hooks/monitoring"
  - name: oncall
    webhook_configs:
      - url: "https://chat.example.com/hooks/oncall"
```
Validate and reload:
```sh
promtool check config prometheus.yml && promtool check rules alerts.yml
amtool check-config alertmanager.yml
curl -X POST http://localhost:9090/-/reload
```
Add Grafana (Prometheus datasource `http://prometheus:9090`) and a standard node-exporter dashboard; keep dashboards as JSON in version control.

**3. Add external uptime checks with Uptime Kuma** (quick status page and notifications):
```sh
docker run -d --restart=always --name uptime-kuma \
  -p 127.0.0.1:3001:3001 -v uptime-kuma:/app/data \
  louislam/uptime-kuma:2
```
Reach `http://127.0.0.1:3001` through an SSH tunnel or authenticated reverse proxy, create monitors (HTTP(s) status/keyword, TCP port, push monitor for cron/backups), configure notification channels, and back up the `/app/data` volume regularly (it holds the SQLite database and config). Keep it outside the infrastructure it monitors when possible.

**4. Test the alert path end to end** before trusting it:
```sh
amtool alert add alertname=TestAlert severity=warning instance=test \
  --annotation=summary="test alert from runbook" --duration=5m
```
Confirm the notification arrives in the right channel, then resolve the alert and remove any test silence.

### Alternatives and trade-offs

- **Hosted monitoring (Grafana Cloud, Better Stack, UptimeRobot, Datadog, cloud-native CloudWatch/Azure Monitor):** no monitoring host to maintain and external probes included; recurring cost and data egress, and you still own rules and alert response. Good default for small teams.
- **Uptime Kuma alone:** enough for small sites and cron dead-man's switches with a public status page; lacks metrics history, PromQL, and rich alert rules.
- **VictoriaMetrics/Mimir/Thanos:** better long-term retention and scale than single-node Prometheus; more moving parts. Start with single Prometheus + 30-day retention and revisit when cardinality or retention hurts.
- **Zabbix/Nagios/Icinga:** mature, host-centric, good for classic infrastructure; heavier configuration than Prometheus for cloud-native and container metrics.
- **Log-based alerting (Loki, Elasticsearch, cloud log alerts):** good for errors that metrics miss, but noisy and slower; pair with metrics alerts rather than replacing them.
- **Synthetic multi-region checks:** essential to distinguish "down for everyone" from "down from one network"; hosted providers make this easy.

## Verify the fix

```sh
promtool check config /etc/prometheus/prometheus.yml && promtool check rules /etc/prometheus/alerts.yml
curl -s http://localhost:9090/api/v1/targets | jq -r '.data.activeTargets[] | "\(.labels.job) \(.health)"'
curl -s http://localhost:9090/api/v1/rules | jq -r '.data.groups[].rules[] | "\(.name) \(.state)"'
amtool check-config /etc/alertmanager/alertmanager.yml && amtool alert query
curl -fsS -m 5 https://app.example.com/healthz
```
Passing state: all targets `up`, rules loaded in `ok` state, a test alert reaches the intended receiver, an external monitor reports the service up, and a deliberately stopped test service fires an alert and notification within the expected `for:` window. Re-check after any config reload and after patching the monitoring host.

## Rollback and aftercare

- Keep `prometheus.yml`, `alerts.yml`, and `alertmanager.yml` in version control; restore and reload (`curl -X POST http://localhost:9090/-/reload`; reload Alertmanager or restart its container).
- `docker compose down` removes the stack (named volumes persist); `down -v` deletes metric/dashboard data — **DANGER**, export dashboards and accept losing history first. Expire test silences (`amtool silence expire`) and resolve test alerts.
- Aftercare: review alert volume monthly (which fired, which were actionable, which were ignored); keep one owner per alert; test notifications after credential rotation; monitor the monitoring host (disk, memory, certificate, clock); retain metrics 30-90 days for capacity reviews; put runbook URLs in alert annotations.

## Common mistakes

- Monitoring only from the same host or network, so a network/LB/DNS outage looks healthy.
- Exposing Prometheus, Grafana, Alertmanager, exporters, or Uptime Kuma to the internet with default or no auth, or leaving Grafana's default admin password.
- Paging on causes (CPU > 80%, one container restart) instead of user-facing symptoms, causing alert fatigue.
- Missing `for:` on transient metrics so alerts flap and get ignored; or alerts with no runbook, owner, or clear action.
- Routing critical alerts to an unread channel; never testing the notification path after setup or token rotation.
- High-cardinality labels (user IDs, raw URL paths, request IDs) in Prometheus, blowing up memory.
- Forgetting TLS/domain/credential expiry monitoring and backup dead-man's switches, or deleting/silencing alerts during an incident and never restoring them.
- Setting Prometheus retention to years on a small disk without capacity planning.

## Official documentation

- [Prometheus: Overview and Docs](https://prometheus.io/docs/introduction/overview/) — architecture, configuration, PromQL, and rule/alerting guides to check current syntax.
- [Alertmanager](https://prometheus.io/docs/alerting/latest/alertmanager/) — routing tree, grouping, inhibition, silences, and receiver configuration.
- [Uptime Kuma](https://github.com/louislam/uptime-kuma) — current Docker image tag (`louislam/uptime-kuma:2`), volume path, and monitor/notification setup notes.

## Related pages

- [Incident Runbooks, Common Outage Patterns, and Postmortems](./incident-runbooks-postmortems.md)
- [Logs: journald, rsyslog, and logrotate](./logs-journald-logrotate.md)
- [Backup Operations and Restore Drills](./backups-restore-drills.md)
- [systemd Services and Timers, and Cron Jobs](./systemd-services-timers-cron.md)
- [Observability and Incident Norms](../engineering/norms-observability-incident.md)
- [Resource Diagnostics, Capacity Planning, and Cost Optimization](./diagnostics-capacity-cost.md)
