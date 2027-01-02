---
title: "Logs: journald, rsyslog, and logrotate"
domain: ops
tags: [journald, journalctl, logrotate, rsyslog, syslog, logs, retention, vacuum, copytruncate, disk-full]
symptoms:
  - "journalctl shows no logs / No journal files were found"
  - "logs disappeared after reboot (volatile journal)"
  - "disk full because of /var/log or /var/log/journal"
  - "logrotate: error: skipping because parent directory has insecure permissions"
  - "logrotate error: unknown user or duplicate log entry"
  - "log file grows forever and is never rotated"
  - "Suppressed N messages from ... (journald rate limiting)"
  - "日志占满磁盘 / 日志不轮转 / journalctl 看不到日志 / 日志保留策略"
risk: medium
---

# Logs: journald, rsyslog, and logrotate

## When to use

Use this page to find logs, keep them across reboots with a bounded size, stop logs from filling the disk, and fix `logrotate` that silently stops rotating. It covers the systemd journal (`journald`/`journalctl`), classic syslog files written by `rsyslog`, and rotation rules. For disk-full emergencies beyond logs, see [Disk Space, Inodes, Mounts, and fstab](../linux/disk-space-inodes-mounts.md); for container logs, see [Containers: Logs, Exec, Stats, and Exit Codes](../docker/containers-logs-exec-stats-exits.md).

## 30-second triage

1. Check how much space logs and the journal consume, and what is erroring right now:
   ```sh
   journalctl --disk-usage
   sudo du -xh /var/log 2>/dev/null | sort -h | tail -15
   journalctl -p err -b --no-pager | tail -30
   ```
   Expected: journal usage within your cap (for example under 1G), `/var/log` with no single runaway file, and only known errors since boot.
2. Check that journald and log rotation are actually alive:
   ```sh
   systemctl status systemd-journald --no-pager | head -8
   systemctl list-timers --all --no-pager | grep -E 'logrotate|NEXT'
   systemctl status logrotate.timer --no-pager 2>/dev/null | head -8
   ```
   Expected: journald active; `logrotate.timer` active with a recent `LAST` time (Debian/Ubuntu and RHEL use a timer; older systems call logrotate from cron). No timer and no cron entry means nothing rotates logs.
3. Inspect one service's log to confirm the query path works:
   ```sh
   journalctl -u nginx -n 30 --no-pager
   ```
   Expected: recent lines with timestamps. If this is empty, check whether the service logs to its own file (`/var/log/nginx/error.log`) or whether the journal is volatile or rate-limited (see investigation).
4. Decision: disk pressure now → **Stop the bleeding**; missing logs → persistent journal section; rotation failures → `logrotate -d` debugging; retention/centralization → **Solutions**.

## Stop the bleeding

- **Save evidence first, then free space without breaking open file handles:**
  ```sh
  sudo tail -n 2000 /var/log/huge.log > /tmp/huge.tail.log
  sudo truncate -s 0 /var/log/huge.log          # keeps the inode; the writer keeps writing
  ```
  Do not `rm` an active log file: the process keeps writing to the unlinked inode and `df` stays full until it restarts.
- **Trim the journal safely** (never `rm -rf /var/log/journal` while journald runs):
  ```sh
  sudo journalctl --vacuum-size=200M
  sudo journalctl --vacuum-time=3d
  journalctl --disk-usage
  ```
  `--vacuum-size` drops the oldest archived journal files until usage is under the target; active files are kept.
- **Force one rotation** when a log is about to fill the disk, after checking the rule with `-d`:
  ```sh
  sudo logrotate -d /etc/logrotate.d/myapp        # dry-run: read decisions and errors first
  sudo logrotate -f /etc/logrotate.d/myapp        # DANGER: forces rotation now; may signal/reload the app
  ```
  Only force rules whose `postrotate` script and `create`/`copytruncate` mode you have read. A forced rotation of a database log without the right reload can leave the database writing to a deleted file.
- **DANGER:** do not delete `/var/log/journal` or `/var/log/*` wholesale, do not `chmod 777` log directories to silence logrotate, and do not `echo > /var/log/foo.log` on a file a service holds open without confirming the service reopens it. On Docker hosts, do not truncate `/var/lib/docker/containers/*/*-json.log` as a habit; configure `log-opts` instead.

## Root cause and investigation

### journald: where logs go and why they vanish

- **Volatile vs persistent:** by default on many distros, journald writes to `/run/log/journal` (tmpfs) unless `/var/log/journal` exists or `Storage=persistent` is set. Logs then vanish on reboot. Check with `journalctl --list-boots` and `ls -ld /var/log/journal`; a missing directory means volatile storage.
- **Rate limiting:** journald drops messages when a service floods the journal; look for `Suppressed N messages from ...` in `journalctl -u myservice`. Limits are `RateLimitIntervalSec=` and `RateLimitBurst=` in `/etc/systemd/journald.conf` (or a drop-in under `/etc/systemd/journald.conf.d/`). Fix the noisy logger first; raising limits only hides it.
- **Query basics:** `journalctl -u myapp --since "1 hour ago" -p warning`, `journalctl -k -b` (kernel this boot), `journalctl -b -1` (previous boot, only with persistent journal), `journalctl -f -u myapp` (follow), `journalctl _PID=1234`, `journalctl --since "2027-01-02 10:00" --until "2027-01-02 11:00" -o short-iso`. Offline disk: `journalctl -D /mnt/root/var/log/journal`.
- **rsyslog files:** `rsyslog` reads the journal (or `/dev/log`) and writes `/var/log/syslog`, `/var/log/auth.log`, `/var/log/kern.log` on Debian/Ubuntu, or `/var/log/messages`, `/var/log/secure` on RHEL-family. Rules live in `/etc/rsyslog.conf` and `/etc/rsyslog.d/*.conf`. If both exist, fixing retention usually means fixing both journald (`SystemMaxUse=`) and rsyslog/logrotate for `/var/log/syslog`.

### logrotate: why a log stops rotating

Run the rule in debug mode as root; it prints what it would do and every error without touching files:
```sh
sudo logrotate -d /etc/logrotate.d/myapp
sudo logrotate -d /etc/logrotate.conf | tail -40
```
Typical findings:

- **`skipping "..." because parent directory has insecure permissions`** — the log directory is writable by a non-root group (common for `/var/log/myapp` owned by the app user). Add a `su <user> <group>` directive inside the log block so logrotate switches to that user/group for the directory check, for example `su myapp adm`, or fix directory ownership to root with mode `0755`.
- **`unknown user '...'`** — the `create` or `su` line names a user that does not exist on this host (for example `syslog` on a system using `adm`, or `adm` on RHEL where `root` is used). Check `getent passwd <user>` and `getent group <group>`, then use real names.
- **`duplicate log entry for /var/log/...`** — the same path appears in two files (for example in `/etc/logrotate.d/app` and `/etc/logrotate.d/legacy`). Find it with `sudo grep -R '/var/log/myapp' /etc/logrotate.conf /etc/logrotate.d/` and delete one rule.
- **`log does not need rotating`** — the schedule (`daily`/`weekly`) or `size`/`maxsize` threshold is not met, or the state file says it was already rotated today. State lives in `/var/lib/logrotate/status` (Debian/Ubuntu) or `/var/lib/logrotate.status` (RHEL); do not delete it casually, because every log would rotate at once.
- **Rotated files not compressed or old files piling up:** check `rotate N`, `maxage`, `compress`, and `delaycompress`. A huge `rotate` count multiplies disk usage.
- **`copytruncate` trade-off:** it copies the file then truncates the original, so the app never needs to reopen the log; lines written during the copy window can be lost. Prefer `create` plus a `postrotate` reload when the app supports reopening (`nginx -s reopen`, `systemctl reload`, `kill -USR1`).
- **Permissions of new files:** `create 0640 myapp adm` sets owner/group/mode of the new file; a wrong group breaks log shippers or support tools reading it.

### Which process is filling the disk

```sh
sudo lsof +L1 | sort -k7 -n | tail -10       # deleted-but-open files
sudo journalctl -u myapp --since "24 hours ago" | wc -l
sudo grep -c '' /var/log/myapp/app.log
```
A single debug-level logger or access log can produce gigabytes per hour. Fix log level, sampling, or rotation thresholds before increasing disk size.

## Solutions

### Safe default

**1. Make the journal persistent and bounded.** Create a drop-in instead of editing the vendor file:
```sh
sudo mkdir -p /etc/systemd/journald.conf.d
sudo tee /etc/systemd/journald.conf.d/99-retention.conf >/dev/null <<'EOF'
[Journal]
Storage=persistent
SystemMaxUse=1G
SystemMaxFileSize=100M
MaxRetentionSec=14day
EOF
sudo mkdir -p /var/log/journal
sudo systemd-tmpfiles --create --prefix /var/log/journal
sudo systemctl restart systemd-journald
journalctl --disk-usage
```
Expected: journal files now live in `/var/log/journal/<machine-id>/`, usage is capped near 1G, and `journalctl --list-boots` shows previous boots after a reboot. Adjust `SystemMaxUse` and `MaxRetentionSec` to your disk size and compliance needs (30-90 days is common; 14 days is a safe small-server default).

**2. Add a rotation rule for each custom log directory** (`/etc/logrotate.d/myapp`):
```
/var/log/myapp/*.log {
    daily
    rotate 14
    maxsize 100M
    missingok
    notifempty
    compress
    delaycompress
    create 0640 myapp adm
    sharedscripts
    postrotate
        systemctl reload myapp >/dev/null 2>&1 || true
    endscript
}
```
Validate before trusting it:
```sh
sudo logrotate -d /etc/logrotate.d/myapp
```
Expected: debug output lists the log files, no `error:` lines, and says the log does not need rotating (or shows the actions it would take). To test real rotation once, use `sudo logrotate -v -f /etc/logrotate.d/myapp` during low traffic, then confirm `ls -lh /var/log/myapp/` shows `app.log`, `app.log.1`, and compressed older files.

If the application cannot reopen its log file, replace the `create` line and `postrotate` block with `copytruncate` (and keep `rotate`/`maxsize` small enough that the copy window is short). Keep `create` + reload as the default because it loses no lines.

**3. Forward logs to a central place for real retention.** For a small setup, keep local rotation and ship to a central store:
- `rsyslog` forwarding over TCP: add `*.* action(type="omfwd" target="logs.internal" port="514" protocol="tcp")` in `/etc/rsyslog.d/50-forward.conf`, allow port 514 on the collector, and validate with `sudo rsyslogd -N1`.
- Grafana Loki / Promtail or Vector/Alloy for container and journal logs, with retention configured on the store (not on every host). Centralized logs survive a host loss and make cross-host incident timelines possible.
- Cloud log services work the same way but watch ingest cost; sample or filter noisy info-level logs before shipping.

### Alternatives and trade-offs

- **journald only (disable rsyslog):** fewer moving parts and structured fields, but many tools and scripts still expect `/var/log/syslog` or `/var/log/messages`. Keep rsyslog unless you have a specific reason and have updated your tooling.
- **rsyslog files only (volatile journal):** classic and familiar, but you lose `journalctl -u` correlation and structured metadata. Not recommended on systemd hosts.
- **Size-based (`maxsize`) vs time-based (`daily`) rotation:** time-based keeps a predictable retention window; `maxsize` protects against sudden bursts between rotations. Use both for high-volume logs.
- **`copytruncate` vs `create` + reload:** copytruncate works with any app that holds the file open but can drop lines under load and briefly doubles disk usage; create + signal/reload is cleaner when supported.
- **Docker/container logs:** configure the daemon or compose logging driver (`json-file` with `max-size`/`max-file`, or `journald`/`local`) instead of relying on host logrotate; see the Docker domain page.
- **Centralized logging platforms (Loki, Elasticsearch/OpenSearch, ClickHouse, cloud logging):** necessary for multi-host search and long retention; adds storage cost and an operational dependency. Decide retention per log class (security/audit 90-365 days, debug 3-7 days).

## Verify the fix

```sh
journalctl --disk-usage
journalctl --list-boots | head -5
sudo logrotate -d /etc/logrotate.d/myapp
sudo systemctl list-timers --all --no-pager | grep -E 'logrotate|NEXT'
df -h /var/log
sudo journalctl -u myapp --since "10 minutes ago" -p warning --no-pager | tail
```
Passing state: journal usage stays under the configured cap, previous boots appear in `--list-boots` after a reboot test, `logrotate -d` prints no errors, rotated/compressed files appear after the next scheduled run, and `/var/log` usage is flat or falling. After changing retention, check again in 24 hours; a misconfigured drop-in can be ignored if the filename or section is wrong (`journalctl --header` and `systemd-analyze cat-config systemd/journald.conf` show the merged config).

## Rollback and aftercare

- Restore the previous journald config (`sudo rm /etc/systemd/journald.conf.d/99-retention.conf` or put back the backup) and `sudo systemctl restart systemd-journald`. Restarting journald does not delete existing journal files; remove them only with `journalctl --vacuum-*` if you intentionally want less retention.
- Restore the previous logrotate rule from `/etc/logrotate.d/` backup and run `sudo logrotate -d` to confirm it parses. If a forced rotation left an application writing to a deleted file, reload or restart that application.
- Aftercare: alert when `/var/log` or the journal exceeds 80% of its budget; keep logs free of secrets and tokens (rotate credentials if a token was logged); review retention against compliance; test that a central log shipper still delivers after a host rebuild; include log retention in backup/DR notes where audit logs matter.

## Common mistakes

- `rm`-ing an active log file instead of truncating it or letting logrotate rotate it; the disk stays full until the process restarts.
- Deleting `/var/log/journal` while journald is running, or setting `Storage=volatile` on a cloud VM and losing the crash evidence after a reboot.
- Fixing `logrotate` "insecure permissions" by `chmod 777` or changing ownership to the app user instead of adding `su <user> <group>`.
- Running `logrotate -f` on all configs at once: every log rotates, every service is signalled, and disk usage spikes.
- Editing `/etc/logrotate.conf` or `/etc/logrotate.d/*` without testing with `logrotate -d`; one syntax error can stop rotation for all later files.
- Assuming cron runs logrotate when the distro uses `logrotate.timer` (or the reverse).
- Leaving application debug logging on in production and only increasing the disk or `SystemMaxUse`.
- Using `copytruncate` for a high-volume log and losing the lines that explain an incident.
- Forgetting Docker's `json-file` logs have no size limit by default and fill `/var/lib/docker`.
- Setting a very short journal retention and then needing logs from last week for a security review.

## Official documentation

- [journalctl(1)](https://man7.org/linux/man-pages/man1/journalctl.1.html) — query filters, `--vacuum-*`, `--disk-usage`, boot and time ranges, output formats.
- [journald.conf(5)](https://man7.org/linux/man-pages/man5/journald.conf.5.html) — `Storage=`, `SystemMaxUse=`, `MaxRetentionSec=`, and rate-limit settings.
- [logrotate(8)](https://man7.org/linux/man-pages/man8/logrotate.8.html) — directive semantics, state file behavior, `su`, `copytruncate`, and debug/force flags.

## Related pages

- [systemd Services and Timers, and Cron Jobs](./systemd-services-timers-cron.md)
- [Resource Diagnostics, Capacity Planning, and Cost Optimization](./diagnostics-capacity-cost.md)
- [Monitoring and Alerting](./monitoring-alerting.md)
- [Disk Space, Inodes, Mounts, and fstab](../linux/disk-space-inodes-mounts.md)
- [Containers: Logs, Exec, Stats, and Exit Codes](../docker/containers-logs-exec-stats-exits.md)
