# Playbooks Manual Index

Cross-domain troubleshooting playbooks and stop-loss procedures: what to do in the first minutes when something is on fire, how to triage "nothing works" and find the right domain from an exact error string, how to debug scientifically, run an incident and escalate for help, protect and restore data, debug performance, respond to security incidents, and roll back a bad release. Start here when you do not know which domain owns the problem, or when the cost of guessing is high. For domain-specific fixes, follow the links into the [git](../git/INDEX.md), [docker](../docker/INDEX.md), [ssh](../ssh/INDEX.md), [jdk](../jdk/INDEX.md), [linux](../linux/INDEX.md), [dev](../dev/INDEX.md), [network](../network/INDEX.md), [data](../data/INDEX.md), and [engineering](../engineering/INDEX.md) manuals.

## Pages

| Page | Title | Use when / symptoms |
| --- | --- | --- |
| [emergency-stop-loss](./emergency-stop-loss.md) | Emergency Stop-Loss Checklist | Active damage: runaway CPU/memory process, disk 100% full, bad deploy rolling out, accidental deletion or dropped table, leaked secret, runaway cloud spend. "Stop the bleeding" commands and DANGER warnings. |
| [nothing-works-triage](./nothing-works-triage.md) | Nothing Works: Universal Triage and Cross-Domain Error Finder | Several things fail at once, "it worked yesterday", unknown layer, or an exact error string (`No space left on device`, `Permission denied`, `Connection refused`, `Temporary failure in name resolution`). Includes bottom-up layer checks and the cross-domain error-message finder for git, docker, ssh, jdk, linux, dev, network, data, and engineering. |
| [scientific-debugging](./scientific-debugging.md) | Scientific Debugging Method | Hard-to-reproduce bugs, flaky tests, regressions, "works on my machine", need root cause instead of guesses. Hypothesis loop, `git bisect run`, minimal reproducible example, red/green regression test. |
| [incident-and-escalation](./incident-and-escalation.md) | Incident First 15 Minutes, Escalation, and Asking for Help | Production outage or degradation, SEV1/SEV2, status updates, incident commander roles, when and how to escalate, bug report / support ticket template, minimal reproducible example, sanitizing logs before sharing, postmortem. |
| [data-loss-and-backup-drills](./data-loss-and-backup-drills.md) | Data-Loss Prevention and Backup/Restore Drills | Accidental deletion, dropped table, corrupted database, failing disk, backup design, 3-2-1, RPO/RTO, `rsync`, `restic`, `pg_dump`/`pg_restore`, SQLite `.backup`/`VACUUM INTO`, git reflog recovery, and actual restore drills. |
| [performance-debugging](./performance-debugging.md) | Performance Debugging | Slow service or host, 100% CPU, high memory or leak, OOM, I/O wait, p99 latency spikes, timeouts, slow database queries, N+1, connection pool exhaustion, GC pauses, container throttling. Measure, profile (`perf`, pprof, py-spy, JFR, `EXPLAIN ANALYZE`), fix one bottleneck, re-measure. |
| [security-incident-response](./security-incident-response.md) | Security Incident Response | Leaked key/token/password, secret committed to git, compromised host/container/account, crypto miner, public bucket or exposed database, ransomware. Contain, preserve evidence, revoke/rotate, check persistence, clean git history after revocation, verify old credentials fail. |
| [release-rollback](./release-rollback.md) | Release Rollback | Bad deploy or release: `git revert`, `kubectl rollout undo --to-revision`, Docker Compose previous image, Swarm rollback, feature flag kill switch, ConfigMap/Secret/static-asset rollback, database migration compatibility, rollback vs roll-forward, verification. |

## Symptoms and keywords

### On fire / stop-loss / 止损

- emergency, stop the bleeding, stop-loss, damage control, kill switch, abort, freeze, rollback now
- runaway process, 100% CPU, high load, memory hog, OOM killer, `Killed process ... out of memory`
- disk full, `No space left on device`, inode exhaustion, `lsof +L1`, deleted-but-open file, log rotation
- `kill -STOP`, `kill -CONT`, `kill -TERM`, `kill -KILL`, `systemd-run --scope -p MemoryMax=`
- accidental deletion, `rm -rf` mistake, dropped table, `DROP DATABASE`, corrupted data, snapshot first
- bad deploy rolling out, `kubectl rollout pause`, `docker compose stop`, cloud bill spike, leaked key
- 止损, 救火, 紧急处理, 删库, 磁盘满了, 内存爆了, CPU 打满, 发布出问题, 先止血

### Nothing works / unknown cause / 报错大全

- nothing works, everything fails, suddenly broken, worked yesterday, broke after reboot/update
- exact error message, error lookup, error finder, cross-domain error, which manual, where do I start
- `No space left on device`, `Permission denied`, `Read-only file system`, `Input/output error`
- `Connection refused`, `Temporary failure in name resolution`, `Could not resolve host`, `Network is unreachable`
- `command not found`, `bad interpreter`, `No such file or directory`, `Too many open files`, `Argument list too long`
- clock skew, `timedatectl`, DNS failure, proxy, expired certificate, disk inode, `df -i`, `df -hT`
- 什么都跑不了, 突然全部报错, 报错大全, 查错, 排查, 电脑坏了, 网络断了, 命令找不到, 权限不够

### Debugging method / 调试

- debugging, scientific method, hypothesis, experiment, evidence, root cause, reproduce, minimal repro, MRE
- `git bisect`, `git bisect run`, bisect exit code 125, regression, recent change, `git log -S`
- flaky test, intermittent, heisenbug, race condition, `-race`, cannot reproduce, works on my machine
- read the error, stack trace, `strace`, `bash -x`, debug log, hypothesis log, rubber duck
- 调试, 复现, 复现不了, 偶发, 二分定位, 找根因, 本地好的线上不行, 时好时坏

### Incident / escalation / asking for help / 线上故障

- outage, down, degraded, production incident, SEV1, SEV2, severity, incident commander, IC, on-call, paging
- status update, incident channel, timeline, mitigation, mitigate before diagnose, evidence capture, postmortem
- escalate, escalation ladder, when to escalate, 15 minutes no progress, need authority, data loss, security
- ask for help, bug report, bug report template, support ticket, vendor ticket, minimal reproducible example
- `kubectl logs --previous`, `kubectl describe pod`, `kubectl get events`, `journalctl -u`, incident timeline
- sanitize logs, redact secrets, paste safely, what to include, what I tried, expected vs actual
- 线上故障, 报警, 事故, 升级, 上报, 求助, 工单, 故障复盘, postmortem, 状态更新

### Data loss / backup / restore / 数据丢失

- backup, restore, restore drill, disaster recovery, DR, RPO, RTO, 3-2-1, offsite, immutable backup, offline backup
- accidental delete, undelete, `rm -rf`, recover deleted files, trash, `lsof +L1`, snapshot, btrfs, zfs, LVM
- `pg_dump`, `pg_restore`, `pg_dumpall`, `pg_basebackup`, PITR, WAL, `mysqldump --single-transaction`
- SQLite `.backup`, `VACUUM INTO`, `database disk image is malformed`, `PRAGMA integrity_check`
- `rsync -aHAX --numeric-ids`, `--dry-run`, `tar -tzf`, `restic backup`, `restic snapshots`, `restic check`, `restic restore --verify`
- `git reflog`, `git fsck --lost-found`, deleted branch, `git reset --hard` recovery, `ddrescue`, `smartctl -H`, `fsck` warning
- 备份, 恢复, 误删, 数据丢失, 删库, 快照, 容灾, 恢复演练, 磁盘坏了, 恢复数据

### Performance / 性能

- slow, sluggish, latency, p50, p95, p99, throughput, timeout, response time, performance regression
- high CPU, 100% CPU, load average, `uptime`, `vmstat`, `mpstat`, `pidstat`, `iostat`, `%iowait`, disk I/O
- memory leak, RSS growth, OOM, swap thrashing, GC pauses, `free -h`, `/proc/pressure`
- profiling, `perf top`, `perf record`, `perf report`, flamegraph, pprof, `py-spy`, `node --cpu-prof`, JFR, `jcmd`, `jstack`, `jstat`
- slow query, `EXPLAIN (ANALYZE, BUFFERS)`, `pg_stat_statements`, `pg_stat_activity`, N+1, missing index, `CREATE INDEX CONCURRENTLY`
- connection pool exhaustion, lock contention, deadlock, cache stampede, retry storm, throttling, `OOMKilled`, `docker stats`, `kubectl top`
- `curl -w`, TTFB, DNS lookup time, `mtr`, `ss -ti`, retransmits, benchmark, `hyperfine`, load test, k6, wrk, hey
- 卡顿, 变慢, 性能优化, 接口超时, 内存泄漏, CPU 100%, 慢查询, 响应慢, 压测, 火焰图

### Security / 安全事件

- secret leak, leaked key, API key committed, token in logs, password in repo, `.env` committed, screenshot leak
- revoke, rotate credentials, invalidate sessions, old credential fails, audit log, unauthorized access
- compromised host, hacked server, malware, crypto miner, ransomware, persistence, backdoor, cron, `authorized_keys`
- public bucket, exposed database, open security group, unpatched service, default credentials, MFA
- git history cleanup, `git filter-repo --replace-text`, `git filter-repo --invert-paths`, force push, push protection, secret scanning, `gitleaks git`, `trufflehog git`
- incident response, forensics, preserve evidence, isolate host, `ss -tunap`, `lastb`, `journalctl -u ssh`, `dpkg -V`
- disclosure, notification, GDPR, legal hold, security incident
- 密钥泄漏, 被入侵, 安全事件, 账号被盗, 密钥轮换, 撤销密钥, 勒索软件, 挖矿木马, 数据泄露, 入侵排查

### Release rollback / 回滚

- bad deploy, bad release, rollback, revert, `git revert`, `git revert -m 1`, roll-forward, hotfix, feature flag off
- `kubectl rollout undo`, `kubectl rollout history`, `kubectl rollout undo --to-revision`, `kubectl rollout pause`, `kubectl rollout status`
- Docker Compose rollback, previous image tag, image digest, `docker compose up -d --force-recreate`, `docker service rollback`
- database migration rollback, destructive migration, expand and contract, schema compatibility, `schema_migrations`, `alembic_version`
- ConfigMap, Secret, static assets, CDN cache, service worker, canary, blue-green, traffic shift
- rollback verification, old version running, image digest, crash loop after rollback
- 回滚, 发布失败, 版本回退, 灰度, 上线出问题, 降级, 紧急发布, 迁移回滚

### Cross-domain manuals

- [git manual index](../git/INDEX.md) — commits, branches, merges, push/pull, authentication, bisect, reflog, history cleanup
- [docker manual index](../docker/INDEX.md) — daemon, containers, Compose, images, networks, volumes, builds
- [ssh manual index](../ssh/INDEX.md) — keys, `authorized_keys`, host keys, config, tunnels, connection failures
- [jdk manual index](../jdk/INDEX.md) — JVM, classpath, `JAVA_HOME`, OOM, GC, TLS, build errors
- [linux manual index](../linux/INDEX.md) — processes, disk, permissions, systemd, journald, kernel, networking basics
- [dev manual index](../dev/INDEX.md) — languages, package managers, build tools, test runners, environments
- [network manual index](../network/INDEX.md) — DNS, TCP/UDP, TLS, proxies, firewalls, latency, HTTP errors
- [data manual index](../data/INDEX.md) — SQL, PostgreSQL, MySQL, SQLite, migrations, transactions, replication
- [engineering manual index](../engineering/INDEX.md) — code quality, testing, CI/CD, code review, architecture, reliability
- [How to use the manual](../00-how-to-use.md)
