---
title: Processes, Signals, Jobs, and Open Ports
domain: linux
tags: [process, kill, signal, jobs, ports, lsof, ss, fuser, ulimit, eaddrinuse, emfile, zombie]
symptoms:
  - "Address already in use"
  - "listen tcp :8080: bind: address already in use"
  - "OSError: [Errno 98] Address already in use"
  - "Too many open files"
  - "EMFILE: too many open files"
  - "Process does not die after kill"
  - "Zombie process"
  - "Which process is using port 8080?"
risk: medium
---

# Processes, Signals, Jobs, and Open Ports

## When to use

Use this page when a port is already occupied, a process ignores a stop request, a service leaves zombie children, a long-running command dies when the terminal closes, or an application fails with "Too many open files". It shows how to identify the exact process, stop it safely, run background jobs reliably, and raise file-descriptor limits in the right layer.

## 30-second triage

1. Find the listener or process. Process names for other users require root:
   ```sh
   sudo ss -ltnp 'sport = :8080'
   sudo lsof -nP -iTCP:8080 -sTCP:LISTEN
   sudo fuser -v 8080/tcp
   ```
   Expected: one line per socket with `users:(("java",pid=1234,fd=42))`. No output from `ss` means nothing is listening on that port; output without a process name means you ran `ss` without enough privileges.

2. Inspect the process before touching it:
   ```sh
   ps -o pid,ppid,pgid,stat,etime,pcpu,pmem,user,cmd -p <pid>
   pgrep -af '<pattern>'
   ```
   Expected: `STAT` `S` or `R` for a normal process, `D` for uninterruptible I/O sleep, `Z` for zombie, `T` for stopped. Record `PGID` and `PPID` so you know what else the process belongs to.

3. For descriptor problems, compare open descriptors with the process limit:
   ```sh
   ls /proc/<pid>/fd | wc -l
   grep 'Max open files' /proc/<pid>/limits
   ulimit -Sn; ulimit -Hn
   ```
   Expected: `Max open files` shows soft and hard limits (systemd default is `1024` soft, `524288` hard). If the fd count is at or near the soft limit, the process is out of descriptors.

4. Decision: port conflict -> investigate the listener; ignored signal -> check state and parent; fd exhaustion -> raise the limit for the right layer and look for a leak; shell job dying on logout -> use `nohup`/`setsid`/systemd.

## Stop the bleeding

- Stop gracefully first: `sudo systemctl stop <unit>` for managed services, `kill -TERM <pid>` for strays. **DANGER** `kill -9` (SIGKILL) cannot be caught: databases, package managers, and editors may lose uncommitted data or leave lock files behind. Use it only after SIGTERM had time to work (5-15 seconds).
- Never run `kill -9 -1` (signals every process you may signal, including your shell and system daemons) or `pkill -9 -f <pattern>` without first checking `pgrep -af <pattern>`. **DANGER** `fuser -k 8080/tcp` also kills whatever holds the port; run `fuser -v 8080/tcp` first.
- If a deploy is blocked by an old process, stop the old systemd unit (`sudo systemctl stop old.service`) or kill the verified stray PID; do not kill PID 1, `systemd-journald`, `systemd-logind`, or an unknown root process.
- If a service is leaking descriptors, restart it to regain headroom after raising the limit, and capture evidence before restarting:
  ```sh
  sudo ls -l /proc/<pid>/fd > /tmp/fds-before.txt
  sudo lsof -p <pid> > /tmp/lsof-before.txt
  ```
- If a terminal job must survive logout right now, disown it (`disown -h %1`) or move it under `nohup`/`setsid` (see Solutions).

## Root cause and investigation

### Signals and exit codes

`kill -l` lists signal names and numbers. The common ones:

| Signal | Number | Meaning |
| --- | --- | --- |
| SIGHUP | 1 | Terminal closed / reload request; many daemons reload config |
| SIGINT | 2 | Ctrl-C interrupt |
| SIGQUIT | 3 | Quit with core dump (Ctrl-\\) |
| SIGKILL | 9 | Uncatchable, immediate termination |
| SIGTERM | 15 | Polite termination request; the default for `kill` |
| SIGSTOP / SIGCONT | 19 / 18 | Stop and resume (Ctrl-Z sends SIGTSTP, 20) |
| SIGUSR1 / SIGUSR2 | 10 / 12 | Application-defined (often log rotation or reload) |

`kill -0 <pid>` succeeds if the process exists and you may signal it; it sends nothing. Shell exit status for a signaled child is `128 + signal`: `137` = SIGKILL (often OOM; see [memory-cpu-load-swap.md](./memory-cpu-load-swap.md)), `143` = SIGTERM, `130` = SIGINT, `139` = SIGSEGV, `134` = SIGABRT. For services, `systemctl status` shows `code=killed, status=9/KILL` and similar.

### Process states: why a process will not die

`ps -eo pid,ppid,stat,wchan:32,cmd` reveals the state:

- `D` (uninterruptible sleep): blocked in a kernel call, usually disk or NFS I/O. SIGKILL stays pending until the I/O returns; killing faster does nothing. Check `ps -eo state,pid,user,wchan:32,cmd | awk '$1 ~ /^D/'` and `cat /proc/<pid>/stack` (root) or kernel logs for I/O errors. Fix the storage/NFS problem or wait.
- `Z` (zombie): the process has exited but its parent has not called `wait()`. Zombies hold no memory or descriptors and cannot be killed; find the parent (`ps -o ppid= -p <pid>`) and restart or fix the parent so it reaps children. If the parent is PID 1, a reboot clears it.
- `T` (stopped): stopped by SIGSTOP/SIGTSTP or a debugger; resume with `kill -CONT <pid>` or `fg`.
- `S`/`R`: normal sleeping/running; if SIGTERM is ignored, the program may install a handler that waits for graceful shutdown or is stuck.

```sh
ps -eo pid,ppid,pgid,stat,etime,cmd --forest | less
ps -eo pid,ppid,stat,cmd | awk '$3 ~ /^Z/'
```

### Jobs, terminals, and background processes

Ctrl-Z sends SIGTSTP (stop), `bg` resumes in background, `fg` brings it back, `jobs -l` lists jobs with PIDs. Closing a terminal sends SIGHUP to its jobs; shells send SIGHUP again to running jobs on exit unless they were disowned or started with `nohup`. That is why a script started as `./job.sh &` from an SSH session disappears when the session ends.

### Ports: ss, lsof, fuser

- `ss -ltnp` lists TCP listeners with process info; `ss -lunp` adds UDP; `ss -tulpn` is the all-in-one replacement for the deprecated `netstat -tulpn`.
- Filter directly: `sudo ss -ltnp 'sport = :8080'`; established connections: `sudo ss -tanp state established '( sport = :8080 )'`; summary counts: `ss -s`.
- `lsof -nP -iTCP:8080 -sTCP:LISTEN` (`-n` no DNS, `-P` no port names); `sudo lsof -i :8080` for all protocols.
- `sudo fuser -v 8080/tcp` lists users of the port; `sudo fuser -v /mnt/data` lists processes using a mount.
- `ss` without root hides PIDs of other users' processes; an empty process column does not mean no process.

### "Address already in use" (EADDRINUSE)

Another socket already holds the address/port, or a bind conflict exists:

1. Find the holder with `sudo ss -ltnp 'sport = :8080'`, `sudo lsof -nP -iTCP:8080 -sTCP:LISTEN`, or `sudo fuser -v 8080/tcp`.
2. Check IPv4/IPv6 dual-stack conflicts. A listener on `[::]:8080` with `net.ipv6.bindv6only=0` also occupies IPv4 port 8080, and vice versa. Compare `ss -ltnp` output for `0.0.0.0:8080`, `*:8080`, `127.0.0.1:8080`, and `[::]:8080`.
3. Check systemd socket activation: `systemctl list-sockets --all | grep 8080`; the socket unit owns the port and passes it to a service.
4. Check containers: `docker ps --format '{{.Names}}\t{{.Ports}}'`; `docker-proxy` or a container bound to the host port holds it. `docker port <name>` shows mappings.
5. Check `TIME_WAIT` sockets: `ss -tan state time-wait | grep -c ':8080'`. TIME_WAIT is normal after a server closes connections and does not block a listener that sets `SO_REUSEADDR`; if the app does not set it, the port can be unavailable for about 60 seconds. Do not tune `tcp_tw_recycle` (removed from modern kernels).
6. Multiple listeners on one port are possible only when all set `SO_REUSEPORT`; `ss -ltnp` then shows several entries. That is intentional load sharing, not a bug.

### "Too many open files" (EMFILE / ENFILE)

Each process has a soft and hard `RLIMIT_NOFILE`. When the soft limit is reached, `open()`, `socket()`, `accept()`, or `pipe()` fails with `EMFILE` ("Too many open files"); system-wide exhaustion gives `ENFILE`.

- Per-process: `grep 'Max open files' /proc/<pid>/limits`, `ls /proc/<pid>/fd | wc -l`, `sudo lsof -p <pid> | wc -l`.
- What is open: `sudo lsof -p <pid> | awk '{print $5}' | sort | uniq -c | sort -rn | head` shows counts by type (`REG`, `IPv4`, `IPv6`, `unix`, `DIR`). Many `IPv4`/`IPv6` entries suggest leaked connections or too many workers; many `REG` entries suggest leaked files.
- Where limits come from, in order: shell `ulimit -n` (soft only, up to the hard limit); PAM `/etc/security/limits.conf` and `/etc/security/limits.d/*.conf` for login sessions (`pam_limits`); systemd unit `LimitNOFILE=` or global `DefaultLimitNOFILE=` in `/etc/systemd/system.conf` (defaults `1024:524288`); container runtime limits.
- System-wide: `sysctl fs.file-max` (very large on modern kernels); hitting it produces `ENFILE`, not `EMFILE`.
- Related limit: inotify instances (`fs.inotify.max_user_instances`) also return `EMFILE`; inotify watches return `ENOSPC` ("System limit for number of file watchers reached"), covered in [disk-space-inodes-mounts.md](./disk-space-inodes-mounts.md).

## Solutions

### Safe default

1. **Free a port** by stopping the legitimate owner:
   ```sh
   sudo ss -ltnp 'sport = :8080'          # confirm the PID and service
   sudo systemctl stop old.service        # preferred when it is a managed unit
   # or, for a verified stray process:
   kill -TERM <pid>; sleep 5; kill -0 <pid> 2>/dev/null && kill -KILL <pid>
   sudo ss -ltnp 'sport = :8080'          # empty output = port is free
   ```
   If the app cannot rebind immediately because of TIME_WAIT, enable `SO_REUSEADDR` in the application (most frameworks do this by default) rather than waiting or killing sockets.

2. **Stop a stubborn process** step by step:
   ```sh
   kill -TERM <pid>
   sleep 10
   kill -0 <pid> 2>/dev/null && echo "still alive"
   kill -KILL <pid>       # only if still alive and data loss is acceptable
   ```
   To signal a whole process group (children included), use the PGID from `ps -o pgid= -p <pid>`: `kill -TERM -- -<pgid>`. For a systemd service, `sudo systemctl kill -s TERM <unit>` targets its cgroup.

3. **Raise open-file limits for a systemd service** with a drop-in:
   ```sh
   sudo systemctl edit myapp.service
   ```
   Add:
   ```ini
   [Service]
   LimitNOFILE=65536
   ```
   Then `sudo systemctl daemon-reload && sudo systemctl restart myapp.service` and verify:
   ```sh
   pid=$(systemctl show -p MainPID --value myapp.service)
   grep 'Max open files' /proc/$pid/limits
   ```
   Expected: `Max open files 65536 65536 files` (a single value sets soft and hard to the same number; use `65536:524288` to keep them separate).

4. **Raise limits for interactive login sessions** (not systemd services) with a limits drop-in:
   ```sh
   printf '%s\n' '* soft nofile 65536' '* hard nofile 65536' | sudo tee /etc/security/limits.d/90-nofile.conf
   ```
   Log out and back in, then check `ulimit -Sn` and `ulimit -Hn`. The wildcard `*` does not apply to root; add lines starting with `root` if root needs them. For the current shell only, `ulimit -n 65536` raises the soft limit up to the hard limit.

5. **Keep a long-running job alive** without a terminal:
   ```sh
   nohup /usr/local/bin/backup.sh >> /var/log/backup.log 2>&1 &
   # or detach from the terminal session entirely:
   setsid /usr/local/bin/backup.sh >> /var/log/backup.log 2>&1 < /dev/null &
   ```
   For anything important, prefer a systemd service (`systemd-run --user --unit=backup --collect /usr/local/bin/backup.sh` for a transient user unit, or a real unit file for boot-time jobs).

### Alternatives and trade-offs

- **`fuser -k 8080/tcp`** kills every process on the port in one step. Fast during local development; **DANGER** in production because it may kill a process you did not inspect and gives it no graceful shutdown.
- **`pkill -f '<pattern>'`** matches the full command line and can match your own shell command or an editor. Always test with `pgrep -af '<pattern>'` first; prefer exact PIDs or `pkill -x <name>`.
- **`prlimit --pid <pid> --nofile=65536:524288`** adjusts a running process without restart (root). Useful as an emergency measure; some runtimes cache the limit or keep already-leaked descriptors, and the change is lost on restart.
- **`SO_REUSEADDR` / `SO_REUSEPORT`.** Setting `SO_REUSEADDR` lets a server rebind over TIME_WAIT sockets; `SO_REUSEPORT` allows multiple processes to share a listening port. Both are application/framework changes, not kernel tunables.
- **systemd socket activation.** A `.socket` unit owns the port and starts the service on demand; restarts do not hit EADDRINUSE because the socket stays open. More moving parts, but useful for zero-downtime restarts.
- **Raise the limit vs. fix the leak.** Raising `LimitNOFILE` buys time but a leak will hit the new ceiling; monitor `ls /proc/<pid>/fd | wc -l` over time and fix connection/file handling in the application.
- **`nohup`/`setsid` vs. tmux/screen vs. systemd.** `nohup` and `setsid` survive logout but have no supervision or restart; tmux/screen keep an interactive session; systemd gives logs, restart policy, and resource limits.
- **macOS/Windows differences.** macOS uses `launchctl limit maxfiles` and `ulimit -n`; `lsof` and `kill` work similarly, but `ss` is absent (use `lsof -i` or `netstat`). Windows has `netstat -ano` and `taskkill /PID <pid> /F`; limits are not POSIX `ulimit` values.

## Verify the fix

```sh
sudo ss -ltnp 'sport = :8080'              # expect empty, or the new expected listener
ps -p <pid> -o pid,stat,cmd                # expect "no such process" after a kill
kill -0 <pid> 2>/dev/null; echo "exit=$?"  # expect non-zero
grep 'Max open files' /proc/<newpid>/limits
ls /proc/<newpid>/fd | wc -l               # stable over a few minutes, not climbing
curl -sS -o /dev/null -w '%{http_code}\n' http://127.0.0.1:8080/   # app answers after restart
```

Passing means the port is held by exactly the intended process, the old PID is gone (`kill -0` non-zero), the new process shows the new `Max open files`, and a real request succeeds. For a descriptor leak fix, sample `ls /proc/<pid>/fd | wc -l` at intervals and confirm the count plateaus instead of growing.

## Rollback and aftercare

- Remove a `LimitNOFILE=` drop-in by deleting `/etc/systemd/system/myapp.service.d/override.conf` (or the file `systemctl edit` created) and running `sudo systemctl daemon-reload && sudo systemctl restart myapp.service`. `sudo systemctl revert myapp.service` removes all local overrides for the unit.
- Remove `/etc/security/limits.d/90-nofile.conf` to restore PAM defaults; existing sessions keep their limits until logout.
- If you stopped a service to free a port, restart the previous unit: `sudo systemctl start old.service`, then verify `ss -ltnp` and its health check.
- Aftercare: run one-shot jobs under systemd or tmux instead of `&`; set `LimitNOFILE=` only where needed; monitor fd counts and listening ports (`ss -ltnp`) as part of health checks; avoid `kill -9` in scripts and always send SIGTERM first.

## Common mistakes

- Running `kill -9` immediately and corrupting data or leaving stale locks; send SIGTERM and wait first.
- Using `ss -ltnp` without root, seeing no PID, and concluding the port is free or owned by nobody.
- Killing a random process with `pkill -f 8080` (matches the shell command itself) or `fuser -k` without checking `fuser -v` first.
- Expecting a D-state process to die instantly; it only exits after its I/O completes.
- Trying to kill a zombie instead of fixing or restarting its parent.
- Raising `ulimit -n` in one terminal and expecting a systemd service, cron job, or new SSH session to inherit it.
- Treating TIME_WAIT sockets as leaked listeners; they are normal connection teardown and do not block `SO_REUSEADDR` listeners.
- Ignoring an IPv6 `[::]:8080` listener when binding `0.0.0.0:8080` fails.
- Forgetting that closing an SSH session sends SIGHUP to background jobs unless they are disowned, under `nohup`/`setsid`, or managed by systemd.

## Official documentation

- [Linux man-pages](https://www.kernel.org/doc/man-pages/) — official manual pages for system calls, files and tools.
- [Linux kernel documentation](https://docs.kernel.org/) — kernel, cgroup, memory and filesystem reference.
- [systemd documentation](https://systemd.io/) — official systemd units, journal and service documentation.

## Related pages

- [Memory, CPU, Load Average, Swap, and OOM Kills](./memory-cpu-load-swap.md)
- [systemd Services, journald, and Log Locations](./systemd-services-journal.md)
- [Disk Space, Inodes, Mounts, and fstab](./disk-space-inodes-mounts.md)
- [Networking Basics: Interfaces, Routes, DNS, Ports, and Firewalls](./networking-basics.md)
