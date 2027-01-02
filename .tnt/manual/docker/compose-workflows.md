---
title: Compose Workflows and Troubleshooting
domain: docker
tags: [docker, compose, docker-compose, compose-yaml, healthcheck, depends-on, env-file, profiles, orphans, project-name]
symptoms:
  - "no configuration file provided: not found"
  - "service \"web\" has neither an image nor a build context specified: invalid compose project"
  - "service \"api\" depends on undefined service \"db\""
  - "Found orphan containers ([...]) for this project"
  - "network ... was found but has incorrect label com.docker.compose.network set to"
  - "the attribute `version` is obsolete, it will be ignored"
  - "Error response from daemon: Conflict. The container name \"/web\" is already in use"
  - "docker: 'compose' is not a docker command"
  - "compose changes not applied after docker compose up -d / restart"
  - "The \"FOO\" variable is not set. Defaulting to a blank string"
risk: medium
---

# Compose Workflows and Troubleshooting

## When to use

Use this page for day-to-day Compose v2 (`docker compose`): validating files, env vars and
`.env`, startup order, rebuilds, logs/exec, profiles, orphans, teardown safety, and common
errors. It assumes the Compose plugin (`docker compose version`); legacy Python
`docker-compose` v1 is end-of-life and uses different names and labels.

## 30-second triage

1. Validate and render the resolved configuration:
   ```sh
   docker compose config --quiet && echo "compose OK"
   docker compose ls
   ```
   Healthy: `compose OK` with exit 0; `docker compose ls` lists running projects with the expected name and file path.
2. Check service state, health, and recent logs:
   ```sh
   docker compose ps -a
   docker compose logs --tail=80 --no-color <service>
   ```
   Healthy: services `running` (or `exited (0)` for one-shot jobs), health `healthy` where defined, no orphan warnings.
3. Decision: config error -> `docker compose config` and env section; service exits -> [containers-logs-exec-stats-exits.md](./containers-logs-exec-stats-exits.md); port conflict -> [ports-networks-dns.md](./ports-networks-dns.md); changes not applied -> rebuild/recreate section; orphan/network errors -> project name/network section.

## Stop the bleeding

- **DANGER:** never run `docker compose down -v` unless you have verified backups. `-v` deletes named volumes declared in the file and anonymous volumes; `--rmi all` deletes the images used by services. Plain `docker compose down` keeps named volumes, bind mounts, and images.
- Before any teardown, capture state and logs: `docker compose ps -a > /tmp/compose-ps.txt` and `docker compose logs --no-color > /tmp/compose-logs.txt 2>&1`.
- Stop a crash-looping service without touching data: `docker compose stop <service>` or `docker compose up -d --no-recreate` after fixing the config.
- Before removing orphans, verify the project name and what will be removed: `docker compose ps --orphans`, `docker compose ls`. Running `--remove-orphans` in the wrong directory or with a wrong `-p` can remove containers you did not intend to touch.
- Do not delete `compose.yaml`/`.env` or prune networks/volumes to "reset" a broken stack; fix the configuration error first.

## Root cause and investigation

### File discovery, project name, and merge order

- Default files: `compose.yaml` (preferred), `compose.yml`, `docker-compose.yaml`, `docker-compose.yml`, plus automatic `compose.override.yaml`/`.yml`. `-f a.yaml -f b.yaml` merges left to right (later overrides earlier); `--project-directory` sets the base for relative paths and `.env`.
- Project name precedence: `-p` > `COMPOSE_PROJECT_NAME` > top-level `name:` > directory basename (lowercased). It prefixes containers and networks: `<project>-<service>-1`, `<project>_default`. `COMPOSE_FILE` and `COMPOSE_PROFILES` act like `-f` and `--profile`.
- `no configuration file provided: not found` means the wrong directory or missing `-f`: check `pwd; ls compose.y*ml docker-compose.y*ml`.

Inspect the resolved model instead of guessing:

```sh
docker compose config --services
docker compose config --volumes
docker compose config --images
docker compose config --profiles
docker compose config --environment
docker compose config                 # full resolved YAML; may contain secrets, do not paste publicly
```

### Validation and YAML errors

Common failures from `docker compose config`:

- Wrong types: `ports` must be strings or long-syntax mappings; `environment` is a `KEY=VALUE` list or mapping; YAML tabs are illegal.
- `service "web" has neither an image nor a build context specified: invalid compose project` — add `image:` or `build:`.
- `service "api" depends on undefined service "db"` — typo or removed service; fix `depends_on`.
- `The "FOO" variable is not set. Defaulting to a blank string.` — missing interpolation variable; set it or use `${FOO:-bar}`.
- `env file .env.prod not found` — `env_file:` paths are relative to the Compose file; create it or fix the path.
- `the attribute \`version\` is obsolete` — remove top-level `version:`; it is ignored in Compose v2.
- `no such service: <name>` — wrong file/profiles or wrong project directory.

### Environment variables and precedence

Two mechanisms are often confused:

- **Interpolation** (`${VAR}` in YAML): shell env > `--env-file` (later file wins) > project `.env`. Passing `--env-file` replaces the default `.env`.
- **Container env**: `run -e` > `environment:`/`env_file:` interpolated values > literal `environment:` > `env_file:` > image `ENV`. `environment:` overrides `env_file:`. `--env-file` does **not** populate container env by itself; use the `env_file:` attribute.
- Escape a literal dollar sign as `$$` in Compose strings (for example healthchecks: `pg_isready -U $${POSTGRES_USER}`). Keep `.env` out of git and the build context, commit `.env.example`, and verify with `docker compose config --environment`.

### Startup order and readiness

`depends_on` short syntax controls start order only; it does not wait for readiness, so apps that connect immediately fail with "connection refused".

```yaml
services:
  api:
    build: .
    depends_on:
      db:
        condition: service_healthy
      migrate:
        condition: service_completed_successfully
  db:
    image: postgres:17
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U $${POSTGRES_USER} -d $${POSTGRES_DB}"]
      interval: 5s
      timeout: 3s
      retries: 10
      start_period: 20s
  migrate:
    build: .
    command: ["./migrate"]
    depends_on:
      db: { condition: service_healthy }
```

- `service_healthy` requires a `healthcheck` on the dependency; `service_completed_successfully` is for one-shot jobs (migrations, seeders) that must exit 0 first.
- `docker compose up -d --wait --wait-timeout 120` waits until services are running or healthy (implies detached mode) and exits non-zero if one becomes unhealthy or exits. Without `--wait`, `up -d` returns after start.
- `docker compose ps` shows `(healthy)` / `(unhealthy)` / `(health: starting)`; inspect with `docker inspect --format '{{json .State.Health}}' <container> | jq`. Healthchecks do not restart containers by themselves; add `restart: unless-stopped` if the service should recover.

### Changes not applied: rebuild, recreate, restart

- `docker compose restart <svc>` restarts the existing container with its old image, env, and config; it does not apply Compose changes or rebuild.
- `docker compose up -d` recreates containers whose config or image changed, but does **not** rebuild from source unless you pass `--build` or run `docker compose build` first.
- Apply changes: `docker compose up -d --build <svc>` (rebuild + recreate), `docker compose build --no-cache --pull <svc>` (clean build), `docker compose up -d --force-recreate <svc>` (recreate without rebuild), `docker compose up -d --no-deps <svc>` (one service, keep deps running).
- Bind-mounted source updates live; env, ports, volumes, command, or image changes require recreate. If a `build:` service also has `image:`, ensure you are not running a stale pulled tag (`up --pull always` or `build`).
- `docker compose watch` (with `develop.watch:`) syncs/rebuilds on file changes for development only.

### Ports, networks, orphans, and names

- **Port conflict:** `up` fails with `port is already allocated` / `address already in use` and may leave a `Created` container. Check `docker compose ps -a`, remove the failed container (`docker compose down` without `-v`, or `docker rm <name>`), fix the port mapping, retry. See [ports-networks-dns.md](./ports-networks-dns.md).
- **Network label error:** `network <name> was found but has incorrect label com.docker.compose.network set to "..."` means the name exists but was created by another project, Compose v1, or `docker network create`. Remove the unused network (`docker network rm <name>`) and let Compose recreate it, or declare it `external: true` under `networks:` if intentionally shared.
- **Orphan containers:** `Found orphan containers ([project-old-1]) for this project` appears after a service rename/removal or when two files share a project name. Review with `docker compose ps --orphans`, then remove deliberately with `up -d --remove-orphans` or `down --remove-orphans` after confirming the project name. Orphan removal deletes containers, not named volumes.
- **Container name conflict:** `Conflict. The container name "/web" is already in use` comes from explicit `container_name:` colliding with another project or `docker run --name web` (`docker ps -a --filter name=^/web$`). Prefer removing `container_name`; it blocks scaling and breaks project isolation.
- **Profiles:** services with `profiles: [debug]` start only with `--profile debug` or `COMPOSE_PROFILES=debug`; services without profiles always start. **Scaling:** `deploy.replicas` or `--scale app=2` requires no fixed `container_name` and no fixed host port.

### Teardown semantics and `exec` vs `run`

- `docker compose down` stops and removes containers and the project's default network; it keeps named volumes, bind mounts, and images. `--remove-orphans` also removes orphans; `-t <seconds>` sets the shutdown timeout. `-v` removes declared named and anonymous volumes (**DANGER**). `--rmi local` removes images without a custom tag; `--rmi all` removes all images used by services (**DANGER** on shared hosts).
- `exec <svc> <cmd>` runs inside the running container (`-T` in CI, `-u root` to debug permissions); it fails if the service is stopped. `run --rm <svc> <cmd>` starts a new one-off container, publishes no ports unless `--service-ports`, and starts dependencies unless `--no-deps` (for migrations: `docker compose run --rm --no-deps api ./migrate`). `docker compose cp` copies files to/from a service container.

### Secrets and healthcheck details

- File-based secrets work without Swarm: top-level `secrets: { db_password: { file: ./secrets/db_password.txt } }` plus service `secrets: [db_password]` mounts read-only at `/run/secrets/db_password`. Do not commit secret files; add them to `.gitignore` and `.dockerignore`.
- Healthcheck `test` accepts exec form (`["CMD", "curl", "-f", "http://localhost:8080/health"]`) or shell form (`["CMD-SHELL", "..."]`); use `start_period` for slow starters. Compose applies `deploy.resources.limits` and `mem_limit`/`cpus`/`pids_limit` on a single host; see [containers-logs-exec-stats-exits.md](./containers-logs-exec-stats-exits.md).

## Solutions

### Safe default

1. **Validate before running:** `docker compose config --quiet && docker compose config --services`.
2. **Bring the stack up and wait for readiness:**
   ```sh
   docker compose up -d --build --wait --wait-timeout 180
   docker compose ps
   docker compose logs --tail=50 --no-color
   ```
3. **Operate with targeted commands:**
   ```sh
   docker compose exec -T api ./healthcheck.sh
   docker compose run --rm --no-deps api ./migrate
   docker compose restart api            # restart only; config/image changes need up -d --build / --force-recreate
   ```
4. **Use a minimal, explicit Compose file.** Pin images (or build), declare healthchecks, set `restart: unless-stopped`, use named volumes for state, `extra_hosts` for host access, and log rotation:

   ```yaml
   services:
     api:
       build: .
       restart: unless-stopped
       ports: ["127.0.0.1:${API_PORT:-8080}:8080"]
       environment:
         DATABASE_URL: postgres://app:${DB_PASSWORD:?DB_PASSWORD is required}@db:5432/app
       depends_on:
         db: { condition: service_healthy }
       extra_hosts: ["host.docker.internal:host-gateway"]
       logging:
         driver: json-file
         options: { max-size: "10m", max-file: "3" }
     db:
       image: postgres:17
       restart: unless-stopped
       environment:
         POSTGRES_PASSWORD: ${DB_PASSWORD:?DB_PASSWORD is required}
       volumes: ["dbdata:/var/lib/postgresql/data"]
       healthcheck:
         test: ["CMD-SHELL", "pg_isready -U postgres"]
         interval: 5s
         timeout: 3s
         retries: 10
   volumes:
     dbdata:
   ```

   `${VAR:?message}` fails fast with a clear error if the variable is missing, instead of starting with an empty password.
5. **Tear down safely:** `docker compose down --remove-orphans` keeps named volumes and images. Only after a verified backup: `docker compose down -v`.

### Alternatives and trade-offs

- **Multiple files per environment:** `docker compose -f compose.yaml -f compose.prod.yaml up -d`. Later files override earlier ones; merge rules can surprise (`ports`/`command` replace, maps merge). Keep base files environment-neutral.
- **Profiles for optional tooling:** put admin tools, debuggers, and seeders behind `profiles: [tools]`; start with `docker compose --profile tools up -d`. Keeps default startup lean without extra files.
- **Dev sync with `watch`:** `develop.watch` rules (`action: sync` or `rebuild`) plus `docker compose watch`; faster than rebuild loops for interpreted languages, not a CI substitute.
- **Preview with `--dry-run`:** `docker compose --dry-run up -d` prints planned actions without applying them; still verify with `config`.
- **Shared external network:** declare `networks: shared: { name: shared-net, external: true }` in both projects; neither project removes it on `down`, so clean it up manually when retired.
- **Legacy `docker-compose` v1:** do not install alongside v2. Migrate by running `docker-compose down` first (or remove its containers), then `docker compose up -d`; v1's underscore names and labels cause orphan and network-label errors.
- **Monorepos:** prefer separate project directories with distinct `name:` values over one giant Compose file; cross-project calls go through explicit external networks or hostnames.

## Verify the fix

```sh
docker compose config --quiet && echo "config OK"
docker compose ps --format 'table {{.Name}}\t{{.Service}}\t{{.Status}}\t{{.Ports}}'
docker compose logs --tail=30 --no-color <service>
docker compose up -d --wait --wait-timeout 60; echo "wait exit=$?"
```

Passing: `config OK`, long-running services are `running` (and `healthy` where defined),
one-shot services exited 0, logs show no startup errors, `--wait` returns 0, and
`docker compose ls` shows one project with the intended name. After teardown,
`docker compose ps` is empty and no stale project network remains.

## Rollback and aftercare

- **Config rollback:** `docker compose down` (no `-v`), restore the previous Compose file and `.env`, then `docker compose up -d --build --wait`.
- **Image rollback:** redeploy the previous image tag/digest and `docker compose up -d --no-deps <service>`.
- **Volume loss:** after `down -v`, restore from backup into a fresh volume and update the volume name (see [volumes-bind-mounts-ownership.md](./volumes-bind-mounts-ownership.md)).
- **Aftercare:** commit `.env.example`, validate Compose in CI (`docker compose config --quiet`), pin versions/digests, avoid `down -v` in scripts, give each project a distinct `name:` or directory, and review orphans after renames.

## Common mistakes

- `docker compose restart` after editing Compose or the Dockerfile — nothing changes; use `up -d --build` / `--force-recreate`.
- `docker compose up -d` after source changes without `--build` for built services.
- `docker compose down -v` as routine cleanup — destroys database volumes.
- Short-syntax `depends_on` with apps that require a ready database.
- Setting `container_name:`, then trying to scale or run a second project copy.
- Committing `.env`/secret files, or expecting `--env-file` to populate container env without `env_file:`.
- Running `--remove-orphans` without checking the project directory/name, or sharing a Compose-created network without `external: true`.
- Using `docker compose exec` for one-off migrations instead of `run --rm --no-deps`.

## Official documentation

- [Docker Docs](https://docs.docker.com/) — official engine, CLI, networking, storage and security guides.
- [Docker Compose Docs](https://docs.docker.com/compose/) — Compose file reference and lifecycle commands.
- [Docker Engine security](https://docs.docker.com/engine/security/) — daemon, socket and host hardening guidance.

## Related pages

- [Ports, Networks, and Container DNS](./ports-networks-dns.md)
- [Volumes, Bind Mounts, and Ownership](./volumes-bind-mounts-ownership.md)
- [Containers: Logs, Exec, Stats, Exits, and Resource Limits](./containers-logs-exec-stats-exits.md)
- [Builds, Context, Cache, and Dockerfile Debugging](./builds-context-cache-dockerfile.md)
- [Disk Space, Cleanup, and Prune Safety](./disk-cleanup-prune-safety.md)
- [Install, Daemon, Socket Permissions, and Security Basics](./install-daemon-socket-permissions.md)
