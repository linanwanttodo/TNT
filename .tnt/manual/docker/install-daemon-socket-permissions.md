---
title: Install, Daemon, Socket Permissions, and Security Basics
domain: docker
tags: [docker, install, daemon, docker-socket, permissions, docker-group, rootless, daemon-json, systemd, security]
symptoms:
  - "permission denied while trying to connect to the Docker daemon socket at unix:///var/run/docker.sock"
  - "Got permission denied while trying to connect to the Docker daemon socket"
  - "Cannot connect to the Docker daemon at unix:///var/run/docker.sock. Is the docker daemon running?"
  - "WARNING: Error loading config file: /home/<user>/.docker/config.json: permission denied"
  - "docker: 'compose' is not a docker command"
  - "docker: unknown command: docker buildx"
  - "Error response from daemon: client version 1.43 is too old. Minimum supported API version is 1.44"
  - "dockerd fails to start after editing /etc/docker/daemon.json"
  - "user added to docker group but still gets permission denied"
  - "how to harden Docker / rootless Docker / docker group root equivalent"
risk: medium
---

# Install, Daemon, Socket Permissions, and Security Basics

## When to use

Use this page for a fresh Docker Engine install on Linux, a daemon that will not start or
cannot be reached, `permission denied` on the Docker socket, missing Compose or buildx
plugins, rootless mode, and the baseline security checklist for a Docker host and its
containers. Covers Docker Engine 29.x and Compose v2; Docker Desktop is noted where it differs.

## 30-second triage

1. Check that client and daemon both answer: `docker version`. Healthy output has both `Client:` and `Server:` sections. `Cannot connect to the Docker daemon` means the daemon is stopped, unreachable, or your client points at the wrong endpoint.
2. Check socket ownership, groups, and endpoint:
   ```sh
   ls -l /var/run/docker.sock; id -nG; echo "DOCKER_HOST=${DOCKER_HOST:-unset}"; docker context ls
   ```
   Healthy: socket is `srw-rw---- root docker`, `id -nG` includes `docker` (or you use the rootless socket), `DOCKER_HOST` is unset, and the active context is expected.
3. Decision: daemon down or config error -> investigation; socket permission -> Safe default; shared host or stronger isolation -> rootless; missing plugin -> Safe default step 1; hardening review -> security checklist.

## Stop the bleeding

- **Never** `chmod 666 /var/run/docker.sock` or run `--privileged` containers as a "fix". The socket is root-equivalent. Restore tight permissions if someone widened them: `sudo chown root:docker /var/run/docker.sock && sudo chmod 660 /var/run/docker.sock`.
- If the daemon stopped starting after a `daemon.json` edit, restore the backup first, then inspect:
  ```sh
  sudo cp /etc/docker/daemon.json.bak /etc/docker/daemon.json
  sudo dockerd --validate --config-file=/etc/docker/daemon.json
  sudo systemctl restart docker
  ```
- If an unauthenticated TCP daemon listens on 2375, treat the host as compromised: anyone who can reach it can start a privileged container and take root. Check with `ss -ltnp | grep -E ':(2375|2376)\b'`; remove any `-H tcp://...` from drop-ins in `/etc/systemd/system/docker.service.d/` (or firewall the port), then `sudo systemctl daemon-reload && sudo systemctl restart docker`. Prefer mutual TLS on 2376 or an SSH context.
- If you suspect unwanted privileged containers, list them before removing anything:
  ```sh
  docker ps -q | xargs -r docker inspect --format '{{.Name}} privileged={{.HostConfig.Privileged}} user={{.Config.User}}'
  ```

## Root cause and investigation

### The daemon is not running or was disabled

```sh
systemctl status docker --no-pager; systemctl is-enabled docker
journalctl -u docker --no-pager -n 100
```

Healthy: `Active: active (running)` and `enabled`. `journalctl` shows why a start failed:
invalid JSON in `daemon.json`, a port or socket conflict, a storage-driver error, or a full
disk (`no space left on device`, see [disk-cleanup-prune-safety.md](./disk-cleanup-prune-safety.md)).
Validate the config and inspect the real unit command line:

```sh
jq . /etc/docker/daemon.json
sudo dockerd --validate --config-file=/etc/docker/daemon.json
systemctl cat docker
```

Healthy validation prints `configuration OK`. `systemctl cat docker` shows drop-ins under
`/etc/systemd/system/docker.service.d/` that may inject `--dns`, `--insecure-registry`,
`-H tcp://...`, or another config file overriding your expectations.

### Socket permission denied

```text
permission denied while trying to connect to the Docker daemon socket at unix:///var/run/docker.sock: Get "http://%2Fvar%2Frun%2Fdocker.sock/v1.xx/containers/json": dial unix /var/run/docker.sock: connect: permission denied
```

Check `getent group docker`, `id`, and `ls -l /var/run/docker.sock`. Typical causes:

- Your user is not in the `docker` group (or the socket's group is not `docker`).
- `usermod -aG docker` was run, but the current shell, IDE, SSH session, or CI agent still has the old group list. Groups are read at login: restart the agent or log out and back in.
- `DOCKER_HOST` or the active context points at a rootless or remote socket your user cannot open: `docker context ls; docker context show; env | grep '^DOCKER_'`.
- Earlier `sudo docker` left root-owned files in your home (`ls -ld ~/.docker ~/.docker/config.json`), producing `WARNING: Error loading config file: /home/<user>/.docker/config.json: permission denied`.
- Docker Desktop (macOS/Windows): the app is not running or a stale context points at an old socket. Start Docker Desktop and select the right context.

### Old client API version

Docker Engine 29.0–29.2 requires API v1.44; 29.3+ lowered the floor to v1.40. Old SDKs and CI images fail with:

```text
Error response from daemon: client version 1.43 is too old. Minimum supported API version is 1.44, please upgrade your client to a newer version
```

Upgrade the client/CLI on the machine or in the CI image. `DOCKER_MIN_API_VERSION` or `"min-api-version": "1.44"` in `daemon.json` is a stopgap, not a permanent fix.

### Missing Compose or buildx plugin

```sh
docker compose version; docker buildx version
```

`docker: 'compose' is not a docker command` or `docker: unknown command: docker buildx` means the plugin package is missing. On Ubuntu/Debian from Docker's official repository:

```sh
sudo apt-get update && sudo apt-get install -y docker-compose-plugin docker-buildx-plugin
```

Distro packages may be named `docker-compose-v2` and `docker-buildx`. Without buildx, `docker build` falls back to the deprecated legacy builder and lacks BuildKit features (`--progress=plain`, cache mounts, multi-platform builds).

## Solutions

### Safe default

1. **Install Docker Engine from the official repository (Ubuntu/Debian example).** Do not mix the distro `docker.io` package with `docker-ce` packages.

   ```sh
   sudo install -m 0755 -d /etc/apt/keyrings
   curl -fsSL https://download.docker.com/linux/ubuntu/gpg | sudo gpg --dearmor -o /etc/apt/keyrings/docker.gpg
   sudo chmod a+r /etc/apt/keyrings/docker.gpg
   echo "deb [arch=$(dpkg --print-architecture) signed-by=/etc/apt/keyrings/docker.gpg] https://download.docker.com/linux/ubuntu $(. /etc/os-release && echo "$VERSION_CODENAME") stable" | sudo tee /etc/apt/sources.list.d/docker.list >/dev/null
   sudo apt-get update && sudo apt-get install -y docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin
   sudo systemctl enable --now docker
   ```

   For Fedora/RHEL use `dnf` with Docker's `docker-ce` repository; for macOS/Windows install Docker Desktop. The `get.docker.com` convenience script is acceptable for disposable lab machines; read it before piping it to a shell.

2. **Grant socket access deliberately.** The `docker` group grants root-equivalent access: any member can run `docker run --privileged -v /:/host ...` and change anything on the host. On a personal workstation:

   ```sh
   sudo groupadd -f docker && sudo usermod -aG docker "$USER"
   newgrp docker          # or log out and back in
   id -nG | tr ' ' '\n' | grep -x docker
   docker run --rm hello-world
   ```

   On shared or multi-tenant hosts, skip the group and use rootless Docker (below). Repair root-owned home files from earlier `sudo docker` use: `sudo chown -R "$USER":"$USER" ~/.docker && chmod 700 ~/.docker && chmod 600 ~/.docker/config.json`.

3. **Configure `daemon.json` safely.** Back up, edit, validate, then restart. Restarting the daemon stops running containers unless live-restore is enabled, so plan a maintenance window on production hosts.

   ```sh
   sudo cp /etc/docker/daemon.json /etc/docker/daemon.json.bak 2>/dev/null || true
   sudo tee /etc/docker/daemon.json >/dev/null <<'EOF'
   {
     "log-driver": "json-file",
     "log-opts": { "max-size": "10m", "max-file": "3" }
   }
   EOF
   sudo dockerd --validate --config-file=/etc/docker/daemon.json
   sudo systemctl restart docker
   docker info --format '{{.ServerVersion}} | log={{.LoggingDriver}} | root={{.DockerRootDir}} | driver={{.Driver}}'
   ```

   Log rotation applies only to containers created after the restart; recreate existing containers to pick it up. Docker 29 fresh installs default to the containerd image store (`driver=overlayfs` in `docker info`); upgraded hosts keep `overlay2` until opted in.

4. **Security basics checklist (host and containers).**

   - Treat `docker` group membership as root; audit it with `getent group docker`. Keep the daemon on the local Unix socket: never expose `tcp://0.0.0.0:2375`; use `ssh://` contexts or mutual TLS on 2376 for remote access.
   - Run containers as non-root: add `RUN useradd -r -u 10001 app && USER 10001` in the Dockerfile, or pass `--user 10001:10001`. Drop capabilities, block privilege escalation, and use a read-only root filesystem by default:
     ```sh
     docker run --rm --cap-drop=ALL --security-opt=no-new-privileges:true --read-only --tmpfs /tmp:rw,noexec,nosuid,size=64m alpine id
     ```
     Add back only what is needed (for example `--cap-add=NET_BIND_SERVICE`). Never use `--privileged` to silence a permission error.
   - Do not mount `/var/run/docker.sock` into application containers; that gives them root on the host. Use a restricted socket proxy instead.
   - Keep secrets out of images and build history: `ARG`, `ENV`, and `COPY` layers are visible to `docker history --no-trunc` and `docker save`. Use BuildKit secrets (`RUN --mount=type=secret,id=npmrc,target=/root/.npmrc` with `docker build --secret id=npmrc,src="$HOME/.npmrc" .`), runtime env/secret files, and `.dockerignore` entries for `.env`, `.git`, `*.pem`, and keys. If a secret leaked into a layer, rotate it and rebuild from a clean base; deleting it in a later layer does not remove it. Pin base images by version and digest (`FROM node:24-bookworm-slim@sha256:...`), rebuild for patches, and scan images (`docker scout cves <image>` or an external scanner). Keep `~/.docker/config.json` at mode `600` and prefer a credential helper.

### Alternatives and trade-offs

- **Rootless Docker** — daemon and containers run inside a user namespace as your user, with the socket at `$XDG_RUNTIME_DIR/docker.sock` (`/run/user/1000/docker.sock`). Best for shared hosts and laptops where you do not want root-equivalent group membership. Prerequisites: `uidmap`, `slirp4netns`, `fuse-overlayfs` (recommended), a D-Bus user session, and at least 65,536 subordinate UIDs/GIDs in `/etc/subuid` and `/etc/subgid`. From `docker-ce-rootless-extras`, as your normal user:

  ```sh
  dockerd-rootless-setuptool.sh install
  systemctl --user enable --now docker
  sudo loginctl enable-linger "$USER"
  docker context use rootless
  docker info --format '{{.SecurityOptions}}'
  ```

  Expect `name=rootless`. Trade-offs: ports below 1024 need `net.ipv4.ip_unprivileged_port_start` lowered via sysctl; slirp4netns adds overhead and does not preserve client source IPs by default; cgroup v2 delegation is required for `--cpus`/`--memory`; `--privileged` is unavailable; data lives under `~/.local/share/docker` (with the containerd image store, image content may live under `~/.local/share/containerd`; check `du -sh ~/.local/share/*`). Shut down the rootful daemon and remove `/var/run/docker.sock` if rootless should be the only daemon.

- **SSH context to a remote daemon** — avoids exposing TCP entirely:

  ```sh
  docker context create prod-host --docker "host=ssh://deploy@server.example.com"
  docker context use prod-host && docker ps
  ```

  Switch back with `docker context use default`.

- **userns-remap** — keeps the daemon rootful but remaps container UIDs into a subordinate range (`"userns-remap": "default"`). The containerd image store is not compatible with `userns-remap` in Docker 29; prefer rootless mode for new setups.

- **Daemon proxy** — the daemon does not inherit shell proxy variables. Add a systemd drop-in for pulls behind a corporate proxy, then `sudo systemctl daemon-reload && sudo systemctl restart docker`:

  ```sh
  sudo mkdir -p /etc/systemd/system/docker.service.d
  sudo tee /etc/systemd/system/docker.service.d/http-proxy.conf >/dev/null <<'EOF'
  [Service]
  Environment="HTTP_PROXY=http://proxy.example.com:8080"
  Environment="HTTPS_PROXY=http://proxy.example.com:8080"
  Environment="NO_PROXY=localhost,127.0.0.1,.internal.example.com"
  EOF
  ```

  Container runtime proxies are configured separately (app settings or `~/.docker/config.json` `proxies` for builds).

- **Docker Desktop (macOS/Windows)** — the daemon runs in a VM, so host `systemctl`, socket ownership, and `/var/lib/docker` paths do not apply. Permission errors usually mean the app is stopped or the context is stale; settings expose daemon JSON, limits, file sharing, and disk image size.

## Verify the fix

```sh
docker info --format '{{.ServerVersion}} | {{.SecurityOptions}} | {{.DockerRootDir}}'
docker run --rm hello-world
docker compose version; docker buildx version; docker context show
ss -ltnp | grep -E ':(2375|2376)\b' || echo "no tcp docker listener"
```

Passing state: `docker info` prints a server version and expected security options (`name=rootless` for rootless), `hello-world` exits 0, both plugins print versions, the active context is correct, a fresh login shell without `sudo` runs `docker ps`, and no plaintext TCP daemon is listening.

## Rollback and aftercare

- **daemon.json:** restore `/etc/docker/daemon.json.bak`, validate, then `sudo systemctl restart docker`.
- **docker group:** `sudo gpasswd -d "$USER" docker` (or `sudo deluser "$USER" docker`), then log out and verify with `id -nG`.
- **rootless:** `dockerd-rootless-setuptool.sh uninstall`, `systemctl --user disable --now docker`, `sudo loginctl disable-linger "$USER"`, then `docker context use default`.
- **aftercare:** keep `daemon.json` in configuration management, enable log rotation before disks fill, `systemctl enable docker`, review `getent group docker` periodically, and monitor free space on `/var/lib/docker` and `/var/lib/containerd`.

## Common mistakes

- `chmod 666 /var/run/docker.sock` or `chown $USER /var/run/docker.sock` — removes all access control.
- Running everything with `sudo docker` — creates root-owned files in bind mounts and `~/.docker`, and hides the runtime user.
- Adding a user to `docker` and expecting an already-running shell, IDE, or CI agent to pick it up without a restart.
- Editing `daemon.json` without validation; one bad comma or type stops the daemon from starting.
- Restarting the daemon on a busy production host without checking that containers will stop.
- Exposing port 2375 "just for CI", mounting `docker.sock` into web apps, or using `--privileged` to silence permission errors.
- Passing secrets through `ARG`/`ENV`, committing `.env` into the build context, or treating Docker 29's containerd image store as identical to `overlay2` when sizing disks or moving data.

## Official documentation

- [Docker Docs](https://docs.docker.com/) — official engine, CLI, networking, storage and security guides.
- [Docker Compose Docs](https://docs.docker.com/compose/) — Compose file reference and lifecycle commands.
- [Docker Engine security](https://docs.docker.com/engine/security/) — daemon, socket and host hardening guidance.

## Related pages

- [Builds, Context, Cache, and Dockerfile Debugging](./builds-context-cache-dockerfile.md)
- [Containers: Logs, Exec, Stats, Exits, and Resource Limits](./containers-logs-exec-stats-exits.md)
- [Images, Registries, Auth, and Pull Limits](./images-registries-auth.md)
- [Disk Space, Cleanup, and Prune Safety](./disk-cleanup-prune-safety.md)
- [Compose Workflows and Troubleshooting](./compose-workflows.md)
