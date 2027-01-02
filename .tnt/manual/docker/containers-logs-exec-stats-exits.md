---
title: "Containers: Logs, Exec, Stats, Exits, and Resource Limits"
domain: docker
tags: [docker, containers, logs, exec, stats, exit-code, oom, memory-limit, cpu-limit, pids-limit, restart-policy]
symptoms:
  - "container exits immediately / Exited (1) / restart loop / Restarting"
  - "Exited (137) / OOMKilled / killed by out-of-memory"
  - "Exited (127) executable file not found in $PATH"
  - "Exited (126) permission denied / Exited (139) segmentation fault"
  - "OCI runtime exec failed: exec: \"bash\": executable file not found in $PATH"
  - "Error response from daemon: container ... is not running"
  - "docker stats shows high memory / CPU / container uses all host memory"
  - "WARNING: Your kernel does not support swap limit capabilities"
  - "fork: retry: Resource temporarily unavailable (pids limit)"
  - "the input device is not a TTY"
risk: medium
---

# Containers: Logs, Exec, Stats, Exits, and Resource Limits

## When to use

Use this page when a container exits immediately, crash-loops, reports a non-zero exit
code, ignores `docker exec`, floods logs, or consumes too much memory/CPU/PIDs and gets
OOM-killed. It also covers configuring and verifying memory, CPU, and PID limits for
`docker run` and Compose.

## 30-second triage

1. List state, exit code, and restart count:
   ```sh
   docker ps -a --format 'table {{.Names}}\t{{.Image}}\t{{.Status}}\t{{.Ports}}'
   docker inspect --format 'status={{.State.Status}} exit={{.State.ExitCode}} oom={{.State.OOMKilled}} restarts={{.RestartCount}} error={{.State.Error}}' <name>
   ```
   Healthy long-running service: `status=running`, `exit=0`, `oom=false`, `restarts=0`, empty `error`.
2. Read the last logs with timestamps:
   ```sh
   docker logs --tail 80 --timestamps <name> 2>&1 | tail -80
   ```
3. Decision: `oom=true` or exit 137 -> OOM section; exit 127/126/139 -> entrypoint/binary section; exit 1/2 -> application logs; `is not running` -> container already stopped; high CPU/memory -> limits section.

## Stop the bleeding

- Break a crash loop before it fills logs or burns CPU: `docker update --restart=no <name> && docker stop <name>` (or `docker compose stop <service>`). Save evidence first — `docker rm` destroys logs and the writable layer:
  ```sh
  docker logs --timestamps <name> > /tmp/container.log 2>&1
  docker inspect <name> > /tmp/container.inspect.json
  ```
- For an OOM loop, note the limit and current usage before changing anything: `docker stats --no-stream <name>`. Stop the container or raise the limit temporarily; do not disable the OOM killer.
- Never `docker restart` in a tight loop or use `--restart=always` while debugging; use `--restart=on-failure:5` so it stops after repeated failures.
- If a container is filling the disk with logs, truncate rather than delete the active log file (see [disk-cleanup-prune-safety.md](./disk-cleanup-prune-safety.md)).

## Root cause and investigation

### Exit code meanings

| Code | Meaning | Usual cause |
| --- | --- | --- |
| 0 | Clean exit | One-shot job finished; long-running service should not exit 0 |
| 1 | Application error | Unhandled exception, missing config/env, failed migration |
| 2 | Shell/usage error or app-specific | Bad arguments, syntax error in entrypoint |
| 125 | Docker itself failed | Invalid `docker run` flag, daemon error, port/network failure |
| 126 | Command found but not executable | Missing execute bit, permission denied, wrong architecture |
| 127 | Command not found | Typo in `ENTRYPOINT`/`CMD`, binary or interpreter absent from image, `$PATH` issue |
| 134 | SIGABRT (128+6) | Native crash, JVM/Node heap abort, assertion failure |
| 137 | SIGKILL (128+9) | Kernel OOM kill, `docker kill`, `docker stop` timeout, host shutdown |
| 139 | SIGSEGV (128+11) | Segmentation fault (native code, bad library, wrong arch) |
| 143 | SIGTERM (128+15) | Graceful stop via `docker stop` / `docker compose down` |

`125` means the container never started; `137` alone does not prove OOM — check
`State.OOMKilled` and host logs.

### Logs and inspect

```sh
docker logs --tail 200 -t <name>
docker logs --since 15m <name>
docker inspect --format '{{json .State}}' <name> | jq
docker inspect --format 'entrypoint={{json .Config.Entrypoint}} cmd={{json .Config.Cmd}} user={{json .Config.User}} workdir={{json .Config.WorkingDir}}' <name>
docker inspect --format '{{.LogPath}}' <name>
```

`State.Error` explains runtime failures (entrypoint not found, mount failure, port bind
error). If logs are empty, the process likely died before writing to stdout/stderr, or the
app logs to a file inside the container (`docker cp <name>:/var/log/app.log -`). With
`--log-driver=none` or a remote driver, `docker logs` has nothing to show.

### `docker exec` failures

- `Error response from daemon: container <id> is not running` — exec only works on a running container; use `docker start` or debug with a fresh container from the same image.
- `OCI runtime exec failed: exec failed: ... executable file not found in $PATH` — the image has no shell (distroless, `scratch`, slim images). Try `docker exec -it <name> /bin/sh` or `/bin/bash`; if neither exists, use `nsenter` from the host (below).
- `the input device is not a TTY` — add `-T` in scripts/CI (`docker exec -T <name> ...`), or use `-it` interactively.
- Permission denied inside the container — retry with `docker exec -u root -it <name> sh` to diagnose, then fix the image `USER`/ownership properly.

### Why a container exits immediately

Check the image config and try to start a shell in a fresh container:

```sh
docker image inspect <image> --format '{{json .Config.Entrypoint}} {{json .Config.Cmd}} user={{.Config.User}}'
docker run --rm -it --entrypoint sh <image>          # bypasses ENTRYPOINT, keeps image env
```

Common causes:

- **Bad entrypoint/CMD:** typo, relative path not in `PATH`, binary missing, script without execute permission, CRLF line endings (`exec /entrypoint.sh: no such file or directory`), or wrong architecture (`exec format error`). See [builds-context-cache-dockerfile.md](./builds-context-cache-dockerfile.md).
- **Process daemonizes or runs in background:** PID 1 exits and Docker stops the container. Run the process in the foreground (`nginx -g 'daemon off;'`, `postgres` directly, no `&`/`service ... start`).
- **Missing configuration:** required env var, secret, config file, or database not yet reachable. The app exits 1 before logging much.
- **Entrypoint script fails:** runs as non-root and cannot read/write a required path; runs migrations that fail; `set -e` aborts on a missing variable.
- **Port already in use inside the container** (rare, usually host port conflict, see [ports-networks-dns.md](./ports-networks-dns.md)).
- **Read-only root filesystem or tmpfs too small:** app tries to write to `/tmp` or its workdir and fails with `Read-only file system` / `No space left on device`.
- **Wrong user/permissions:** non-root `USER` cannot read the binary/config or bind a privileged port (<1024); use `--cap-add=NET_BIND_SERVICE` or a higher port instead of reverting to root.
- **Healthcheck failures do not stop a container:** `(unhealthy)` is informational unless an orchestrator restarts it. Investigate health logs separately.

### Resource limits, `docker stats`, and OOM

Without limits, a container can consume all host memory and CPU; the kernel OOM killer
then picks a victim by `oom_score`, which may be another container, `dockerd`, or your
shell. With a memory limit, the container's cgroup is killed on breach and reports exit
137 with `OOMKilled=true`.

```sh
docker stats --no-stream
docker stats --no-stream --format 'table {{.Name}}\t{{.CPUPerc}}\t{{.MemUsage}}\t{{.MemPerc}}\t{{.PIDs}}'
```

`MEM USAGE / LIMIT` shows `512MiB / 1GiB` when a limit is set, or `/ 15.5GiB` (host total)
when unlimited. High `MEM%` sustained near 100% predicts OOM; a leak climbs steadily.

Confirm an OOM kill:

```sh
docker inspect --format '{{.State.OOMKilled}} {{.State.ExitCode}}' <name>
docker events --since 1h --filter container=<name> --filter event=oom
dmesg -T | grep -iE 'oom|killed process' | tail -20      # or: journalctl -k | grep -i oom
```

On cgroup v2 (systemd driver), the container's counters are at
`/sys/fs/cgroup/system.slice/docker-<full-id>.scope/memory.events`; `oom_kill 1` confirms
a kill. Distinguish kernel OOM (exit 137, `OOMKilled=true`) from application heap errors
that exit 1/134 (Node `JavaScript heap out of memory`, JVM `OutOfMemoryError`).

## Solutions

### Safe default

1. **Debug with evidence, not restarts.** Save logs and inspect, then reproduce in a fresh interactive container with the same image and env (`docker run --rm -it --entrypoint sh <image>`). For a container that has no shell, enter its namespaces from the host:
   ```sh
   PID=$(docker inspect -f '{{.State.Pid}}' <name>)
   sudo nsenter -t "$PID" -m -u -i -n -p -- /bin/sh
   ```
   This uses host binaries against the container's filesystem and namespaces; it needs root on the host and a running container.

2. **Fix the root cause in the image or config.** Correct `ENTRYPOINT`/`CMD` (prefer exec-form JSON arrays), add missing env/config, run the process in the foreground, fix file ownership with `COPY --chown` and `USER`, and handle dependency startup with retries or Compose healthchecks.

3. **Set explicit limits sized from measurement.** Start with `docker stats` under realistic load, then set memory with 20–25% headroom over steady-state RSS:

   ```sh
   docker run -d --name app \
     --memory 512m --memory-swap 512m \
     --cpus 1.0 --pids-limit 256 \
     --restart unless-stopped \
     app:dev
   ```

   - `--memory 512m --memory-swap 512m` sets hard memory to 512 MiB and disables swap. If `--memory-swap` is omitted, Docker allows swap up to the memory size (total 2x); `-1` means unlimited swap.
   - `--cpus 1.0` limits CPU time (quota); `--cpuset-cpus 0-1` pins to cores instead.
   - `--pids-limit 256` caps processes/threads and prevents fork bombs (`Resource temporarily unavailable`).
   - `--memory-reservation 384m` sets a soft limit used under host memory pressure.

   Compose equivalent (honored by `docker compose up`, no Swarm required):

   ```yaml
   services:
     app:
       image: app:dev
       mem_limit: 512m
       cpus: 1.0
       pids_limit: 256
       # or: deploy.resources.limits: {memory: 512M, cpus: "1.0", pids: 256}
   ```

   Do not set both `mem_limit` and a different `deploy.resources.limits.memory`; Compose rejects conflicting values. Recreate the container (`docker compose up -d --force-recreate`) after changing limits.

4. **Tune runtimes for containers.** JVMs and Node heaps must respect cgroup limits: set `-XX:MaxRAMPercentage=75` (or `-Xmx`) for Java and `--max-old-space-size=<MB>` for Node below the container limit, leaving room for stacks, metaspace, and native memory. A process can hit its own heap limit (exit 1/134) long before the kernel OOM killer.

5. **Restart policy:** `on-failure:5` while stabilizing, `unless-stopped` in production, `no` for one-shot jobs run by a scheduler. Change on a running container with `docker update --restart=unless-stopped <name>`.

### Alternatives and trade-offs

- **Cgroup verification:** `docker exec <name> cat /sys/fs/cgroup/memory.max /sys/fs/cgroup/cpu.max /sys/fs/cgroup/pids.max` (cgroup v2; `max` means unlimited). On cgroup v1 the files are `memory.limit_in_bytes`, `cpu.cfs_quota_us`, `pids.max`. If `--memory` is ignored, the kernel lacks cgroup memory support or you are in rootless mode without cgroup v2 delegation.
- **CPU shares instead of hard cap:** `--cpu-shares 512` only sets relative weight under contention; it does not cap usage. Use `--cpus` when you need a ceiling.
- **Swap warning:** `WARNING: Your kernel does not support swap limit capabilities` means the host kernel lacks memory+swap accounting (often in VMs); memory limits still apply, swap limits do not. Enable with kernel parameters `swapaccount=1`/`cgroup_enable=memory` (cgroup v1) or use cgroup v2.
- **Shared-namespace debug sidecar:** for images without any shell, run a temporary tool container in the target's namespaces: `docker run --rm -it --pid=container:<name> --net=container:<name> --cap-add=SYS_PTRACE busybox sh`. It sees processes and network but not the target's filesystem; remove capabilities after debugging.
- **Avoid `--oom-kill-disable`:** it prevents the kernel from killing a runaway container and can hang the whole host. If you must use it, always pair with a hard `--memory` limit, and never in production.
- **Host OOM protection:** set `--oom-score-adj` higher for critical containers or lower for batch jobs, and reserve memory for the OS and `dockerd`. Host-level OOM kills show in `dmesg` even when container `OOMKilled` is false.
- **One-off vs service:** use `docker run --rm` (or a Compose `run --rm`) for migration/debug jobs; exit code is returned directly to the shell.

## Verify the fix

```sh
docker ps --filter name=<name> --format '{{.Names}} {{.Status}}'
docker inspect --format 'status={{.State.Status}} exit={{.State.ExitCode}} oom={{.State.OOMKilled}} restarts={{.RestartCount}} health={{if .State.Health}}{{.State.Health.Status}}{{else}}none{{end}}' <name>
docker logs --tail 30 <name>
docker stats --no-stream --format 'table {{.Name}}\t{{.CPUPerc}}\t{{.MemUsage}}\t{{.MemPerc}}\t{{.PIDs}}' <name>
docker exec <name> cat /sys/fs/cgroup/memory.max /sys/fs/cgroup/pids.max
```

Passing: the container stays `running` with a stable `RestartCount`, logs show normal
startup, memory stays below the limit with headroom, `oom=false`, health is `healthy` (if
defined), and one-shot jobs exit 0. Re-run the original failing command and confirm the
exit code.

## Rollback and aftercare

- **Revert limits:** recreate the container with previous values (`docker compose up -d --force-recreate`). `docker update --memory ... --cpus ... --restart ...` can change some settings on a running container, but recreate is more predictable.
- **Revert image:** redeploy the previous tag or digest; keep the old tag until the new one is verified.
- **Aftercare:** add healthchecks and startup probes, alert on `OOMKilled`/restart counts, log rotation in `daemon.json` (see [install-daemon-socket-permissions.md](./install-daemon-socket-permissions.md)), and load-test with the limits applied to size them from data rather than guesses.

## Common mistakes

- Running `docker rm -f` before saving logs and inspect output — evidence is gone.
- Using `--restart=always` while debugging so the crash loop hides the first failure.
- Assuming exit 137 always means OOM; it can also be `docker kill`, a stop timeout (`docker stop -t 0`), or host shutdown.
- Raising memory limits repeatedly instead of finding the leak or sizing heap limits.
- Using `--oom-kill-disable` without a memory limit.
- Running `docker exec` against a stopped container, or expecting a shell in a distroless image.
- Testing `docker exec -it` in CI without `-T` (`the input device is not a TTY`).
- Treating `(unhealthy)` as the cause of exit — healthchecks do not stop containers by themselves.
- Debugging permission errors by switching the container to root instead of fixing ownership.

## Official documentation

- [Docker Docs](https://docs.docker.com/) — official engine, CLI, networking, storage and security guides.
- [Docker Compose Docs](https://docs.docker.com/compose/) — Compose file reference and lifecycle commands.
- [Docker Engine security](https://docs.docker.com/engine/security/) — daemon, socket and host hardening guidance.

## Related pages

- [Install, Daemon, Socket Permissions, and Security Basics](./install-daemon-socket-permissions.md)
- [Builds, Context, Cache, and Dockerfile Debugging](./builds-context-cache-dockerfile.md)
- [Ports, Networks, and Container DNS](./ports-networks-dns.md)
- [Volumes, Bind Mounts, and Ownership](./volumes-bind-mounts-ownership.md)
- [Compose Workflows and Troubleshooting](./compose-workflows.md)
- [Disk Space, Cleanup, and Prune Safety](./disk-cleanup-prune-safety.md)
