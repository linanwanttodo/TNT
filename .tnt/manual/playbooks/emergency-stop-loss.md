---
title: Emergency Stop-Loss Checklist
domain: playbooks
tags: [stop-loss, emergency, incident, runaway-process, disk-full, data-safety, kill-switch]
symptoms:
  - "runaway process eating CPU, memory, or disk"
  - "disk is 100% full and services are failing"
  - "accidentally deleted files or dropped a database table"
  - "bad deploy rolling out to production right now"
  - "API key or token leaked publicly"
  - "cloud bill or API spend spiking out of control"
  - "commands fail with No space left on device or Cannot allocate memory"
  - "止损 / 救火 / 紧急处理 / 删库 / 磁盘满了"
risk: high
---

# Emergency Stop-Loss Checklist

## When to use

Use this page when damage is actively spreading: a process is consuming all CPU or memory, a disk is filling, a bad release is rolling out, a database was dropped, a secret leaked, or a cloud bill is climbing. The goal is to stop further damage in minutes, keep every recovery option alive, and preserve evidence. For a single unexplained error or a system that is merely broken, start with [Nothing Works: Universal Triage and Error Finder](./nothing-works-triage.md).

## 30-second triage

Answer these three questions before typing any fix:

1. **Is something still writing or destroying data?** Pause the writer first (`kill -STOP`, stop the deploy, revoke the key, detach the volume). A copy of data that is still changing is not a backup.
2. **What is the one thing you cannot afford to lose?** Snapshot or copy that before cleanup, restart, or rollback.
3. **What is the blast radius?** One process, one host, one service, one database, one account, or one cloud project.

Run this read-only snapshot first (it takes under two seconds and works even when the box is unhealthy):

```sh
mkdir -p /tmp/incident-$(date -u +%Y%m%dT%H%M%SZ) && INC=$(ls -d /tmp/incident-* | tail -1)
{
  date -u
  uptime
  free -h
  df -hT
  df -i
  ps -eo pid,ppid,user,stat,%cpu,%mem,etime,cmd --sort=-%cpu | head -20
  ss -tunap 2>/dev/null | head -40
  systemctl --failed --no-pager
} > "$INC/snapshot.txt" 2>&1
echo "saved to $INC/snapshot.txt"
```

A healthy snapshot shows disk below 90% (blocks and inodes), available memory, no failed units, and a short list of expected high-CPU processes. Anything at 100%, in `D` state, or in `Failed` is your first target.

**macOS / Windows:** use `top -l 1` or `Get-Process` and `vm_stat` or `Get-Counter` instead of `free`/`ps` flags, Activity Monitor or Task Manager to stop a process, and `log show` or `Get-WinEvent` instead of `journalctl`; `systemd-run` limits are Linux-only (use Windows Job Objects or containers).

## Stop the bleeding

### Runaway CPU or memory process

Pause first, kill later. `SIGSTOP` freezes the process and can be undone with `SIGCONT`, so you keep the option to inspect or resume it.

```sh
kill -STOP <PID>          # freeze; process stays in memory, no work lost yet
ps -o pid,stat,%cpu,%mem,etime,cmd -p <PID>
kill -CONT <PID>          # resume if you paused the wrong process
kill -TERM <PID>          # ask it to shut down cleanly
sleep 5
kill -KILL <PID>          # last resort: no cleanup, in-flight writes may be lost
```

For any new risky command, cap it up front so it cannot take the host down:

```sh
systemd-run --user --scope -p MemoryMax=2G -p MemorySwapMax=0 -p CPUQuota=200% -- ./expensive-job
# for root jobs, drop --user and run under sudo systemd-run --scope ...
```

**DANGER:** `kill -KILL` on a database, filesystem tool, or package manager can corrupt data. Prefer `kill -TERM`, and if the process is stuck in `D` state, fix the underlying I/O instead of killing harder.

### Disk full or inode exhaustion

Find the consumer without deleting anything yet:

```sh
df -hT
df -i
du -xhd1 /var /home /tmp 2>/dev/null | sort -h | tail -20
lsof +L1 2>/dev/null | head -20      # deleted files still held open by a process
journalctl --disk-usage
```

Interpretation: a huge file under `/var/log` points to missing rotation; a deleted file in `lsof +L1` means a process holds the space until it restarts or is truncated; full inodes with free blocks means millions of tiny files (often sessions or caches).

Free space in the least destructive order:

```sh
sudo journalctl --vacuum-size=200M                  # shrink systemd journal
sudo truncate -s 0 /var/log/huge-app.log            # only if you know the file is disposable
# then stop or restart the writer that is filling the disk
```

**DANGER:** do not run `rm -rf` on `/var/log`, `/tmp`, or a directory chosen by a wildcard. Do not delete database WAL files to free space. Stop the writer before truncating; otherwise the file grows back within seconds.

### Bad deploy rolling out

Stop the rollout, then decide between rollback, feature flag, and roll-forward:

```sh
kubectl rollout pause deployment/app              # stop further progress
kubectl rollout undo deployment/app --to-revision=<good-revision>
kubectl rollout status deployment/app --timeout=5m
```

```sh
docker compose ps
# set image back to the previous tag or digest in compose.yaml, then:
docker compose up -d --force-recreate app
```

Full procedure and migration caveats: [Release Rollback](./release-rollback.md).

### Accidental deletion, dropped table, or corrupted data

1. Stop every process that can write to that disk or database. For a database, put it in read-only mode or stop the application, not the database, if possible.
2. Take a block-level or volume snapshot if the platform supports it (LVM `lvcreate -s`, `btrfs subvolume snapshot -r`, `zfs snapshot`, cloud volume snapshot). If the disk is failing, image it with `ddrescue` before anything else.
3. Copy the damaged state aside before attempting repair. Never restore over the live copy until the restore has been tested elsewhere.
4. Do not run `fsck`, `mkfs`, or install recovery tools onto the affected filesystem.

Details and recovery commands: [Data-Loss Prevention and Backup/Restore Drills](./data-loss-and-backup-drills.md).

### Leaked secret or compromised credential

Revoke first, clean up later. Deleting the file or the commit does not un-leak the secret.

```sh
# 1. Revoke/rotate at the issuer (provider console or CLI) before anything else.
# 2. Record what was exposed, where, and when (UTC); check audit logs for use since exposure.
# 3. Deploy the replacement secret and confirm the old one fails.
```

Do not force-push rewritten history until the secret is revoked and the team is coordinated. Full procedure: [Security Incident Response](./security-incident-response.md).

### Runaway cloud or API spend

- Disable or delete the leaked key or service account, stop the spending resources (scale to zero, stop instances, delete the mining or looping job), set a hard budget alert or spend cap, and check for unexpected regions, instance types, or new IAM users before restoring service.

### Preserve evidence before restarting or wiping

```sh
{
  date -u; who; w; last -a | head -20
  systemctl list-units --type=service --state=running --no-pager
  crontab -l 2>/dev/null; ss -ltnp 2>/dev/null
} > "$INC/evidence.txt" 2>&1
journalctl --since "1 hour ago" --no-pager > "$INC/journal.txt" 2>&1
```

For containers and Kubernetes, capture `docker logs`, `docker inspect`, `kubectl describe pod`, `kubectl logs --previous`, and events before deleting or restarting anything.

## Root cause and investigation

Only investigate after the bleeding has stopped or while a second person mitigates. Confirm the current state before deciding what to restore:

```sh
systemctl --failed --no-pager; journalctl -b -p err --no-pager | tail -40
dmesg -T | grep -iE 'oom|killed process|i/o error|read-only' | tail -20
docker ps -a --format '{{.Names}}\t{{.Status}}' | grep -Ei 'restarting|exited|unhealthy'
kubectl get pods -A | grep -vE 'Running|Completed'
```

Typical root causes behind stop-loss events:

| Symptom | Usual cause | Confirm with |
| --- | --- | --- |
| Disk fills in minutes | Missing log rotation, verbose debug logging, core dumps | `du -xhd1 /var`, `journalctl --disk-usage`, `coredumpctl list` |
| Disk full but `du` is small | Deleted file held open by a process | `lsof +L1` |
| Memory climbs until OOM | Leak, unbounded cache, too many workers | `dmesg -T \| grep -i oom`, `/proc/<pid>/status` |
| Deploy fails immediately | Bad config, missing secret, incompatible migration | `kubectl logs --previous`, `kubectl describe pod` |
| Database damaged | Wrong `DROP`/`DELETE`, failed migration, full disk, `kill -9` | DB logs, migration history, `df -h` |
| Secret exposed | Committed `.env`, CI log, screenshot, public repo | `git log -p`, CI logs, provider audit log |
| Everything slow before crash | Swap thrashing, I/O saturation, runaway fork | `vmstat 1 5`, `iostat -xz 1 5`, `ps` |

If the host shows `I/O error`, `EXT4-fs error`, `XFS ... corruption`, or `SMART` failures, treat the disk as failing: copy data off with `ddrescue` and replace the disk before running repair tools.

## Solutions

### Safe default

Follow this order, even under pressure. It keeps recovery options open:

1. **Declare and assign.** Say out loud (or in the incident channel) what is happening, who is coordinating, and when the next update is due. For a real outage, use [Incident First 15 Minutes, Escalation, and Asking for Help](./incident-and-escalation.md).
2. **Freeze the writer.** Pause the process, stop the pipeline, disable the flag, revoke the key, or cut traffic. Never clean up while writes continue.
3. **Snapshot and preserve.** Copy the current state and the evidence to a different disk or host. Record timestamps in UTC.
4. **Mitigate with the smallest reversible action.** Feature flag off, rollback, scale out, fail over, or restore into a scratch location. Prefer reversible over clever.
5. **Verify the mitigation.** Check the user-visible path, error rate, logs, and data integrity, not just process state.
6. **Fix the root cause and add a guardrail.** Rotation, alert, limit, test, backup drill, or deploy check that would have caught this earlier.

Useful guardrails to add right after the incident:

```sh
# Stop a script from deleting the wrong directory when a variable is empty
: "${TARGET_DIR:?TARGET_DIR must be set}"
# Refuse obviously catastrophic targets
case "$TARGET_DIR" in /|/home|/var|"$HOME") echo "refusing"; exit 1;; esac
```

### Alternatives and trade-offs

- **Freeze (`SIGSTOP`) vs terminate (`SIGTERM`).** Freezing preserves memory state and is reversible, but the process still holds locks, ports, and disk space. Terminating frees resources but may lose in-flight work. Use freeze while you decide, terminate once you know.
- **Rollback vs roll-forward vs feature flag.** A feature flag is fastest and needs no deploy, but only works if the code shipped behind one. Rollback restores known-good behavior but can conflict with database migrations. Roll-forward is better when rollback is impossible (destructive migration, mobile clients), at the cost of longer exposure.
- **Restore from backup vs repair in place.** Restore is predictable but loses everything after the backup. Repair can preserve recent data but risks making corruption worse. Always restore to a scratch target first.
- **Isolate a host vs power it off.** Network isolation keeps memory and logs available for investigation. Powering off stops malware immediately but destroys volatile evidence and may prevent the host from booting again. For security events, isolate first.
- **Scale down vs rate limit.** Scaling down protects the budget and dependencies but causes an outage. Rate limiting or load shedding keeps partial service alive. Choose based on whether the workload is valuable or abusive.

## Verify the fix

Do not call the incident over until all of these pass:

```sh
df -hT && df -i && free -h                        # below 90% blocks/inodes; available memory healthy
systemctl --failed --no-pager                     # no failed units
curl -fsS -o /dev/null -w '%{http_code} %{time_total}\n' https://your-service/health
kubectl rollout status deployment/app --timeout=5m  # if Kubernetes
journalctl -u your-service --since "5 minutes ago" --no-pager | grep -iE 'error|fatal' | tail -20
```

A passing result is: health endpoint returns `200` with normal latency, error logs are quiet for at least 5 minutes, disk and memory stay stable, and the data check passes (for example `SELECT count(*) FROM critical_table;` returns the expected order of magnitude, or checksums of restored files match). Also confirm the backup or snapshot you took is readable: a backup that was never listed is not a backup.

## Rollback and aftercare

- Undo temporary measures: `kill -CONT <PID>` for paused processes, re-enable the feature flag, restore firewall rules, remove temporary limits, re-enable the deploy pipeline.
- Keep the incident directory (`/tmp/incident-*`) until the postmortem is written; remove it afterward if it contains secrets or customer data.
- Write a short blameless timeline in UTC, then list action items with owners and dates: monitoring, log rotation, resource limits, backup drills, secret scanning, deploy checks, and runbook updates.
- If data was lost, tell affected users and record the data-loss window; do not quietly patch over it. Test the recovery path you just relied on: if a restore worked, schedule a repeat drill; if it failed, fix it before the next incident.

## Common mistakes

- **Rebooting or reinstalling first.** It destroys evidence, may not fix the cause, and turns a recoverable disk into an unrecoverable one.
- **`rm -rf` to free disk space.** Wildcards, empty variables, and wrong directories turn a full disk into a deleted system.
- **`kill -9` on a database.** It can leave the database needing recovery or corrupt unflushed writes.
- **Deleting the leaked secret commit without revoking.** History, forks, caches, and CI logs still contain the value.
- **Restoring over production.** Always restore to a scratch location first and snapshot the broken state.
- **Changing several things at once.** You lose the ability to tell which change helped and which made it worse.
- **Skipping the timeline or forgetting the temporary fix.** Without timestamps the postmortem is guesswork; a paused process, disabled firewall rule, or open debug endpoint becomes the next incident.

## Official documentation

- [Google SRE Book](https://sre.google/sre-book/table-of-contents/) — incident response, postmortems, monitoring and capacity practice.
- [OWASP Top Ten](https://owasp.org/www-project-top-ten/) — security incident and vulnerability context.
- [RFC 2119](https://www.rfc-editor.org/rfc/rfc2119) — normative requirement keywords for runbooks and specs.
- [Official documentation hub](../official-docs/INDEX.md) — curated official links for every domain.

## Related pages

- [Nothing Works: Universal Triage and Error Finder](./nothing-works-triage.md)
- [Incident First 15 Minutes, Escalation, and Asking for Help](./incident-and-escalation.md)
- [Data-Loss Prevention and Backup/Restore Drills](./data-loss-and-backup-drills.md)
- [Security Incident Response](./security-incident-response.md)
- [Release Rollback](./release-rollback.md)
- [Linux manual](../linux/INDEX.md), [Docker manual](../docker/INDEX.md), [Data manual](../data/INDEX.md)
