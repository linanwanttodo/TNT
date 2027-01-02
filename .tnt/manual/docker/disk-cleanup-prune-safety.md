---
title: Disk Space, Cleanup, and Prune Safety
domain: docker
tags: [docker, disk, no-space-left, prune, cleanup, build-cache, logs, volumes, containerd, data-root, inodes]
symptoms:
  - "no space left on device"
  - "failed to register layer: ... no space left on device"
  - "write /var/lib/docker/...: no space left on device"
  - "docker build fails with no space left on device"
  - "docker system df shows huge build cache / reclaimable space"
  - "container log file fills the disk"
  - "df shows free space but docker says no space left (inodes)"
  - "docker system prune -a --volumes deleted data"
  - "how to safely reclaim Docker disk space / move Docker data-root"
risk: high
---

# Disk Space, Cleanup, and Prune Safety

## When to use

Use this page when Docker fills the disk (`no space left on device`), when you need to
reclaim space without losing data, when logs or build cache grow without bound, when
inodes are exhausted, or when moving Docker's data directories. Every prune command is
irreversible for the objects it removes; actions are ordered from least to most destructive.

## 30-second triage

1. See what Docker thinks it uses:
   ```sh
   docker system df
   docker system df -v | head -60
   ```
   Columns: `TYPE` (Images, Containers, Local Volumes, Build Cache), `TOTAL`, `ACTIVE`, `SIZE`, `RECLAIMABLE`. Build Cache and Images are usually the largest; `-v` breaks usage down per image, container, volume, and cache record.
2. Check the real filesystems and inodes:
   ```sh
   docker info --format 'root={{.DockerRootDir}} driver={{.Driver}} status={{.DriverStatus}}'
   df -h / /var/lib/docker /var/lib/containerd 2>/dev/null
   df -i / /var/lib/docker /var/lib/containerd 2>/dev/null
   ```
   Healthy: every filesystem below 80% and inode usage well below 100%. On Docker 29 fresh installs with the containerd image store, images/snapshots live under `/var/lib/containerd`, so checking only `/var/lib/docker` is misleading.
3. Decision: dangling images -> `image prune`; build cache -> `builder prune`; stopped containers -> review then remove; logs -> truncate + configure rotation; volumes -> backup first; inode exhaustion -> prune images/cache and reduce file count; chronic shortage -> move data directories or expand disk.

## Stop the bleeding

- **Protect data before any cleanup.** Record state: `docker system df -v > /tmp/docker-df-before.txt`, `docker ps -a --format 'table {{.Names}}\t{{.Image}}\t{{.Status}}'`, `docker volume ls`.
- **DANGER — commands that permanently delete data:**
  - `docker system prune -a --volumes` — removes all stopped containers, unused networks, all images not referenced by a container, unused build cache, and anonymous volumes.
  - `docker volume prune -a` — removes all unused volumes, including named volumes not attached to a container. Plain `docker volume prune` removes only anonymous volumes.
  - `docker compose down -v` — removes named volumes declared in the Compose file plus anonymous volumes.
  - `docker image prune -a` — removes all images not referenced by any container (including stopped containers), such as rollback images.
  - `docker builder prune -a` — wipes the entire build cache, making the next builds cold.
  - `rm -rf /var/lib/docker` or deleting `/var/lib/containerd` — **DANGER**, corrupts the daemon and destroys all containers, images, volumes, and networks.
- Safe emergency relief that does not delete volumes or running containers: `docker builder prune --filter until=24h -f` (cache unused for 24h) and `docker image prune -f` (dangling untagged images only).
- **Truncate a runaway container log instead of deleting it.** Find the largest log and zero it while the container runs: `sudo sh -c 'du -sh /var/lib/docker/containers/*/*-json.log 2>/dev/null | sort -h | tail -5'`, then `sudo truncate -s 0 /var/lib/docker/containers/<id>/<id>-json.log`. Deleting (`rm`) an active log file does not free space while the daemon holds it open and breaks logging for that container.
- If the root filesystem is 100% full and Docker cannot start, free space outside Docker first: `journalctl --disk-usage`, `sudo journalctl --vacuum-size=200M`, package caches, old files in `/tmp`. Do not edit Docker database files by hand.

## Root cause and investigation

### Where the space actually goes

- **Legacy `overlay2`:** everything lives under `/var/lib/docker` (images, containers, volumes, build cache, logs).
- **Containerd image store (Docker 29 default on fresh installs):** images and snapshots live under `/var/lib/containerd`; volumes, metadata, and logs stay under `/var/lib/docker`. It keeps compressed layers plus unpacked snapshots, so images use roughly 25–40% more disk than `overlay2`.
- `docker info --format '{{.Driver}} {{.DriverStatus}}'` shows `overlayfs` + `io.containerd.snapshotter.v1` for the containerd store, or `overlay2` for classic storage.

Break down usage on the host (read-only):

```sh
sudo du -xh --max-depth=1 /var/lib/docker 2>/dev/null | sort -h | tail -12
sudo du -xh --max-depth=1 /var/lib/containerd 2>/dev/null | sort -h | tail -12
docker image ls --format 'table {{.Repository}}\t{{.Tag}}\t{{.ID}}\t{{.Size}}'
docker ps -a --size --format 'table {{.Names}}\t{{.Image}}\t{{.Status}}\t{{.Size}}'
docker volume ls -f dangling=true
docker buildx du 2>/dev/null | head -30        # requires buildx; otherwise use docker system df
```

- `docker ps -a --size` shows each container's writable layer (not volumes). `docker buildx du` lists build cache records (`--verbose` adds the Dockerfile step or mount).
- Dangling images (`docker image ls -f dangling=true`) have `<none>` tags and are leftovers from rebuilds. Volumes are the only category that can hold irreplaceable data; `dangling=true` means "unused", not "safe to delete".

### Container logs

The default `json-file` driver has no size limit unless configured; a noisy app can write tens of gigabytes to `/var/lib/docker/containers/<id>/<id>-json.log`. Inspect with `docker ps -q | xargs -r docker inspect --format '{{.Name}} {{.HostConfig.LogConfig.Type}} {{.LogPath}}'` (`LogPath` is empty for `none`/`journald`). `daemon.json` log options (`max-size`, `max-file`) apply only to containers created after the change; recreate existing containers, or set `logging:` per service in Compose.

### Build cache

BuildKit keeps intermediate layers and cache mounts to speed up builds; `docker system df` shows it as `Build Cache`, often exceeding image usage on build hosts and CI runners. BuildKit runs automatic GC, and you can bound it in `/etc/docker/daemon.json` for the default builder:

```json
{
  "builder": {
    "gc": {
      "enabled": true,
      "defaultKeepStorage": "20GB"
    }
  }
}
```

Validate (`sudo dockerd --validate --config-file=/etc/docker/daemon.json`) and restart Docker. Custom `builder.gc.policy` blocks exist but are fragile; prefer `defaultKeepStorage` plus scheduled bounded prunes. Custom `docker-container` builders ignore `daemon.json` and use their own BuildKit config.

### Inodes and "no space left" with free bytes

`df -h` shows free space but `df -i` shows `IUse% 100%`: the filesystem ran out of inodes, usually from millions of small files in images, layers, or volumes. `no space left on device` and `failed to register layer` happen on both byte and inode exhaustion. Prune unused images/cache, remove small-file volumes after backup, or move Docker to a filesystem with more inodes. `docker system df` reports bytes, not inodes.

### `failed to register layer: ... no space left on device`

The image downloaded but layer extraction failed. Free space (a pull needs roughly 2x the compressed image size transiently), then retry `docker pull`. If a partial image remains, remove it by ID and pull again. Persistent `no such file or directory` or `unexpected EOF` under the data root after disk-full events can indicate a corrupted layer store; restarting Docker usually clears partial state, otherwise remove the affected image and re-pull.

## Solutions

### Safe default

Run cleanup in this order, checking `docker system df` and `df -h` after each step:

1. **Snapshot and back up** what matters: `docker system df -v > /tmp/docker-df-before.txt`, `docker volume ls > /tmp/docker-volumes-before.txt`, and back up critical volumes first (see [volumes-bind-mounts-ownership.md](./volumes-bind-mounts-ownership.md)).
2. **Prune dangling images only** (safe; untagged and unreferenced): `docker image prune -f`.
3. **Trim build cache with a bound** (keeps recent cache): `docker builder prune --filter until=168h -f` or cap size with `docker builder prune --keep-storage=20GB -f` (newer buildx adds `--reserved-space`, `--max-used-space`, `--min-free-space`; check `docker builder prune --help`).
4. **Remove stopped containers after review** (writable-layer data is lost, named volumes kept): list with `docker ps -a --filter status=exited --filter status=created --format 'table {{.Names}}\t{{.Image}}\t{{.Status}}'`, save logs (`docker logs <name> > /tmp/<name>.log`), then `docker rm <specific-container>` or `docker container prune --filter until=72h`.
5. **Prune unused networks** after checking `docker network ls`: `docker network prune -f`.
6. **Remove unused images only after confirming no rollback need:** inspect `docker image ls`, then `docker image prune -a --filter until=336h -f` (unused for 14 days). Prefer deleting specific tags (`docker rmi repo:tag`) when keeping rollback versions.
7. **Volumes — explicit, one at a time, after backup:** `docker volume ls -f dangling=true`, confirm with `docker ps -a --filter volume=<name>`, then `docker volume rm <name>`. Never run `docker volume prune -a` on a host with databases unless every unused volume is backed up.
8. **Fix logs now and prevent recurrence:** `sudo truncate -s 0 /var/lib/docker/containers/<id>/<id>-json.log`; add log rotation to `daemon.json` (`"log-driver": "json-file", "log-opts": {"max-size": "10m", "max-file": "3"}`), validate, restart, and recreate containers. Cap journald with `journalctl --vacuum-size=500M`.
9. **Set a build cache ceiling** with `builder.gc.defaultKeepStorage` in `daemon.json` and schedule bounded prunes for CI runners.

### Alternatives and trade-offs

- **Move Docker's data directories to a larger disk (planned maintenance, not an emergency fix).** Stop Docker first; copying a live layer store on a full disk risks corruption: `sudo systemctl stop docker docker.socket containerd`, `sudo mkdir -p /mnt/big/docker`, `sudo rsync -aHAX --info=progress2 /var/lib/docker/ /mnt/big/docker/`, add `"data-root": "/mnt/big/docker"` to `daemon.json`, validate, `sudo systemctl start docker`, then `docker info --format '{{.DockerRootDir}}'`. With the containerd image store, images/snapshots stay under `/var/lib/containerd` and are **not** moved by `data-root`; move that separately via containerd's config (`/etc/containerd/config.toml`, `root = "/mnt/big/containerd"`) and restart `containerd` and `docker`. Keep the old directories until images, containers, and volumes are verified; rollback is stopping Docker, reverting config, and restarting. Rootless data lives under `~/.local/share/docker`; with the containerd image store, image content may live under `~/.local/share/containerd` (check `du -sh ~/.local/share/*`).
- **Alternative log drivers:** `local` (rotation defaults, efficient), `journald` (centralized with journald limits), `syslog` (ship off-host), or `none` (no logs; avoid in production). Changing the daemon default requires restart and container recreation.
- **Centralized logging:** ship logs to a log collector and keep only a small local buffer; costs infrastructure but removes log growth from Docker hosts.
- **Ephemeral CI runners:** prune at the end of the job (`docker system prune -af --filter until=24h` on a disposable runner only) or discard the runner; persist only the build cache you need via registry cache.
- **Docker Desktop (macOS/Windows):** Docker data lives in a VM disk image with a maximum size. `docker system df` and prune commands free space inside the VM; the host file may not shrink until the disk is compacted from Docker Desktop's settings/troubleshooting tools, or the virtual disk size is increased. Inodes are managed inside the VM.
- **Filesystem snapshots/LVM:** grow the filesystem or add a dedicated volume for `/var/lib/docker` and `/var/lib/containerd`; solves chronic undersizing without changing Docker config.

## Verify the fix

```sh
docker system df
df -h / /var/lib/docker /var/lib/containerd 2>/dev/null
df -i / /var/lib/docker /var/lib/containerd 2>/dev/null
docker ps -a --format 'table {{.Names}}\t{{.Status}}'
docker volume ls
docker run --rm alpine echo "docker ok"
```

Passing: `docker system df` shows reduced sizes with expected objects remaining; filesystems and inodes have healthy headroom (for example >20% free); running services and volumes are intact; `docker run` works; `docker logs` still shows output; and a previously failing `docker pull <image>` completes.

## Rollback and aftercare

- **Prune is irreversible.** Restore deleted volumes from backups (see [volumes-bind-mounts-ownership.md](./volumes-bind-mounts-ownership.md)); re-pull deleted images by tag/digest; rebuild cache by running builds again (slower first build). Do not start databases on empty replacement volumes if the original data was lost — restore first.
- **daemon.json changes:** restore `/etc/docker/daemon.json.bak`, validate, restart Docker, recreate containers for log/DNS settings to take effect.
- **data-root move rollback:** stop Docker, revert `daemon.json` (and containerd `root`), start Docker, confirm old images/containers are visible, then delete the copied data only after verification.
- **Aftercare:** set log rotation before disks fill, configure `builder.gc`, alert on `df -h`/`df -i` thresholds, review `docker system df` monthly, keep backups off the Docker data disk, and size build hosts with separate disks for `/var/lib/docker` and `/var/lib/containerd`.

## Common mistakes

- Running `docker system prune -a --volumes` or `docker volume prune -a` as a habit — silent data loss; same for `docker compose down -v` in scripts.
- Deleting `/var/lib/docker` or `/var/lib/containerd` directly to free space.
- `rm`-ing an active container log instead of truncating it.
- Checking only `/var/lib/docker` on Docker 29 with the containerd image store — the big directory is `/var/lib/containerd`.
- Assuming `docker system prune` removes named volumes (it removes anonymous volumes only with `--volumes`), or that pruning images shrinks build cache.
- Ignoring inode usage when `df -h` shows free bytes.
- Moving the data-root while Docker is running or without moving containerd's store.
- Pruning during active builds or without checking what stopped containers held.

## Official documentation

- [Docker Docs](https://docs.docker.com/) — official engine, CLI, networking, storage and security guides.
- [Docker Compose Docs](https://docs.docker.com/compose/) — Compose file reference and lifecycle commands.
- [Docker Engine security](https://docs.docker.com/engine/security/) — daemon, socket and host hardening guidance.

## Related pages

- [Builds, Context, Cache, and Dockerfile Debugging](./builds-context-cache-dockerfile.md)
- [Volumes, Bind Mounts, and Ownership](./volumes-bind-mounts-ownership.md)
- [Images, Registries, Auth, and Pull Limits](./images-registries-auth.md)
- [Install, Daemon, Socket Permissions, and Security Basics](./install-daemon-socket-permissions.md)
- [Containers: Logs, Exec, Stats, Exits, and Resource Limits](./containers-logs-exec-stats-exits.md)
