---
title: systemd Services, journald, and Log Locations
domain: linux
tags: [systemd, systemctl, journalctl, journald, service, logs, unit, daemon-reload, logrotate]
symptoms:
  - "Job for X.service failed because the control process exited with error code"
  - "Unit X.service could not be found"
  - "Failed to start X.service"
  - "Start request repeated too quickly"
  - "systemctl status shows failed or activating (auto-restart)"
  - "status=203/EXEC or status=200/CHDIR"
  - "No journal files were found"
  - "Where are the logs?"
  - "Journal is using too much disk space"
risk: medium
---

# systemd Services, journald, and Log Locations

## When to use

Use this page to start, stop, enable, or debug a systemd service; to understand unit file precedence and drop-ins; to find and filter logs with `journalctl`; to control journal disk usage; and to locate traditional log files on Debian/Ubuntu and RHEL/Fedora. It assumes a systemd host (Ubuntu, Debian, Fedora, RHEL, Arch, openSUSE) and notes where SysV init scripts or rsyslog still matter.

## 30-second triage

1. Ask systemd what state the unit is in and why it exited: `systemctl status myapp.service --no-pager`, `systemctl is-active myapp.service`, `systemctl is-enabled myapp.service`. Healthy output shows `Active: active (running)` and `Loaded: loaded (...; enabled; ...)`. Failed units show `Active: failed (Result: exit-code)` and `Main PID: ... (code=exited, status=...)`.

2. Read the unit's own logs: `journalctl -u myapp.service -n 80 --no-pager` and `journalctl -xeu myapp.service`. `-x` adds explanation text, `-e` jumps to the end, `-u` selects the unit. The last lines before failure usually name the missing file, permission, or config error.

3. Check which unit file and drop-ins systemd actually loaded: `systemctl cat myapp.service` and `systemctl show -p FragmentPath,ExecStart,User,Group,Restart,ActiveState,SubState myapp.service`. `systemctl cat` prints `# /path/to/file` before each fragment; if your edit is not listed, systemd did not load it (wrong directory or missing `daemon-reload`).

4. List failed units and verify the unit file before restarting: `systemctl --failed --no-pager` and `sudo systemd-analyze verify /etc/systemd/system/myapp.service`. Verify prints errors and exits non-zero (for example `Unit ... not found.`) for missing executables, units, or invalid directives.

5. Decision: unit not found -> search path or suffix; app exited -> read logs; 203/EXEC or 200/CHDIR -> path/permission/WorkingDirectory; repeated restarts -> start limit; logs missing -> journald storage or permissions; logs filling disk -> journald caps and logrotate.

## Stop the bleeding

- A service in a restart loop: stop it first, then investigate: `sudo systemctl stop myapp.service`. Left running, it floods the journal, burns CPU, and can hide the first error. After fixing the cause, `sudo systemctl reset-failed myapp.service` clears the start-rate counter before starting again.
- A failed change: revert the unit or drop-in and reload before retrying:
  ```sh
  sudo systemctl edit myapp.service     # remove the bad lines
  sudo systemctl daemon-reload
  sudo systemctl restart myapp.service
  ```
- Journal filling the disk: free archived logs, then set a permanent cap:
  ```sh
  sudo journalctl --disk-usage
  sudo journalctl --rotate && sudo journalctl --vacuum-size=200M
  ```
  **DANGER** Do not `rm -rf /var/log/journal` while journald is running; use `journalctl --vacuum-*`. Vacuuming is irreversible: old logs are deleted immediately.
- Do not edit files under `/usr/lib/systemd/system/`; package updates overwrite them and `systemctl edit` is the supported override path. Do not `systemctl mask` a unit to silence a failure (it breaks dependencies); use `stop` or `disable`. **DANGER** Disabling or restarting `ssh`, `sshd`, or networking units over a remote session can lock you out; keep a second session or console open.
- Keep a root shell open while editing critical units so a broken boot-time service does not leave you without access.

## Root cause and investigation

### Unit search path, drop-ins, and reload

System units are loaded from, in order of precedence: `/etc/systemd/system`, `/run/systemd/system`, `/usr/local/lib/systemd/system`, `/usr/lib/systemd/system`. User units live in `~/.config/systemd/user` and `/etc/systemd/user`. `systemctl cat <unit>` shows the effective fragments and drop-ins in load order.

- `sudo systemctl edit myapp.service` creates `/etc/systemd/system/myapp.service.d/override.conf` and reloads the manager automatically. `systemctl edit --full` edits a full copy of the unit; avoid it because the copy stops tracking package updates.
- After editing unit files manually (or copying a unit into `/etc/systemd/system`), run `sudo systemctl daemon-reload`. Without it, systemd keeps the old definition.
- `systemctl revert myapp.service` removes local drop-ins and overrides for the unit, restoring the vendor version. Check `systemctl cat` afterward.

### "Unit could not be found"

- Typos and missing suffixes: `systemctl status myapp` assumes `myapp.service`, but `systemctl enable` also needs a real unit file; verify with `systemctl list-unit-files | grep myapp`.
- Wrong directory: a unit dropped in `/etc/systemd/system/` needs `daemon-reload`; a unit in `/usr/local/bin/` is not found at all.
- Template units: `myapp@blue.service` is an instance of `myapp@.service`; check `systemctl list-units 'myapp@*'`.
- User vs. system: `systemctl --user status myapp` looks in `~/.config/systemd/user`, not `/etc/systemd/system`.
- Legacy SysV init scripts: systemd 259 deprecates the System V service script generators (`systemd-sysv-generator` and `systemd-sysv-install` are being removed). Old LSB scripts may appear as `loaded failed` or stop working; convert them to native `.service` units.

### Service exit codes and status

`systemctl status` reports the main process exit code or signal. Common values:

| Status | Meaning | Typical fix |
| --- | --- | --- |
| `status=1/FAILURE` | Application exited with a generic error | Read `journalctl -u <unit>` for the app's own error |
| `status=200/CHDIR` | `WorkingDirectory=` does not exist or is not accessible | Create the directory or fix `WorkingDirectory=` |
| `status=203/EXEC` | `ExecStart=` path missing, not executable, wrong shebang, or bad interpreter | Use an absolute path, `chmod +x`, fix `#!`, check with `systemd-analyze verify` |
| `status=217/USER` | `User=` does not exist | Create the account or fix the unit |
| `status=226/NAMESPACE` | Sandboxing directive (`PrivateTmp=`, `ProtectSystem=`, `ReadWritePaths=`, etc.) failed | Check the named path or disable that hardening option |
| `code=killed, status=9/KILL` | SIGKILL: kernel OOM, `systemd-oomd`, or `systemctl kill` | Check `journalctl -k` and `journalctl -u systemd-oomd` (see memory page) |

A real `200/CHDIR` failure looks like:

```text
Process: 11661 ExecStart=/usr/bin/docker compose up -d (code=exited, status=200/CHDIR)
... atom2api.service: Changing to the requested working directory failed: No such file or directory
... atom2api.service: Failed at step CHDIR spawning /usr/bin/docker: No such file or directory
```

The `Failed at step ...` line names the exact startup step that failed.

### Restart loops and start limits

A unit with `Restart=on-failure` or `Restart=always` restarts after a crash. If it restarts more than `StartLimitBurst` times within `StartLimitIntervalSec` (defaults: 5 starts in 10 seconds, from `DefaultStartLimitIntervalSec`/`DefaultStartLimitBurst`), systemd refuses further starts and logs:

```text
myapp.service: Start request repeated too quickly.
myapp.service: Failed with result 'start-limit-hit'.
```

Fix the underlying failure, then clear the counter with `sudo systemctl reset-failed myapp.service` and start again. You can tune `StartLimitIntervalSec=` and `StartLimitBurst=` in `[Unit]`, but a fast restart loop is usually a bug, not a tuning problem.

### journald: querying logs

`journalctl` reads the binary journal written by `systemd-journald`. Useful filters:

```sh
journalctl -u myapp.service -n 100 --no-pager      # unit, last 100 lines
journalctl -u myapp.service -f                     # follow live
journalctl -b                                      # current boot; -b -1 previous boot
journalctl --list-boots                            # boot IDs, newest is 0
journalctl -p err -b                               # priority err (0 emerg .. 7 debug) and higher
journalctl --since "1 hour ago" --until "10 min ago"
journalctl -k -g 'Out of memory|Killed process'    # kernel messages matching a regex
journalctl -t sudo -n 20                           # syslog identifier (tag)
journalctl _PID=1234 -n 20                         # by PID; also _UID=, _COMM=
```

Log levels are `0 emerg`, `1 alert`, `2 crit`, `3 err`, `4 warning`, `5 notice`, `6 info`, `7 debug`; `-p err` includes 0-3. `-x` adds catalog explanations for common systemd errors.

### Missing logs, permissions, and journal storage

- Non-root users may see "No journal files were found" or empty output unless they are in `adm` or `systemd-journal`. Check `id`, then add the user and re-login:
  ```sh
  sudo usermod -aG adm,systemd-journal "$USER"
  ```
  On RHEL/Fedora the group is `systemd-journal`.
- Storage mode is set in `/etc/systemd/journald.conf` (and drop-ins under `/etc/systemd/journald.conf.d/`): `Storage=auto` (default: persistent if `/var/log/journal` exists, otherwise volatile in `/run/log/journal`), `Storage=persistent` (creates `/var/log/journal`), `Storage=volatile` (RAM only, lost on reboot), `Storage=none`. If `/var/log/journal` is missing, logs disappear after reboot; create it (`sudo mkdir -p /var/log/journal && sudo systemd-tmpfiles --create --prefix /var/log/journal`) and restart `systemd-journald`.
- Check service health and files: `systemctl status systemd-journald`, `journalctl --header`, `journalctl --verify` (checks journal file consistency), `journalctl --disk-usage`.
- Default retention: the journal may use up to 10% of the filesystem (capped at 4 GiB) and keeps at least 15% free. Cap it permanently with a drop-in:
  ```ini
  # /etc/systemd/journald.conf.d/99-retention.conf
  [Journal]
  SystemMaxUse=1G
  SystemKeepFree=2G
  MaxRetentionSec=30day
  ```
  Then `sudo systemctl restart systemd-journald`. `--vacuum-size=`, `--vacuum-time=`, and `--vacuum-files=` delete archived journal files immediately; run `--rotate` first if vacuum frees 0B because everything is still in the active file.

### Traditional log files and logrotate

journald is the primary store on systemd hosts, but rsyslog and applications still write text logs:

- Debian/Ubuntu (with rsyslog installed; check `dpkg -s rsyslog`): `/var/log/syslog` (general), `/var/log/auth.log` (sudo, ssh, PAM), `/var/log/kern.log`, `/var/log/dpkg.log`, `/var/log/apt/history.log`, `/var/log/apt/term.log`, `/var/log/unattended-upgrades/`.
- RHEL/Fedora: `/var/log/messages`, `/var/log/secure`, `/var/log/cron`, `/var/log/maillog`.
- Services and audit: `/var/log/nginx/`, `/var/log/mysql/error.log`, `/var/log/postgresql/`, `/var/log/audit/audit.log`.
- Login history: `last` reads `/var/log/wtmp`, `lastb` reads `/var/log/btmp`, `lastlog` reads `/var/log/lastlog`.

Rotation is controlled by `/etc/logrotate.conf` and `/etc/logrotate.d/*`; state lives in `/var/lib/logrotate/status`. Test safely with `sudo logrotate -d /etc/logrotate.d/myapp` (debug: no files changed), and force one rotation with `sudo logrotate -f /etc/logrotate.d/myapp`. Common failures are wrong file ownership/permissions (`su` or `create` options), a missing `postrotate` reload command, and a log file not matching the configured path.

## Solutions

### Safe default

1. **Debug a failing service in order**: `systemctl status` -> `journalctl -xeu <unit>` -> fix the app/config/unit -> `systemd-analyze verify` -> `sudo systemctl daemon-reload` (if the unit changed) -> `sudo systemctl reset-failed <unit>` -> `sudo systemctl start <unit>` -> `systemctl status`.
2. **Enable at boot and start now**: `sudo systemctl enable --now myapp.service`. Disable with `sudo systemctl disable --now myapp.service` (stops and removes boot links). Use `mask` only to prevent any start, and `unmask` to reverse.
3. **Override a packaged unit** with a drop-in instead of editing vendor files:
   ```sh
   sudo systemctl edit myapp.service
   ```
   Add only the directives you need, for example:
   ```ini
   [Service]
   Environment=APP_ENV=production
   LimitNOFILE=65536
   MemoryMax=2G
   ```
   `systemctl edit` reloads the manager; restart the service and confirm with `systemctl cat myapp.service`.
4. **Write a minimal service unit** at `/etc/systemd/system/myapp.service`:
   ```ini
   [Unit]
   Description=My App
   After=network-online.target
   Wants=network-online.target

   [Service]
   Type=simple
   User=myapp
   Group=myapp
   WorkingDirectory=/srv/myapp
   EnvironmentFile=-/etc/myapp/env
   ExecStart=/srv/myapp/bin/server
   Restart=on-failure
   RestartSec=5

   [Install]
   WantedBy=multi-user.target
   ```
   Then `sudo systemd-analyze verify /etc/systemd/system/myapp.service`, `sudo systemctl daemon-reload`, `sudo systemctl enable --now myapp.service`. `ExecStart=` must be absolute and is not run through a shell: pipes, `&&`, and `$VAR` expansion do not work; use a wrapper script or `/bin/sh -c '...'` explicitly. `EnvironmentFile=-/path` ignores a missing file. Use `Type=oneshot` for scripts that run and exit, `Type=notify` for apps that call `sd_notify`, and keep processes in the foreground with `Type=simple`/`exec` rather than daemonizing.
5. **Cap journal size** with the drop-in above and restart `systemd-journald`; free space now with `journalctl --rotate && journalctl --vacuum-size=200M`.
6. **Grant a user log access**: `sudo usermod -aG adm,systemd-journal <user>`, then have them re-login and test `journalctl -u myapp -n 5`.

### Alternatives and trade-offs

- **User services** (`systemctl --user`, units in `~/.config/systemd/user`): good for per-user daemons and development; they stop at logout unless you run `loginctl enable-linger <user>`. Use `journalctl --user -u <unit>` for logs. System-wide units are for production services.
- **Drop-in vs. `systemctl edit --full`; `Restart=on-failure` vs. `always`.** Drop-ins survive package updates, while `--full` copies the whole unit and stops tracking vendor changes. `on-failure` restarts on non-zero exit, signals, and timeouts but not a clean exit; `always` also restarts after success (combine with start limits).
- **journald vs. rsyslog vs. remote logging.** journald handles local structured logs with rotation; rsyslog forwards to central servers or legacy files. For production retention, ship logs off-host (journald `ForwardToSyslog=`, rsyslog `omfwd`, or an agent) because local logs are lost with the disk.
- **SysV init scripts.** systemd 259 deprecates SysV generator support; rewrite old LSB scripts as native units. `systemd-analyze blame`/`critical-chain` identify slow boot units.
- **macOS/Windows differences.** macOS uses `launchd` (`launchctl list`, `launchctl print`) and `log show`; Windows uses Services (`sc query`, `Get-Service`) and Event Viewer. Command names and unit syntax do not transfer.

## Verify the fix

```sh
systemctl is-active myapp.service && systemctl is-enabled myapp.service
systemctl status myapp.service --no-pager
journalctl -u myapp.service -n 20 --no-pager
systemctl --failed --no-pager
systemd-analyze verify /etc/systemd/system/myapp.service
journalctl --disk-usage; journalctl --verify
```

Passing means `is-active` prints `active` (exit 0), `is-enabled` prints `enabled` for boot services, `status` shows `Active: active (running)` with a stable PID, recent journal lines show a clean start, `--failed` does not list the unit, `systemd-analyze verify` prints nothing, and `journalctl --disk-usage` is under your cap with `--verify` reporting no corruption.

## Rollback and aftercare

- Undo a drop-in: delete `/etc/systemd/system/myapp.service.d/override.conf` (or run `sudo systemctl revert myapp.service` to remove all local overrides), then `sudo systemctl daemon-reload && sudo systemctl restart myapp.service`.
- Undo a custom unit: `sudo systemctl disable --now myapp.service`, `sudo rm /etc/systemd/system/myapp.service`, `sudo systemctl daemon-reload`, `sudo systemctl reset-failed myapp.service`.
- Unmask a unit you masked: `sudo systemctl unmask myapp.service`.
- Revert a journald drop-in by removing `/etc/systemd/journald.conf.d/99-retention.conf` and restarting `systemd-journald`. Vacuumed logs cannot be restored; keep off-host copies if logs are required for audit.
- Restore a logrotate config from backup (or the package default) and run `sudo logrotate -d /etc/logrotate.d/myapp` to validate before the next scheduled run.
- Aftercare: use drop-ins for all local changes; keep `Restart=` and start limits deliberate; monitor `systemctl --failed`, journal disk usage, and `df -h /var`; keep a console/second SSH session when changing remote-access units.

## Common mistakes

- Editing `/usr/lib/systemd/system/foo.service` directly; package updates overwrite it and the change is invisible to `systemctl cat` expectations.
- Forgetting `systemctl daemon-reload` after manual unit edits, then wondering why nothing changed.
- Putting shell syntax (`&&`, pipes, `$VAR`, redirections) in `ExecStart=`; systemd does not run it through a shell.
- Using `Type=simple` with a program that forks into the background: the main process exits, systemd treats the unit as finished, and `Restart=always` loops it.
- `systemctl enable foo` without `--now` (not started) or `start` without `enable` (gone after reboot).
- Masking a unit to "fix" a failure and breaking services that depend on it.
- Hammering `systemctl restart` before running `reset-failed` after a start-limit hit.
- Assuming `/var/log/syslog` exists on every distribution, forgetting the user needs `adm`/`systemd-journal` for `journalctl`, running `rm -rf /var/log/journal` instead of `journalctl --vacuum-*`, or restarting networking/SSH units over the only remote session.

## Official documentation

- [Linux man-pages](https://www.kernel.org/doc/man-pages/) — official manual pages for system calls, files and tools.
- [Linux kernel documentation](https://docs.kernel.org/) — kernel, cgroup, memory and filesystem reference.
- [systemd documentation](https://systemd.io/) — official systemd units, journal and service documentation.

## Related pages

- [Processes, Signals, Jobs, and Open Ports](./processes-signals-ports.md)
- [Memory, CPU, Load Average, Swap, and OOM Kills](./memory-cpu-load-swap.md)
- [Disk Space, Inodes, Mounts, and fstab](./disk-space-inodes-mounts.md)
- [Packages, cron, and systemd Timers](./packages-cron-timers.md)
- [Shell Startup, PATH, Environment, Users, and sudo](./shell-path-env-sudo.md)
