---
title: Images, Registries, Auth, and Pull Limits
domain: docker
tags: [docker, images, registry, docker-hub, login, auth, pull-rate-limit, digest, multi-arch, tls, insecure-registry, mirror]
symptoms:
  - "toomanyrequests: You have reached your pull rate limit. You may increase the limit by authenticating and upgrading"
  - "429 Too Many Requests / toomanyrequests: Too Many Requests"
  - "pull access denied for ..., repository does not exist or may require 'docker login'"
  - "unauthorized: authentication required / denied: requested access to the resource is denied"
  - "manifest unknown / no matching manifest for linux/arm64/v8 in the manifest list entries"
  - "x509: certificate signed by unknown authority / http: server gave HTTP response to HTTPS client"
  - "Client.Timeout exceeded while awaiting headers / TLS handshake timeout"
  - "repository name must be lowercase / invalid reference format"
  - "image is being used by running container / conflict: unable to delete"
  - "docker login works as user but sudo docker pull says unauthorized"
risk: medium
---

# Images, Registries, Auth, and Pull Limits

## When to use

Use this page for `docker pull`/`push` failures, Docker Hub rate limits, registry login
problems, private registry TLS errors, choosing tags and digests, architecture mismatches,
image deletion conflicts, and registry mirrors/proxies. Commands never print credential
values; inspect `~/.docker/config.json` keys only.

## 30-second triage

1. Check which registry and auth entries exist without exposing secrets:
   ```sh
   jq -r '.auths // {} | keys[]' ~/.docker/config.json 2>/dev/null
   jq -r '.credsStore // empty, (.credHelpers // {} | to_entries[] | "\(.key) -> \(.value)")' ~/.docker/config.json 2>/dev/null
   echo "DOCKER_CONFIG=${DOCKER_CONFIG:-unset}"
   ```
   Healthy: the registry hostname you are pulling from appears in `auths` or a credential helper is configured.
2. Read the error prefix from `docker pull <image>`:
   ```text
   toomanyrequests / 429        -> Docker Hub rate limit or abuse limit
   unauthorized / denied        -> missing, expired, or wrong-scope credentials
   pull access denied           -> typo, private repo, or not logged in
   manifest unknown             -> tag does not exist
   no matching manifest         -> image has no build for your CPU architecture
   x509 / HTTP response to HTTPS-> private registry certificate or scheme problem
   Client.Timeout / TLS timeout -> DNS, proxy, firewall, or registry outage
   ```
3. Decision: rate limit -> auth/mirror section; auth -> login section; TLS -> CA or insecure-registry section; platform -> multi-arch section; tag -> pin digest section.

## Stop the bleeding

- Stop retry storms first: parallel CI jobs and loops hammering Docker Hub trigger the separate abuse limit (plain `429 Too Many Requests` / `toomanyrequests: Too Many Requests`, counted per IP across all accounts). Pause the pipeline, add exponential backoff, and deduplicate pulls.
- Never pass passwords or tokens with `docker login -p`; they leak into shell history and process lists. Use `--password-stdin` from a secret manager or CI secret variable:
  ```sh
  printf '%s' "$REGISTRY_TOKEN" | docker login registry.example.com -u "$REGISTRY_USER" --password-stdin
  ```
- Do not "fix" `x509` or `http: server gave HTTP response to HTTPS client` by adding `insecure-registries` for a production registry. That disables TLS verification and sends credentials in plaintext. Fix the CA trust instead.
- If a credential leaked into an image (`docker history --no-trunc`, `docker save`), rotate the credential immediately and rebuild from a clean base; the old image layers remain readable wherever the image was pushed.
- If a pull failed mid-extraction with `no space left on device`, free disk before retrying (see [disk-cleanup-prune-safety.md](./disk-cleanup-prune-safety.md)); a half-registered layer can leave a partial image.

## Root cause and investigation

### Image reference anatomy

`[registry[:port]/]namespace/name[:tag][@sha256:digest]`

- No registry hostname means Docker Hub (`docker.io`); `nginx` expands to `docker.io/library/nginx:latest`.
- Repository names must be lowercase: `repository name must be lowercase` or `invalid reference format` means uppercase characters, spaces, or a malformed host:tag combination. Example: `MyApp` -> `myapp`.
- Pushing a locally built image without a registry namespace (`docker push myapp:1.0`) targets `docker.io/library/myapp`, which you do not own: `denied: requested access to the resource is denied`. Tag with your namespace or private registry first.
- A digest (`@sha256:...`) is immutable; a tag is a mutable pointer. Production deployments should pin tags plus digest or digest alone.

### Login, credential storage, and common auth errors

`docker login <registry>` writes credentials to `~/.docker/config.json` either as base64
`auths` entries (encoding, not encryption) or via a credential helper configured in
`credsStore`/`credHelpers`. `docker logout <registry>` removes them.

| Error | Usual cause | Check / fix |
| --- | --- | --- |
| `unauthorized: authentication required` | No login for this registry, expired token, or CLI using a different config | Compare registry host in error with `jq '.auths \| keys' ~/.docker/config.json`; log in again |
| `pull access denied for X, repository does not exist or may require 'docker login'` | Typo in name, private repo, wrong registry, or missing permission | Verify name/tag; `docker login <registry>`; check token scopes |
| `denied: requested access to the resource is denied` | Push to a repo you do not own, wrong namespace, read-only token | Tag as `registry/namespace/name:tag` with your namespace; use a write-scoped token |
| Works as user, `sudo docker` says unauthorized | `sudo` reads `/root/.docker/config.json`, not yours | Run without `sudo` (docker group), or log in as the user that runs Docker |
| `unauthorized: incorrect username or password` | Wrong password, or using an account password where a token is required | Use a personal access token with the right scope |

CI notes: pass credentials via `--password-stdin` in a step that runs as the same user as
the build; set `DOCKER_CONFIG` to an isolated directory if multiple registries or jobs
share a host; never bake credentials into images or compose files. Registry tokens should
be read-only for pull-only CI and short-lived where the registry supports it.

### Docker Hub pull rate limits

Docker Hub limits pulls per 6-hour window per IPv4 address or IPv6 /64 subnet:

| Account type | Pulls per 6 hours |
| --- | --- |
| Unauthenticated | 100 |
| Personal (authenticated) | 200 |
| Pro, Team, Business (authenticated) | Unlimited (fair use) |

- Pull-limit error includes the rate-limit link: `toomanyrequests: You have reached your pull rate limit. You may increase the limit by authenticating and upgrading: https://www.docker.com/increase-rate-limits`.
- A plain `429 Too Many Requests` or `toomanyrequests: Too Many Requests` is the abuse limit (thousands of requests per minute per IP), not the pull quota; fix retry loops.
- A multi-arch image counts one pull per platform manifest fetched; version checks do not count.
- Check remaining quota with the registry API headers (requires `curl` and `jq`):
  ```sh
  TOKEN=$(curl -fsSL "https://auth.docker.io/token?service=registry.docker.io&scope=repository:library/alpine:pull" | jq -r .token)
  curl -sI -H "Authorization: Bearer $TOKEN" -H "Accept: application/vnd.oci.image.index.v1+json" \
    https://registry-1.docker.io/v2/library/alpine/manifests/latest | grep -i 'ratelimit\|docker-ratelimit'
  ```
  Expect headers like `ratelimit-limit: 100;w=21600` and `ratelimit-remaining: 20;w=21600`. If no `ratelimit` headers appear, the image or IP is unlimited (publisher partnership or paid plan).

Mitigations: authenticate all pulls with a free account or CI token (100 -> 200);
use a Pro/Team plan for heavy CI; pull by digest and cache images in CI; reduce matrix
duplication; configure a Docker Hub registry mirror (`registry-mirrors` in `daemon.json`)
or a pull-through cache for public images; mirror critical base images into your own
registry (GHCR, ECR, Quay, GitLab, self-hosted `registry:2`) and pull from there.
Mirrors do not grant access to private Docker Hub repositories and do not bypass abuse
limits. Respect Docker Hub's terms when using pull-through caches.

### Registry connectivity, proxy, and TLS

- `Client.Timeout exceeded while awaiting headers`, `TLS handshake timeout`, `i/o timeout`: check host network first (`curl -v https://registry-1.docker.io/v2/` returns `401 Unauthorized` when reachable — that is healthy). The daemon does not inherit shell proxy variables; configure `HTTP_PROXY`/`HTTPS_PROXY`/`NO_PROXY` in a systemd drop-in (see [install-daemon-socket-permissions.md](./install-daemon-socket-permissions.md)) and restart Docker. Corporate TLS inspection requires trusting the corporate CA on the daemon host (system trust store) or in `/etc/docker/certs.d/<registry>/ca.crt`.
- `dial tcp: lookup registry-1.docker.io on 127.0.0.53:53: server misbehaving`: daemon DNS problem, not container DNS. Fix host resolver or set `"dns"` in `daemon.json` (see [ports-networks-dns.md](./ports-networks-dns.md)).
- `x509: certificate signed by unknown authority`: private registry uses a certificate from a CA the daemon does not trust. Copy the CA certificate to `/etc/docker/certs.d/<registry-host[:port]>/ca.crt` on the daemon host (filename must end in `.crt`; for a registry on port 5000 the directory is `/etc/docker/certs.d/registry.example.com:5000/`). Verify the chain with:
  ```sh
  openssl s_client -connect registry.example.com:443 -servername registry.example.com </dev/null 2>/dev/null | openssl x509 -noout -issuer -subject -dates
  ```
  Then retry `docker pull`. If the certificate is valid but the hostname is wrong, fix the certificate SANs instead of trusting it.
- `http: server gave HTTP response to HTTPS client`: registry is plain HTTP. Prefer enabling TLS on the registry. For an isolated lab registry only, add `"insecure-registries": ["registry.local:5000"]` to `/etc/docker/daemon.json`, validate, and restart Docker. This sends registry credentials and image data unencrypted; never use it for internet-facing registries.

### Platform and tag errors

- `manifest unknown`: the tag does not exist. Check available tags in the registry UI or `docker buildx imagetools inspect <image>` / `docker manifest inspect <image>`. Pin a real version.
- `no matching manifest for linux/arm64/v8 in the manifest list entries` (or `linux/amd64`): the image is not published for your host architecture. Check `docker image inspect <image> --format '{{.Os}}/{{.Architecture}}'`. Options: use a multi-arch image, run with `--platform linux/amd64` (requires emulation; slow, not for production), or build your own multi-arch image with buildx (see [builds-context-cache-dockerfile.md](./builds-context-cache-dockerfile.md)).
- Compose can pin digests for you: `docker compose config --resolve-image-digests` prints the file with tags resolved to digests.

### Inspecting, saving, and deleting images

```sh
docker image ls --format 'table {{.Repository}}\t{{.Tag}}\t{{.ID}}\t{{.Size}}'
docker image history --no-trunc <image> | head -30
docker image inspect <image> --format '{{.Os}}/{{.Architecture}} {{.Config.User}} {{json .RepoDigests}}'
docker save -o app.tar registry.example.com/team/app:1.2.3
docker load -i app.tar
```

`docker rmi <image>` fails when a container references it:

```text
Error response from daemon: conflict: unable to delete 3f2c... (must be forced) - image is being used by stopped container ...
Error response from daemon: conflict: unable to remove repository reference "app:dev" (must force) - container ... is using its referenced image ...
```

Find referencing containers with `docker ps -a --filter ancestor=<image>` (add `--filter status=running` or `status=exited`), remove or retag them, then delete. `docker rmi -f` untags and can leave dangling layers; use it only for disposable images. Deleting unused images safely is covered in [disk-cleanup-prune-safety.md](./disk-cleanup-prune-safety.md).

## Solutions

### Safe default

1. **Authenticate with `--password-stdin` and verify.**
   ```sh
   printf '%s' "$REGISTRY_TOKEN" | docker login registry.example.com -u "$REGISTRY_USER" --password-stdin
   docker pull registry.example.com/team/app:1.2.3
   ```
   Log out on shared machines when done: `docker logout registry.example.com`. Keep `~/.docker/config.json` at mode `600`; prefer `credsStore`/`credHelpers` (desktop, pass, secretservice, wincred) over plain `auths`.

2. **Handle Docker Hub rate limits.**
   - `docker login` with your Docker ID (Personal: 200 pulls/6h) or a CI read-only token; verify `jq '.auths | keys' ~/.docker/config.json` shows `https://index.docker.io/v1/`.
   - Pull pinned digests and cache them in CI (`docker save`/`docker load`, registry cache, or runner-local cache).
   - For heavy CI, upgrade to a paid plan or mirror base images to a registry you control; pull those instead of Docker Hub.
   - Avoid anonymous parallel pulls; add retry with backoff and stop the job on 429.

3. **Push images correctly.**
   ```sh
   docker tag app:dev registry.example.com/team/app:1.2.3
   docker push registry.example.com/team/app:1.2.3
   docker pull registry.example.com/team/app@sha256:<digest>
   ```
   Tag with a version or git SHA plus digest, not only `latest`; verify the pushed manifest with `docker buildx imagetools inspect registry.example.com/team/app:1.2.3` (or `docker manifest inspect`).

4. **Fix private registry TLS properly.** Install the CA at `/etc/docker/certs.d/<registry-host[:port]>/ca.crt`, verify with `openssl s_client`, and retry. Use `insecure-registries` only for isolated lab registries and document the risk; remove it after enabling TLS.

5. **Pin platforms deliberately.** Pull and run the architecture you deploy to; for multi-arch images use `--platform linux/amd64` in CI builds and deployments. Verify with `docker image inspect --format '{{.Os}}/{{.Architecture}}'`.

### Alternatives and trade-offs

- **Registry mirror / pull-through cache:** `"registry-mirrors": ["https://mirror.example.com"]` in `daemon.json`, validate, restart Docker. Mirrors only apply to Docker Hub images, do not make private repositories accessible, and add a trust dependency on the mirror operator; for authenticated pulls the daemon still contacts Docker Hub for auth.
- **Cloud/alternative registries:** GHCR, Amazon ECR Public, Quay, GitLab Container Registry, and a self-hosted `registry:2` distribute load and often have separate limits. Each has its own login flow, token scopes, and image naming (`ghcr.io/org/app:tag`); self-hosted registries need TLS and auth in front.
- **Copy images without a local Docker daemon:** tools such as `skopeo` or `crane` copy multi-arch manifests between registries directly; useful for air-gapped mirrors and CI, but add a tool dependency and need their own credential setup.
- **Air-gapped transfer:** `docker save` on the connected host, transfer the tar, `docker load` on the target. Includes all platforms present locally and is large; do not use it as a routine deploy path.
- **Image scanning:** `docker scout cves <image>` (Docker Scout plugin) or Trivy/Grype. Scans find known CVEs but do not fix base-image age; pair with a rebuild cadence.

## Verify the fix

```sh
docker pull registry.example.com/team/app:1.2.3
docker image inspect registry.example.com/team/app:1.2.3 --format '{{.Os}}/{{.Architecture}} {{index .RepoDigests 0}}'
docker push registry.example.com/team/app:1.2.3
curl -sS -o /dev/null -w '%{http_code}\n' https://registry.example.com/v2/
```

Passing: pulls complete with `Status: Downloaded newer image` or `Image is up to date`;
the inspect output shows the expected platform and a `@sha256:` digest; push reports
layer progress and a digest; `/v2/` returns `401` (TLS and endpoint reachable; `200`
would mean an open registry — restrict it). Rate-limit checks show `ratelimit-remaining`
above zero or no limit headers.

## Rollback and aftercare

- **Logout / credential cleanup:** `docker logout <registry>`; if a token leaked, revoke it at the registry and log in with a new one.
- **Revert daemon registry settings:** restore `/etc/docker/daemon.json.bak`, validate, restart Docker; remove `insecure-registries` and mirrors you no longer trust.
- **Bad image pushed:** redeploy the previous digest; re-push a corrected build with a new version tag rather than overwriting a tag others already pulled.
- **Aftercare:** pin base images by digest in Dockerfiles, rebuild regularly for CVEs, rotate CI tokens, avoid `latest` in production, document registry TLS/CA expiry dates, and monitor rate-limit headers in CI logs.

## Common mistakes

- `docker login -p <password>` — leaks the secret into shell history and process listings.
- Logging in as your user, then running `sudo docker` — root reads a different config and reports `unauthorized`.
- Pushing an untagged local image (`docker push app`) — targets `docker.io/library/app` and fails with `denied`.
- Disabling TLS verification with `insecure-registries` for an internet-facing registry.
- Assuming a registry mirror bypasses pull limits for private or authenticated pulls.
- Pulling a foreign-architecture image with `--platform` for production and wondering why it is slow.
- Using `:latest` in production; rollbacks become non-reproducible.
- `docker rmi -f` on an image still used by containers — leaves dangling layers and breaks rollbacks.
- Treating `manifest unknown` as an auth error; it usually means a wrong tag.

## Official documentation

- [Docker Docs](https://docs.docker.com/) — official engine, CLI, networking, storage and security guides.
- [Docker Compose Docs](https://docs.docker.com/compose/) — Compose file reference and lifecycle commands.
- [Docker Engine security](https://docs.docker.com/engine/security/) — daemon, socket and host hardening guidance.

## Related pages

- [Builds, Context, Cache, and Dockerfile Debugging](./builds-context-cache-dockerfile.md)
- [Disk Space, Cleanup, and Prune Safety](./disk-cleanup-prune-safety.md)
- [Install, Daemon, Socket Permissions, and Security Basics](./install-daemon-socket-permissions.md)
- [Compose Workflows and Troubleshooting](./compose-workflows.md)
- [Ports, Networks, and Container DNS](./ports-networks-dns.md)
