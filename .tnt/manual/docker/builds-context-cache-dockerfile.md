---
title: Builds, Context, Cache, and Dockerfile Debugging
domain: docker
tags: [docker, build, buildx, buildkit, dockerfile, dockerignore, cache, multi-stage, multi-arch, troubleshooting]
symptoms:
  - "failed to solve: process \"/bin/sh -c ...\" did not complete successfully: exit code: 1"
  - "COPY failed: file not found in build context or excluded by .dockerignore"
  - "failed to compute cache key: failed to calculate checksum of ref ...: not found"
  - "failed to read dockerfile: open Dockerfile: no such file or directory"
  - "ERROR: failed to build: ... no space left on device"
  - "docker: unknown command: docker buildx / legacy builder is deprecated"
  - "exec /docker-entrypoint.sh: no such file or directory / exec format error"
  - "no matching manifest for linux/arm64/v8 in the manifest list entries"
  - "docker build is slow / cache not reused / Sending build context to Docker daemon 2.4GB"
risk: medium
---

# Builds, Context, Cache, and Dockerfile Debugging

## When to use

Use this page when `docker build` or `docker buildx build` fails, sends a huge context,
ignores files, reruns cached steps, fails with architecture or entrypoint errors, or fills
the disk with build cache. Commands assume BuildKit via buildx (`docker buildx version`);
without it, `docker build` uses the deprecated legacy builder and lacks many flags below.

## 30-second triage

1. Check the builder and reproduce with plain output:
   ```sh
   docker buildx version || echo "buildx missing"
   docker build --progress=plain -t app:dev . 2>&1 | tail -60
   ```
   Healthy: `buildx` prints a version and the last lines show either `exporting to image` / `naming to ... done` or the exact failing `RUN` step and exit code.
2. Inspect the files sent and the cache/disk state:
   ```sh
   ls -la Dockerfile .dockerignore 2>/dev/null; du -sh .; docker system df; df -h /var/lib/docker /var/lib/containerd 2>/dev/null
   ```
   A context far larger than the source tree (or `transferring context: 2.4GB`) means `.dockerignore` is missing or wrong. `df` near 100% means disk, not code.
3. Decision: `not found` / `excluded by .dockerignore` -> context section; `did not complete successfully` -> failing step section; every step reruns -> cache section; `exec format error` / `no such file or directory` -> platform or line-ending section; `no space left on device` -> [disk-cleanup-prune-safety.md](./disk-cleanup-prune-safety.md).

## Stop the bleeding

- Keep a last-known-good tag before experimenting so rollback is instant: `docker tag app:dev app:lastgood 2>/dev/null || true`.
- Capture the full log instead of retrying blindly: `docker build --progress=plain -t app:debug . > /tmp/build.log 2>&1; echo "exit=$?"; tail -40 /tmp/build.log`.
- Do not loop `--no-cache` builds on a nearly full disk; check `df -h` and prune only build cache if needed (`docker builder prune --filter until=24h -f`, see [disk-cleanup-prune-safety.md](./disk-cleanup-prune-safety.md)).
- If a base image update broke the build, pin the previous tag or digest in `FROM` to unblock, then debug the newer base separately. Do not delete `.dockerignore` or permanently use `--network=host` to "make it work"; both widen what the build can see.

## Root cause and investigation

### Context and `.dockerignore`

The build context is the path argument (`.` above), not the Dockerfile's directory. `-f sub/Dockerfile .` still sends `.`; use `-f sub/Dockerfile sub` or a narrower context.

```text
COPY failed: file not found in build context or excluded by .dockerignore
failed to compute cache key: failed to calculate checksum of ref ...: /app/dist: not found
```

Check each path:

```sh
ls -la ./dist ./package.json
docker build --progress=plain --target base -t app:ctx . 2>&1 | grep -iE 'transferring context|error'
```

`.dockerignore` is evaluated from the context root, supports `#` comments, `!` negation, and `**` globs. Dockerfile and `.dockerignore` are always sent. Common mistakes: ignoring `dist/` and then `COPY dist/`, ignoring `*.lock` that `npm ci` needs, or excluding a parent directory before a `!` exception (re-include parents too). Check what the build receives with a throwaway stage:

```sh
printf 'FROM busybox\nCOPY . /ctx\nRUN find /ctx -maxdepth 2 | head -50\n' > /tmp/ctx.Dockerfile
docker build -f /tmp/ctx.Dockerfile -t ctx-check . && docker run --rm ctx-check
```

### The failing step

`--progress=plain` prints each `RUN` command and its exit code:

```text
#8 [build 3/5] RUN npm ci
#8 0.412 npm error code EUSAGE
#8 ERROR: process "/bin/sh -c npm ci" did not complete successfully: exit code: 1
```

Reproduce interactively in the previous layer: build a named stage with `docker build --target builder -t app:builder .`, then `docker run --rm -it --entrypoint sh app:builder` and run the failing command by hand. Check `pwd`, `env`, file ownership, and network. For dependency installs, common causes are a missing lockfile in the context, a proxy or private registry credential missing at build time, or no network/DNS (see [ports-networks-dns.md](./ports-networks-dns.md)). Secrets must be mounted with `--mount=type=secret`, not copied.

### Cache is not reused

BuildKit caches each layer by parent layer, exact instruction string, and copied file contents/metadata. Cache misses happen when `COPY . .` runs before dependency install (every source edit invalidates installs), the base tag moved, a `RUN` command or build-arg value changed, copied files or `.dockerignore` changed, or `docker builder prune` / `docker system prune` / BuildKit garbage collection removed the cache. Inspect and compare:

```sh
docker build --progress=plain -t app:dev . 2>&1 | grep -E 'CACHED|RUN|COPY'
docker buildx du 2>/dev/null || docker system df
```

`CACHED` marks reused layers; `docker buildx du --verbose` lists cache records with size and last use. If cache vanishes between CI jobs, the runner is ephemeral; see Alternatives.

### Platform, entrypoint, and line-ending errors

```text
exec /docker-entrypoint.sh: no such file or directory
standard_init_linux.go:228: exec user process caused: exec format error
no matching manifest for linux/arm64/v8 in the manifest list entries
```

- **Wrong architecture:** `docker image inspect app:dev --format '{{.Os}}/{{.Architecture}}'` shows what you built; `docker build --platform linux/amd64 -t app:dev .` targets a platform. Multi-platform `--load` requires the containerd image store (default on Docker 29 fresh installs); otherwise you get `ERROR: docker exporter does not currently support exporting manifest lists` — use `--push`.
- **CRLF in scripts:** `file entrypoint.sh` reports `CRLF line endings`, or `head -1 entrypoint.sh | od -c` shows `\r \n`; the kernel looks for `/bin/sh\r` and reports "no such file or directory". Fix with `RUN sed -i 's/\r$//' /app/entrypoint.sh` or `.gitattributes` `*.sh text eol=lf`, ensure `chmod +x`, or use `ENTRYPOINT ["sh", "/app/entrypoint.sh"]`.
- **Missing interpreter or library:** Alpine uses musl; glibc binaries fail with `Error loading shared library` or `not found`. Build in the same base family as runtime, or use static binaries.

### Disk and network during builds

`no space left on device` during `RUN`, export, or `FROM` pull is a host disk problem; go to [disk-cleanup-prune-safety.md](./disk-cleanup-prune-safety.md). Network failures inside `RUN` (`Could not resolve host`, `Temporary failure in name resolution`, `TLS handshake timeout`) come from the build container's network: configure daemon DNS or proxy, pass `--build-arg HTTP_PROXY=... --build-arg HTTPS_PROXY=... --build-arg NO_PROXY=...`, or set `proxies` in `~/.docker/config.json`. `--network=host` is a quick diagnostic but gives the build full host network access; do not leave it in shared CI.

## Solutions

### Safe default

1. **Ensure buildx is installed** (needed for BuildKit flags and multi-platform):

   ```sh
   docker buildx version || sudo apt-get install -y docker-buildx-plugin
   docker buildx ls
   ```

2. **Write a minimal `.dockerignore`** so the context is small and secrets never enter it:

   ```text
   .git
   .env
   .env.*
   node_modules
   dist
   *.log
   *.pem
   id_rsa*
   ```

   Keep files the build needs (lockfiles, source, config templates). Re-include a file under an ignored directory with `!dist/keep.txt` and `!dist`.

3. **Order the Dockerfile for cache reuse and least privilege.** Copy dependency manifests
   first, install, then copy source; use multi-stage builds; create and switch to a
   non-root user; pin the base image.

   ```dockerfile
   FROM node:24-bookworm-slim AS build
   WORKDIR /app
   COPY package.json package-lock.json ./
   RUN --mount=type=cache,target=/root/.npm npm ci
   COPY . .
   RUN npm run build

   FROM node:24-bookworm-slim
   ENV NODE_ENV=production
   WORKDIR /app
   COPY --from=build /app/package.json /app/package-lock.json ./
   RUN npm ci --omit=dev && npm cache clean --force
   COPY --from=build /app/dist ./dist
   RUN useradd -r -u 10001 app && chown -R app:app /app
   USER app
   CMD ["node", "dist/server.js"]
   ```

   The cache mount persists package downloads across builds without baking them into a layer. Use the same pattern for Go (`/root/.cache/go-build`), pip (`/root/.cache/pip`), Maven (`/root/.m2`), or Cargo.

4. **Debug and rebuild with the right flags.**

   ```sh
   docker build --progress=plain --no-cache-filter build -t app:dev .   # rebuild one stage only
   docker build --pull -t app:dev .                                      # refresh base image
   docker build --no-cache --pull -t app:dev .                           # full clean rebuild
   docker build --target build -t app:build .                            # stop at a stage
   ```

   Prefer `--no-cache-filter <stage>` over full `--no-cache` to keep dependency caches.

### Alternatives and trade-offs

- **CI cache backends** — ephemeral runners lose local cache. Export/import registry cache:
  ```sh
  docker buildx build --push -t registry.example.com/team/app:1.2.3 \
    --cache-from type=registry,ref=registry.example.com/team/app:buildcache \
    --cache-to type=registry,ref=registry.example.com/team/app:buildcache,mode=max .
  ```
  Costs registry storage and push time; `mode=max` caches all stages, `mode=min` only final layers. Inline cache (`--cache-to type=inline`) stores metadata in the image but only for the final stage.

- **Custom docker-container builder for multi-arch** — the default builder loads single-platform images on classic storage. Create a builder and build a manifest list:
  ```sh
  docker buildx create --name multi --driver docker-container --use --bootstrap
  docker buildx build --platform linux/amd64,linux/arm64 -t registry.example.com/team/app:1.2.3 --push .
  ```
  Foreign-architecture builds need emulation (QEMU/binfmt, included in Docker Desktop; on Linux install `qemu-user-static`). Emulation is slow; use it for small images or native arm64 runners. Docker 29 with the containerd image store can `--load` multi-platform builds locally; classic `overlay2` cannot.

- **Build without sending a context** — for Dockerfiles that only download artifacts, a Git URL (`https://github.com/org/repo.git#ref:dir`) or stdin avoids copying a local tree; needs network and a committed `.dockerignore`.

- **Named build contexts** — `docker buildx build --build-context deps=../shared-lib .` with `COPY --from=deps /dist ./dist` shares sibling directories without restructuring repos (BuildKit only).

- **Legacy builder** — only if buildx cannot be installed. It has no cache mounts, no `--progress=plain`, no `--secret`, and no multi-platform output.

## Verify the fix

```sh
docker build --progress=plain -t app:dev . 2>&1 | tail -5
docker image inspect app:dev --format '{{.Os}}/{{.Architecture}} size={{.Size}} user={{.Config.User}}'
docker run --rm app:dev id -u
docker history --no-trunc app:dev | head -20
```

Passing: the build finishes with `naming to ... done` or `exporting to image`, the architecture matches your target, `id -u` prints a non-zero UID, `docker history` shows no secrets or unexpected large layers, the context is small in build output (`transferring context: 2.1MB`), and a no-change rebuild shows `CACHED` for dependency steps.

## Rollback and aftercare

- **Broken new image:** `docker tag app:lastgood app:dev` restores the previous local tag; in a registry, redeploy the previous version tag or digest.
- **Dockerfile regression:** revert the Dockerfile and `.dockerignore` in version control; rebuild with `--pull` if the base changed.
- **Pruned cache:** irreversible but safe; the next build is slower while cache warms. Never prune cache as a first response to a failing build.
- **aftercare:** keep `.dockerignore` next to the Dockerfile, pin base digests, add a CI build with `--progress=plain` on failure, bound build cache (`docker builder prune --filter until=168h -f` or `builder.gc` in `daemon.json`), and monitor disk on build hosts.

## Common mistakes

- `COPY . .` before installing dependencies — every source change reinstalls everything.
- Missing or overly broad `.dockerignore` — gigabytes of `.git`, `node_modules`, and secrets sent to the daemon.
- Using `--no-cache` as a reflex — turns a cache problem into a slow build problem; inspect why the cache missed first.
- `RUN apt-get update` in a separate layer from `apt-get install`, or not cleaning `/var/lib/apt/lists/*`.
- Passing secrets via `ARG`/`ENV`; they remain in image history and layers.
- Assuming `--load` supports multiple platforms on classic `overlay2`, or building on arm64 and deploying to amd64 without `--platform`.
- Debugging a failing `RUN` by guessing instead of running a shell from the previous stage, or leaving `--network=host` in CI builds.

## Official documentation

- [Docker Docs](https://docs.docker.com/) — official engine, CLI, networking, storage and security guides.
- [Docker Compose Docs](https://docs.docker.com/compose/) — Compose file reference and lifecycle commands.
- [Docker Engine security](https://docs.docker.com/engine/security/) — daemon, socket and host hardening guidance.

## Related pages

- [Install, Daemon, Socket Permissions, and Security Basics](./install-daemon-socket-permissions.md)
- [Containers: Logs, Exec, Stats, Exits, and Resource Limits](./containers-logs-exec-stats-exits.md)
- [Images, Registries, Auth, and Pull Limits](./images-registries-auth.md)
- [Disk Space, Cleanup, and Prune Safety](./disk-cleanup-prune-safety.md)
- [Compose Workflows and Troubleshooting](./compose-workflows.md)
