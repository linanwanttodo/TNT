---
title: Volumes, Bind Mounts, and Ownership
domain: docker
tags: [docker, volumes, bind-mount, permissions, ownership, uid-gid, selinux, backup, restore, compose-volumes, tmpfs]
symptoms:
  - "touch: cannot touch '/data/file': Permission denied"
  - "mkdir: cannot create directory ...: Permission denied"
  - "chown: changing ownership of ...: Operation not permitted"
  - "Are you trying to mount a directory onto a file (or vice-versa)?"
  - "Read-only file system"
  - "Error response from daemon: remove ...: volume is in use - [container-id]"
  - "bind source path does not exist"
  - "volume data lost after docker compose down -v / docker rm -v / docker volume prune"
  - "SELinux denied access to bind mount on Fedora/RHEL"
risk: high
---

# Volumes, Bind Mounts, and Ownership

## When to use

Use this page to choose between named volumes, bind mounts, and tmpfs; fix `Permission
denied` and ownership errors between host and container; resolve file-vs-directory mount
errors and SELinux denials; back up and restore volume data; and avoid destructive volume
operations. Anything that removes a volume is irreversible without a backup.

## 30-second triage

1. Identify mounts, source paths, and read/write mode:
   ```sh
   docker inspect <c> --format '{{range .Mounts}}{{.Type}} {{.Source}} -> {{.Destination}} rw={{.RW}} {{println}}{{end}}'
   ```
   Healthy: each mount has the expected type/source/destination and `rw=true` where the app must write.
2. Compare the container user with host ownership:
   ```sh
   docker exec <c> id
   ls -lan /host/path
   stat -c '%u:%g %a %n' /host/path
   ```
   If the container UID/GID has no write permission on the host directory (or SELinux labels differ), you have found the cause.
3. Decision: `not a directory` / file-vs-dir -> mount-type section; `Permission denied` -> ownership or SELinux; `Read-only file system` -> `:ro` mount or read-only rootfs; `volume is in use` -> stop/remove the container using it; data loss risk -> stop before any prune/down command.

## Stop the bleeding

- **DANGER — before any of these commands, back up volumes first:** `docker compose down -v`, `docker volume prune -a`, `docker system prune --volumes`, `docker rm -v`, `docker volume rm <name>`, or deleting files under `/var/lib/docker/volumes/`. These delete data permanently. `docker compose down -v` removes named volumes declared in the Compose file and anonymous volumes; `docker volume prune -a` removes all unused volumes including named ones.
- Never run `docker compose down -v` or `docker volume prune -a` from scripts, cron jobs, or "cleanup" aliases on hosts with databases. Plain `docker compose down` (without `-v`) keeps named volumes.
- If a container is writing root-owned files into a bind mount, stop it (`docker stop <c>`) and back up the directory (`sudo tar czf /tmp/data-backup.tgz -C /path data`) before changing ownership. Do **not** `chmod -R 777` to make the error disappear.
- Do not edit files under `/var/lib/docker/volumes/<name>/_data` directly while a container uses them; stop the container or use a helper container so databases do not see torn writes.
- If you just ran a destructive prune, stop using the affected volumes immediately (do not start the database on an empty volume) and restore from backup.

## Root cause and investigation

### Mount types and syntax

- **Named volume** — managed by Docker, stored under `/var/lib/docker/volumes/<name>/_data` (rootful). Best for persistent app and database data. When an empty named volume is mounted over a path that exists in the image, Docker copies the image directory's contents and ownership into the volume on first use.
- **Bind mount** — maps an existing host path into the container. Best for source code and config in development, or host directories you manage. Host ownership and permissions apply directly.
- **Anonymous volume** — created by `-v /data` or `VOLUME /data` in an image; gets a random hash name. It survives `docker rm` unless you pass `-v`, and survives container recreation.
- **tmpfs** — in memory, gone on stop; use for scratch/caches (`--tmpfs /tmp:rw,noexec,nosuid,size=64m`).

`-v` vs `--mount`: `-v ./missing:/data` silently creates a host directory as root; `--mount type=bind,source=./missing,target=/data` fails clearly (`invalid mount config for type "bind": bind source path does not exist`). Prefer `--mount` in scripts and docs. Read-only: `-v "$PWD/nginx.conf:/etc/nginx/nginx.conf:ro"` or `--mount type=bind,source=...,target=...,readonly`.

Compose long syntax makes intent explicit:

```yaml
services:
  app:
    volumes:
      - type: volume
        source: appdata
        target: /data
      - type: bind
        source: ./config
        target: /etc/app/config
        read_only: true
volumes:
  appdata:
```

Top-level `volumes:` declares named volumes; `external: true` uses an existing volume without creating or deleting it; `name:` overrides the project-prefixed name. Compose `down -v` removes declared named volumes and anonymous volumes attached to service containers, but never bind mounts or external volumes.

### File vs directory mismatch

```text
Error response from daemon: failed to create task for container: ... mounting ".../nginx.conf" to rootfs at "/etc/nginx/nginx.conf": ... not a directory: Are you trying to mount a directory onto a file (or vice-versa)? Check if the specified host path exists and is the expected type.
```

Cause: the host path is a directory while the container target is a file (often because a previous `-v ./nginx.conf:...` created `nginx.conf/` as a directory), or the reverse. Inspect with `ls -ld ./nginx.conf`. Fix the host path (remove the accidental empty directory, create the file), then `docker rm` the `Created`/failed container and recreate. `--mount type=bind` reports missing source files instead of creating directories.

### Ownership and UID/GID mismatches

Container users are numeric UID/GID inside the container's user namespace. With rootful Docker and no `userns-remap`, UID 1000 in the container is host UID 1000. Root in the container is host root. Symptoms:

- `touch: cannot touch '/data/file': Permission denied` — container UID lacks write access to the host directory (common with bind mounts owned by your host user and an image running as uid 1000/999/`node`/`postgres`).
- `chown: changing ownership of '/app': Operation not permitted` — a non-root `USER` in a Dockerfile or runtime tries to `chown`; only root (with `CAP_CHOWN`) can. Do chown as root before switching user, or use `COPY --chown=app:app`.
- `EACCES` reading mounted config — file mode `600` owned by host root or your user, unreadable by the container user.
- Named volumes usually avoid this because Docker copies ownership from the image path on first mount; bind mounts do not copy ownership.

Diagnose precisely:

```sh
docker exec <c> sh -c 'id; ls -lan /data; touch /data/.probe && echo writable || echo NOT-writable'
docker image inspect <image> --format 'user={{.Config.User}}'
docker top <c> -eo user,pid,args
```

SELinux hosts (Fedora, RHEL, CentOS, Rocky): check `getenforce` and `ls -Z /host/path`. A bind mount labeled `user_home_t` is denied to container processes running as `container_t`; the app sees `Permission denied` even when Unix modes allow it. Confirm with `sudo ausearch -m avc -ts recent | tail`. Fix with `:z` (shared label) or `:Z` (private label, relabels the directory for exclusive container use):

```sh
docker run --rm -v "$PWD/data:/data:Z" alpine touch /data/test
```

`:Z` changes host SELinux labels; do not use it on a directory shared with host services or other containers. `chcon -Rt container_file_t ./data` is the persistent-label alternative.

Rootless Docker: container UID 0 maps to your host user, and other container UIDs map into your subordinate range (100000+). Host files owned by your user appear owned by root inside the container and are writable; files created inside as non-root map to high host UIDs. This often eliminates bind-mount friction but changes what `ls -l` shows on the host.

### Volume in use and orphaned volumes

```text
Error response from daemon: remove appdata: volume is in use - [3f2c...]
```

Find and stop the user: `docker ps -a --filter volume=appdata --format 'table {{.Names}}\t{{.Status}}'`. A stopped container still references its volumes; remove the container (`docker rm <name>`) if it is disposable. Anonymous volumes left behind by removed containers show as 64-hex names in `docker volume ls -f dangling=true`; verify before removing.

### Backup and restore

Back up a named volume from a helper container (runs as root inside, so file ownership is preserved):

```sh
docker run --rm \
  -v appdata:/from:ro \
  -v "$PWD":/backup \
  alpine tar czf "/backup/appdata-$(date +%Y%m%d-%H%M%S).tgz" -C /from .
```

List and verify the archive before trusting it: `tar tzf appdata-*.tgz | head`. For databases, prefer logical dumps (`pg_dump`, `mysqldump`) over raw file copies for consistency; if you copy files, stop the database or use its snapshot mechanism.

Restore into a fresh volume (create it first with `docker volume create appdata-restore`), then swap the volume name in Compose or reattach:

```sh
docker run --rm \
  -v appdata-restore:/to \
  -v "$PWD":/backup:ro \
  alpine sh -c 'cd /to && tar xzf /backup/appdata-YYYYMMDD-HHMMSS.tgz'
docker run --rm -v appdata-restore:/data alpine ls -lan /data
```

Restoring with root in the helper preserves numeric ownership from the archive. A bind mount backup uses the same tar pattern with the host path as source; on the host use `sudo tar --numeric-owner -czf backup.tgz -C /path data` when root-owned files matter.

## Solutions

### Safe default

1. **Pick the right mount type.** Named volume for database/app state, bind mount for source/config, tmpfs for scratch. Avoid bind-mounting single files that editors replace atomically (vim's rename breaks the inode; the container keeps reading the old content) — mount a directory or restart the container after edits.

2. **Match container UID/GID to host ownership for bind mounts.** Pick one approach per service:
   - Run as your host user for development: `docker run --rm -u "$(id -u):$(id -g)" -v "$PWD:/work" -w /work node:24 npm test`. Caveat: the app may expect a passwd entry/home directory; add `-e HOME=/tmp` or use an image with a matching user.
   - Build the image with a fixed UID/GID and `COPY --chown`, then `USER`:
     ```dockerfile
     RUN groupadd -g 10001 app && useradd -r -u 10001 -g app app
     COPY --chown=app:app . /app
     WORKDIR /app
     USER app
     ```
     Then `sudo chown -R 10001:10001 ./data` once on the host (or `setfacl -R -m u:10001:rwX ./data` to grant access without changing the owner).
   - Use a named volume so Docker initializes ownership from the image directory, avoiding host UID differences entirely.

3. **Fix SELinux with the narrowest label.** Use `:z` for a directory shared between containers, `:Z` for a directory exclusive to one container; verify with `ls -Z` and `docker exec <c> touch /data/probe`.

4. **Back up before every destructive operation.** Run the tar backup above, test the archive listing, and only then remove volumes or run `down -v`. Keep backups outside the Docker data root and off the host for production data.

5. **Remove volumes explicitly and one at a time.** Confirm no container uses it (`docker ps -a --filter volume=<name>`), then `docker volume rm <name>`. Use `docker volume ls -f dangling=true` to review candidates; never bulk-prune named volumes blindly.

### Alternatives and trade-offs

- **Init/permission-fix step at startup:** run the container entrypoint as root briefly to `chown` the volume, then drop privileges with `gosu`/`su-exec` (`exec gosu app "$@"`). Convenient for databases and images that need root for setup; requires `gosu`/`su-exec` in the image and careful signal handling.
- **Supplemental groups and ACLs:** `--group-add <gid>` lets a non-root container access a group-writable host directory without changing its primary UID; `setfacl` grants a specific UID access without broad `chmod`. Both preserve least privilege better than `chmod 777`.
- **Copy files instead of bind-mounting them:** `docker cp ./config.yml <c>:/etc/app/config.yml` or `docker compose cp` for one-off config injection. Avoids inode and SELinux issues; changes do not propagate live.
- **Rootless Docker:** container root maps to your host user, so many bind-mount ownership errors disappear. Trade-offs: subuid mapping, slower I/O, port <1024 limitations (see [install-daemon-socket-permissions.md](./install-daemon-socket-permissions.md)).
- **Bind propagation:** `:rshared`/`:rslave` only matters when a bind mount itself contains host mounts that must propagate into the container. Rarely needed and unsupported on Docker Desktop.
- **macOS/Windows Docker Desktop:** file sharing is mediated by the VM (VirtioFS on macOS); Unix UID/GID modes are largely ignored for bind mounts, `chmod` often has no effect, and only shared paths are visible. Performance is better for named volumes than for bind-mounted `node_modules`-style directories. Windows paths need forward slashes or `${PWD}` in Git Bash; use `MSYS_NO_PATHCONV=1` if a path is mangled.

## Verify the fix

```sh
docker exec <c> sh -c 'id; touch /data/.write-test && rm /data/.write-test && echo WRITE_OK'
docker inspect <c> --format '{{range .Mounts}}{{.Type}} {{.Source}} -> {{.Destination}} rw={{.RW}} {{println}}{{end}}'
docker compose restart app && docker compose exec app ls -lan /data
docker run --rm -v appdata-restore:/data alpine ls -lan /data
```

Passing: the write probe prints `WRITE_OK`, mount flags show `rw=true` where required
(`rw=false` only for intentional read-only config), data survives a container
recreate/restart, and restored volume contents match the backup's ownership and files.
For SELinux, `ls -Z` shows `container_file_t` on the mounted path and no new AVC denials.

## Rollback and aftercare

- **Ownership change:** revert with `sudo chown -R <old-owner>:<old-group> <path>` from the backup notes; `restorecon -Rv <path>` restores default SELinux labels after `:Z` experiments.
- **Volume restore:** if data was damaged, stop containers using the volume, restore from the verified tar archive into a fresh volume, then repoint Compose/`docker run` to it and start.
- **Removed volume:** without a backup, recovery is only possible from filesystem snapshots/backups of `/var/lib/docker/volumes`; stop writing to the disk to avoid overwriting freed blocks.
- **Aftercare:** schedule backups (and test restores), avoid `down -v` in automation, document each volume's purpose and backup owner, set Compose `name:`/`external:` deliberately, and keep log/data volumes off the root disk when possible.

## Common mistakes

- `chmod -R 777` on a bind mount — hides the UID mismatch and weakens host security.
- Running `docker compose down -v` as routine cleanup — deletes named database volumes.
- Deleting `/var/lib/docker/volumes` or its `_data` contents — corrupts Docker metadata and loses data.
- Mounting a missing host file with `-v` — Docker creates a root-owned directory, then the next run fails with "Are you trying to mount a directory onto a file".
- Backing up a live database by copying `_data` files — produces inconsistent backups.
- Editing bind-mounted single files in an editor that replaces the inode — the container silently keeps old config.
- Using `:Z` on a shared host directory — breaks SELinux access for host services and other containers.
- Forgetting `-v` on throwaway `docker run -v /data` containers — anonymous volumes accumulate and consume disk.
- Assuming macOS/Windows bind mounts enforce Linux ownership the way Linux hosts do.

## Official documentation

- [Docker Docs](https://docs.docker.com/) — official engine, CLI, networking, storage and security guides.
- [Docker Compose Docs](https://docs.docker.com/compose/) — Compose file reference and lifecycle commands.
- [Docker Engine security](https://docs.docker.com/engine/security/) — daemon, socket and host hardening guidance.

## Related pages

- [Disk Space, Cleanup, and Prune Safety](./disk-cleanup-prune-safety.md)
- [Compose Workflows and Troubleshooting](./compose-workflows.md)
- [Containers: Logs, Exec, Stats, Exits, and Resource Limits](./containers-logs-exec-stats-exits.md)
- [Install, Daemon, Socket Permissions, and Security Basics](./install-daemon-socket-permissions.md)
