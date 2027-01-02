---
title: "CI/CD, SemVer Releases, and Supply-Chain Hygiene"
domain: engineering
tags: [ci-cd, github-actions, semver, release, versioning, supply-chain, sbom, dependency, security, secrets, slsa, signing]
symptoms:
  - "CI is red on main or a pipeline takes 40 minutes"
  - "release version wrong / breaking change shipped as a minor"
  - "go get example.com/mod/v2 fails or module has no /v2 suffix"
  - "npm audit reports high vulnerabilities"
  - "govulncheck reports a vulnerability in a called symbol"
  - "secret committed to git history"
  - "workflow uses unpinned action or write-all token permissions"
  - "customer asks for an SBOM or build provenance"
risk: high
---

# CI/CD, SemVer Releases, and Supply-Chain Hygiene

## When to use

Use this page when building or repairing a CI pipeline, cutting a release, deciding whether a change is major/minor/patch, responding to a vulnerable dependency or leaked credential, or tightening the path from commit to published artifact. Examples use GitHub Actions, Go, npm/pnpm, and common scanners; the principles transfer to GitLab CI, Jenkins, and other registries.

## 30-second triage

1. **Pipeline state:** `gh run list --limit 10` shows recent runs with status and duration; `gh pr checks <number> --required` shows gating checks. A healthy main has one green run per merge and a total CI time under ~10 minutes for PR feedback.
2. **Failure detail:** `gh run view <run-id> --log-failed | tail -100`. Read the first real error, not the last line. Rerun only if the error is infrastructure-shaped (`502`, runner lost, network timeout): `gh run rerun <run-id> --failed`.
3. **Release/version sanity:** `git tag --sort=-v:refname | head -5` and `gh release view <tag> --json tagName,isDraft,isPrerelease,publishedAt,targetCommitish`. Verify the tag points at the intended commit (`git rev-list -n 1 <tag>` vs `git rev-parse origin/main`).
4. **Dependency and secret scan:** `govulncheck ./...`, `npm audit --omit=dev --audit-level=high`, and `gitleaks git --redact --no-banner`. Clean output: govulncheck exits 0 with no called vulnerabilities; npm prints `found 0 vulnerabilities`; gitleaks exits 0 with no leaks.
5. **Workflow risk scan:** `rg -n 'uses:.*@(main|master)$|permissions: write-all|pull_request_target|secrets\.' .github/workflows/` (expect only intentional matches). Decide: red main -> Stop the bleeding; versioning question -> Root cause; vulnerability or leak -> Stop the bleeding first.

## Stop the bleeding

- **Main is broken.** Hold merges (disable auto-merge with `gh pr merge --disable-auto` or pause the merge queue), fix forward if the fix is minutes away, otherwise revert: `git revert <sha>` on a branch and open a revert PR. Do not disable required checks permanently; if you must bypass one, restore it in the same day and open an issue.
- **Bad release is live.** Roll back to the previous known-good artifact instead of hot-patching in production (`kubectl rollout undo deployment/api -n prod && kubectl rollout status deployment/api -n prod`, or redeploy the previous immutable image tag/digest). Keep the bad release tagged but mark it clearly; do not delete tags that consumers may already have pulled.
  - npm: `npm deprecate <pkg>@<bad-version> "broken: use <good-version>"` (prefer deprecation over unpublishing; unpublish is restricted and breaks lockfiles).
  - Go: add `retract v1.2.3 // broken release, use v1.2.4` to `go.mod`, publish `v1.2.4`, and push the tag. Existing downloads are not deleted; consumers see `(retracted)` in `go list -m -u all`.
  - **DANGER:** deleting a GitHub release/tag or unpublishing a package is irreversible for consumers and blocked when release immutability is enabled. Only do it within minutes of publishing, before anyone depends on it, after checking download counts and announcing it.
- **Secret leaked into git.** **Rotate or revoke the credential first** (assume it is compromised even if the commit was deleted). Then remove it from history. **DANGER:** history rewriting rewrites every commit SHA; all clones, forks, open PRs, and cached views must be re-synced. Preconditions: rotate the secret, mirror-backup the repo (`git clone --mirror <url> /tmp/repo-backup.git`), notify collaborators, and prefer doing it in a maintenance window:

  ```bash
  git clone --mirror <repo-url> /tmp/repo-clean.git && cd /tmp/repo-clean.git
  git filter-repo --path .env --invert-paths
  git remote add origin <repo-url>   # filter-repo removes origin by default
  git push --force --all && git push --force --tags
  ```
  For a leaked string inside files use `--replace-text replacements.txt` (lines `literal==>***REMOVED***` or `regex:PATTERN==>***REMOVED***`). If a rewrite is impossible right now, keep the rotated secret invalid and track the cleanup as a follow-up. For GitHub, also enable secret scanning push protection and review open alerts.
- **Actively exploited dependency vulnerability.** Stop deploys if the vulnerable path is reachable, pin to a fixed version or disable the feature behind a flag, and block the release until `govulncheck`/`npm audit` is clean or a documented exception exists. Never run `npm audit fix --force` on a release branch (**DANGER:** it can install breaking major versions); upgrade deliberately in a PR.

## Root cause and investigation

**Pipeline failures and slowness.** Distinguish deterministic failures from flakes by rerunning the same run (`gh run rerun <run-id> --failed`) and reading timings: `gh run view <run-id> --json jobs --jq '.jobs[] | {name, conclusion, startedAt, completedAt}'`. Common causes: uncached dependency downloads, tests running sequentially across many packages, oversized Docker build contexts, missing path filters, and fork PRs that legitimately cannot read repository secrets.

**Versioning mistakes.** SemVer 2.0.0 is MAJOR.MINOR.PATCH: increment MAJOR for incompatible public API changes, MINOR for backward-compatible features, PATCH for backward-compatible bug fixes. `0.y.z` is initial development and anything may change; pre-release identifiers (`1.4.0-rc.1`) sort before the release and compare lexically/numerically (`1.0.0-alpha < 1.0.0-alpha.1 < 1.0.0-rc.1 < 1.0.0`); build metadata (`+build.7`) is ignored for precedence. Decide and document what "public API" means for your project. In Go, major version 2+ must appear in the module path (`module example.com/app/v2`, imported as `example.com/app/v2/pkg`); a v2 tag without `/v2` is invalid module versioning. Confirm what the toolchain sees: `go list -m -versions example.com/app` and `go list -m -u all` (output like `example.com/lib v1.2.0 [v1.3.1]`, or `(retracted)`).

**Supply-chain exposure.** Check the usual weak points:
- Unpinned actions (`uses: some/action@main` or a movable major tag) can change under you; third-party actions should be pinned to a full 40-character commit SHA.
- `pull_request_target` and `workflow_run` run with repository secrets; checking out untrusted PR head code there is remote code execution. Recent `actions/checkout` majors refuse fork PR code in `pull_request_target` by default; do not set `allow-unsafe-pr-checkout: true`.
- `permissions: write-all` or default write tokens give compromised steps repository write access. Set `permissions: contents: read` at workflow level and grant per-job minimums.
- Long-lived cloud keys in repository secrets leak easily; prefer OIDC federation (`id-token: write`) to a short-lived cloud role.
- Missing or dirty lockfiles, transitive dependencies, typosquatted package names, abandoned packages, and outdated base images. Audit: `go mod verify`, `go list -m -u all`, `npm ls --all`, `npm explain <pkg>`, `gh api 'repos/{owner}/{repo}/dependabot/alerts?state=open' --jq 'length'`, `gh secret list`.
- Secrets in history or logs: `gitleaks git --redact --no-banner` scans commits; `gitleaks dir . --redact` scans the working tree; `gitleaks git --staged` checks staged changes for pre-commit hooks.

## Solutions

### Safe default

**1. A fast, least-privilege pipeline.** One workflow per concern, required on PRs, with concurrency cancellation, timeouts, dependency caching keyed on lockfiles, and build-once-promote-same-artifact. Example `.github/workflows/ci.yml` (replace SHAs with the current release commit; as of early 2027 `actions/checkout` is v7 and `actions/setup-go` is v7):

```yaml
name: ci
on:
  pull_request:
  push:
    branches: [main]
permissions:
  contents: read
concurrency:
  group: ci-${{ github.workflow }}-${{ github.ref }}
  cancel-in-progress: ${{ github.event_name == 'pull_request' }}
jobs:
  test:
    runs-on: ubuntu-latest
    timeout-minutes: 15
    steps:
      - uses: actions/checkout@<checkout-full-sha> # v7.x
        with:
          persist-credentials: false
      - uses: actions/setup-go@<setup-go-full-sha> # v7.x
        with:
          go-version-file: go.mod
          cache: true
      - run: go mod verify
      - run: go vet ./...
      - run: go test ./... -count=1 -race -shuffle=on -timeout 5m
      - run: go install golang.org/x/vuln/cmd/govulncheck@v1.11.0 && govulncheck ./...
```
Pin the scanner version (v1.11.0 was current in December 2026; bump deliberately) so a new scanner release cannot change CI behavior unexpectedly.

Pin every third-party action to a full commit SHA (`uses: owner/action@<40-hex-sha> # v1.2.3`), and let Dependabot/Renovate bump the pins. Add required checks in branch protection so red CI cannot merge. Cache only dependencies and build outputs, never test results; keep unit tests under a few minutes and push integration/e2e to merge queue or nightly.

**2. SemVer policy tied to commits.** Define public API (exported Go symbols, HTTP/CLI contracts, config schema, database migrations). Use Conventional Commits and map types to bumps: `fix` -> PATCH, `feat` -> MINOR, `!` or `BREAKING CHANGE:` footer -> MAJOR. Automate or script the release:

```bash
# annotated (or -s signed) tag on the exact release commit
git switch main && git pull --ff-only
git tag -a v1.4.0 -m "release v1.4.0"
git push origin v1.4.0
gh release create v1.4.0 --verify-tag --generate-notes
```
Expected: the tag exists on the remote, the release lists commits since the previous tag, and `gh release view v1.4.0` shows `tagName: v1.4.0`. For Go major upgrades, rename the module path to `.../v2` in `go.mod`, update imports, tag `v2.0.0`, and publish; consumers then run `go get example.com/app/v2@v2.0.0`. Keep the previous major branch for fixes. For npm: `npm version minor` (creates commit + tag), `npm publish`, and `npm deprecate` for bad versions. Pre-releases (`v1.4.0-rc.1`) let consumers opt in before the final tag. Never move or delete a published tag; publish a new patch instead. For emergency fixes to an older line, branch from the release tag (`git switch -c release/1.3 v1.3.9`), cherry-pick, and tag `v1.3.10`.

**3. Dependency and supply-chain hygiene.**
- Commit lockfiles (`go.sum`, `package-lock.json` or `pnpm-lock.yaml`, `uv.lock`, `Cargo.lock`) and install from them in CI (`npm ci`, `pnpm install --frozen-lockfile`, `go mod download`). A lockfile diff in a PR is a review item, not noise.
- Automate updates with `.github/dependabot.yml` (group non-breaking updates to reduce PR noise):

  ```yaml
  version: 2
  updates:
    - package-ecosystem: "gomod"
      directory: "/"
      schedule: { interval: "weekly" }
      groups:
        go-minor-patch: { patterns: ["*"], update-types: ["minor", "patch"] }
    - package-ecosystem: "npm"
      directory: "/"
      schedule: { interval: "weekly" }
      groups:
        npm-minor-patch: { patterns: ["*"], update-types: ["minor", "patch"] }
    - package-ecosystem: "github-actions"
      directory: "/"
      schedule: { interval: "weekly" }
  ```
- Gate PRs and releases with scanners: `govulncheck ./...` (Go; note JSON/SARIF output modes may exit 0 even with findings, so gate on default text mode or parse the JSON), `npm audit --omit=dev --audit-level=high`, `pip-audit` for Python, and `trivy fs --scanners vuln,secret,misconfig --severity HIGH,CRITICAL --exit-code 1 .` or `trivy image --severity HIGH,CRITICAL --ignore-unfixed --exit-code 1 <image>`. Accept risk explicitly with an owner and expiry date; never add `continue-on-error: true` to a security gate.
- Generate an SBOM per release: `syft scan dir:. -o cyclonedx-json=sbom.cdx.json` (or `syft <image> -o spdx-json=sbom.spdx.json`) and attach it to the release. CycloneDX and SPDX are both widely accepted; pick one and keep it versioned.
- Sign and attest artifacts from CI: use `actions/attest-build-provenance` (v4 as of early 2027) with job permissions `id-token: write`, `attestations: write`, `contents: read`, then verify with `gh attestation verify ./dist/app --repo OWNER/REPO` (default predicate `https://slsa.dev/provenance/v1`). For container images, sign keyless with cosign and verify with identity constraints:

  ```bash
  cosign verify ghcr.io/OWNER/IMAGE@sha256:<digest> \
    --certificate-identity-regexp '^https://github.com/OWNER/REPO/\.github/workflows/release\.yml@refs/tags/v' \
    --certificate-oidc-issuer https://token.actions.githubusercontent.com
  ```
  Expected: `Verification for ghcr.io/... -- The following checks were performed` and exit 0. SLSA v1.2 defines Build levels L1 (provenance exists), L2 (signed provenance from a hosted build platform), L3 (hardened build platform), plus a Source track; hosted CI plus attestation gets you to L2 quickly, while L3 requires isolated, hardened builders.
- Protect workflow files with CODEOWNERS and require review for `.github/workflows/` changes. Rotate secrets on a schedule; prefer environment-scoped secrets with required reviewers for production.

**4. Security hygiene beyond the pipeline.** Keep secrets out of source, build logs, and error reports: store them in a secret manager or CI secrets scoped per environment, inject at runtime, never echo them, and rotate immediately on exposure. Apply least privilege to tokens, cloud roles, database users, and service accounts; prefer short-lived OIDC credentials over static keys. Validate at trust boundaries (schema validation, parameterized queries, output encoding, path-traversal checks, server-side authorization on every handler). Threat-model new data flows and external integrations, and record security decisions in ADRs. Provide a vulnerability disclosure path (`SECURITY.md`), enable dependency and secret scanning alerts, and run static analysis in CI (`go vet ./...`, `staticcheck ./...`, or CodeQL/Semgrep) with reviewed exceptions that expire. Treat CI logs, build artifacts, and SBOMs as potentially public and scan them for secrets too.

**Platform notes.** On Windows run shell snippets in WSL or Git Bash; ensure scripts keep executable bits (`git update-index --chmod=+x scripts/release.sh`) because Windows checkouts can drop them, and enforce LF line endings with `.gitattributes`. On macOS use `shasum -a 256 <file>` where Linux uses `sha256sum <file>`; `gh`, GitHub Actions, Go, and npm commands are identical across platforms.

### Alternatives and trade-offs

- **Release automation:** release-please, semantic-release, and GoReleaser derive versions/changelogs from commits and tags. They remove manual mistakes but add config and a bot with write access; start manual with a documented policy, automate once the policy is stable. CalVer (`2027.01.2`) communicates dates but not compatibility; use it only for products without a library API.
- **Feature flags vs release branches:** flags decouple deploy from release and enable canaries/kill switches, at the cost of flag debt and more code paths. Release branches suit software shipped to customers on their schedule (desktop, on-prem, mobile app stores) where you cannot roll forward instantly.
- **Dependabot vs Renovate:** Dependabot is zero-setup on GitHub and groups updates; Renovate is more configurable (schedules, automerge rules, custom managers) but needs tuning to avoid PR floods. Either way, auto-merge only patch/minor updates covered by tests.
- **Trivy vs Grype vs language-native scanners:** native tools (`govulncheck`, `npm audit`) understand reachability in their ecosystem; image scanners (Trivy, Grype) catch OS packages and base images. Run both, deduplicate, and triage by reachability rather than raw CVE counts.
- **Signing keys vs keyless OIDC:** keyless (Sigstore/OIDC) avoids key management but depends on the identity provider and transparency log; KMS-backed keys work air-gapped and on-prem at the cost of key custody. Choose based on where consumers verify.
- **Self-hosted runners:** cheaper at high volume and needed for private networks, but you own patching and isolation; never run untrusted fork PRs on self-hosted runners with secrets or cloud credentials. GitHub-hosted runners are the safe default.

## Verify the fix

```bash
gh pr checks <number> --required
gh run view <run-id> --exit-status && echo "run passed"
git tag --sort=-v:refname | head -5
gh release view v1.4.0 --json tagName,isDraft,isPrerelease,targetCommitish
govulncheck ./... && echo "no called vulnerabilities"
npm audit --omit=dev --audit-level=high
gitleaks git --redact --no-banner && echo "no leaks found"
go mod verify
gh attestation verify ./dist/app --repo OWNER/REPO
```

Passing looks like: required checks green; tag matches the intended commit; release is published (not draft/prerelease unless intended); govulncheck and npm audit exit 0; gitleaks prints no findings and exits 0; `go mod verify` prints `all modules verified`; attestation verification prints the artifact digest and exits 0. For a vulnerability fix, confirm the vulnerable symbol no longer appears in `govulncheck ./...` output and add a regression test or pinned minimum version.

## Rollback and aftercare

- Redeploy the previous immutable artifact/digest (`kubectl rollout undo deployment/api -n prod`, or re-run the deploy pipeline with the previous tag). Schema changes must follow expand-contract so the previous version can still run.
- npm: deprecate the bad version and publish a patch; avoid `npm unpublish` except immediately after an accidental publish. Go: `retract` the bad version, publish a fixed patch, and keep the retracted tag so checksums remain verifiable.
- **DANGER:** deleting a release or tag that has been public can break builds and lockfiles; treat it as irreversible and announce it. If release immutability is on, it is blocked by design.
- After a leaked secret: confirm the old credential is revoked (`gh secret list`, cloud IAM audit), rotate adjacent secrets that shared the same value, review audit logs for misuse, and add a pre-commit/CI secret scan so it cannot recur.
- After a bad release: update the release checklist, add the missed check to CI, and record the cause in the postmortem or ADR. Keep the rollback runbook tested.

## Common mistakes

- Running `npm audit fix --force` or auto-merging major dependency bumps; this silently breaks APIs.
- Unpublishing npm packages or deleting Go tags that consumers already use; retract/deprecate and publish a fix instead.
- Tagging a release from a laptop on an unmerged branch or moving an existing tag.
- Shipping a breaking change as MINOR because "nobody uses that endpoint"; if it is public, it is breaking.
- Creating a Go v2 tag without `/v2` in the module path, or importing `example.com/mod` for a v2 module.
- Using `pull_request_target` with PR-head checkout, unpinned actions from `@main`, or `permissions: write-all`.
- Storing long-lived cloud access keys as repository secrets when OIDC federation is available.
- Ignoring lockfile diffs, or not committing the lockfile at all.
- Adding `continue-on-error: true` to security scanners so the pipeline looks green.
- Forgetting that `govulncheck -json` may exit 0 while reporting findings; gate on text mode or parse results.

## Official documentation

- [OWASP Top Ten](https://owasp.org/www-project-top-ten/) — security risk categories and mitigation guidance.
- [Semantic Versioning](https://semver.org/) — official SemVer specification.
- [Conventional Commits](https://www.conventionalcommits.org/en/v1.0.0/) — commit message convention and tooling interoperability.
- [RFC 2119](https://www.rfc-editor.org/rfc/rfc2119) — normative requirement keywords used in specifications.

## Related pages

- [Testing Strategy and Flaky Test Triage](./norms-testing-flaky-tests.md)
- [Code Review, Commit/PR Flow, and ADRs](./norms-code-review.md)
- [Observability, Incident Response, and Postmortems](./norms-observability-incident.md)
- [Architecture, Design Patterns, and Build-vs-Buy](./theory-architecture-patterns.md)
- [Reliability, Capacity, and Performance Trade-offs](./theory-reliability-performance.md)
- [Engineering Manual Index](./INDEX.md)
