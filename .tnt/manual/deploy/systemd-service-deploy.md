---
title: "Deploying App Services with systemd"
domain: deploy
tags: [systemd, systemctl, service, unit-file, journalctl, daemon-reload, restart, environmentfile, hardening, timer, exit-code, 203, 226]
symptoms:
  - "systemctl status myapp shows failed with status=203/EXEC"
  - "status=200/CHDIR or status=217/USER or status=226/NAMESPACE"
  - "App runs in a terminal but exits immediately as a systemd service"
  - "start request repeated too quickly / start-limit-hit"
  - "bind: address already in use when starting the service"
  - "Need env vars, logs, auto-restart on boot, or a scheduled job on a Linux server"
  - "Service restarted but still running the old binary or config"
risk: medium
---

# Deploying App Services with systemd

## When to use

You are running a long-lived application (Go/Rust binary, Node.js server, Python app, Java jar) on a Linux VM and want it started at boot, restarted on crash, isolated with a dedicated user, and logged to the journal. This page covers writing and installing the unit, environment files, permissions, restart behavior, common failure statuses, logs with `journalctl`, and timers. For release switching and rollback across deploys, see [CI/CD and Rollback](./ci-cd-zero-downtime-rollback.md).

## 30-second triage

1. Read the unit state, exit code, and last messages together:
   ```sh
   systemctl status myapp --no-pager -l
   ```
   Look at `Active: failed (Result: exit-code)` and the `Process: ... status=...` line (for example `status=203/EXEC`). Healthy output shows `Active: active (running)` with a `Main PID` and recent log lines.
2. Read the application's own error output from the journal:
   ```sh
   sudo journalctl -u myapp -n 80 --no-pager
   ```
   Typical real errors: `bind: address already in use`, `no such file or directory`, `permission denied`, missing environment variable, failed DB connection.
3. Validate the unit file and confirm systemd has the latest version:
   ```sh
   sudo systemd-analyze verify /etc/systemd/system/myapp.service
   systemctl cat myapp | head -40
   ```
   After editing any unit file you must run `sudo systemctl daemon-reload`; `systemctl cat` shows whether your edit is actually loaded.

## Stop the bleeding

Preserve logs before restarting, stop a crash loop, and keep a known-good binary and unit:

```sh
sudo journalctl -u myapp --since '30 min ago' --no-pager > /tmp/myapp-journal-$(date +%s).txt
sudo systemctl stop myapp          # stops the restart loop while you fix it
sudo cp -a /etc/systemd/system/myapp.service /root/myapp.service.$(date +%F-%H%M%S).bak
```

If a new binary or unit broke the service, restore the previous binary and unit, reload, and start:

```sh
sudo install -o root -g root -m 0755 /opt/myapp/myapp.prev /opt/myapp/myapp.new && sudo mv /opt/myapp/myapp.new /opt/myapp/myapp
sudo systemctl daemon-reload && sudo systemctl start myapp
```

**DANGER:** `systemctl restart` kills in-flight requests; do not use `kill -9` or `systemctl kill -s SIGKILL` unless the process ignores `SIGTERM` and `TimeoutStopSec` has already passed. Do not "fix" permission errors by changing `User=root` — run the app as its own system user and fix ownership. Never point `ExecStart` at a binary inside `/tmp` or a world-writable directory.

## Root cause and investigation

### Step 1: Know which unit file systemd is using

Unit precedence is `/etc/systemd/system/` → `/run/systemd/system/` → `/usr/lib/systemd/system/` (vendor packages). Put your unit in `/etc/systemd/system/myapp.service`; never edit files under `/usr/lib/systemd/system/` because package updates overwrite them.

```sh
systemctl cat myapp                                   # effective unit + drop-ins
systemctl show myapp -p FragmentPath -p DropInPaths   # which files are loaded
systemctl show myapp -p ExecStart -p User -p WorkingDirectory -p Restart -p NRestarts
sudo systemctl edit myapp                             # create a drop-in override
```

Use `systemctl edit myapp` for small local overrides (it writes `/etc/systemd/system/myapp.service.d/override.conf`). `daemon-reload` is required after creating or editing any unit or drop-in, but not after editing an `EnvironmentFile` — environment files are read at service start, so `systemctl restart myapp` is enough for those.

### Step 2: Decode the failure status

| Status / log | Meaning | Fix |
| --- | --- | --- |
| `status=203/EXEC` | `ExecStart` path missing, not executable, bad shebang, or CRLF line endings in a script | `ls -l`, `file`, `head -1`; use absolute paths and Unix line endings |
| `status=200/CHDIR` | `WorkingDirectory` does not exist or is not accessible to `User` | Create the directory and grant `x` on all parents |
| `status=217/USER` | `User=`/`Group=` does not exist | `useradd --system --home-dir /var/lib/myapp --shell /usr/sbin/nologin myapp` |
| `status=209/STDOUT` | `StandardOutput=` target not writable | Fix path permissions or log to the journal |
| `status=226/NAMESPACE` | A sandboxing option (`ProtectSystem`, `ProtectHome`, `PrivateTmp`, `ReadWritePaths`) prevents setup | Check `systemd-analyze verify`; grant the needed path or relax that option |
| `status=1/FAILURE` plus app log | App-level error (port in use, config, DB, missing env) | Read `journalctl -u myapp -n 80`; for port conflicts `sudo ss -ltnp \| grep :3000` |
| `status=137` / `Killed process` | `SIGKILL`: out of memory or `TimeoutStopSec` expired | `sudo dmesg -T \| grep -i 'killed process'`; raise `MemoryMax` or fix the leak; raise `TimeoutStopSec` only if graceful shutdown is genuinely slow |
| `start request repeated too quickly` | Restart rate limit (`StartLimitBurst=5` within `StartLimitIntervalSec=10s`) | Fix the crash, then `sudo systemctl reset-failed myapp` |

`Result=exit-code` means the process exited non-zero; `Result=signal` names the signal; `Result=timeout` means start or stop timed out. Check `systemctl show myapp -p NRestarts` after a fix: a growing counter means it is still crash-looping even if `status` briefly looks active.

### Step 3: Environment variables and command lines

- `EnvironmentFile=/etc/myapp/myapp.env` is parsed by systemd, not by a shell: one `KEY=value` per line, `#` comments, no `export`, no command substitution, no `${VAR}` expansion. Quotes can be used around values with spaces. Keep the file `0600` owned by root; systemd reads it before dropping privileges.
- `Environment=KEY=value` inside the unit works for non-secrets and is visible in `systemctl show`; never put secrets in a unit file stored in a repo or world-readable location.
- `ExecStart` is not run through a shell. Pipes, `&&`, `>`, `*` globs, and `$VAR` do not work; invoke `/bin/sh -c '...'` only when you truly need shell behavior. Escape literal `%` as `%%` because systemd expands specifiers.
- Relative paths resolve against `WorkingDirectory`, so set it explicitly and test with the same `User=`.
- Secrets can also be passed as credentials with `LoadCredential=db_password:/etc/myapp/db_password`; the app reads `$CREDENTIALS_DIRECTORY/db_password`, which avoids environment variables showing up in `/proc/<pid>/environ` and `systemctl show`.

### Step 4: Logs and journald

stdout and stderr go to the journal by default (`StandardOutput=journal`). Read them with:

```sh
sudo journalctl -u myapp -f
sudo journalctl -u myapp -n 100 --no-pager
sudo journalctl -u myapp -p err --since '1 hour ago' --no-pager
sudo journalctl -u myapp --since '2027-01-02 10:00' --until '2027-01-02 10:30'
sudo journalctl -u myapp -o json-pretty | head -40
journalctl --disk-usage
```

If you must write to a file instead, `StandardOutput=append:/var/log/myapp/app.log` (systemd 240+) requires the directory to exist and be writable after sandboxing; add it to `LogsDirectory=myapp` or `ReadWritePaths=`. Then configure logrotate — see [HTTP Errors, Logs, and Monitoring](./http-errors-logs-and-monitoring.md).

### Step 5: Timers for scheduled jobs

A `.timer` with the same base name as a `.service` activates it. Prefer timers over cron on systemd hosts because logs go to the journal and `Persistent=true` catches up after downtime.

```ini
# /etc/systemd/system/myapp-backup.timer
[Unit]
Description=Nightly myapp backup
[Timer]
OnCalendar=*-*-* 03:30:00
Persistent=true
RandomizedDelaySec=15m
[Install]
WantedBy=timers.target
```

```sh
sudo systemctl daemon-reload
sudo systemctl enable --now myapp-backup.timer
systemctl list-timers --all | grep myapp
```

## Solutions

### Safe default

Create a dedicated system user, directories, the environment file, and a hardened unit:

```sh
sudo useradd --system --home-dir /var/lib/myapp --shell /usr/sbin/nologin myapp
sudo install -d -o myapp -g myapp -m 0750 /var/lib/myapp
sudo install -d -o root -g root -m 0755 /opt/myapp
sudo install -o root -g root -m 0755 ./myapp /opt/myapp/myapp
sudo install -d -o root -g root -m 0750 /etc/myapp
sudo install -o root -g root -m 0600 /dev/null /etc/myapp/myapp.env
sudoedit /etc/myapp/myapp.env     # add e.g. PORT=3000 and DATABASE_URL=...
```

```ini
# /etc/systemd/system/myapp.service
[Unit]
Description=MyApp web service
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=myapp
Group=myapp
WorkingDirectory=/opt/myapp
EnvironmentFile=/etc/myapp/myapp.env
ExecStart=/opt/myapp/myapp
Restart=on-failure
RestartSec=3
TimeoutStopSec=20
NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=strict
ProtectHome=true
ReadWritePaths=/var/lib/myapp

[Install]
WantedBy=multi-user.target
```

If the app must bind port 80 or 443 directly, add `AmbientCapabilities=CAP_NET_BIND_SERVICE` instead of running as root. Load and start it:

```sh
sudo systemctl daemon-reload
sudo systemctl enable --now myapp
systemctl status myapp --no-pager
curl -fsS http://127.0.0.1:3000/healthz
```

Deploying a new binary without "Text file busy": install to a new name and rename atomically, then restart:

```sh
sudo install -o root -g root -m 0755 ./myapp /opt/myapp/myapp.new
sudo mv /opt/myapp/myapp.new /opt/myapp/myapp
sudo systemctl restart myapp
```

`install` directly over a running executable fails with `Text file busy`; the rename replaces the directory entry while the old process keeps its inode.

### Alternatives and trade-offs

- **`Type=notify` with `sd_notify`** — the app tells systemd when it is actually ready; `systemctl start` blocks until ready and `systemctl reload`/watchdog become possible. Requires library support (`sd_notify`, `go-systemd`, `systemd-python`), and `WatchdogSec=` can restart hung processes.
- **Socket activation (`myapp.socket` + `Type=notify`/simple)** — systemd owns the listening socket, so restarts do not drop incoming connections (they queue until the app accepts). Best zero-downtime story without a second instance, but the app must accept an inherited file descriptor.
- **`ExecStartPre=` for migrations** — convenient, but runs on every restart and can fail in confusing ways; for zero-downtime or rollback-safe deploys run migrations as an explicit pipeline step instead.
- **Supervisor, PM2, or containers** — useful for multi-process apps or when you already ship Docker images; running two supervisors for the same service causes port conflicts and restart fights. For containers, use [Docker Compose](./docker-compose-deployment.md) or the compose page's systemd integration.

## Verify the fix

```sh
systemctl is-enabled myapp && systemctl is-active myapp   # enabled, active
systemctl show myapp -p NRestarts -p MainPID -p ActiveState
sudo journalctl -u myapp -n 20 --no-pager  # clean startup line, no repeated crash
curl -fsS http://127.0.0.1:3000/healthz && echo OK
systemd-analyze verify /etc/systemd/system/myapp.service
```

Then test the restart path in a maintenance window or staging: `sudo systemctl restart myapp`, confirm `is-active` returns `active` within a few seconds, and `curl` succeeds. A kill test (`sudo systemctl kill -s SIGKILL myapp` on staging only) should show `NRestarts` incrementing and the service coming back; if it stays failed, check the start limit (`systemctl reset-failed myapp`).

## Rollback and aftercare

Restore the previous binary and unit backup, then reload and restart:

```sh
sudo install -o root -g root -m 0755 /opt/myapp/myapp.prev /opt/myapp/myapp.new
sudo mv /opt/myapp/myapp.new /opt/myapp/myapp
sudo cp -a /root/myapp.service.<timestamp>.bak /etc/systemd/system/myapp.service
sudo systemctl daemon-reload && sudo systemctl restart myapp
```

To remove a service cleanly: `sudo systemctl disable --now myapp`, delete the unit, `sudo systemctl daemon-reload`, `sudo systemctl reset-failed`. Keep journal retention bounded (`SystemMaxUse=1G` in `/etc/systemd/journald.conf`) and review hardening with `systemd-analyze security myapp` — a low exposure score is a bonus, not a substitute for correct ownership and a dedicated user. Monitor the service from outside as well: systemd restarts crashes, but it cannot alert you that the app is returning 500s — pair it with the health checks in [HTTP Errors, Logs, and Monitoring](./http-errors-logs-and-monitoring.md).

## Common mistakes

- Forgetting `sudo systemctl daemon-reload` after editing the unit; `systemctl restart` keeps using the old definition.
- Writing shell syntax into `ExecStart` (`ExecStart=/bin/bash -c "cd /opt && ./myapp"` works but hides signals; `ExecStart=/opt/myapp/myapp && echo started` does not).
- Leaving `User=` unset so the app runs as root, then hitting files owned by root in `/var/lib` or exposing secrets in `/proc`.
- Enabling `ProtectSystem=strict` or `ProtectHome=true` without adding the writable paths the app needs, producing `Read-only file system` or `226/NAMESPACE`.
- Enabling with `systemctl start myapp` only, so the service disappears after reboot; use `systemctl enable --now myapp`.
- Putting `export KEY=value` or `${OTHER}` interpolation inside `EnvironmentFile`; systemd reads it literally.

## Official documentation

- [systemd.service](https://www.freedesktop.org/software/systemd/man/latest/systemd.service.html) — `ExecStart`, `Type`, `Restart`, `RestartSec`, `TimeoutStopSec`, `StartLimit*`, and service lifecycle details.
- [systemd.exec](https://www.freedesktop.org/software/systemd/man/latest/systemd.exec.html) — `User`, `WorkingDirectory`, `EnvironmentFile`, `StandardOutput`, `LoadCredential`, and sandboxing directives.
- [journalctl](https://www.freedesktop.org/software/systemd/man/latest/journalctl.html) — filtering by unit, priority, and time, JSON output, and journal disk usage management.

## Related pages

- [Web Server Configuration: Nginx, Apache, and Caddy](./web-server-config-nginx-apache-caddy.md)
- [HTTP Errors, Logs, and Monitoring](./http-errors-logs-and-monitoring.md)
- [CI/CD Deployment, Zero-Downtime Releases, and Rollback](./ci-cd-zero-downtime-rollback.md)
- [Docker Compose Deployment](./docker-compose-deployment.md)
- [DNS, Domains, Firewall, and Ports](./dns-domains-firewall-ports.md)
