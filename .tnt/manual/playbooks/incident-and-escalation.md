---
title: "Incident First 15 Minutes, Escalation, and Asking for Help"
domain: playbooks
tags: [incident, outage, sev, escalation, communication, on-call, bug-report, minimal-repro, postmortem]
symptoms:
  - "production is down or degraded"
  - "error rate or latency spike, 502/503/504"
  - "need to page on-call or escalate a problem"
  - "how to ask for help without wasting time"
  - "need a bug report or minimal reproducible example"
  - "stuck for an hour and need another pair of eyes"
  - "线上故障 / 报警 / 升级 / 求助 / 工单 / 复现步骤"
risk: high
---

# Incident First 15 Minutes, Escalation, and Asking for Help

## When to use

Use this page when a service is down or degraded, when a change is causing customer-visible errors, or when you are stuck on a high-impact problem and need another person, team, or vendor to help. The first 15 minutes set the blast radius: declare early, mitigate before diagnosing, communicate on a schedule, and escalate with a report that lets someone help without repeating your work. For active data destruction or a runaway process, pair this with [Emergency Stop-Loss Checklist](./emergency-stop-loss.md).

## 30-second triage

1. **Decide: is this an incident?** Declare if any of these is true: customers see errors or data loss, a security event is suspected, a core flow is unavailable, error rate or latency is clearly above baseline, or you are unsure and the impact is growing. It is cheaper to declare and downgrade than to discover an hour later that nobody was coordinating.
2. **Set severity quickly** (adjust to your organization's scale):

| Severity | Typical meaning | Response |
| --- | --- | --- |
| SEV1 | Total outage, data loss, security breach, safety risk | Page on-call and lead now; all hands; updates every 15 min |
| SEV2 | Major feature broken or degraded for many users | Page service owner; mitigation now; updates every 30 min |
| SEV3 | Minor feature broken, workaround exists | Ticket; fix in business hours |
| SEV4 | Cosmetic or single-user issue | Backlog |

3. **Run first checks** (read-only):

```sh
curl -fsS -o /dev/null -w '%{http_code} %{time_total}s\n' --max-time 5 https://your-service/health
kubectl get pods -A | grep -vE 'Running|Completed'          # if Kubernetes
kubectl rollout history deployment/app | tail -5
docker compose ps                                            # if Compose
df -hT; free -h; systemctl --failed --no-pager
```

Look at the dashboards, error logs, recent deploys, and dependency status pages before forming a theory.

## Stop the bleeding

### 0-2 minutes: declare and assign

- Open an incident channel and a shared timeline document. Name an incident commander (IC) even if it is you, plus a communications lead if more than two people are involved. In a small team, write the roles in the channel: "IC: me, comms: me, investigating: you".
- State the impact in one sentence and start the UTC timeline:

```sh
date -u +%FT%TZ
```

- If the problem is clearly a recent deploy and rollback is safe, roll back now; do not wait for root cause. See [Release Rollback](./release-rollback.md).

### 2-5 minutes: mitigate before diagnosing

Pick the smallest reversible mitigation that fits the evidence:

- **Bad deploy:** `kubectl rollout undo deployment/app` or redeploy the previous image digest; turn off the feature flag first if one exists.
- **Runaway resource:** scale out, rate-limit, pause a batch job, or stop the offending worker; see [Emergency Stop-Loss Checklist](./emergency-stop-loss.md).
- **Bad dependency or traffic:** fail over to a healthy region, drain the bad node (`kubectl drain --ignore-daemonsets --delete-emptydir-data <node>`, disruptive: pods reschedule elsewhere), block abusive traffic at the edge.
- **Data corruption:** stop writes and preserve the damaged state before restoring; see [Data-Loss Prevention and Backup/Restore Drills](./data-loss-and-backup-drills.md).
- **Suspected breach:** isolate and revoke credentials; see [Security Incident Response](./security-incident-response.md).

### 5-15 minutes: capture evidence and communicate

Capture evidence **before** restarting or wiping anything:

```sh
INC=/tmp/incident-$(date -u +%Y%m%dT%H%M%SZ); mkdir -p "$INC"
kubectl get pods -A -o wide > "$INC/pods.txt" 2>&1
kubectl describe pod <pod> > "$INC/describe.txt" 2>&1
kubectl logs --previous <pod> > "$INC/previous.log" 2>&1
journalctl -u <service> --since "30 min ago" --no-pager > "$INC/journal.log" 2>&1
docker logs --since 30m <container> > "$INC/docker.log" 2>&1
date -u > "$INC/captured-at.txt"
```

Send the first status update within 10 minutes, even if the news is "still investigating". Plain language, no blame, no speculation:

```text
[SEV2] Checkout failing for ~5% of EU users since 14:02 UTC.
Impact: payment attempts error; browsing works.
Current action: rolling back release 1.42.0; error rate falling.
Next update: 14:25 UTC. IC: @name.
```

- **DANGER:** do not `rm`, `DROP`, `git reset --hard`, force-push, wipe a host, or restore a backup over production under pressure without a snapshot and a second person. Do not restart the only host that holds evidence of data corruption or intrusion. Do not hide or downgrade an incident to avoid attention.
- **DANGER:** do not roll back an application across a destructive database migration without reading [Release Rollback](./release-rollback.md); the old code may fail against the new schema.

## Root cause and investigation

Investigation runs in parallel with mitigation, by a different person if possible. One person keeps the timeline; every action and observation gets a UTC timestamp.

### Triage hypotheses in order of likelihood

1. **Recent change (~most incidents):** deploy, config, secret rotation, infrastructure or DNS change, dependency bump. Check `git log --since="24 hours ago"`, CI/CD history, `kubectl rollout history`, cloud audit logs.
2. **Capacity or resource:** disk, inodes, memory, CPU, connection pool, queue depth, file descriptors. Check `df -hT`, `df -i`, `free -h`, `ss -s`, `vmstat 1 5`.
3. **Dependency failure:** database, cache, DNS, third-party API, certificate expiry, auth provider. Check `curl -v`, status pages, `openssl s_client ... | openssl x509 -noout -dates`.
4. **Traffic or abuse:** sudden spike, retry storm, bot traffic, scraper, DDoS. Check request rate by route and source.
5. **Data or state:** corrupted row, stuck queue, bad migration, cache poisoning, clock skew.

### Useful investigation commands

```sh
kubectl get events --sort-by=.lastTimestamp | tail -30
kubectl describe pod <pod> | sed -n '/Events/,$p'
kubectl top pods 2>/dev/null | head -20
docker compose logs --tail=200 app
systemctl status <service> --no-pager
journalctl -u <service> --since "15 min ago" --no-pager | tail -100
ss -s; df -hT; free -h
```

**macOS / Windows:** logs via `log show --last 15m --predicate 'process == "app"'` or `Get-WinEvent -FilterHashtable @{LogName='Application'; StartTime=(Get-Date).AddMinutes(-15)}`; services via `launchctl print system/<service>` or `Get-Service`; listeners via `lsof -iTCP -sTCP:LISTEN -nP` or `Get-NetTCPConnection -State Listen`.

Record a timeline as you go:

```text
14:02 UTC  Alert: checkout error rate 12% (baseline 0.2%).
14:04 UTC  Rollback of app 1.42.0 started by @ops.
14:07 UTC  Error rate 6%; previous-version pods ready 2/3.
14:11 UTC  Error rate 0.4%; rollback complete.
14:20 UTC  Mitigated. Root cause investigation continues.
```

### When to escalate

Escalate as soon as any of these is true; do not wait to "finish investigating first":

- No mitigation after 15 minutes, or impact is still growing.
- You need authority you do not have: spending, force-push, restoring a database, shutting down a service, notifying customers.
- Data loss, security breach, legal, privacy, or safety is suspected.
- The problem spans multiple teams, services, or vendors.
- You are tired, guessing, or have tried two hypotheses without progress.

Escalation ladder (use your organization's actual names and contacts): on-call engineer → service owner/tech lead → incident commander/engineering manager → security/legal/comms → vendor support → executive sponsor. Escalation is not blame; it is adding people and authority.

### Asking for help with a useful report

Whether you are pinging a colleague, opening a support ticket, or escalating, send a self-contained packet. A good report gets an answer on the first reply:

```text
Title: <one line: symptom + environment/version>

Impact: <who/what is affected, since when (UTC), severity>
Environment: <version or commit, OS/runtime, deploy method, region>
What changed: <last deploy, config, infrastructure, or credential change>
Steps to reproduce: <numbered, minimal, exact commands>
Expected vs actual: <exact error text, exit code, screenshot, request ID>
Evidence: <logs with timestamps, trace/request IDs, metrics, minimal files>
What I tried: <each action and its result>
Ask: <decision, access, second pair of eyes, fix, or deadline>
```

- **Minimal reproducible example (MRE):** smallest input, code, or command that still fails; exact versions (`git rev-parse --short HEAD`, `python3 --version`, `docker image inspect --format '{{.RepoDigests}}' <image>`); no production data; runnable in a clean checkout or container.
- **For a vendor ticket:** include entitlement/account ID, product version, timestamps with timezone, error codes, what you already tried, and business impact/deadline. Do not paste secrets.
- **Sanitize before sharing:** replace tokens, cookies, `Authorization` headers, private keys, customer names, emails, and internal hostnames with placeholders. Never paste `.env` or full `env` output. Check screenshots for open tabs, bookmarks, and notification popups. Share logs through a private attachment or paste, not a public link.
- **Say what you need:** "I need a second pair of eyes on the query plan" or "I need you to approve the database restore" gets faster action than "please help".

## Solutions

### Safe default

Run the first 15 minutes in this order:

1. **Declare** the incident, assign IC/comms/ops (solo: write roles and set a timer), open the channel and timeline.
2. **Assess impact** and set severity from the user's point of view.
3. **Mitigate** with the smallest reversible action: feature flag off, rollback, failover, scale, rate limit, or stop the writer.
4. **Communicate** the first status update within 10 minutes, then on a fixed cadence until mitigated. Include impact, action, and next update time.
5. **Preserve evidence** before restarting or redeploying; keep the incident directory.
6. **Escalate** when a trigger above is hit, sending the report template with a clear ask. Hand off ownership explicitly if you step away.
7. **Verify and close** only when metrics are stable and the user path works; schedule the postmortem.

### Alternatives and trade-offs

- **Solo/small team incident:** skip formal roles but keep a written timeline, a timer for updates, and a hard rule to escalate after 15 minutes without mitigation.
- **Rollback vs roll-forward:** rollback is usually faster and restores known-good behavior, but can fail with destructive migrations. Roll-forward keeps schema compatibility but extends exposure. Feature flag off beats both when available.
- **Full failover vs partial traffic shift:** failover is decisive but can double cost and capacity risk; partial traffic shift limits blast radius but takes longer and needs healthy capacity.
- **Internal fix vs vendor escalation:** work the workaround yourself in parallel with opening the vendor ticket; do not wait for the vendor to mitigate customer impact.
- **Public status page vs direct customer communication:** public updates scale to many users but need careful wording; direct outreach is better for high-value or data-sensitive incidents. Let comms/legal own external wording.

## Verify the fix

- Error rate, latency, and saturation are back to baseline for at least 15 minutes, not just for one scrape.
- Synthetic checks and the critical user path pass (`curl -fsS` health and a real workflow, not only `/health`).
- Logs show no new errors and no crash loops; queue depth and DB connections are normal.
- Data checks pass: row counts, checksums, no duplicate or missing orders, no lagging replication.
- The status page and stakeholders are updated; the incident is marked mitigated (not resolved until monitoring stays stable).

## Rollback and aftercare

- Keep the bad artifact, logs, and timeline for the postmortem; do not delete the evidence directory until the review is complete.
- Write a blameless postmortem within 48-72 hours: timeline in UTC, impact, root cause, contributing factors, what went well, what went badly, and action items with owners and due dates.
- Add the missing guardrail: alert, test, deploy check, runbook step, dashboard, or automation that would have detected or prevented this.
- Re-enable deploys and temporary restrictions only after the fix is verified; remove temporary access or firewall exceptions.
- Follow up with affected customers if required, and record any data-loss window honestly.
- Share the lessons with the team; update this playbook if a step was missing or wrong.

## Common mistakes

- **Debugging before mitigating.** Customers stay down while you read code.
- **Nobody communicates.** Stakeholders escalate on their own; trust drops.
- **Restarting before capturing logs and state.** The fastest way to lose the root cause.
- **Changing multiple things at once.** You cannot tell which change mitigated the incident.
- **Blind rollback across a database migration.** The old version crashes or corrupts data.
- **Declaring too late or not escalating out of pride.** The 15-minute mark exists for a reason.
- **Pasting secrets into the incident channel or ticket.** Rotate any secret that leaks there.
- **Promising a root cause before knowing it.** Say "mitigated; investigation continues" instead.
- **Skipping the postmortem.** The same incident returns with the same cause.

## Official documentation

- [Google SRE Book](https://sre.google/sre-book/table-of-contents/) — incident response, postmortems, monitoring and capacity practice.
- [OWASP Top Ten](https://owasp.org/www-project-top-ten/) — security incident and vulnerability context.
- [RFC 2119](https://www.rfc-editor.org/rfc/rfc2119) — normative requirement keywords for runbooks and specs.
- [Official documentation hub](../official-docs/INDEX.md) — curated official links for every domain.

## Related pages

- [Emergency Stop-Loss Checklist](./emergency-stop-loss.md)
- [Release Rollback](./release-rollback.md)
- [Scientific Debugging Method](./scientific-debugging.md)
- [Security Incident Response](./security-incident-response.md)
- [Nothing Works: Universal Triage and Error Finder](./nothing-works-triage.md)
- [engineering manual](../engineering/INDEX.md) · [docker manual](../docker/INDEX.md) · [jdk manual](../jdk/INDEX.md)
