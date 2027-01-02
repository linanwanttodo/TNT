---
title: Release Rollback
domain: playbooks
tags: [rollback, release, deploy, revert, kubernetes, docker, migration, feature-flag]
symptoms:
  - "bad deploy broke production"
  - "new release causes errors, latency, or crash loops"
  - "need to roll back a deployment or revert a commit"
  - "kubectl rollout undo / docker compose previous image"
  - "database migration made rollback unsafe"
  - "feature flag kill switch"
  - "回滚 / 发布出问题 / 版本回退 / 灰度失败"
risk: high
---

# Release Rollback

## When to use

Use this page when a release caused errors, latency, crashes, or data problems, and when preparing a rollback plan before shipping. A release includes more than code: container images, config, secrets, database migrations, static assets, caches, feature flags, infrastructure, and client apps. The goal is to return to the last known good state quickly and safely, without losing data. If the service is down right now, run this alongside [Incident First 15 Minutes, Escalation, and Asking for Help](./incident-and-escalation.md).

## 30-second triage

1. **Confirm the release is the cause:** error rate or latency moved with the rollout, failures started at deploy time, or a canary shows the same errors. Check version and rollout state:

```sh
curl -fsS https://your-service/version
kubectl rollout status deployment/app
kubectl rollout history deployment/app | tail -5
kubectl get pods -l app=app -o wide
docker compose ps
docker compose images app
```

2. **Check whether rollback is safe before doing it:**
   - Did the release run a database migration? Is it additive/backward-compatible, or did it drop/rename columns or rewrite data?
   - Did config, secrets, feature flags, static assets, or queue/message schemas change?
   - Were other services or clients deployed together with this release?
3. **Choose the path:**

| Situation | Action |
| --- | --- |
| Code/config bug, schema still compatible | Roll back to the previous artifact now |
| Change is behind a feature flag | Turn the flag off first (fastest, no deploy) |
| Destructive migration already ran | Do not blindly run the old app; roll forward or restore from backup |
| Canary/partial rollout failing | Stop the rollout and shift traffic back; keep healthy pods |
| Static assets/CDN changed | Roll back assets and HTML together and purge caches |

## Stop the bleeding

- **Freeze further changes:** pause the rollout and stop the deploy pipeline:

```sh
kubectl rollout pause deployment/app
# stop CI/CD auto-deploy or pause GitOps sync before editing manifests
```

- **Capture the bad state before replacing it** (you will need it for the postmortem):

```sh
kubectl get deployment app -o yaml > /tmp/bad-deploy.yaml
kubectl logs -l app=app --tail=200 > /tmp/bad-pods.log
kubectl logs --previous <failing-pod> > /tmp/bad-previous.log 2>/dev/null
docker compose logs --tail=200 app > /tmp/bad-compose.log
```

- **Record the exact running artifact** so you can restore or inspect it later: image digest (`kubectl get deploy app -o jsonpath='{.spec.template.spec.containers[*].image}'`), git commit, config checksum, migration version.
- **If data may be at risk, snapshot the database before rollback** (`pg_dump -Fc`, volume snapshot). If the new release corrupted data, stop writes first and see [Data-Loss Prevention and Backup/Restore Drills](./data-loss-and-backup-drills.md).
- **DANGER:** do not `git reset --hard` and force-push a shared branch to "undo" a release. Use `git revert` to create a new commit, or redeploy the previous artifact. Do not roll back an app across a destructive migration without a compatibility check and a backup. Do not delete the bad image, ReplicaSet, or logs before the postmortem. Do not roll back security patches without a compensating control.
- **DANGER:** restoring a database over production is destructive and loses all writes since the backup; restore to a scratch database first, verify, then schedule a controlled cutover.

## Root cause and investigation

Find out what changed in the release while mitigation runs:

```sh
git log --oneline <last-good-tag>..HEAD
git diff --stat <last-good-tag>..HEAD
git diff <last-good-tag>..HEAD -- migrations/ config/ deploy/
```

- **Kubernetes:** `kubectl describe deployment app`, `kubectl get events --sort-by=.lastTimestamp | tail -30`, `kubectl describe pod <pod>` (look for `CrashLoopBackOff`, `ImagePullBackOff`, `OOMKilled`, failed readiness/liveness probes, `CreateContainerConfigError`), `kubectl logs --previous <pod>`, `kubectl top pods`.
- **Docker Compose:** `docker compose ps`, `docker compose logs --tail=200 app`, `docker inspect --format '{{.State.OOMKilled}} {{.State.ExitCode}} {{.RestartCount}}' <container>`, `docker inspect --format '{{.Config.Image}} {{.Image}}' <container>`.
- **Migrations:** check the migration history table (`flyway_schema_history` for Flyway, `schema_migrations` for golang-migrate, `alembic_version` for Alembic, `django_migrations` for Django, `_prisma_migrations` for Prisma) and read the release's migration files. Additive changes (new nullable column, new table, new index) are usually safe for the previous app version. Destructive changes (drop/rename column, type change, backfill that rewrote data, NOT NULL without default) are not.
- **Common release failure causes:** missing env var or secret, bad config default, failed or skipped migration, API contract mismatch with another service, missing static asset, dependency version change, resource limit too low, wrong image architecture (`exec format error`), readiness probe misconfigured, cache key/format change, feature flag default flipped, expired certificate bundled in the release, and rolling out to all pods at once.

## Solutions

### Safe default

Roll back to the **exact previous artifact**, not a fresh rebuild from old source.

1. **Identify the last known good artifact:** previous image digest/tag, previous git tag, previous build number, previous config revision. Prefer an immutable digest (`repo/app@sha256:...`) over a mutable tag.
2. **Roll back the workload:**

**Kubernetes**

```sh
kubectl rollout history deployment/app
kubectl rollout history deployment/app --revision=3    # inspect image/env of target revision
kubectl rollout undo --dry-run=server deployment/app    # preview target revision
kubectl rollout undo deployment/app --to-revision=3   # expected: deployment.apps/app rolled back
kubectl rollout status deployment/app --timeout=5m
```

`kubectl rollout undo` restores the Deployment's pod template only. It does **not** revert ConfigMaps, Secrets, Service/RBAC objects, database migrations, PVCs, or replica counts. Roll back config separately, and prefer versioned ConfigMap/Secret names (content-hash suffixes) so the old pod template points at the old config.

**Docker Compose**

```sh
# 1. Edit compose.yaml or .env: set the previous image tag or digest
#    image: registry.example.com/app:1.4.1   (or @sha256:...)
# 2. Pull and recreate only the affected service
docker compose pull app
docker compose up -d --force-recreate app   # expected: Container app Recreated / Started
docker compose ps
```

Compose has no built-in rollback command; it recreates the service when the image or config changes. If it says the container is "up to date", the file was not saved or a different compose file/env is in use; `--force-recreate` forces the change.

**Docker Swarm**

```sh
docker service rollback app            # restores the previous service spec
docker service ps app                  # confirm tasks converge on the old image
```

**Git / config / IaC**

```sh
git revert --no-edit <bad-commit>      # safe: creates a new commit
git revert -m 1 <merge-commit>         # revert a merge commit via parent 1
```

Push through the normal review/emergency process, then redeploy from the reverted commit. For infrastructure-as-code, check out the previous tag, review `terraform plan` (or equivalent), and apply only the expected changes.

3. **Roll back everything that shipped together:** config and secrets (to previous versions), static assets and HTML manifest (purge CDN cache; update service worker), feature flags, queue schemas, and dependent services. A code rollback with new config or new assets is half a rollback.
4. **Handle the database deliberately:** keep additive schema changes in place while the old app runs (expand/contract pattern). If the migration was destructive, prefer roll-forward or restore from a verified backup into a scratch database, verify, then cut over during a window. Never let the old app run against an incompatible schema.
5. **Verify** (next section), then unfreeze the pipeline only after the root cause is understood or a guard is in place.

### Alternatives and trade-offs

- **Roll forward (hotfix):** faster when rollback is impossible (destructive migration, mobile clients, external API consumers) but keeps users exposed longer and requires a fast, reliable pipeline. Best when the fix is small and well understood.
- **Feature flag kill switch:** seconds to apply, no deploy, easy to reverse; only works if the risky code shipped behind a flag, and flags need their own tests and cleanup.
- **Blue-green / canary traffic shift:** roll back by shifting traffic to the old environment or scaling the old ReplicaSet up; requires two compatible versions and schema compatibility, but gives near-instant rollback with minimal in-flight disruption.
- **Database restore:** last resort for corrupted data; loses everything after the backup (RPO) and takes time (RTO). Always restore to scratch first.
- **Pin by digest vs tag:** digests are exact and auditable; tags are human-readable but can be moved or deleted. Keep previous images in the registry for at least your rollback window; do not run `docker image prune -a` or registry retention policies that delete the last good version.
- **Mobile and desktop clients:** installed versions cannot be rolled back. Ship server-side feature flags, keep APIs backward-compatible for at least one client version, and halt phased rollouts at the store/console when needed.
- **Migration safety practices:** additive-only in the same release, expand/contract across two releases, test the previous app version against the new schema in staging, back up before destructive migrations, and never combine a destructive migration with an application rollback plan.

**macOS / Windows notes:** `kubectl` and Docker Compose commands are identical. For native services use `launchctl kickstart -k system/<label>` (macOS) or `Restart-Service <name>` / `sc.exe stop <name>` (Windows); for IIS/.NET use a slot swap or the previous deployment artifact.

## Verify the fix

- Rollout is complete and the intended artifact is actually running:

```sh
kubectl rollout status deployment/app --timeout=5m
kubectl get deploy app -o jsonpath='{.spec.template.spec.containers[*].image}{"\n"}'
kubectl get pods -l app=app
docker compose ps
docker compose images app
```

- Health and version endpoints report the old version and `200`:

```sh
curl -fsS https://your-service/version
curl -fsS -o /dev/null -w '%{http_code} %{time_total}s\n' https://your-service/health
```

- Error rate and latency are back to baseline for at least 15 minutes; logs show no new errors; no `CrashLoopBackOff`, `OOMKilled`, or restart loops.
- The critical user path works end to end (login, checkout, API call), not just `/health`.
- Database queries used by the old version work; no migration errors; queues drain normally.
- Static assets load without 404s; CDN cache and service worker are not serving mixed old/new bundles; clients are not stuck on stale cache.
- Feature flags and config are in the expected state.

## Rollback and aftercare

- If the rollback itself fails: check that the old image still exists in the registry (`docker manifest inspect <image>`), check cluster capacity and events, confirm ConfigMap/Secret names referenced by the old template still exist, and consider traffic shift or failover. Escalate using [Incident First 15 Minutes, Escalation, and Asking for Help](./incident-and-escalation.md).
- Preserve the bad deployment manifest, logs, image digest, and migration state for the postmortem; do not delete the bad image or ReplicaSet until the investigation is complete.
- Fix forward on a branch with a regression test that reproduces the failure; redeploy only after CI passes and the rollback plan is updated.
- Clean up: remove orphaned resources from the bad release (new ConfigMaps, Jobs, feature flags, DNS entries), restore the deploy freeze rules, and update the runbook with what actually happened.
- Add the missing guardrail: canary/gradual rollout, automated rollback on SLO burn, backward-compatibility check for migrations, schema-compatibility tests, image digest pinning, or a smoke test in the deploy pipeline.

## Common mistakes

- **Using `latest` tags.** You cannot reliably identify or redeploy the previous version.
- **Rebuilding old source instead of redeploying the previous artifact.** Rebuilds can pull changed dependencies or base images; use the recorded digest/tag.
- **Rolling back the app after a destructive migration.** The old version crashes or writes corrupt data.
- **Forgetting ConfigMaps, Secrets, static assets, CDN, and service workers.** The old code runs with new config or mixed assets.
- **`git reset --hard` plus force-push on a shared branch.** Rewrites history for everyone and breaks collaborators; use `git revert`.
- **Assuming `kubectl rollout undo` reverts everything.** It only restores the pod template.
- **Rolling back one service of a multi-service release.** Version skew breaks contracts; roll back the whole release or verify compatibility.
- **Not verifying with the real user path.** A green health check does not prove checkout works.
- **Deleting old images during cleanup.** The next incident has no rollback target.

## Official documentation

- [Google SRE Book](https://sre.google/sre-book/table-of-contents/) — incident response, postmortems, monitoring and capacity practice.
- [OWASP Top Ten](https://owasp.org/www-project-top-ten/) — security incident and vulnerability context.
- [RFC 2119](https://www.rfc-editor.org/rfc/rfc2119) — normative requirement keywords for runbooks and specs.
- [Official documentation hub](../official-docs/INDEX.md) — curated official links for every domain.

## Related pages

- [Incident First 15 Minutes, Escalation, and Asking for Help](./incident-and-escalation.md)
- [Emergency Stop-Loss Checklist](./emergency-stop-loss.md)
- [Data-Loss Prevention and Backup/Restore Drills](./data-loss-and-backup-drills.md)
- [Scientific Debugging Method](./scientific-debugging.md)
- [docker manual](../docker/INDEX.md) · [git manual](../git/INDEX.md) · [engineering manual](../engineering/INDEX.md) · [data manual](../data/INDEX.md)
