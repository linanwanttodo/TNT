---
title: systemd Services and Timers, and Cron Jobs
domain: ops
tags: [systemd, systemctl, unit, timer, journalctl, cron, crontab, anacron, flock, restart, failed, scheduled-jobs]
symptoms:
  - "Job for myapp.service failed because the control process exited with error code"
  - "Main process exited, code=exited, status=203/EXEC"
  - "status=203/EXEC or status=217/USER or status=226/NAMESPACE"
  - "systemd service keeps restarting / restart loop"
  - "systemctl start hangs or service immediately inactive (dead)"
  - "systemd timer not running / timer never fires"
  - "cron job not running / crontab does nothing"
  - "date +%Y in crontab breaks the command (percent sign)"
  - "cron works manually but not from crontab (PATH, environment)"
  - "服务启动失败 / systemd 服务重启 / 定时任务不执行 / cron 不生效 / 计划任务"
risk: medium
---

# systemd Services and Timers, and Cron Jobs

## When to use

Use this page to run, debug, and schedule background work on Linux: a service unit that fails or restart-loops, a systemd timer that never fires, or a cron job that works by hand but not on schedule. It includes a hardened unit template, a timer template, cron pitfalls (environment, `%`, timezones, overlapping runs), and how to choose between systemd timers and cron. Commands target systemd 250+ (Ubuntu 22.04+, Debian 12+, RHEL 9+) and the standard `cron`/`cronie` daemons.

## 30-second triage

1. See everything that is broken and read the last lines of its log:
   ```sh
   systemctl --failed --no-pager
   systemctl status myapp.service --no-pager -l
   journalctl -u myapp.service -n 80 --no-pager
   ```
   Expected: active services say `Active: active (running)`; a failure shows the exit code (`status=1/FAILURE`, `203/EXEC`, etc.) and the last stderr lines. `203/EXEC` points at the command path or permissions, not your application logic.
2. Check scheduled work:
   ```sh
   systemctl list-timers --all --no-pager
   systemctl status cron --no-pager 2>/dev/null || systemctl status crond --no-pager
   journalctl -u cron --since today --no-pager 2>/dev/null | grep -i CRON | tail -20
   ```
   Expected: timers show `NEXT` and `LAST` timestamps; cron logs show `CMD (...)` lines for each run. No `CMD` line means cron never tried to run the job.
3. Test the exact command as the service user with a clean environment:
   ```sh
   sudo -u myapp env -i PATH=/usr/local/bin:/usr/bin:/bin HOME=/var/lib/myapp /bin/sh -c '/opt/myapp/bin/server --check'
   ```
   Expected: same result as in the unit. If it passes here but fails in the unit, compare `User=`, `WorkingDirectory=`, `EnvironmentFile=`, and `ExecStart=` in `systemctl cat myapp.service`.
4. Decision: unit syntax/path problem → fix the unit; application crash → inspect app logs and exit code; timer/cron never ran → check enablement, schedule expression, and logs; overlapping or slow job → add locking.

## Stop the bleeding

- **Restart loop burning CPU or spamming logs:** stop the unit and clear its failed counter before fixing it:
  ```sh
  sudo systemctl stop myapp.service
  sudo systemctl reset-failed myapp.service
  sudo systemctl status myapp.service --no-pager | head -15
  ```
  If something keeps starting it (socket, path, timer, dependency), mask it: `sudo systemctl mask myapp.service` (undo with `unmask`).
- **Runaway cron job:** find it (`ps -eo pid,ppid,etime,cmd | grep myjob`), stop it with `sudo kill -TERM <PID>`, then comment out the line (`crontab -l > ~/crontab.bak.$(date +%F) && crontab -e`) or disable the timer (`sudo systemctl disable --now myjob.timer`).
- **Preserve evidence before restarting:** `journalctl -u myapp.service --since "1 hour ago" --no-pager > /tmp/myapp-incident.log`. For a crashing process, capture `dmesg -T | tail -50` (OOM kills appear here) first.
- **DANGER:** do not `systemctl stop` or `disable` `ssh`, `sshd`, `systemd-networkd`, `NetworkManager`, or the firewall unit over a remote session. Do not delete or overwrite unit files while the service is active without `daemon-reload`; do not `rm -rf` a unit's state directory to "reset" it without checking what data it holds.
- **DANGER:** `kill -9` on a database or a process holding locks can cause recovery or corruption; stop the service with `systemctl stop` and let it shut down cleanly.

## Root cause and investigation

### Reading systemd exit codes

| Exit status | Meaning | First check |
| --- | --- | --- |
| `203/EXEC` | `ExecStart` binary missing, not executable, bad shebang, or CRLF line endings | `ls -l` the path, `file` it, `head -1` the script, `systemctl cat` |
| `200/CHDIR` | `WorkingDirectory=` does not exist | create it or fix the path |
| `217/USER` | `User=` or `Group=` does not exist | `getent passwd myapp` |
| `226/NAMESPACE` | A sandboxing option is incompatible with this binary/path | remove `ProtectSystem`/`PrivateTmp` etc. one by one |
| `137` / `143` | SIGKILL (often OOM killer or timeout) or SIGTERM (normal stop) | `journalctl -k --since "1 hour ago" | grep -iE 'oom|killed process'`; `TimeoutStopSec=` |
| `1/FAILURE` | Generic application exit 1 | application stderr in `journalctl -u` |

### Unit file and dependency checks

```sh
systemctl cat myapp.service                 # shows vendor unit plus every drop-in, in order
systemctl show myapp.service -p FragmentPath -p DropInPaths -p ExecStart -p User -p Environment -p Restart -p WorkingDirectory
systemd-analyze verify /etc/systemd/system/myapp.service
systemctl list-dependencies myapp.service --no-pager
```
- `systemctl cat` is the truth: a drop-in in `/etc/systemd/system/myapp.service.d/override.conf` can override the vendor file in `/usr/lib/systemd/system/`. An empty `ExecStart=` in a drop-in clears the vendor command, which is required before adding a new one.
- `Type=simple` starts and immediately reports active even if the app exits a second later; `Type=exec` waits for exec; `Type=notify` requires app support; `Type=oneshot` is for jobs that finish and exit. A daemon that forks belongs with `Type=forking` or better, stays in the foreground.
- Ordering is not readiness: `After=network-online.target` orders startup but does not prove the network works; add `Wants=network-online.target` (or `Requires=`) so the target is pulled in.
- `Restart=on-failure` plus `RestartSec=5` in `[Service]`, and `StartLimitBurst=5` / `StartLimitIntervalSec=60` in `[Unit]` stop a crash loop from spinning forever. After the burst, the unit enters `failed` until `reset-failed`.

### Environment and command execution

- systemd does not run a shell. Pipes, `&&`, globs, `$HOME` expansion, and redirection in `ExecStart=` fail or behave unexpectedly; put logic in a script or use `ExecStart=/bin/bash -c '...'`.
- `EnvironmentFile=/etc/myapp/env` expects `KEY=value` lines, no `export`, and should be `0600` because it usually holds secrets. Prefix with `-` (`EnvironmentFile=-/etc/myapp/env`) to ignore a missing file.
- A unit inherits only what the unit sets: set `WorkingDirectory=` explicitly and use absolute paths. Check applied values with `systemctl show myapp.service -p Environment` (secrets appear there — do not paste in shared terminals).

### Timers that never fire

```sh
systemctl list-timers --all --no-pager
systemctl cat backup.timer
systemd-analyze calendar '*-*-* 03:30:00'
systemctl status backup.timer --no-pager
journalctl -u backup.timer -u backup.service --since "7 days ago" --no-pager
```
Common causes: the timer is not enabled (`systemctl enable --now backup.timer`), it lacks `[Install] WantedBy=timers.target`, `OnCalendar=` syntax is wrong (verify with `systemd-analyze calendar`), the matching service name is wrong (`Unit=` defaults to the timer's name with `.service`), or `Persistent=true` is missing so runs missed during downtime are skipped. Timers with `OnBootSec=` fire relative to boot, not wall clock. Check `NextElapseUSecRealtime` in `systemctl show backup.timer` if the next run looks odd.

### Cron jobs that never run or fail silently

- **Not scheduled at all:** confirm the daemon is running (`systemctl status cron` on Debian/Ubuntu, `crond` on RHEL), the crontab belongs to the right user (`crontab -l` as that user, or `sudo crontab -l -u myapp`), and the log shows `CRON[...]: (user) CMD (...)`. On Debian/Ubuntu read `journalctl -u cron` or `grep CRON /var/log/syslog`; on RHEL read `/var/log/cron` or `journalctl -u crond`.
- **Runs and fails immediately:** cron uses `PATH=/usr/bin:/bin` (plus the distro default) and no shell profile, so `node`, `python3` from pyenv, or a virtualenv is not found. Set `PATH=` and `SHELL=/bin/bash` at the top of the crontab, or use absolute paths. Test with `sudo -u myapp env -i PATH=/usr/bin:/bin HOME=/home/myapp /bin/sh -c '...'`.
- **Percent signs:** an unescaped `%` in a crontab command is converted to a newline and everything after the first `%` becomes stdin. Write `date +\%F`, `date +\%H:\%M`, or move the logic into a script.
- **`/etc/cron.d` files ignored:** the filename must contain only letters, digits, underscores, and hyphens (no `.sh`, no dots), the file must be owned by root and not writable by others, and each line needs the user field: `30 3 * * * root /usr/local/sbin/backup.sh`. Every crontab must end with a newline or the last line is ignored.
- **Timezone:** Debian/Ubuntu `cron` runs all jobs in the system timezone and does not support per-user timezones (a `TZ=` line does not change scheduling). `cronie` on RHEL/Fedora supports `CRON_TZ=Asia/Shanghai` at the top of the crontab. When in doubt, schedule in the system timezone and verify `timedatectl`; or use a systemd timer with an explicit timezone suffix.
- **Silent failures:** cron only mails output when a local MTA exists. Redirect output to a log or the journal: `>> /var/log/myjob.log 2>&1` or pipe through `systemd-cat -t myjob`. Exit codes are not alerted by default.

## Solutions

### Safe default

**Write a hardened service unit** (`/etc/systemd/system/myapp.service`):
```ini
[Unit]
Description=MyApp API server
After=network-online.target
Wants=network-online.target
StartLimitIntervalSec=60
StartLimitBurst=5

[Service]
Type=exec
User=myapp
Group=myapp
WorkingDirectory=/opt/myapp
EnvironmentFile=-/etc/myapp/env
ExecStart=/opt/myapp/bin/server
Restart=on-failure
RestartSec=5
NoNewPrivileges=yes
PrivateTmp=yes
ProtectSystem=strict
ProtectHome=yes
StateDirectory=myapp
ReadWritePaths=/var/lib/myapp

[Install]
WantedBy=multi-user.target
```
```sh
sudo systemd-analyze verify /etc/systemd/system/myapp.service
sudo systemctl daemon-reload
sudo systemctl enable --now myapp.service
systemctl status myapp.service --no-pager
journalctl -u myapp.service -f
```
`StateDirectory=myapp` creates `/var/lib/myapp` owned by `User=`; use `RuntimeDirectory=`, `LogsDirectory=`, or `CacheDirectory=` the same way. Change settings without editing vendor files via `sudo systemctl edit myapp.service` (creates `/etc/systemd/system/myapp.service.d/override.conf`), then `sudo systemctl daemon-reload && sudo systemctl restart myapp.service`.

**Schedule work with a timer pair** (`/etc/systemd/system/backup.service` and `backup.timer`):
```ini
# backup.service
[Unit]
Description=Nightly backup

[Service]
Type=oneshot
User=root
ExecStart=/usr/local/sbin/backup.sh
Nice=10

# backup.timer
[Unit]
Description=Run nightly backup at 03:30

[Timer]
OnCalendar=*-*-* 03:30:00
Persistent=true
RandomizedDelaySec=10m

[Install]
WantedBy=timers.target
```
```sh
systemd-analyze calendar '*-*-* 03:30:00'
sudo systemctl daemon-reload
sudo systemctl enable --now backup.timer
systemctl list-timers backup.timer --no-pager
sudo systemctl start backup.service          # run now to test
journalctl -u backup.service -n 50 --no-pager
```
Use an explicit timezone in `OnCalendar=` when the job's schedule must not follow the host timezone, for example `OnCalendar=*-*-* 03:30:00 Asia/Shanghai`. For failure alerts, add `OnFailure=unit-failed@%n.service` (a template that sends a notification) or have the script ping a dead-man's-switch monitor; see [Monitoring and Alerting](./monitoring-alerting.md).

**Use cron safely** for simple, short jobs:
```sh
crontab -l > ~/crontab.bak.$(date +%F)
crontab -e
```
```cron
SHELL=/bin/bash
PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
MAILTO=""

*/5 * * * * flock -n /run/lock/myjob.lock /opt/scripts/job.sh >> /var/log/myjob.log 2>&1
15 2 * * * /opt/scripts/cleanup.sh 2>&1 | systemd-cat -t cleanup
```
`flock -n` exits immediately if the previous run still holds the lock, preventing overlap. For system-wide jobs use `/etc/cron.d/myjob` (root:root, mode 0644, no dots in the name, user field included) rather than editing `/etc/crontab`. Prefer `cron.d` + files in version control over `crontab -e` on servers you rebuild.

### Alternatives and trade-offs

- **systemd timer vs cron:** timers log to journald, support dependencies, cgroups resource limits, `Persistent=true`, randomized delays, timezone suffixes, and `OnFailure=` alerting without an MTA. Cron is simpler, portable, and familiar for tiny jobs; choose cron when the host already relies on it or the job is one line. `anacron` (or `/etc/cron.daily` via anacron) runs missed daily jobs on machines that are not always on; timers with `Persistent=true` replace it on systemd hosts.
- **Cron in containers:** most minimal container images have no cron daemon; use a systemd timer on the host, a Kubernetes CronJob, or a scheduler in the app instead.
- **`systemd-run` for transient tests:** `systemd-run --on-calendar='*-*-* 04:00:00' --unit=oneoff-job /path/script.sh` creates a temporary timer without unit files; it disappears on reboot.
- **Application-level scheduler (Celery beat, Sidekiq cron, Quartz):** good when jobs need app context, retries, and visibility; adds a moving part and needs its own monitoring and single-instance guarantees.

## Verify the fix

```sh
systemctl is-active myapp.service && systemctl is-enabled myapp.service
systemctl --failed --no-pager
journalctl -u myapp.service -n 30 --no-pager
systemctl list-timers --all --no-pager | grep -E 'backup|NEXT'
sudo systemctl start backup.service && journalctl -u backup.service -n 20 --no-pager
```
Passing state: the service is `active` and `enabled`, `systemctl --failed` is empty, logs show no new errors over a few minutes, a manual `systemctl start backup.service` exits 0, and `systemctl list-timers` shows the expected `NEXT` time. For cron, wait for one real interval and confirm the log or journald line appears; do not assume it works because the command succeeds in your shell. Run `sudo systemd-analyze security myapp.service` for a sandboxing score if you enabled hardening options.

## Rollback and aftercare

- Unit rollback: revert your drop-in (`sudo systemctl revert myapp.service` removes all overrides) or delete the unit file, then `sudo systemctl daemon-reload`.
- Timer/cron rollback: `sudo systemctl disable --now backup.timer` stops future runs (remove unit files and `daemon-reload`); restore crontabs with `crontab ~/crontab.bak.<date>` as the owning user.
- Aftercare: rotate any log file your cron job appends to; alert on job failure (dead-man's switch, `OnFailure=`, or log check); document each timer/cron with owner and schedule; retest after timezone or host changes.

## Common mistakes

- Editing a unit file and running `systemctl restart` without `systemctl daemon-reload`; the old definition stays loaded.
- Using shell syntax (`|`, `>`, `&&`, `$VAR`) in `ExecStart=` without `/bin/bash -c`, a relative `ExecStart=` path, or relying on the service user's `.bashrc` for `PATH`.
- Leaving `Type=simple` on a command that exits immediately and expecting systemd to report the failure; use `Type=exec` or `Type=oneshot` as appropriate.
- Forgetting `Persistent=true` on a timer, then missing runs whenever the host is down at the scheduled time.
- Using `Restart=always` on a service that fails due to a bad config; it loops forever and hides the real error in log noise.
- Unescaped `%` in crontab (`date +%F`), missing trailing newline, dots in `/etc/cron.d` filenames, or omitting the user field there.
- Assuming cron uses the interactive shell environment or per-user timezones in Debian/Ubuntu cron.
- Letting long-running cron jobs overlap instead of using `flock -n`, or sending output to `/dev/null` so failures are invisible.
- Putting secrets directly in `ExecStart=` or a world-readable `EnvironmentFile=`; they show up in `systemctl cat` and `ps`.

## Official documentation

- [systemd.service](https://www.freedesktop.org/software/systemd/man/latest/systemd.service.html) — `ExecStart=` syntax, `Type=`, `Restart=`, `EnvironmentFile=`, and sandboxing directives.
- [systemd.timer](https://www.freedesktop.org/software/systemd/man/latest/systemd.timer.html) — `OnCalendar=`, `Persistent=`, `RandomizedDelaySec=`, and timer unit naming.
- [crontab(5)](https://man7.org/linux/man-pages/man5/crontab.5.html) — field syntax, `%` escaping, environment variables, `/etc/cron.d` format, and timezone behavior.

## Related pages

- [Logs: journald, rsyslog, and logrotate](./logs-journald-logrotate.md)
- [Backup Operations and Restore Drills](./backups-restore-drills.md)
- [Monitoring and Alerting](./monitoring-alerting.md)
- [Package Updates and Safe Maintenance Windows](./package-updates-safe-maintenance.md)
- [Processes, Signals, and Ports](../linux/processes-signals-ports.md)
- [Containers: Logs, Exec, Stats, and Exit Codes](../docker/containers-logs-exec-stats-exits.md)
