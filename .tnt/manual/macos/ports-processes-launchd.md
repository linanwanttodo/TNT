---
title: "Ports, Processes, launchd, and Docker/OrbStack"
domain: macos
tags: [macos, ports, lsof, processes, kill, launchd, launchctl, brew-services, docker, orbstack, logs]
symptoms:
  - "EADDRINUSE or Address already in use when starting a dev server"
  - "Port 5000 is in use by ControlCenter or AirPlay Receiver"
  - "a process ignores Ctrl-C or kill and will not exit"
  - "a launchd agent or daemon does not start, exits immediately, or keeps restarting"
  - "Bootstrap failed: 5: Input/output error or Load failed: 5: Input/output error"
  - "Docker or OrbStack container port is not reachable or host port is occupied"
  - "Cannot connect to the Docker daemon at unix:///var/run/docker.sock"
risk: medium
---

# Ports, Processes, launchd, and Docker/OrbStack

## When to use

A local server cannot bind a port, a process will not stop, a background launchd job misbehaves, or Docker/OrbStack networking is broken on macOS. This page covers `lsof`, `ps`, signals, AirPlay Receiver on port 5000, `launchctl` agents and daemons, unified logs, and Docker/OrbStack port checks. For disk cleanup from container data, see [disk-apfs-uninstall-cleanup.md](./disk-apfs-uninstall-cleanup.md).

## 30-second triage

1. Find the process holding the port:
   ```sh
   lsof -nP -iTCP:3000 -sTCP:LISTEN
   lsof -nP -i :3000
   ```
   Expected: columns `COMMAND PID USER FD TYPE DEVICE SIZE/OFF NODE NAME`, for example `node 12345 lin 23u IPv6 0x... 0t0 TCP *:3000 (LISTEN)`. No output means no process is listening on that port (check UDP with the second command).
2. Identify the process before touching it:
   ```sh
   ps -p <PID> -o pid,ppid,user,%cpu,%mem,etime,command
   ```
   Expected: one row with the full command line and parent PID. Confirm it is your dev server or a known service, not a system daemon.
3. Decide the branch:
   - Port 5000 held by `ControlCe`: AirPlay Receiver; change port or disable the receiver below.
   - Normal dev process: stop gracefully with `kill -TERM <PID>`.
   - launchd job: use `launchctl print`, `plutil -lint`, and the unified log.
   - Docker/OrbStack: check `docker ps`, `docker context ls`, and the published host port.

## Stop the bleeding

Pause or stop the misbehaving process without destroying evidence or data:

```sh
kill -STOP <PID>          # pause a runaway process; resume with: kill -CONT <PID>
kill -TERM <PID>          # polite stop; allows cleanup handlers to run
ps -p <PID> -o pid,state,etime,command
```

Expected: `kill -TERM` makes the process exit within a few seconds; `ps -p <PID>` then prints no row. `kill -STOP` changes state to `T`; use it only to freeze a runaway job temporarily.

**DANGER**: `kill -KILL <PID>` (SIGKILL) cannot be caught; the process dies immediately, may leave lock files or unsaved data, and database corruption is possible. Use it only after `kill -TERM` failed and after confirming the exact PID. Never use `killall -9` or `pkill -9` on a broad name; it can kill unrelated processes and system helpers.

For launchd, stop the job through `launchctl` instead of killing its PID repeatedly; otherwise `KeepAlive` restarts it:

```sh
launchctl bootout gui/$(id -u)/com.example.agent 2>/dev/null || true
```

For Docker/OrbStack, stop the single container or compose project rather than killing the VM/backend:

```sh
docker stop <container>
docker compose down
```

Expected: `docker ps` no longer lists the container. **DANGER**: `docker compose down --volumes` deletes named volumes and their data; do not add `--volumes` unless you intend to erase the project's database/cache.

## Root cause and investigation

### Ports and processes

```sh
lsof -nP -iTCP -sTCP:LISTEN
lsof -nP -iTCP:5000 -sTCP:LISTEN
ps -Ao pid,ppid,%cpu,%mem,etime,command | sort -k3 -nr | head -15
top -l 1 -o cpu -n 10
```

- `lsof` shows IPv4 and IPv6 listeners. `EADDRINUSE` on `:::3000` means an IPv6 (possibly dual-stack) listener owns the port; the matching `lsof` line has `IPv6` and `*:3000`.
- `ControlCe` (ControlCenter) listening on port 5000 or 7000 is macOS AirPlay Receiver, not your app. Disable it in System Settings → General → AirDrop & Handoff (wording varies by macOS version) → **AirPlay Receiver**, or run your service on another port.
- A process that will not die may be in uninterruptible kernel I/O (`state D`), stuck in a debugger, or protected by SIP. Check `ps -p <PID> -o pid,state,command` and `sample <PID> 2 -file /tmp/sample.txt` (the sample can take a few seconds). **DANGER**: `sudo kill -9` on a system process can destabilize the machine; only target a PID you identified as your own process.
- Ports below 1024 normally require root. Do not start a dev server with `sudo npm run dev`; use a high port (3000/8080) or a local reverse proxy, and keep `sudo` for system daemons only.
- Check a listener from the client side:
  ```sh
  nc -vz 127.0.0.1 3000
  curl -v --max-time 3 http://127.0.0.1:3000/
  ```
  Expected: `nc` prints `succeeded!`; `curl` prints HTTP headers or a clear connection error.

### launchd agents and daemons

Paths and domains:

- `~/Library/LaunchAgents/*.plist`: per-user agents, loaded in `gui/$(id -u)` for the logged-in user.
- `/Library/LaunchAgents/*.plist`: agents for all users; `/Library/LaunchDaemons/*.plist`: root daemons in the `system` domain.
- `/System/Library/LaunchAgents` and `/System/Library/LaunchDaemons`: Apple jobs; never edit them.

Inspect state and syntax:

```sh
plutil -lint ~/Library/LaunchAgents/com.example.agent.plist
plutil -p ~/Library/LaunchAgents/com.example.agent.plist | head -40
launchctl list | grep -i com.example || true
launchctl print gui/$(id -u)/com.example.agent
launchctl print-disabled gui/$(id -u) | grep -i com.example || true
```

Expected: `plutil -lint` prints `... OK`; `launchctl list` columns are `PID Status Label` (PID `-` means not running; Status is the last exit code); `launchctl print` shows `state = running` or `not running`, `path =`, `program =`, `stdout path =`, `stderr path =`, `runs =`, and `last exit code =`. A non-zero `last exit code` or rapidly increasing `runs` points to a crash loop.

Common launchd failures:

- `Bootstrap failed: 5: Input/output error` or `Load failed: 5: Input/output error`: the service is already loaded, the plist is invalid, or the label/path is wrong. Check `launchctl print` first; if loaded, `bootout` before `bootstrap`. Validate with `plutil -lint`.
- `KeepAlive` set to `true` with a script that exits immediately: launchd restarts it forever. Check `StandardOutPath`/`StandardErrorPath` and `log show`; fix the program or remove `KeepAlive` while debugging.
- Wrong interpreter or PATH: launchd does not read `~/.zshrc` or `~/.zprofile`. Use absolute paths in `ProgramArguments` (for example `/opt/homebrew/bin/node`), and set `EnvironmentVariables` in the plist when needed.
- File permissions: user agents should be owned by the user and not writable by group/others (`chmod 644`); system daemons must be owned by `root:wheel` with mode `644`. An agent in `/Library/LaunchDaemons` loaded into the wrong domain fails.
- Program exits with status 78 (`EX_CONFIG`), 126/127 (not executable/not found), or 1: inspect the error log and test the exact command manually with the same working directory and environment.

### Logs and exit codes

```sh
log show --last 10m --predicate 'process == "com.example.agent"' --style compact
log show --last 10m --predicate 'eventMessage CONTAINS[c] "com.example.agent"' --style compact
log stream --predicate 'process == "com.example.agent"' --style compact
```

Expected: timestamped log lines. If the plist defines `StandardOutPath` and `StandardErrorPath`, read those files directly (`tail -n 50 /path/to/agent.err.log`). Also check `~/Library/Logs/`, `/Library/Logs/`, and `/var/log/system.log`. Launchd itself logs job lifecycle messages under `launchd`; `log show` may redact some fields without appropriate privileges.

### Docker and OrbStack

```sh
docker context ls
docker info 2>&1 | head -25
docker ps --format 'table {{.Names}}\t{{.Status}}\t{{.Ports}}'
docker compose ps
docker port <container>
```

- `Cannot connect to the Docker daemon at unix:///var/run/docker.sock`: the Docker-compatible VM/daemon is not running or `docker context` points at the wrong endpoint. Start Docker Desktop or OrbStack, or run `orb start`; check `docker context ls` and select the right context with `docker context use <name>`.
- `docker ps` port mapping such as `0.0.0.0:3000->3000/tcp` shows the host port. If `lsof -nP -iTCP:3000 -sTCP:LISTEN` shows a host process instead of `com.docker`, `docker`, or `OrbStack`, stop the host process or change the published port (`-p 3001:3000`).
- Container port unreachable from the Mac: confirm the service inside the container listens on `0.0.0.0`, not only `127.0.0.1`; check `docker logs <container>`; ensure the compose `ports:` mapping matches the container port; use `curl -v http://127.0.0.1:<host-port>/`.
- OrbStack health: `orb status` expected `Running`; `orb start` / `orb stop` control its VM. `docker context ls` should show an OrbStack context when installed; switching between Docker Desktop and OrbStack uses `docker context use` and requires the chosen runtime to be running.
- Do not run `sudo dockerd` on macOS; Docker/OrbStack runs Linux containers inside a VM, not as a host daemon. For VM resource pressure, inspect `docker stats --no-stream` and see the disk page for safe cleanup.

## Solutions

### Safe default

For a host port conflict, stop the owning process gracefully or change your app's port:

```sh
lsof -nP -iTCP:3000 -sTCP:LISTEN
kill -TERM <PID>
# Or pick another port, for example:
PORT=3001 npm run dev
```

Expected: `lsof -nP -iTCP:3000 -sTCP:LISTEN` is empty and the new server prints `http://localhost:3001`. If the owner is `ControlCe` on port 5000, disable AirPlay Receiver in System Settings or run on another port; do not kill `ControlCe`.

For launchd, install/reload with modern `bootstrap`/`bootout` and keep plists minimal and valid:

```sh
# Validate first
plutil -lint ~/Library/LaunchAgents/com.example.agent.plist

# Reload an edited agent
launchctl bootout gui/$(id -u)/com.example.agent 2>/dev/null || true
launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/com.example.agent.plist

# Restart a loaded job without reloading the plist
launchctl kickstart -k gui/$(id -u)/com.example.agent
launchctl print gui/$(id -u)/com.example.agent | grep -E 'state =|runs =|last exit code'
```

Expected: `bootstrap` returns without output; `launchctl print` shows `state = running` and `last exit code = 0`; `launchctl list` shows a numeric PID and `0` status. A minimal agent plist needs `Label`, `ProgramArguments` with absolute paths, and log paths:

```xml
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>Label</key><string>com.example.agent</string>
  <key>ProgramArguments</key><array><string>/opt/homebrew/bin/node</string><string>/Users/you/app/server.js</string></array>
  <key>RunAtLoad</key><true/>
  <key>StandardOutPath</key><string>/Users/you/Library/Logs/com.example.agent.out.log</string>
  <key>StandardErrorPath</key><string>/Users/you/Library/Logs/com.example.agent.err.log</string>
</dict></plist>
```

For system daemons, use the `system` domain and root ownership:

```sh
# DANGER: verify the plist, program, and paths first; a bad root daemon runs at boot.
sudo launchctl bootout system/com.example.daemon 2>/dev/null || true
sudo launchctl bootstrap system /Library/LaunchDaemons/com.example.daemon.plist
sudo launchctl print system/com.example.daemon | grep -E 'state =|last exit code'
```

For Docker/OrbStack, use compose lifecycle and explicit host ports:

```sh
docker compose down
docker compose up -d
docker compose ps
curl -v --max-time 3 http://127.0.0.1:3000/
```

Expected: `docker compose ps` shows the service `running`/`Up` with the intended ports, and `curl` gets an HTTP response. If the port is occupied, edit the compose `ports:` mapping (for example `"3001:3000"`) and bring the project up again.

### Alternatives and trade-offs

- **`launchctl load -w` / `unload`**: legacy subcommands still work on some systems but are deprecated in favor of `bootstrap`/`bootout` and `enable`/`disable`. Use `bootstrap`/`bootout` for new work; legacy `load` can return confusing errors when a job is already loaded.
- **`brew services`**: convenient for Homebrew formulae: `brew services list`, `brew services restart <formula>`, `brew services stop <formula>`, `brew services cleanup`. It writes a launch agent for you, so it is less flexible than a custom plist and only applies to Homebrew-installed services.
- **`launchctl kickstart -k` vs bootout/bootstrap**: `kickstart -k` restarts a running job quickly but does not reload an edited plist; `bootout` + `bootstrap` reloads configuration. Use the latter after changing plist keys.
- **Pause instead of kill**: `kill -STOP <PID>` freezes a runaway job for inspection and `kill -CONT <PID>` resumes it. Trade-off: a stopped process holds memory, ports, and locks.
- **Run the service in a container** instead of a host launchd job: easier isolation and cleanup, but requires Docker Desktop/OrbStack to be running and adds VM memory/disk overhead.
- **Switch Docker contexts**: use Docker Desktop for its UI/integration or OrbStack for lighter VM overhead; both can coexist but only one should own the active Docker context at a time. Check with `docker context ls` before debugging "missing" containers.

## Verify the fix

```sh
lsof -nP -iTCP:3000 -sTCP:LISTEN || echo "port 3000 free"
nc -vz 127.0.0.1 3000
curl -v --max-time 3 http://127.0.0.1:3000/ 2>&1 | head -15
launchctl print gui/$(id -u)/com.example.agent | grep -E 'state =|runs =|last exit code'
log show --last 5m --predicate 'process == "com.example.agent"' --style compact | tail -20
docker ps --format 'table {{.Names}}\t{{.Status}}\t{{.Ports}}'
docker info >/dev/null 2>&1 && echo "docker daemon reachable"
```

Expected: the port is owned by the intended process or free; `nc` prints `succeeded!`; `curl` returns HTTP headers; launchd shows `state = running` with a stable `runs` count and `last exit code = 0`; logs show no repeating crash; `docker ps` lists the container with the expected port mapping; Docker daemon is reachable.

## Rollback and aftercare

- Stop a launch agent and prevent it starting at next login: `launchctl bootout gui/$(id -u)/com.example.agent`, then move the plist out of `~/Library/LaunchAgents/` (or `launchctl disable gui/$(id -u)/com.example.agent`). For a system daemon: `sudo launchctl bootout system/com.example.daemon` and remove the plist from `/Library/LaunchDaemons/` only if you own it.
- To restore an edited plist, keep a copy before editing (`cp plist plist.bak`) and bootout/bootstrap after restoring.
- Re-enable a disabled service with `launchctl enable gui/$(id -u)/com.example.agent`; check `launchctl print-disabled gui/$(id -u)`.
- If you changed a dev server port, revert the environment variable or config file; keep `.env` out of git.
- After killing a process with SIGKILL, check for stale PID/lock files and remove only those owned by your project; do not delete system lock files.
- Docker/OrbStack: `docker compose down` cleans containers/networks without deleting named volumes; if containers are gone but disk is still full, see [disk-apfs-uninstall-cleanup.md](./disk-apfs-uninstall-cleanup.md).

## Common mistakes

- Running `sudo kill -9` or `killall -9 node` without checking the PID; you can kill an unrelated project or system helper.
- Killing `ControlCe` or assuming port 5000 is always free; AirPlay Receiver owns it until disabled in settings.
- Using `launchctl load` on a plist that is already loaded, or bootstrapping without `bootout` after editing; `Bootstrap failed: 5` is often "already loaded" or invalid plist.
- Writing relative paths or relying on shell aliases in a launchd plist; launchd has no shell profile or interactive PATH.
- Leaving `KeepAlive` enabled while testing a broken script, creating a tight crash loop.
- Running `sudo npm run dev` to bind port 80, leaving root-owned files in the project.
- Running `sudo dockerd` on macOS or editing Docker/OrbStack VM disks manually; use the app's controls and `docker` commands.
- Using `docker compose down --volumes` as a casual restart; it erases named volumes.

## Official documentation

- [Apple: System Startup Programming Topics](https://developer.apple.com/library/archive/documentation/MacOSX/Conceptual/BPSystemStartup/Chapters/Introduction.html) — launchd architecture, domains, agents, and daemons.
- [Apple: Creating Launchd Jobs](https://developer.apple.com/library/archive/documentation/MacOSX/Conceptual/BPSystemStartup/Chapters/CreatingLaunchdJobs.html) — plist keys, loading jobs, and debugging launchd services.
- [Docker Docs: Install Docker Desktop on Mac](https://docs.docker.com/desktop/setup/install/mac-install/) — official macOS requirements, installation, and VM/port behavior.
- [OrbStack Docs](https://docs.orbstack.dev/) — official CLI (`orb`), Docker context, and macOS integration reference.

## Related pages

- [Permissions, Privacy (TCC), Gatekeeper, and Quarantine](./permissions-privacy-gatekeeper.md)
- [Disk, APFS, Uninstall Leftovers, and Performance Cleanup](./disk-apfs-uninstall-cleanup.md)
- [Homebrew and Apple Silicon vs Rosetta](./homebrew-and-architecture.md)
- [macOS Manual Index](./INDEX.md)
