---
title: "Docker Compose Deployment"
domain: deploy
tags: [docker, compose, deployment, reverse-proxy, caddy, healthcheck, restart-policy, volumes, ports, logs, production, rollback]
symptoms:
  - "docker compose ps shows exited (1), restarting, or unhealthy"
  - "port is already allocated when running docker compose up"
  - "depends_on db failed to start / dependency failed to start: container is unhealthy"
  - "Container writes Permission denied to a mounted volume"
  - "Published port is reachable from the internet despite ufw deny"
  - "exec /app: exec format error on the server"
  - "Disk fills up with container logs or dangling images"
risk: medium
---

# Docker Compose Deployment

## When to use

You are deploying a single-server stack (app + database + reverse proxy) with Docker Compose, moving a development `compose.yaml` to production, updating an image with rollback safety, or diagnosing containers that exit, turn unhealthy, or cannot reach each other. This page focuses on production deployment and operations; image build details live in [Docker Builds, Context, and Cache](../docker/builds-context-cache-dockerfile.md), networking in [Docker Ports, Networks, and DNS](../docker/ports-networks-dns.md), and volumes in [Docker Volumes, Bind Mounts, and Ownership](../docker/volumes-bind-mounts-ownership.md).

## 30-second triage

1. Look at container state, ports, and health in one view:
   ```sh
   docker compose ps -a
   ```
   Healthy output shows `Up 12 minutes (healthy)` for each service. `Restarting`, `Exited (1)`, or `(unhealthy)` identifies the failing service.
2. Read the last 100 log lines from that service (and the exit code / OOM flag):
   ```sh
   docker compose logs --tail=100 app
   docker inspect --format '{{.State.Status}} exit={{.State.ExitCode}} oom={{.State.OOMKilled}}' "$(docker compose ps -q app)"
   ```
3. Validate the merged Compose configuration before changing anything:
   ```sh
   docker compose config --quiet && echo config-ok
   docker compose config | head -60
   ```
   `config --quiet` prints nothing on success; errors name the file and line (bad YAML, missing env variable, unknown key).

## Stop the bleeding

Preserve logs and state, then stop a crash loop or roll back the image tag:

```sh
docker compose logs --no-color > /tmp/compose-$(date +%s).log
docker compose ps -a > /tmp/compose-ps-$(date +%s).txt
docker compose stop app          # stop the loop while you fix it; does not delete containers
```

Roll back one service to its previous pinned image without touching the database:

```sh
# In .env: APP_IMAGE=registry.example.com/myapp:1.4.1
docker compose config --quiet
docker compose up -d --no-deps app
docker compose ps app
```

**DANGER:** `docker compose down -v` and `docker system prune -a --volumes` delete named volumes and therefore database data. `docker compose down` (without `-v`) is safe for data but stops the whole stack. Never run prune commands in production "to free space" without reading `docker system df` first and confirming which volumes and images you are removing.

## Root cause and investigation

### Step 1: Compose file layering and variable resolution

Production setups usually keep a base file plus an override:

```sh
docker compose -f compose.yaml -f compose.production.yaml config --quiet
docker compose -f compose.yaml -f compose.production.yaml ps
```

- A `.env` file in the project directory feeds `${VAR}` interpolation in Compose files, but it does **not** automatically become container environment. Container env comes from `environment:` or `env_file:`.
- `docker compose config` prints the fully resolved file (including interpolated variables and merged overrides), which is the fastest way to see why a port, image tag, or env var is not what you expect.
- Set the project name explicitly on shared hosts (`COMPOSE_PROJECT_NAME=myapp` or `-p myapp`) so another project's `down` does not touch yours.

### Step 2: Exit codes, restarts, and health

- `Exited (0)` immediately: the container's main process finished (a one-shot command or a server that daemonized); keep servers in the foreground.
- `Exited (1)` / `Exited (2)`: app error, bad config, or missing env — the log shows it.
- `OOMKilled=true`: the container exceeded its memory limit or host memory; raise `mem_limit`/`deploy.resources.limits.memory` or fix the leak.
- `Restarting` loop: `restart: unless-stopped` keeps retrying a broken config; fix the cause, then `docker compose up -d app` recreates it.
- `unhealthy`: the healthcheck command itself failed. Run it manually inside the container:
  ```sh
  docker compose exec app sh -c 'wget -qO- http://127.0.0.1:3000/healthz || curl -fsS http://127.0.0.1:3000/healthz'
  docker inspect --format '{{json .State.Health}}' "$(docker compose ps -q app)"
  ```
  Minimal images (distroless, alpine without curl) often lack `curl`/`wget`; use the app's own check subcommand or install a probe. `depends_on: condition: service_healthy` makes startup fail fast with `dependency failed to start: container db is unhealthy` when the dependency never becomes healthy.

### Step 3: Ports and exposure

```sh
docker compose port app 3000
sudo ss -ltnp | grep -E ':(80|443|3000|5432)\b'
```

- `"3000:3000"` publishes on `0.0.0.0` and `::` — reachable from the internet unless a cloud firewall blocks it. **ufw/firewalld on the host often do not block Docker-published ports**, because Docker writes its own iptables/nftables forwarding rules. Do not rely on ufw to protect containers.
- `"127.0.0.1:3000:3000"` binds only loopback: ideal for an app behind a host Nginx/Caddy, and required for databases unless they are on an internal-only network.
- Inside a container, `localhost` means the container itself, not the host and not other services. Use the Compose service name (`db:5432`, `app:3000`) on the shared network; to reach a host service from a container on Linux add `extra_hosts: ["host.docker.internal:host-gateway"]` and connect to `host.docker.internal:<port>`.
- `port is already allocated`: another container or host process owns the port — `sudo ss -ltnp | grep :8080` and `docker compose ps`.

### Step 4: Volumes, ownership, and permissions

- Named volumes (`db-data:/var/lib/postgresql/data`) are the right choice for database data; they survive `docker compose down` and image rebuilds, and are deleted only by `down -v` or explicit `docker volume rm`.
- Bind mounts (`./Caddyfile:/etc/caddy/Caddyfile:ro`) are for config files. `Permission denied` when the container writes usually means the container UID does not match the host directory owner: check `docker compose exec app id`, then `chown` the host directory or set `user: "1000:1000"`. On RHEL/Fedora with SELinux, append `:Z` to the bind mount (`./data:/data:Z`).
- Back up before upgrades: `docker compose exec -T db pg_dump -U app app > backup-$(date +%F).sql` (or stop the app and copy a SQLite file). Test restoring into a throwaway container once, not during an incident.

### Step 5: Logging, disk, and updates

```sh
docker compose logs -f --tail=100 app
docker system df
du -sh /var/lib/docker/containers 2>/dev/null
```

The default `json-file` logging driver grows without bound until configured; add per-service limits such as the `logging` anchor in Safe default.

For updates, pin immutable tags or digests (`myapp:1.4.2` or `@sha256:...`), not `latest`. `docker compose pull app` fetches the new image; `docker compose up -d --no-deps app` recreates only that service. `docker compose up -d --wait` waits for healthchecks before returning, which is useful in deploy scripts.

## Solutions

### Safe default

Production-oriented Compose stack: app bound to loopback, database private, healthchecks and bounded logs:

```yaml
# compose.yaml — production additions live in compose.production.yaml
x-logging: &default-logging
  driver: json-file
  options:
    max-size: "10m"
    max-file: "3"
services:
  app:
    image: registry.example.com/myapp:1.4.2
    restart: unless-stopped
    env_file: [./app.env]
    ports: ["127.0.0.1:3000:3000"]
    depends_on:
      db:
        condition: service_healthy
    healthcheck:
      test: ["CMD", "/app/myapp", "healthcheck"]
      interval: 10s
      timeout: 3s
      retries: 3
      start_period: 10s
    logging: *default-logging
  db:
    image: postgres:17
    restart: unless-stopped
    env_file: [./db.env]
    volumes: [db-data:/var/lib/postgresql/data]
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U app -d app"]
      interval: 10s
      timeout: 5s
      retries: 5
    logging: *default-logging
volumes:
  db-data:
```

Put TLS in front with either the host web server (point it at `http://127.0.0.1:3000`; see [Web Server Configuration](./web-server-config-nginx-apache-caddy.md)) or a Caddy service in Compose:

```yaml
  caddy:
    image: caddy:2
    restart: unless-stopped
    ports: ["80:80", "443:443", "443:443/udp"]
    volumes: ["./Caddyfile:/etc/caddy/Caddyfile:ro", "caddy-data:/data", "caddy-config:/config"]
```

Add `caddy-data` and `caddy-config` to the top-level `volumes:` — certificates and ACME state in `/data` must persist across recreates.

```caddyfile
example.com {
    reverse_proxy app:3000
}
```

Deploy and verify:

```sh
install -m 0600 /dev/null app.env && install -m 0600 /dev/null db.env   # then fill in values
docker compose config --quiet
docker compose pull
docker compose up -d --wait
docker compose ps
curl -fsS http://127.0.0.1:3000/healthz
curl -fsS https://example.com/healthz
```

### Alternatives and trade-offs

- **Host reverse proxy + loopback-published app** — simplest certificate story (certbot on the host) and lowest memory use; host and Compose must be managed as two units. Good default on a single VM.
- **Caddy/Traefik in Compose** — automatic ACME and service-name routing inside the Compose network; certificates live in volumes, so recreating the proxy without persistent volumes hits ACME rate limits. Traefik adds label-based dynamic config and a learning curve.
- **Two-service blue-green in Compose** (`app-blue` and `app-green` on the same network, proxy points at the active one) — near-zero downtime without an orchestrator; double resources and requires backward-compatible DB migrations.
- **Docker Swarm / Kubernetes** — rolling updates, secrets, and multi-node scheduling; much more operational complexity than a single-server Compose stack. Do not adopt them only to avoid a 5-second recreate gap.

## Verify the fix

```sh
docker compose ps                              # all services Up, healthy where defined
docker compose config --quiet && echo config-ok
curl -fsS http://127.0.0.1:3000/healthz
curl -fsS https://example.com/healthz
docker system df                               # disk not growing unexpectedly
sudo ss -ltnp | grep -E ':(80|443|3000|5432)\b'   # db not published; app only on 127.0.0.1
```

Test persistence in staging: `docker compose restart app` should return healthy, and a full `docker compose down && docker compose up -d --wait` (without `-v`) must keep database rows. Confirm the app is reachable from outside over HTTPS while `127.0.0.1:3000` is not reachable from another machine.

## Rollback and aftercare

Pin the previous image tag and recreate only the affected service:

```sh
# Edit .env or compose.production.yaml to the previous tag, e.g. myapp:1.4.1
docker compose config --quiet
docker compose pull app
docker compose up -d --no-deps app
docker compose ps app
curl -fsS http://127.0.0.1:3000/healthz
```

Database migrations are the hard part: keep migrations backward compatible for at least one release so rolling the app image back still works; restoring a pre-upgrade dump (`docker compose exec -T db psql -U app -d app < backup.sql`) is a last resort that loses writes since the backup. **DANGER:** verify the backup file is non-empty and readable before overwriting a live database. Cleanup: `docker image prune` removes only dangling images; `docker image prune -a` removes all unused images and breaks offline rollback to the previous tag — run it deliberately after the rollback window closes. Aftercare: keep `.env` files mode `0600`, rotate registry credentials, monitor disk with `docker system df`, and alert on container health status.

## Common mistakes

- Using `:latest` with no recorded previous tag, leaving nothing to roll back to.
- Publishing the database (`"5432:5432"`) or binding the app to `0.0.0.0:3000` on a host where you expected ufw to block it.
- Forgetting persistent volumes for Caddy `/data` or the database, so certificates re-issue or data disappears on recreate.

## Official documentation

- [Use Compose in production](https://docs.docker.com/compose/how-tos/production/) — production overrides, rebuild/recreate flow, and single-server deployment guidance.
- [Compose services reference](https://docs.docker.com/reference/compose-file/services/) — `ports`, `volumes`, `depends_on`, `healthcheck`, `restart`, `logging`, and resource fields.
- [docker compose up](https://docs.docker.com/reference/cli/docker/compose/up/) — `-d`, `--wait`, `--no-deps`, `--force-recreate`, `--pull`, and `--remove-orphans` behavior.

## Related pages

- [Docker Ports, Networks, and DNS](../docker/ports-networks-dns.md)
- [Docker Volumes, Bind Mounts, and Ownership](../docker/volumes-bind-mounts-ownership.md)
- [Containers: Logs, Exec, Stats, and Exit Codes](../docker/containers-logs-exec-stats-exits.md)
- [Docker Builds, Context, and Cache](../docker/builds-context-cache-dockerfile.md)
- [Web Server Configuration: Nginx, Apache, and Caddy](./web-server-config-nginx-apache-caddy.md)
- [HTTP Errors, Logs, and Monitoring](./http-errors-logs-and-monitoring.md)
- [CI/CD Deployment, Zero-Downtime Releases, and Rollback](./ci-cd-zero-downtime-rollback.md)
- [DNS, Domains, Firewall, and Ports](./dns-domains-firewall-ports.md)
