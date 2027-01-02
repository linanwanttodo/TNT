---
title: "Incident Runbooks, Common Outage Patterns, and Postmortems"
domain: ops
tags: [incident, outage, runbook, postmortem, on-call, severity, rollback, status-page, root-cause, blameless, 502, 503]
symptoms:
  - "site is down / production outage"
  - "502 Bad Gateway or 503 Service Unavailable"
  - "TLS certificate expired / NET::ERR_CERT_DATE_INVALID"
  - "DNS not resolving / wrong IP after migration"
  - "deployment broke production / rollback needed"
  - "how to write an incident runbook and postmortem"
  - "on-call escalation and status page updates"
  - "线上故障 / 网站挂了 / 事故复盘 / 故障预案 / 证书过期 / 发布回滚"
risk: high
---

# Incident Runbooks, Common Outage Patterns, and Postmortems

## When to use

Use this page during an active outage or degradation, when preparing runbooks before something breaks, and when writing a postmortem after recovery. It gives a severity and response flow, a first-checks list, the most common outage patterns with quick diagnosis and mitigation, runbook and postmortem templates, and verification/aftercare. For broader emergency escalation and stop-loss procedure, see [Incident and Escalation](../playbooks/incident-and-escalation.md) and [Emergency Stop-Loss](../playbooks/emergency-stop-loss.md).

## 30-second triage

1. **Declare and assign before debugging.** Decide if this is user-facing and pick a rough severity: SEV1 = total outage, data loss, security breach, or payment failure; SEV2 = major feature down or heavily degraded; SEV3 = minor/partial with a workaround. Name an incident lead (one person coordinating, not heads-down debugging), open a channel/doc, and record the start time.
2. **Check from the outside in:**
   ```sh
   curl -fsS -m 5 https://app.example.com/healthz; echo "curl exit=$?"
   dig +short app.example.com
   openssl s_client -connect app.example.com:443 -servername app.example.com </dev/null 2>/dev/null | openssl x509 -noout -dates
   ```
   Expected: HTTP 200, the expected IP, and a certificate `notAfter` in the future. A non-200, wrong IP, or expired date immediately points to the matching pattern below.
3. **Check what changed recently and the host state:**
   ```sh
   git log --oneline -10 --since="24 hours ago"          # app repo
   systemctl --failed --no-pager; journalctl -p err --since "30 min ago" --no-pager | tail -30
   df -h /; free -h
   ```
   Expected: no deploy/config/DNS/firewall change immediately before the incident started; no failed units, full disk, or OOM. If a change correlates in time, roll it back first (see **Stop the bleeding**).
4. **Decide and communicate:** user-facing and ongoing → mitigate first (rollback/failover), post an initial status update within 15-30 minutes. Not user-facing → ticket. Unknown cause and growing → escalate to the service owner/on-call and keep checking the common patterns.

## Stop the bleeding

Restore service before you fully understand the cause. In order of preference:

- **Roll back the last change** if the outage started within ~30 minutes of a deploy, config edit, DNS change, certificate change, or firewall update. Redeploy the previous known-good image/commit (`kubectl rollout undo deployment/app`, re-run the previous CI deploy, `git revert` + deploy) or restore the previous config file. Rollback is faster and safer than debugging forward under pressure.
- **Fail over / redirect traffic:** switch to a healthy region or standby, remove the bad node from the load balancer, serve a static maintenance page from the CDN/LB, or enable a feature flag that disables the broken path.
- **Stop the damage for data/security incidents:** for a suspected breach or active attack, block offending traffic at the firewall/WAF/security group, revoke leaked credentials/keys, and isolate the host without wiping it. For data corruption, stop writes immediately and snapshot/copy the data directory before any restore attempt.
- **Preserve evidence while mitigating:** before restarting or redeploying, save `journalctl -u <service> --since "1 hour ago" > /tmp/incident-<svc>.log`, app logs, `dmesg -T`, `ss -tanp`, recent deploy IDs, and screenshots of dashboards. Redeploying a broken host destroys the only copy of why it broke.
- **Communicate:** status page or stakeholder channel with what users see, what you are doing, and when the next update will be. Update every 15-30 minutes even if the update is "still investigating, no new information".
- **DANGER:** do not restart or rebuild everything at once (it destroys evidence and can trigger a thundering herd on databases); do not `rm`/reformat/reset production data during an outage; do not force-push, drop databases, or run untested fixes directly on production without a rollback path; do not restore a backup over live data until writes are stopped and the backup is verified; do not speculate publicly about root cause or blame anyone while the incident is active.

## Root cause and investigation

### Common outage patterns

| Pattern | Symptoms | First checks | Mitigation |
| --- | --- | --- | --- |
| Expired TLS certificate | `NET::ERR_CERT_DATE_INVALID`, `SSL certificate problem: certificate has expired` | `openssl s_client ... -dates`; check LB/CDN cert too | Renew, deploy/reload cert; verify full chain |
| DNS failure / wrong record | `NXDOMAIN`, `SERVFAIL`, traffic to old IP after migration | `dig @1.1.1.1 app.example.com`, `dig +trace`, registrar/expiry | Fix record/TTL, restore previous value |
| Deploy regression | 5xx/errors start at deploy time | Deploy timeline vs alert start; error logs | Roll back to previous release |
| Bad config / missing env / secret | App fails to start, 500s after config change | `nginx -t`, `sshd -t`, `systemctl status`, config diff | Revert config, restart, redeploy secret |
| Disk full / read-only FS | Writes fail, DB errors, logs stop | `df -h`, `df -i`, `journalctl -k` | Free space safely; see disk page |
| OOM / memory exhaustion | 502s, processes killed, restart loops | `journalctl -k \| grep -i oom`, `free -h` | Restart service, cap memory, add RAM; see diagnostics page |
| DB connection exhaustion | `too many clients`, `remaining connection slots are reserved`, timeouts | `pg_stat_activity`, pool metrics, `SHOW max_connections` | Fix leak/pool, restart app workers, raise limit carefully |
| Lock contention / long query | Latency spike, blocked queries | `pg_stat_activity`, `pg_locks`, slow query log | Cancel/terminate blocking query, add index/limit |
| Upstream / cloud dependency | One provider errors, timeouts to third party | Provider status page, `curl` from host | Failover, circuit breaker, disable feature, communicate |
| Network / firewall / DDoS | One region unreachable, packet loss, sudden traffic | `mtr`, `ip -s link`, security-group change log, LB metrics | Block/rate-limit at edge, revert firewall change, failover |
| Credential/API key expiry or rotation | 401/403 from external API or between services | Token expiry, secret manager/rotation logs | Rotate with overlap, update config/secret |
| Clock skew | TLS/JWT/2FA failures across nodes | `timedatectl`, `chronyc tracking` | Fix NTP/chrony, restart time sync |
| Capacity / quota saturation | Autoscaling stuck, throttling, quota errors | Instance limits, CPU/memory, LB metrics, cloud quotas | Scale out, raise quota, shed load |
| Backup/restore failure discovered | Need to restore and cannot | `restic snapshots`, `restic check`, job logs | Fix repo/keys/space, use last good copy; see backups page |
| Expired domain / DNS registration | Site unreachable globally, registrar emails | WHOIS expiry, registrar dashboard | Renew immediately, enable auto-renew |

For TLS, DNS, and HTTP diagnosis commands see [HTTP Debugging with curl](../network/http-debugging-with-curl.md) and [DNS Resolution and Caching](../network/dns-resolution-and-caching.md). For system-level stalls see [Resource Diagnostics, Capacity Planning, and Cost Optimization](./diagnostics-capacity-cost.md).

### Runbook template (one per critical service)

Store in the repo under `docs/runbooks/<service>.md` and link it from alerts:

```markdown
# Runbook: <service>
Owner / on-call rotation:
Architecture and dependencies (DB, queue, upstream APIs, DNS, LB):
Dashboards and key metrics:
Alerts and first action for each:
Common failure modes and exact fix commands:
Rollback procedure (deploy, config, migration):
Escalation contacts and when to escalate:
Access notes (where credentials live — never put secrets here):
Verification after mitigation:
Last reviewed / tested date:
```
Test runbooks in game days or tabletop exercises; a runbook with untested commands is a guess.

### Postmortem template (within 5 business days)

```markdown
# Postmortem: <short title>
Date / severity / authors / status (draft, final):
## Summary
Two or three sentences a non-engineer can follow.
## Impact
Users affected, duration (detection to resolution), SLO/error-budget burn, revenue/data impact.
## Timeline (UTC)
- 10:02 alert fired; 10:05 incident declared; 10:12 rollback started; 10:20 service restored; ...
## Root cause and contributing factors
What failed, why, and which conditions let it reach users (testing gap, missing alert, config drift).
Avoid "human error" as the root cause; ask why the system allowed the mistake.
## Detection and response
How we found out (MTTD), how long mitigation took (MTTR), what helped or slowed us.
## What went well / what went badly
## Action items
| Action | Type (prevent/detect/mitigate) | Owner | Due date | Ticket |
## Appendix
Graphs, logs, links to incident channel and change records.
```
Keep it blameless: focus on systems, incentives, and safeguards, not individuals. Every SEV1/SEV2 gets a postmortem; SEV3 gets a short written note.

## Solutions

### Safe default

**1. During the incident, run the loop:** detect → declare (severity + lead) → mitigate (rollback/failover first) → communicate (status update every 15-30 min) → resolve → verify. Keep one person as incident lead coordinating and communicating while others investigate; avoid two people changing the same system at once.

**2. Use a status update format:**
- Investigating: "We are investigating reports of <symptom>. Users may see <impact>. Next update by <time>."
- Identified/Mitigating: "We have identified the cause as <short factual description> and are <action>. Next update by <time>."
- Resolved: "The issue is resolved. Service was degraded from <start> to <end>. We will publish a postmortem by <date>."

**3. After resolution, close the loop:**
- File action items as tickets with owner and due date; prioritize prevention (remove the failure mode), then detection (alert before users notice), then mitigation (faster rollback).
- Update the runbook with what you learned and the exact commands that worked; add or fix the missing alert.
- Schedule the postmortem review within 5 business days, share it widely, and track actions at the next ops review until closed.

**4. Prevent the common patterns cheaply:**
- Certificate and domain expiry alerts at 30/14/7 days (blackbox exporter, registrar auto-renew, Uptime Kuma).
- One-click or documented rollback for every deploy (previous image tag, DB migration compatibility).
- Deploy freeze / change correlation check at incident start.
- Alerts on disk >85%, memory pressure, backup dead-man's switch, and external synthetic checks from outside your network (see [Monitoring and Alerting](./monitoring-alerting.md)).

### Alternatives and trade-offs

- **Formal incident tooling (PagerDuty, Incident.io, Opsgenie, Rootly) vs manual chat + doc:** tooling automates paging, timelines, and status pages; worth it once you have real on-call rotations. Manual is fine for small teams if the lead role and status updates are disciplined.
- **Strict SEV process vs lightweight flow:** formal severity levels and comms cadence prevent chaos in larger teams; a solo operator still benefits from "declare, mitigate, write it down" even without a ticket system.
- **Rollback-first vs debug-first:** rollback-first restores users fastest but may discard forensic state — capture logs/snapshots first when safe, and for data corruption or security incidents preserve evidence before any rollback.
- **Blameless postmortem vs fault-finding:** blameless gets honest timelines and systemic fixes; fault-finding drives information underground without preventing recurrence.
- **Game days / chaos experiments vs tabletop walkthroughs:** game days validate real failover and runbooks but need staging and safety controls; tabletop exercises are cheap and catch missing contacts/steps.
- **Error budgets / SLOs:** tie release velocity to reliability targets; useful once you have measurement, overkill for a single small service.

## Verify the fix

- **Service restored:** external synthetic checks return 200 from multiple locations, error rate and latency are back to baseline for at least 30 minutes, `systemctl --failed` is empty, and no new alerts are firing. For data incidents, run integrity checks (row counts, checksums, queue drained, recent writes present).
- **Temporary mitigations removed:** silences expired, feature flags/bypasses reverted, debug logging turned off, extra replicas scaled back if not needed, firewall allow rules removed, status page set to operational.
- **Postmortem complete:** timeline covers detection → declaration → mitigation → resolution with timestamps; root cause and contributing factors are specific; every action item has an owner, due date, and ticket; the runbook and alerts were updated where the response exposed gaps.

## Rollback and aftercare

- Roll back any temporary mitigation that should not stay (debug endpoints, permissive firewall rules, disabled auth, bypassed checks, extra capacity) and confirm the original path works without it.
- Restore normal backups/schedules if they were paused, and re-run the failed job once to confirm.
- If data was lost or exposed, follow your data-incident process: restore and reconcile, notify affected parties per policy/legal requirements, rotate credentials, and preserve evidence.
- Send the final stakeholder summary after resolution, schedule the postmortem, and review open action items weekly until they are done. Re-run the relevant runbook after changes so the next incident is faster.

## Common mistakes

- Debugging the root cause while users are down instead of mitigating (rollback/failover) first.
- No incident lead, so multiple people make conflicting changes or nobody communicates.
- Restarting or redeploying before capturing logs, dumps, and metrics, destroying evidence.
- Changing several things at once, making it impossible to know what fixed or worsened the issue.
- Late or stale status updates, or a status page that stays green while users are broken.
- Blaming individuals in the postmortem instead of fixing systems and safeguards.
- Action items with no owner, no due date, or no ticket — the same incident repeats.
- Never testing runbooks, alerts, rollbacks, or restores until the real outage.
- Forgetting to remove temporary debug/bypass/firewall changes after the incident.
- Ignoring small precursor alerts (disk 85%, backup failed, cert expiring) until they become outages.

## Official documentation

- [Google SRE Book: Postmortem Culture](https://sre.google/sre-book/postmortem-culture/) — blameless postmortem principles, triggers, and action-item follow-through.
- [Google SRE Book: Managing Incidents](https://sre.google/sre-book/managing-incidents/) — roles (incident command), communication cadence, and live-incident handling.
- [PagerDuty Incident Response](https://response.pagerduty.com/) — severity levels, roles, status updates, and postmortem process templates.

## Related pages

- [Incident and Escalation](../playbooks/incident-and-escalation.md)
- [Emergency Stop-Loss](../playbooks/emergency-stop-loss.md)
- [Monitoring and Alerting](./monitoring-alerting.md)
- [Resource Diagnostics, Capacity Planning, and Cost Optimization](./diagnostics-capacity-cost.md)
- [Backup Operations and Restore Drills](./backups-restore-drills.md)
- [Package Updates and Safe Maintenance Windows](./package-updates-safe-maintenance.md)
- [Observability and Incident Norms](../engineering/norms-observability-incident.md)
