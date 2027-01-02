---
title: "CI/CD Deployment, Zero-Downtime Releases, and Rollback"
domain: deploy
tags: [ci-cd, github-actions, deploy, zero-downtime, blue-green, rolling, symlink, release, rollback, healthcheck, migrations, rsync, ssh]
symptoms:
  - "Deploy failed halfway and the site is serving a broken or partial release"
  - "Need to roll back to the previous version quickly"
  - "Deploy causes 502 or downtime during restarts"
  - "How to structure release directories and atomic symlink switches"
  - "GitHub Actions deploy job fails with permission denied or host key verification failed"
  - "Database migration broke the old version during a rolling deploy"
risk: high
---

# CI/CD Deployment, Zero-Downtime Releases, and Rollback

## When to use

You are automating deployments from CI (GitHub Actions or similar), replacing manual `scp`/`git pull` on the server, reducing deploy downtime, or designing a release layout that lets you roll back in seconds. This page covers build-once pipelines, release directories with atomic symlink switching, health-gated activation, blue-green and rolling strategies, backward-compatible migrations, and rollback drills. For server-side service setup see [systemd Services](./systemd-service-deploy.md); for containers see [Docker Compose](./docker-compose-deployment.md).

## 30-second triage

1. What is actually live right now?
   ```sh
   readlink -f /srv/myapp/current                  # symlink layout
   systemctl show myapp -p ActiveState,ExecMainStartTimestamp,NRestarts
   docker compose ps                               # container layout
   curl -fsS https://example.com/healthz && echo UP
   ```
   Compare the live release ID with the commit or image tag from the last successful pipeline run.
2. Where did the last deploy stop? Read the CI job log for the failing step (build, upload, activate, smoke test), then on the server:
   ```sh
   sudo journalctl -u myapp --since '15 min ago' --no-pager
   ```
3. Decision: if the site is broken, **roll back first** and debug the failed release afterward. If the deploy merely has not finished, check whether the health gate aborted before switching traffic.

## Stop the bleeding

Switch the symlink back to the previous release and restart the service (or reload nothing for static sites):

```sh
readlink -f /srv/myapp/current /srv/myapp/previous
ln -sfn "$(readlink -f /srv/myapp/previous)" /srv/myapp/current.next
sudo mv -Tf /srv/myapp/current.next /srv/myapp/current
sudo systemctl restart myapp
curl -fsS http://127.0.0.1:3000/healthz && echo rolled-back
```

For a container deploy, set the previous image tag and recreate only the app service:

```sh
docker compose up -d --no-deps --wait app      # with APP_IMAGE pinned to the previous tag
```

For a static site served from a symlinked directory, the swap itself is the rollback — no service restart is needed. **DANGER:** do not roll back code across a destructive database migration without a verified backup; restoring a dump loses every write since that backup. Keep the failed release directory on disk until the incident is understood, and never `rm -rf` the `previous` release while diagnosing.

## Root cause and investigation

### Step 1: Understand where the current deploy pipeline fails

| Stage | Typical failure | Check |
| --- | --- | --- |
| Build/test | Failing tests, missing toolchain, lockfile drift | CI job log; reproduce locally with the same command |
| Upload | SSH host key, key permissions, disk full on server | `df -h /srv`, `ssh -v`, `~/.ssh/known_hosts` on runner |
| Activate | Unit file path, permissions, port conflict, crash on start | `journalctl -u myapp`, `systemctl status myapp` |
| Verify | Health endpoint failing, wrong URL, timeout too short | `curl -v` from the server and from outside |

### Step 2: Release-directory layout

```text
/srv/myapp/releases/<release-id>/     # immutable build output
/srv/myapp/shared/{.env,uploads}      # survives deploys
/srv/myapp/current  -> releases/...   # live symlink, swapped atomically
/srv/myapp/previous -> releases/...   # rollback target
```

- Each deploy gets its own immutable directory; never overwrite files in a live release.
- The systemd unit points at the symlink: `ExecStart=/srv/myapp/current/myapp` and `WorkingDirectory=/srv/myapp/current`. Environment files live in `shared/` and are referenced by absolute path.
- Switching is an atomic `rename(2)` of the symlink: `ln -sfn <new> current.next && mv -Tf current.next current`. Never do `rm current && ln -s new current` — that leaves a window where the path does not exist.
- `ln -sfn new current` directly works on macOS/BSD too but is unlink+symlink on some implementations; on Linux servers prefer the `mv -Tf` pattern.
- Nginx follows the symlink on each request, so static sites switch with zero downtime; if `open_file_cache` is enabled, reload Nginx to drop cached descriptors.

### Step 3: Why symlink + restart is not zero downtime

Swapping the symlink is instant, but restarting a single app process still has a gap between `SIGTERM` and the new process accepting connections (typically 1–10 seconds; longer if graceful shutdown waits for keep-alive connections). To eliminate that gap you need at least two listeners or a socket held open by something else:

- **Blue-green:** run two instances (`blue` on `127.0.0.1:3001`, `green` on `127.0.0.1:3002`), start the idle color with the new release, health-check it, switch the proxy upstream, and keep the old color running for instant rollback.
- **Rolling:** run N replicas behind a load balancer and replace one at a time, removing an instance from rotation before stopping it and adding the new one only after its health check passes.
- **Socket activation:** systemd owns the listening socket via `myapp.socket`; connections queue while the app restarts. Minimal moving parts, but the app must accept an inherited file descriptor.

### Step 4: Database migrations during zero-downtime releases

During blue-green or rolling deploys, old and new code run at the same time. Use expand-contract:

1. **Expand:** add nullable columns, new tables, or indexes (`CREATE INDEX CONCURRENTLY` in PostgreSQL) without breaking old code. Deploy the app version that writes both old and new shapes.
2. **Migrate:** backfill data in batches; verify counts and checksums.
3. **Switch:** deploy the version that reads the new shape and stops writing the old one.
4. **Contract:** after the rollback window closes, drop the old columns/tables in a separate release.

Never ship a destructive migration in the same release as the code that depends on it — a rollback then has no valid schema to run against.

### Step 5: CI/CD authentication and safety

- Use a dedicated `deploy` user with an SSH key stored as a CI secret; pin the server's host key in `known_hosts` instead of disabling verification. `StrictHostKeyChecking=no` invites man-in-the-middle attacks on your deploy path.
- Restrict what the deploy user can do: own `/srv/myapp` (symlinks and uploads) and allow only the specific restart commands through sudoers:
  ```sudoers
  # /etc/sudoers.d/myapp-deploy  (validate with: sudo visudo -cf /etc/sudoers.d/myapp-deploy)
  deploy ALL=(root) NOPASSWD: /usr/bin/systemctl restart myapp, /usr/bin/systemctl reload nginx
  ```
- Prefer short-lived OIDC federation for cloud providers over long-lived access keys; for registries, use a scoped token.
- Pin third-party actions to a full commit SHA (or at least a reviewed major version), and set minimal workflow `permissions:` (`contents: read`).

## Solutions

### Safe default

Release-directory deploy with a health-gated activation script and automatic rollback.

Server bootstrap (one time, as an admin):

```sh
sudo useradd --system --create-home --shell /bin/bash deploy
sudo install -d -o deploy -g deploy -m 0755 /srv/myapp/releases /srv/myapp/shared /srv/myapp/bin
sudo -u deploy ssh-keygen -t ed25519 -N '' -f /home/deploy/.ssh/id_ed25519   # if the server generates its own key
```

Point the systemd unit at the symlink (`ExecStart=/srv/myapp/current/myapp`, `WorkingDirectory=/srv/myapp/current`) and restart via sudoers as shown above.

`/srv/myapp/bin/activate` (owned by `deploy`, mode `0755`):

```bash
#!/usr/bin/env bash
set -euo pipefail
root=/srv/myapp
release="${1:?usage: activate <release-id>}"
target="$root/releases/$release"
test -x "$target/myapp" || { echo "missing binary: $target/myapp" >&2; exit 1; }
previous="$(readlink -f "$root/current" 2>/dev/null || true)"
swap() { ln -sfn "$1" "$root/current.next" && mv -Tf "$root/current.next" "$root/current"; }
swap "$target"
sudo -n systemctl restart myapp
ok=0
for _ in $(seq 1 30); do
  curl -fsS --max-time 2 http://127.0.0.1:3000/healthz >/dev/null 2>&1 && { ok=1; break; }
  sleep 2
done
if [ "$ok" -ne 1 ]; then
  echo "health check failed for $release; rolling back" >&2
  if [ -n "$previous" ] && [ -x "$previous/myapp" ]; then swap "$previous"; sudo -n systemctl restart myapp; fi
  exit 1
fi
[ -n "$previous" ] && ln -sfn "$previous" "$root/previous"
echo "activated $release"
```

GitHub Actions workflow (`.github/workflows/deploy.yml`):

```yaml
name: deploy
on:
  push:
    branches: [main]
permissions:
  contents: read
concurrency:
  group: deploy-production
  cancel-in-progress: false
jobs:
  test:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v7
      - run: make test
  deploy:
    needs: test
    runs-on: ubuntu-latest
    environment: production
    env:
      SSH_HOST: ${{ secrets.DEPLOY_HOST }}
      SSH_USER: ${{ secrets.DEPLOY_USER }}
      SSH_KEY: ${{ secrets.DEPLOY_SSH_KEY }}
      KNOWN_HOSTS: ${{ secrets.DEPLOY_KNOWN_HOSTS }}
    steps:
      - uses: actions/checkout@v7
      - run: make build-release        # produces dist/myapp for linux/amd64
      - name: Configure SSH
        run: |
          install -m 700 -d ~/.ssh
          printf '%s\n' "$SSH_KEY" > ~/.ssh/id_ed25519 && chmod 600 ~/.ssh/id_ed25519
          printf '%s\n' "$KNOWN_HOSTS" > ~/.ssh/known_hosts
      - name: Upload and activate
        run: |
          ssh "$SSH_USER@$SSH_HOST" "mkdir -p /srv/myapp/releases/${GITHUB_SHA}"
          rsync -az --delete dist/ "$SSH_USER@$SSH_HOST:/srv/myapp/releases/${GITHUB_SHA}/"
          ssh "$SSH_USER@$SSH_HOST" "/srv/myapp/bin/activate ${GITHUB_SHA}"
      - run: curl -fsS --retry 5 --retry-delay 2 --max-time 10 https://example.com/healthz
```

For a container deploy, the same pattern uses immutable tags: CI builds and pushes `registry.example.com/myapp:${GITHUB_SHA}`, then on the server runs `docker compose pull app && docker compose up -d --no-deps --wait app` with `APP_IMAGE` set to that tag; rollback means pointing `APP_IMAGE` back at the previous tag.

### Alternatives and trade-offs

- **Blue-green with a proxy switch** — near-zero downtime and instant rollback (flip the upstream back), at the cost of running two instances and requiring backward-compatible sessions/migrations. Switch Nginx by rewriting an upstream file (`upstream myapp { server 127.0.0.1:3001 max_fails=3 fail_timeout=10s; }` with green on 3002), then `sudo nginx -t && sudo systemctl reload nginx`. Caddy can switch upstreams via its Caddyfile or localhost admin API.
- **Rolling deployment across multiple servers/replicas** — no downtime at scale, but needs a load balancer, health checks, connection draining, and strict migration discipline; overkill for a single VM.
- **systemd socket activation** — close to zero downtime on one host with minimal extra infrastructure; the app must support inherited sockets and you still need a rollback path.
- **Static site symlink swap** — already zero downtime with no process to restart; make sure HTML is `no-cache` so clients pick up the new asset hashes (see [Caching and Security Headers](./caching-compression-security-headers.md)).
- **Feature flags** — decouple deploy from release: ship dark, enable gradually, disable instantly without redeploying. Adds flag-management code or a service; excellent for risky changes.

## Verify the fix

```sh
readlink -f /srv/myapp/current                   # matches the intended release
curl -fsS http://127.0.0.1:3000/healthz && echo OK
curl -fsS https://example.com/healthz && echo public-OK
systemctl is-active myapp && systemctl show myapp -p NRestarts
sudo journalctl -u myapp --since '5 min ago' --no-pager
```

Run a rollback drill in staging before relying on it in production: deploy a deliberately failing build and confirm `activate` exits non-zero and the previous release is serving again; then deploy a good build and roll back manually via `previous`. Passing result: the live symlink points at the new release only after the health check passes, public smoke tests return `200`, and rolling back restores the old release within one health-check interval.

## Rollback and aftercare

- **Rollback commands:** rerun `activate` with the release ID from `readlink -f /srv/myapp/previous`, or run the symlink swap and `systemctl restart myapp` shown in Stop the bleeding. For containers, recreate with the previous pinned tag.
- **Retention:** keep at least the last 3–5 releases and the failed release; prune older ones on a schedule (for example after the rollback window closes), never automatically before verification.
- **Database:** take a dump before every migration; design migrations to be backward compatible for one release; if a rollback requires a data restore, **DANGER:** restoring overwrites live data written since the backup — freeze writes first and confirm the backup file size and restore test.
- **Aftercare:** watch 5xx rate, latency, and restart counts for 15–30 minutes after deploy; record the deployed SHA and time; rotate deploy keys periodically; audit sudoers; make sure the rollback procedure is written in the runbook and tested, not improvised during an incident.

## Common mistakes

- `rsync --delete` with a wrong source or target (missing trailing slash or wrong directory) wiping the live release or `shared/` data. **DANGER:** always dry-run with `rsync -n` before adding `--delete`, and never sync onto `shared/` or `current`.
- Deploying by overwriting files in place, so a failed upload leaves a half-old, half-new release with no rollback point.
- Replacing the `current` symlink with `rm current && ln -s new current`, creating a 404 window; use the atomic rename pattern.
- Shipping a destructive migration together with code that requires it, then discovering rollback is impossible.
- Deleting the previous release "to save disk" before the new release has been verified.

## Official documentation

- [GitHub Actions documentation](https://docs.github.com/en/actions) — workflow syntax, secrets, environments, concurrency, and security hardening.
- [Deploying with GitHub Actions](https://docs.github.com/en/actions/deployment/about-deployments/deploying-with-github-actions) — deployment jobs, environments, and protection rules.
- [Use Compose in production](https://docs.docker.com/compose/how-tos/production/) — image rebuild/recreate workflow and production overrides for container deploys.

## Related pages

- [Deploying App Services with systemd](./systemd-service-deploy.md)
- [Docker Compose Deployment](./docker-compose-deployment.md)
- [Web Server Configuration: Nginx, Apache, and Caddy](./web-server-config-nginx-apache-caddy.md)
- [HTTP Errors, Logs, and Monitoring](./http-errors-logs-and-monitoring.md)
- [Caching, Compression, Security Headers, and Performance](./caching-compression-security-headers.md)
- [CI/CD and Release Norms](../engineering/norms-ci-cd-release.md)
