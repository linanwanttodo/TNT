---
title: Packages, cron, and systemd Timers
domain: linux
tags: [packages, apt, dpkg, dnf, rpm, pacman, apk, zypper, cron, crontab, systemd-timer, oncalendar, scheduled-jobs]
symptoms:
  - "E: Could not get lock /var/lib/dpkg/lock-frontend"
  - "Unable to acquire the dpkg frontend lock"
  - "dpkg was interrupted, you must manually run 'sudo dpkg --configure -a'"
  - "E: Unable to locate package"
  - "The following packages have unmet dependencies"
  - "Sub-process /usr/bin/dpkg returned an error code (1)"
  - "cron job not running"
  - "systemd timer not firing"
  - "command not found in cron script"
risk: medium
---

# Packages, cron, and systemd Timers

## When to use

Use this page to install, upgrade, remove, or recover packages on Linux distributions (apt/dpkg, dnf/rpm, pacman, apk, zypper); to schedule recurring jobs with cron or systemd timers; and to debug scheduled jobs that do not run, run in the wrong environment, or fail silently. Package database and sudoers-level operations are destructive when rushed, so back up or validate before acting.

## 30-second triage

1. For package errors, check the database state and the lock holder:
   ```sh
   dpkg -l <pkg>; apt-cache policy <pkg>
   sudo dpkg --audit
   pgrep -af 'apt|dpkg|unattended|packagekit'
   sudo fuser -v /var/lib/dpkg/lock-frontend
   ```
   Expected: `dpkg -l` shows `ii` for installed packages; `apt-cache policy` shows Installed and Candidate versions. `dpkg --audit` prints nothing when consistent. `pgrep`/`fuser` name the process holding the package lock (often `unattended-upgr` or `packagekitd`).

2. For cron, confirm the daemon, the crontab, and the log:
   ```sh
   systemctl is-active cron        # RHEL/Fedora/Arch: crond
   crontab -l
   journalctl -u cron --since "1 hour ago" --no-pager | grep -i CRON | tail -20
   ```
   Expected: `active`; `crontab -l` shows your job lines; the journal shows `CRON[...]: (user) CMD (command)` lines around the scheduled minute. No `CMD` line means cron never ran it (syntax, spool, or daemon problem); a `CMD` line with no effect means the command failed.

3. For systemd timers, check the schedule and last run:
   ```sh
   systemctl list-timers --all --no-pager | grep -E 'NEXT|myjob'
   systemctl status myjob.timer myjob.service --no-pager
   journalctl -u myjob.service -n 50 --no-pager
   ```
   Expected: the timer is `active (waiting)` with a `NEXT` time; the service shows `Active: inactive (dead)` (oneshot finished) with exit code 0, or a failed state with logs. If the timer is not enabled, `list-timers` shows no `NEXT`.

4. Decision: package lock or broken dpkg -> package sections; cron job never logged -> cron configuration; cron logged `CMD` but failed -> environment/permissions/script; timer missing -> enable/calendar; timer fired but failed -> service logs.

## Stop the bleeding

- Package lock: do not delete `/var/lib/dpkg/lock*` or kill `dpkg`/`apt` mid-transaction. **DANGER** Killing a package manager can leave the dpkg database half-configured. Wait for the holder to finish; if a package manager was already killed, run `sudo dpkg --configure -a` before anything else.
- Broken dpkg state: `sudo dpkg --configure -a`, then `sudo apt --fix-broken install`. Never delete `/var/lib/dpkg/status` (it is the package database; **DANGER** removing it makes the system think no packages are installed).
- A cron job or timer that is flooding logs or running too often: comment out the crontab line (`crontab -e`, prefix `#`) or stop the timer (`sudo systemctl stop myjob.timer`), then debug. `crontab -r` deletes the whole crontab without confirmation; **DANGER** back it up first with `crontab -l > ~/crontab.bak`.
- A failed upgrade that removed a needed package or broke a service: stop further package operations, read `/var/log/dpkg.log` and `/var/log/apt/term.log` for the last actions, and reinstall the specific package (`sudo apt install --reinstall <pkg>`) rather than forcing removals.
- **DANGER** `sudo apt autoremove --purge` can remove kernels, headers, or libraries you still need; review the list (`apt-get -s autoremove`) before confirming. `--force-remove-reinstreq`, `--allow-unauthenticated`, and `--nogpgcheck` bypass safety checks and should be last resorts with a clear reason.

## Root cause and investigation

### Debian/Ubuntu: apt, dpkg, and locks

Only one process may modify packages at a time. apt/dpkg use file locks: `/var/lib/dpkg/lock-frontend`, `/var/lib/dpkg/lock`, `/var/lib/apt/lists/lock`, `/var/cache/apt/archives/lock`. Modern apt names the holder in the error:

```text
E: Could not get lock /var/lib/dpkg/lock-frontend. It is held by process 2412 (unattended-upgr)
```

Check the holder with `ps -o pid,comm,etime,args -p 2412` and `systemctl status unattended-upgrades`; if it is a normal unattended upgrade it finishes in seconds to minutes. For scripts, wait for the lock instead of polling: `sudo apt-get -o DPkg::Lock::Timeout=120 install <pkg>`. If `apt-get check` reports `E: Could not open lock file ... Permission denied`, you simply forgot `sudo`.

- **`dpkg was interrupted, you must manually run 'sudo dpkg --configure -a'`**: finish the interrupted transaction with `sudo dpkg --configure -a`, then `sudo apt --fix-broken install`. `sudo dpkg --audit` lists packages in a broken state; `dpkg -l | grep -v '^ii'` shows non-installed entries (the header lines are normal).
- **`E: Unable to locate package <pkg>`**: run `sudo apt update` first; check that the repository and component (`main`, `universe`, `multiverse`, `restricted`) are enabled in `/etc/apt/sources.list` or `/etc/apt/sources.list.d/*.sources`; check architecture with `dpkg --print-architecture`; search with `apt-cache search <term>` and `apt-cache policy <pkg>` (shows which versions and repos are available).
- **`The following packages have unmet dependencies` / held packages**: `apt-mark showhold` lists held packages (`sudo apt-mark unhold <pkg>` to release). `sudo apt --fix-broken install` repairs half-installed dependencies. `apt upgrade` never removes packages; `apt full-upgrade` may remove or add packages to resolve dependencies. Phased updates appear in `apt-cache policy` and can be bypassed only by explicitly installing a version; usually just wait.
- **`Sub-process /usr/bin/dpkg returned an error code (1)`**: the real error is above this line in the output (a failing maintainer script, permission problem, disk full, or conffile prompt). Check `/var/log/dpkg.log` and `/var/log/apt/term.log` for the failing package and script. Free disk space if needed (`df -h /`), then `sudo dpkg --configure -a`; for a broken maintainer script, fix the script or remove the package with `sudo dpkg --remove --force-remove-reinstreq <pkg>` (**DANGER** only when you accept losing that package's files).
- **GPG errors (`NO_PUBKEY`, "The following signatures couldn't be verified")**: install the repository's signing key into `/etc/apt/keyrings/<vendor>.asc` or `.gpg` and reference it with `signed-by=` in the `.sources` entry; do not use `apt-key` (deprecated) or `--allow-unauthenticated`. **DANGER** Disabling signature checks exposes the host to malicious packages.
- **`404 Not Found` / `Release file is expired` on `apt update`**: the distribution codename or repository suite is wrong or end-of-life (`/etc/os-release` `VERSION_CODENAME`); remove or update the stale source; `sudo apt clean` clears cached indexes.
- **Unattended upgrades**: `systemctl status unattended-upgrades`; logs in `/var/log/unattended-upgrades/`; config `/etc/apt/apt.conf.d/50unattended-upgrades`. A pending reboot appears as `/var/run/reboot-required` (and `/var/run/reboot-required.pkgs`); `needrestart` (if installed) lists services still using old libraries.
- **Useful queries**: `apt list --upgradable`, `apt-cache depends <pkg>`, `apt-cache rdepends <pkg>`, `dpkg -L <pkg>` (files owned by an installed package), `dpkg -S /path` (package owning a file), `apt-file search bin/foo` (needs `apt-file update`), `dpkg -V <pkg>` (verify installed file checksums), `sudo apt clean` (clear `/var/cache/apt/archives`).

### Other package managers

| Distro family | Install / remove | Query / repair | Lock or DB notes |
| --- | --- | --- | --- |
| RHEL/Fedora (dnf/rpm) | `sudo dnf install <pkg>`, `sudo dnf remove <pkg>`, `sudo dnf upgrade` | `dnf provides '*/foo'`, `rpm -qf /path`, `rpm -qa`, `dnf history list`, `dnf clean all`, `dnf repolist` | `rpm --rebuilddb` (dnf4) or `dnf rpmdb --rebuilddb` (dnf5) for RPM DB corruption; repos in `/etc/yum.repos.d/*.repo`; dnf4 `dnf history undo <id>` (on dnf5 use `dnf downgrade` / versioned install if undo is unavailable) |
| Arch (pacman) | `sudo pacman -S <pkg>`, `sudo pacman -Rns <pkg>`, `sudo pacman -Syu` (full upgrade) | `pacman -Qo /path`, `pacman -Ql <pkg>`, `pacman -Qkk` (verify files), `pacman -Q` | Lock `/var/lib/pacman/db.lck`; remove only after confirming no `pacman` runs. Never do a partial upgrade (`pacman -Sy pkg` without `-u`); keyring: `sudo pacman-key --populate archlinux`, `--refresh-keys` |
| Alpine (apk) | `sudo apk add <pkg>`, `sudo apk del <pkg>`, `sudo apk upgrade` | `apk info -W /path` (owner), `apk fix`, `apk search` | Lock `/lib/apk/db/lock`; repos in `/etc/apk/repositories`; `sudo apk update` refreshes indexes |
| openSUSE (zypper) | `sudo zypper install <pkg>`, `sudo zypper rm <pkg>`, `sudo zypper dup` | `zypper se <term>`, `zypper what-provides /path`, `zypper refresh` | Lock `/var/run/zypp.pid`; `dup` is the supported full upgrade |

On any distro, `command -v foo` tells you whether a binary exists; `dpkg -S`/`rpm -qf`/`pacman -Qo`/`apk info -W` tells you which package owns it; if none does, it came from a tarball, `/usr/local`, a language package manager, snap, or flatpak (`snap list`, `flatpak list`).

### cron: how jobs are stored and run

- Daemons and spools: Debian/Ubuntu `cron` stores user crontabs in `/var/spool/cron/crontabs/<user>` (directory mode `1730`); RHEL/Fedora/Arch `crond` uses `/var/spool/cron/<user>`. System jobs live in `/etc/crontab` and `/etc/cron.d/*`, which have an extra **user** field after the five time fields. `/etc/cron.hourly`, `/etc/cron.daily`, `/etc/cron.weekly`, `/etc/cron.monthly` are run by `run-parts` (scripts must be executable; Debian skips filenames containing dots).
- Syntax: `minute hour day-of-month month day-of-week command`. Ranges (`1-5`), lists (`1,15`), steps (`*/5`, `0-23/2`), and names for month/weekday (`mon`, `jan`) are supported. `@reboot`, `@daily`/`@midnight`, `@weekly`, `@monthly`, `@yearly` are shortcuts. When both day-of-month and day-of-week are restricted (not `*`), cron runs the job when **either** matches.
- `%` in the command is converted to a newline unless escaped as `\%`, and everything after the first unescaped `%` becomes standard input. This breaks `date +%F` inside crontabs; put the command in a script or escape every `%`.
- Environment: cron sets only `HOME`, `LOGNAME`, `SHELL=/bin/sh` (or `/usr/bin/sh`), and a minimal `PATH` (commonly `/usr/bin:/bin`). It does not read `~/.bashrc` or `~/.profile`; `PATH=` lines in a crontab do not expand `$PATH` or `~`. Set `SHELL=/bin/bash` and an explicit `PATH=...` at the top of the crontab, or (better) use absolute paths and a script that sets its own environment. `MAILTO="ops@example.com"` mails job output (requires a working MTA); `MAILTO=""` suppresses mail.
- Timezone: cron uses the system timezone (`timedatectl`). `CRON_TZ` is supported by cronie (RHEL/Fedora) but not reliably by every cron implementation; set `TZ=` in the command or use a systemd timer if timezone control matters.

### Why a cron job did not run or failed

1. **Daemon not running or wrong crontab**: `systemctl status cron` (or `crond`; containers often have no cron daemon); `crontab -l` as the owning user and `sudo crontab -u www-data -l` for service users; root's crontab is separate. `/etc/crontab` needs the user column; a user crontab must not have it.
2. **Never logged**: no `CRON[...] CMD (...)` line in `journalctl -u cron` (Debian/Ubuntu) or `/var/log/cron` (RHEL) means cron did not attempt it. Check for a missing trailing newline on the last line, invalid syntax, bad file mode/owner (`BAD FILE MODE`/`WRONG FILE OWNER` in the log), or a file with a dot/`~` in `/etc/cron.d`.
3. **Logged but failed**: redirect output to a file (`>> /var/log/myjob.log 2>&1`) or set `MAILTO`. Reproduce with the same minimal environment as the cron user:
   ```sh
   sudo -u www-data -- env -i HOME=/var/www PATH=/usr/bin:/bin SHELL=/bin/sh /bin/sh -c '/usr/local/bin/myjob.sh'
   ```
   Common failures: relative paths, missing `cd`, `bash` features used under `/bin/sh` (dash), script not executable or not readable by the cron user, environment variables loaded from a shell rc, `%` unescaped, secrets stored in the crontab (visible via `crontab -l`). Cron mails output only if an MTA is configured; without `MAILTO` or redirection, silent failures leave no trace.

### systemd timers: unit pairs and calendar events

A timer is a `.timer` unit paired with a same-named `.service` (or `Unit=`). Timers are managed by systemd, log to the journal, support dependencies and resource limits, and can catch up after downtime.

- Calendar timers use `OnCalendar=` in `systemd.time(7)` syntax: `daily`, `weekly`, `*-*-* 03:00:00`, `Mon *-*-* 03:00:00`, `*-*-* *:00/15:00` (every 15 minutes). Verify any expression with `systemd-analyze calendar 'Mon *-*-* 03:00:00'` (shows `Normalized form` and `Next elapse`).
- Monotonic timers use `OnBootSec=`, `OnStartupSec=`, `OnUnitActiveSec=`, `OnActiveSec=` (for example `OnBootSec=15min`, `OnUnitActiveSec=1h`).
- `Persistent=true` runs a missed calendar job once after boot (useful on laptops/desktops); without it, runs missed while powered off are skipped. `RandomizedDelaySec=5m` spreads load; `AccuracySec=1m` trades precision for power.
- `[Install] WantedBy=timers.target` plus `systemctl enable --now myjob.timer` makes it start at boot.

Why a timer did not fire:

1. Timer not enabled or not active: `systemctl is-enabled myjob.timer`, `systemctl status myjob.timer`; `systemctl list-timers --all` shows `NEXT` for scheduled timers.
2. Invalid `OnCalendar` expression: systemd logs a warning and the timer may have no next elapse; validate with `systemd-analyze calendar`.
3. Unit file edited without `sudo systemctl daemon-reload`, or the service name does not match (`myjob.timer` activates `myjob.service` unless `Unit=` says otherwise).
4. `Persistent=true` missing after downtime, or the system clock/timezone differs from expectation (`timedatectl`).
5. The timer fired but the service failed or skipped: `systemctl status myjob.service`, `journalctl -u myjob.service -n 100`; check `Condition...=` lines, `User=` permissions, and exit status. `systemctl start myjob.timer` only starts the timer (it does not run the service immediately); test the service directly with `sudo systemctl start myjob.service`.
6. User timers (`systemctl --user`): they run only while the user manager is alive; `loginctl enable-linger <user>` keeps user services and timers running without an active login. Logs: `journalctl --user -u myjob.service`.

## Solutions

### Safe default

1. **Recover the package manager (Debian/Ubuntu)**:
   ```sh
   sudo dpkg --configure -a
   sudo apt --fix-broken install
   sudo apt update
   sudo dpkg --audit
   sudo apt-get check
   ```
   Expected: `dpkg --audit` prints nothing, `apt-get check` exits 0, and the package you need shows `ii` in `dpkg -l <pkg>`. For scripted installs use `sudo apt-get -o DPkg::Lock::Timeout=120 install <pkg>`.

2. **Run a reliable cron job**: put the logic in a script and keep the crontab line trivial:
   ```sh
   # /usr/local/bin/backup.sh  (mode 0755, owned by root)
   #!/usr/bin/env bash
   set -euo pipefail
   export PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
   exec flock -n /run/lock/backup.lock /usr/local/bin/backup-real.sh
   ```
   ```sh
   sudo crontab -e
   # add:
   SHELL=/bin/bash
   PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
   MAILTO=""
   0 3 * * * /usr/local/bin/backup.sh >> /var/log/backup.log 2>&1
   ```
   `flock -n` prevents overlapping runs; redirecting output preserves evidence. Test exactly as the cron user with the `env -i` command above, then wait for the next scheduled minute or check the log/journal.

3. **Create a systemd timer** for a script at `/usr/local/bin/backup.sh`:
   ```ini
   # /etc/systemd/system/backup.service
   [Unit]
   Description=Nightly backup

   [Service]
   Type=oneshot
   User=backup
   ExecStart=/usr/local/bin/backup.sh
   ```
   ```ini
   # /etc/systemd/system/backup.timer
   [Unit]
   Description=Run nightly backup

   [Timer]
   OnCalendar=*-*-* 03:00:00
   Persistent=true
   RandomizedDelaySec=5m

   [Install]
   WantedBy=timers.target
   ```
   ```sh
   sudo systemd-analyze verify /etc/systemd/system/backup.service /etc/systemd/system/backup.timer
   sudo systemctl daemon-reload
   sudo systemctl enable --now backup.timer
   sudo systemctl start backup.service          # test the service now
   systemctl list-timers --all | grep backup
   journalctl -u backup.service -n 50 --no-pager
   ```
   Expected: `list-timers` shows `backup.timer` with the next 03:00 run; the manual service run logs success and exits 0.

4. **Test package changes safely before applying**: simulate with `apt-get -s install <pkg>` (Debian/Ubuntu) or review the transaction list before confirming dnf/zypper/pacman operations; keep `/var/log/apt/history.log` or `dnf history` for rollback.

### Alternatives and trade-offs

- **cron vs. systemd timers.** cron is simple, portable, and works on non-systemd systems, but has a minimal environment, no built-in logging beyond mail/syslog, and no catch-up except anacron. systemd timers give journal logs, `Persistent=true`, dependencies, resource limits (`MemoryMax=`, `CPUQuota=`), and `RandomizedDelaySec`; they need systemd and a unit pair. Prefer timers on systemd hosts for anything important.
- **anacron** (`/etc/anacrontab`) runs daily/weekly/monthly jobs that were missed while the machine was off; useful for desktops and laptops without systemd timers. **at** (`echo '/path/job.sh' | at now + 5 minutes`, `atq`, `atrm <id>`) is for one-off delayed jobs and needs the `atd` service.
- **Package upgrade strategies.** `apt upgrade` / `dnf upgrade` / `zypper update` apply safe updates; `apt full-upgrade` / `dnf distro-sync` / `zypper dup` / `pacman -Syu` may add or remove packages and are required on rolling releases (Arch) or for release upgrades. Pin versions with `apt-mark hold` / `dnf versionlock` / `pacman -U` of cached packages when you need stability.
- **Rollback package changes.** Debian/Ubuntu: install the previous version (`sudo apt install <pkg>=<version>`) or reinstall; config backups appear as `/etc/<file>.dpkg-old`/`.dpkg-dist`. dnf4: `sudo dnf history undo <id>`; Arch: downgrade from cache (`/var/cache/pacman/pkg/`) with `pacman -U` or a downgrade helper. Snap/flatpak keep old revisions (`snap revert <name>`).
- **Secrets in scheduled jobs.** Crontabs are readable by the owning user and root and visible in `ps` if passed on the command line; use a root-only env file sourced by the script, or systemd `EnvironmentFile=` with mode `0600`. Never commit secrets into unit files or crontabs.
- **macOS/Windows differences.** macOS has no native cron (use `launchd` agents/daemons or `cron` if installed) and uses Homebrew for packages; Windows uses Task Scheduler and winget/Chocolatey. Linux-specific paths and tools do not transfer.

## Verify the fix

```sh
dpkg -l <pkg> | tail -1; sudo dpkg --audit; sudo apt-get check
command -v <tool> && dpkg -S "$(command -v <tool>)"
crontab -l; journalctl -u cron --since "15 min ago" --no-pager | grep -i 'CMD' | tail -5
tail -n 20 /var/log/backup.log
systemctl is-enabled backup.timer && systemctl is-active backup.timer
systemctl list-timers --all --no-pager | grep backup
journalctl -u backup.service -n 20 --no-pager
systemd-analyze calendar '*-*-* 03:00:00'
```

Passing means the package is `ii`, `dpkg --audit` and `apt-get check` are clean, and the tool is in `PATH` and owned by its package; cron shows a `CMD` line at the scheduled time and the job log grows with exit status 0; the timer is enabled and active with a correct `NEXT` time, and a manual `systemctl start backup.service` finishes successfully in the journal.

## Rollback and aftercare

- Package changes: downgrade or reinstall the previous version; restore modified config files from `/etc/<file>.dpkg-old`/`.dpkg-dist` (Debian/Ubuntu) or `*.rpmnew`/`*.rpmsave` (RHEL/Fedora); use `dnf history undo <id>` on dnf4 or `pacman -U /var/cache/pacman/pkg/<old>.pkg.tar.zst` on Arch. Check `/var/log/apt/history.log` or `dnf history` to find the exact transaction.
- Remove a cron job by editing the crontab (`crontab -e`, delete or comment the line); restore from a backup with `crontab ~/crontab.bak` if needed. `crontab -r` is irreversible (**DANGER**).
- Remove a systemd timer cleanly: `sudo systemctl disable --now backup.timer`, delete `/etc/systemd/system/backup.timer` and `backup.service`, then `sudo systemctl daemon-reload && sudo systemctl reset-failed backup.service backup.timer`.
- Aftercare: simulate upgrades before production; enable unattended security updates where appropriate; monitor scheduled jobs with a dead-man's-switch or log check; rotate job logs with logrotate; keep crontab/unit files in version control; test timers with `systemctl start <service>` after any edit.

## Common mistakes

- Deleting `/var/lib/dpkg/lock*` or killing `apt`/`dpkg` mid-install (wait for the holder or use `DPkg::Lock::Timeout=`), or running `apt install` without `apt update` and mixing repositories from different distributions.
- Using `--force-remove-reinstreq`, `--allow-unauthenticated`, or `--nogpgcheck` as a first fix.
- Confusing `apt upgrade` with `apt full-upgrade`, or doing partial upgrades on Arch (`pacman -Sy pkg` without `-u`).
- Using `sudo` inside a root crontab (unnecessary and may fail), or relying on `~/.bashrc` environment variables in cron.
- Unescaped `%` in crontab commands (`date +%F` becomes a newline), missing trailing newline, relative paths, or `MAILTO=""` without redirecting output so failures leave no trace.
- Letting cron jobs overlap without `flock`, storing secrets in the crontab, editing `/etc/crontab` without the user column, or putting the user column in a user crontab.
- Forgetting `Persistent=true` on a timer that must catch up after downtime, forgetting `daemon-reload`/`enable` after creating units, or testing a timer with `systemctl start backup.timer` and expecting the service to run immediately (start the `.service` instead).

## Official documentation

- [Linux man-pages](https://www.kernel.org/doc/man-pages/) — official manual pages for system calls, files and tools.
- [Linux kernel documentation](https://docs.kernel.org/) — kernel, cgroup, memory and filesystem reference.
- [systemd documentation](https://systemd.io/) — official systemd units, journal and service documentation.

## Related pages

- [systemd Services, journald, and Log Locations](./systemd-services-journal.md)
- [Shell Startup, PATH, Environment, Users, and sudo](./shell-path-env-sudo.md)
- [Disk Space, Inodes, Mounts, and fstab](./disk-space-inodes-mounts.md)
- [Networking Basics: Interfaces, Routes, DNS, Ports, and Firewalls](./networking-basics.md)
