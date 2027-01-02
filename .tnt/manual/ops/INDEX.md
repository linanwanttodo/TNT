# Ops Manual Index

This domain covers running Linux servers in production: provisioning and hardening (users, SSH, firewall), systemd services and timers, cron, logs (journald/rsyslog/logrotate), backup operations and restore drills, monitoring and alerting (Prometheus, Grafana, Alertmanager, Uptime Kuma, simple checks), package updates and safe maintenance windows, CPU/memory/I/O/network diagnostics, capacity planning and cost optimization, and incident runbooks, common outage patterns, and postmortems. For disk-space/inode emergencies see the Linux domain, and for data-loss recovery procedures see the Playbooks domain.

## Pages

| Page | Title | Use when / symptoms |
| --- | --- | --- |
| [server-provisioning-hardening](./server-provisioning-hardening.md) | Server Provisioning, Users, SSH, and Firewall Hardening | New server setup checklist, non-root admin user and sudo, key-only SSH, `PermitRootLogin no` / `PasswordAuthentication no` ignored by a drop-in, ufw/firewalld rules, fail2ban, locked out of SSH or sudo, cloud security groups |
| [systemd-services-timers-cron](./systemd-services-timers-cron.md) | systemd Services and Timers, and Cron Jobs | `systemctl start` failures, `203/EXEC`, `217/USER`, restart loops, unit hardening, timers not firing, cron job not running, `%` in crontab, cron `PATH` and timezone problems, `flock` overlap locking |
| [logs-journald-logrotate](./logs-journald-logrotate.md) | Logs: journald, rsyslog, and logrotate | `journalctl` missing logs, volatile journal lost after reboot, logs filling `/var/log` or `/var/log/journal`, logrotate `insecure permissions` / `unknown user` / `duplicate log entry`, rotation not running, retention and central log shipping |
| [backups-restore-drills](./backups-restore-drills.md) | Backup Operations and Restore Drills | Backup job failed or silent, restic setup/prune/lock, `pg_dump` / SQLite `.backup` consistency, 3-2-1 offsite copies, repository password escrow, restore drill and RPO/RTO, dead-man's-switch alerting for backups |
| [monitoring-alerting](./monitoring-alerting.md) | Monitoring and Alerting: Prometheus, Grafana, Uptime Kuma, and Simple Checks | Set up server/service monitoring, Prometheus targets down, alerts not firing or not delivered, alert fatigue and silences, TLS/domain expiry alerts, Grafana no data, Uptime Kuma monitors and notifications, external uptime checks |
| [package-updates-safe-maintenance](./package-updates-safe-maintenance.md) | Package Updates and Safe Maintenance Windows | Safe patching for apt/dnf, unattended-upgrades and dnf-automatic, `reboot-required` / needrestart / needs-restarting, interrupted dpkg or dnf, holds and pins, maintenance window checklist, canary/batch rollout, snapshot and downgrade rollback |
| [diagnostics-capacity-cost](./diagnostics-capacity-cost.md) | Resource Diagnostics, Capacity Planning, and Cost Optimization | Slow server, high load average, CPU 100%, iowait, OOM killer and memory leaks, network drops/conntrack full, `iostat`/`vmstat`/PSI checks, headroom and growth planning, rightsizing, idle resource cleanup, cloud bill reduction |
| [incident-runbooks-postmortems](./incident-runbooks-postmortems.md) | Incident Runbooks, Common Outage Patterns, and Postmortems | Production outage, 502/503, expired TLS cert, DNS failure, bad deploy rollback, disk full, DB connection exhaustion, upstream outage, severity and incident lead, runbook and blameless postmortem templates, status updates |

## Symptoms and keywords

### Provisioning, users, SSH, firewall

- new server setup, server hardening checklist, baseline security, cloud-init, Ubuntu 22.04/24.04/26.04, Debian 12/13, RHEL/Rocky/Alma 9/10, lynis audit
- add admin user, `adduser`, `usermod -aG sudo`, `usermod -aG wheel`, `/etc/sudoers.d`, `visudo`, `sudo: user is not in the sudoers file`, `sudo -l -U`
- `Permission denied (publickey)`, `ssh-copy-id`, `authorized_keys` permissions, `AllowUsers`, `PermitRootLogin`, `PasswordAuthentication no` ignored, `sshd -T`, `sshd -t`, `/etc/ssh/sshd_config.d/50-cloud-init.conf`, `systemctl reload ssh`
- `ufw allow OpenSSH`, `ufw default deny incoming`, `ufw status verbose`, `ufw enable` lockout, `firewall-cmd --permanent --add-service=https`, `firewall-cmd --reload`, nftables, cloud security group, Docker bypasses ufw
- `fail2ban-client status sshd`, `jail.local`, brute force, account compromise, `timedatectl`, chrony
- 新服务器初始化, 安全加固, 防火墙放行, SSH 登录不上, 公钥登录, sudo 权限, 用户组

### systemd, timers, cron

- `systemctl status`, `systemctl --failed`, `systemctl cat`, `systemctl edit`, `systemctl daemon-reload`, `systemctl reset-failed`, `systemctl revert`, `systemctl mask`
- `status=203/EXEC`, `status=217/USER`, `status=226/NAMESPACE`, `status=137`, OOM kill, `Main process exited, code=exited, status=1/FAILURE`, restart loop, `StartLimitBurst`, `Restart=on-failure`
- unit file, `ExecStart`, `EnvironmentFile`, `WorkingDirectory`, `Type=oneshot`, `Type=exec`, `ProtectSystem`, `NoNewPrivileges`, `StateDirectory`, `systemd-analyze verify`, `systemd-analyze security`
- systemd timer, `OnCalendar`, `Persistent=true`, `RandomizedDelaySec`, `systemd-analyze calendar`, `systemctl list-timers`, timer not firing
- cron, crontab, `crontab -e`, `/etc/cron.d`, anacron, `CRON_TZ`, timezone, `%` in crontab, `date +%F`, cron PATH, `SHELL=/bin/bash`, `flock -n`, `systemd-cat`, `journalctl -u cron`, `/var/log/cron`, cron job not running
- 服务启动失败, 服务重启循环, 定时任务, 计划任务, cron 不生效, systemd 定时器

### Logs and rotation

- `journalctl`, `journalctl -u`, `journalctl -f`, `journalctl -p err`, `journalctl -b -1`, `--since`, `--vacuum-size`, `--vacuum-time`, `journalctl --disk-usage`, `--list-boots`
- persistent journal, `/var/log/journal`, `Storage=persistent`, `SystemMaxUse`, `MaxRetentionSec`, `Suppressed N messages`, journald rate limit, volatile journal lost after reboot
- rsyslog, `/var/log/syslog`, `/var/log/auth.log`, `/var/log/messages`, `/var/log/secure`, forwarding logs, Loki, Vector
- logrotate, `/etc/logrotate.d`, `logrotate -d`, `logrotate -f`, `copytruncate`, `create`, `postrotate`, `su` directive, `parent directory has insecure permissions`, `unknown user`, `duplicate log entry`, `log does not need rotating`, logrotate.timer, `/var/lib/logrotate/status`
- logs filling disk, truncate log file, deleted-but-open file, `lsof +L1`
- 日志占满磁盘, 日志轮转, 日志不切割, 日志保留, journalctl 看不到日志

### Backups and restore drills

- backup job, backup failed, silent backup failure, systemd backup timer, dead-man's switch, healthchecks ping, `OnFailure=`
- restic, `restic init`, `restic backup`, `restic snapshots`, `restic forget --keep-daily --keep-weekly --keep-monthly --prune`, `restic check --read-data-subset`, `restic restore latest --target`, `restic unlock`, `repository is already locked`
- RPO, RTO, 3-2-1 rule, offsite backup, S3 bucket versioning, object lock, rclone sync, borg, backup encryption, `RESTIC_PASSWORD_FILE`, password escrow
- PostgreSQL backup, `pg_dump -Fc`, `pg_restore --list`, `pg_restore -d`, `mysqldump --single-transaction`, SQLite `.backup`, `PRAGMA integrity_check`, WAL archiving, PITR
- restore drill, restore test, snapshot vs backup, backup target full
- 备份失败, 恢复演练, 数据备份, 定时备份, 备份验证, 异地备份, 数据库备份

### Monitoring and alerting

- Prometheus, `prometheus.yml`, `scrape_configs`, `rule_files`, `promtool check config`, `promtool check rules`, `promtool test rules`, `/-/reload`, PromQL, `up == 0`, `probe_success`
- node_exporter, port 9100, blackbox_exporter, port 9115, `/probe?target=`, TLS certificate expiry, `probe_ssl_earliest_cert_expiry`, domain expiry
- Alertmanager, `alertmanager.yml`, `route`, `group_by`, `group_wait`, `group_interval`, `repeat_interval`, `inhibit_rules`, `amtool check-config`, `amtool alert add`, `amtool alert query`, `amtool silence add`, silences, alert not firing, alerts not delivered
- Grafana, datasource, dashboard no data, default admin password, port 3000, Prometheus port 9090, Alertmanager port 9093
- Uptime Kuma, `louislam/uptime-kuma:2`, port 3001, `/app/data`, HTTP monitor, keyword monitor, push monitor, status page, notification test
- alert fatigue, paging on symptoms, golden signals, USE method, RED method, health endpoint, `curl -fsS /healthz`, synthetic checks, monitor the monitor
- 监控搭建, 告警不触发, 告警太多, 证书过期告警, 服务宕机通知, 状态页

### Package updates and maintenance

- apt, `apt update`, `apt upgrade`, `apt full-upgrade`, `apt list --upgradable`, `dpkg --configure -a`, `apt-get -f install`, dpkg lock, `/var/lib/dpkg/lock-frontend`, `apt-mark showhold`, `/etc/apt/sources.list.d/`, deb822
- dnf, `dnf upgrade --security`, `dnf check-update`, `dnf history`, `dnf downgrade`, `dnf needs-restarting -r`, `dnf needs-restarting -s`, versionlock, `do-release-upgrade`
- unattended-upgrades, `20auto-upgrades`, `50unattended-upgrades`, `Allowed-Origins`, `/var/log/unattended-upgrades/unattended-upgrades.log`, `unattended-upgrade --dry-run`, `apt-daily-upgrade.timer`
- dnf-automatic, `/etc/dnf/automatic.conf`, `dnf-automatic.timer`, `apply_updates`, `upgrade_type`, `dnf-automatic-notifyonly.timer`
- needrestart, `needrestart -r l`, `-r a`, `-r i`, `/var/run/reboot-required`, `*** System restart required ***`, kernel update, livepatch, `/boot` full, `apt autoremove --purge`
- maintenance window, change window, pre-checks, drain traffic, canary, batch rollout, snapshot rollback, package downgrade, config backup
- 服务器更新, 打补丁, 内核更新, 重启维护, 自动更新, 回滚, 维护窗口

### Resource diagnostics, capacity, cost

- slow server, load average, `uptime`, `nproc`, `top`, `htop`, `ps --sort=-%cpu`, `pidstat`, `mpstat`, `perf top`, steal time, CPU throttling, cgroup `cpu.stat`
- memory, `free -h`, available vs free, `vmstat`, swap, `si`/`so`, `/proc/meminfo`, `MemAvailable`, `Slab`, `smem`, `ps_mem`, memory leak, RSS, OOM killer, `journalctl -k`, `oom_score`, `MemoryMax`, `MemoryHigh`, `systemd set-property`, `fallocate /swapfile`, `mkswap`, `swapon`
- PSI, `/proc/pressure/cpu`, `/proc/pressure/memory`, `/proc/pressure/io`, `avg10`, stall
- disk I/O, `iostat -xz`, `%util`, `await`, `iotop`, `pidstat -d`, `dmesg` I/O error
- network, `ss -s`, `ss -tan`, `ss -tlnp`, `TIME_WAIT`, `CLOSE_WAIT`, `ip -s link`, `ethtool -S`, `nstat`, conntrack, `nf_conntrack_count`, `nf_conntrack_max`, `mtr`, `ping -M do -s 1472`, MTU, `iperf3`, DNS slowness
- sysstat, `sar -u -r -d -n DEV`, performance history, baseline
- capacity planning, headroom, p95/p99, peak utilization, `predict_linear`, time to exhaustion, load test, k6, wrk
- cost optimization, cloud bill, rightsizing, idle resources, unattached volumes, old snapshots, object storage lifecycle, egress, NAT gateway, reserved instances, savings plans, spot instances, committed use, budget alerts, tagging, auto-stop dev environments
- 服务器卡顿, 内存不足, 内存泄漏, CPU 飙高, 负载高, iowait, 网络丢包, 连接数满, 容量规划, 成本优化, 云账单

### Incidents and postmortems

- production outage, site down, incident, SEV1, SEV2, SEV3, incident lead, incident commander, on-call, escalation, status page, status update, maintenance page
- 502 Bad Gateway, 503 Service Unavailable, 504, 500, `NET::ERR_CERT_DATE_INVALID`, `SSL certificate problem: certificate has expired`, `NXDOMAIN`, `SERVFAIL`, wrong IP after migration, `too many clients`, `remaining connection slots are reserved`, OOM, disk full, clock skew
- rollback, `kubectl rollout undo`, redeploy previous image, `git revert`, feature flag, failover, drain node, circuit breaker
- runbook, runbook template, game day, tabletop exercise, blameless postmortem, postmortem template, timeline, root cause, contributing factors, action items, MTTD, MTTR, SLO, error budget
- 线上故障, 网站挂了, 事故复盘, 故障预案, 证书过期, 发布回滚, 故障处理, 复盘模板
