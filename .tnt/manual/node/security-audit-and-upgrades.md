---
title: Security Audits, Dependency Upgrades, and Supply-Chain Hardening
domain: node
tags: [security, audit, npm-audit, pnpm-audit, yarn-audit, bun-audit, vulnerabilities, supply-chain, postinstall, ignore-scripts, overrides, upgrades, lts, provenance, sbom]
symptoms:
  - "npm audit reports vulnerabilities (low/moderate/high/critical)"
  - "npm audit fix --force broke the build or upgraded a major version"
  - "npm error code EINTEGRITY / integrity checksum failed"
  - "A dependency has a suspicious preinstall/postinstall script"
  - "ERR_PNPM_IGNORED_BUILDS or untrusted dependency scripts block install"
  - "npm WARN deprecated / EBADENGINE / Node version is end-of-life"
  - "Need a CI gate for vulnerabilities or a safe dependency upgrade workflow"
  - "依赖漏洞 / 安全审计 / 升级依赖 / 供应链安全 / postinstall 脚本"
risk: high
---

# Security Audits, Dependency Upgrades, and Supply-Chain Hardening

## When to use

Use this page when an audit reports vulnerable packages, when you need to upgrade dependencies or the Node runtime safely, or when you want to harden installs against supply-chain attacks through lifecycle scripts, typosquatting, or compromised maintainers. It covers `npm audit`, `pnpm audit`, `yarn npm audit`, and `bun audit`, overrides and upgrades, registry authentication, lockfile integrity, and the Node LTS upgrade path. It does not replace an incident-response process for an already-compromised host or account.

## 30-second triage

1. Get the production-facing audit summary and separate dev-only findings:

   ```sh
   npm audit --omit=dev 2>&1 | tail -25
   # pnpm audit --prod; yarn npm audit --environment production; bun audit --prod
   npm audit --json > /tmp/npm-audit.json 2>/dev/null || true
   node -e "const a=require('/tmp/npm-audit.json'); console.log(a.metadata && a.metadata.vulnerabilities)"
   ```

   Healthy output: `found 0 vulnerabilities`. For findings, note severity, whether the vulnerable package is a direct or transitive dependency, and whether a fix is available.

2. Check runtime and dependency freshness:

   ```sh
   node -v
   npm outdated 2>&1 | head -20        # pnpm outdated; yarn outdated (v1); bun outdated
   npm ls <vulnerable-pkg> 2>&1 | head -20
   ```

   Compare `node -v` with the release schedule: Node 22 reaches end of life in April 2027, Node 24 in April 2028, Node 26 in April 2029. Node 25 and older are already end of life.

3. Branch:

   - Vulnerable package with a fix inside current ranges: **Safe default** steps 1–2.
   - Fix requires a major bump or a transitive override: read **Root cause and investigation** and **Alternatives**.
   - Suspicious package or postinstall script: stop and read **Stop the bleeding** before installing again.
   - Node runtime is EOL or `EBADENGINE` appears: see **Node runtime upgrades**.

## Stop the bleeding

- Work on a clean git state before running any fixer. `npm audit fix --force` can install semver-major versions; `bun audit fix --latest` and `pnpm audit --fix` rewrite ranges or overrides. Commit or stash first and back up the lockfile:

  ```sh
  mkdir -p /tmp/lock-backup
  cp package-lock.json pnpm-lock.yaml yarn.lock bun.lock /tmp/lock-backup/ 2>/dev/null || true
  ```

- If you suspect a compromised dependency or leaked token:
  - Remove or pin the package to a known-good version, run a frozen install in a clean checkout, and diff the lockfile (`git diff -- package-lock.json pnpm-lock.yaml`).
  - Revoke npm tokens (`npm token list`, `npm token revoke <id>`), rotate CI secrets and any credentials the install could read, and check publish logs (`npm owner ls <pkg>`, registry audit logs).
  - Do not run the suspect package's install scripts while investigating.
- When evaluating an untrusted repository or pull request, install without lifecycle scripts and without credentials in the environment:

  ```sh
  npm ci --ignore-scripts          # pnpm install --ignore-scripts; yarn install --mode=skip-build (Berry); bun install --ignore-scripts
  ```

- Do not disable auditing in CI (`--no-audit`, `audit=false`) or set `strict-ssl=false` to get past registry errors; fix the registry, proxy, or CA instead (see [Runtime Errors: Ports, OpenSSL, TLS, and Network](./runtime-network-tls-and-openssl-errors.md)).
- **DANGER:** `npm audit fix --force`, `bun audit fix --latest`, and `pnpm audit --fix override` can move packages across major versions. Never run them straight on `main` or in an automated pipeline without a reviewed PR and passing tests.

## Root cause and investigation

### Reading an audit report

- **Direct vs transitive**: a vulnerable direct dependency is fixed by upgrading it; a transitive one needs the parent upgraded, or an `overrides`/`resolutions` entry when no parent release fixes it yet. Find the path with `npm explain <pkg>`, `npm ls <pkg>`, `pnpm why <pkg>`, `yarn why <pkg>`, or `bun pm why <pkg>`.
- **Production vs development**: `--omit=dev` / `--prod` / `--environment production` limits findings to packages that ship to production. Dev-only findings still matter on CI runners with secrets, but prioritize prod findings.
- **Fix availability**: npm's JSON reports `fixAvailable: true` (safe within ranges), `{ "name": ..., "version": ..., "isSemVerMajor": true }` (needs a major upgrade), or `false` (no fixed version published). `isSemVerMajor: true` is exactly what `--force` would install.
- **Reachability**: a vulnerable function in a package you never call is lower risk than one on your request path, but severity and exploitability still depend on your usage. Record the decision in the PR when deferring a finding.
- **Registry data**: audits query the registry's advisory endpoint. Scoped or private registries may not serve advisories; pnpm's `--ignore-registry-errors` and Bun's behavior for scoped registries without an endpoint exist because of this. Public mirrors can lag behind the official advisory database.

### Lifecycle script trust models

Install scripts (`preinstall`, `install`, `postinstall`, `prepare`) run arbitrary code with your user's permissions and environment, including CI secrets. The managers differ:

| Manager | Default behavior | Approve / list commands |
| --- | --- | --- |
| npm | Runs dependency lifecycle scripts | `--ignore-scripts`, then `npm rebuild <pkg>` selectively |
| pnpm 11/12 | Blocks dependency builds until approved (`allowBuilds` in `pnpm-workspace.yaml`); `strictDepBuilds` fails on unapproved builds (`ERR_PNPM_IGNORED_BUILDS`) | `pnpm ignored-builds`, `pnpm approve-builds <pkg>`, `pnpm approve-builds --all` |
| Bun | Never runs dependency lifecycle scripts unless listed in `trustedDependencies` | `bun pm untrusted`, `bun pm trust <pkg>` |
| Yarn Berry | Runs build scripts only for packages listed in `dependenciesMeta.<pkg>.built` or allowed by `enableScripts` | `.yarnrc.yml`, `dependenciesMeta` |

Review the package name, version, maintainers, and repository before approving. Approving every pending build (`--all`, `trust --all`) defeats the protection.

### Lockfile and registry integrity

- Lockfiles record `integrity` hashes for every tarball. `EINTEGRITY` means the downloaded tarball did not match the lockfile: a corrupted cache, a rewriting mirror/proxy, or a manually edited lockfile. Run `npm cache verify` (or `pnpm store status`) and retry; treat repeated mismatches from a private mirror as a security question.
- CI must use frozen installs (`npm ci`, `pnpm install --frozen-lockfile` or `pnpm ci`, `yarn install --immutable`, `bun ci`) so a compromised or drifting registry cannot change versions silently.
- Project `.npmrc` files are committed and visible. Never put tokens in them; reference environment variables (`//registry.example.com/:_authToken=${NPM_TOKEN}`) or keep auth in the user-level `~/.npmrc`. Scope private packages explicitly with `@scope:registry=https://registry.example.com/`.
- Check new dependencies before adding them: `npm view <pkg> name version repository.url maintainers time.modified dist.integrity` and compare the name character by character (typosquatting, dependency confusion with internal scope names).

### Node runtime upgrades and deprecations

Node 17 moved to OpenSSL 3 (legacy algorithms such as MD4 stopped working by default). Newer majors remove deprecated APIs and raise native-module ABIs. Symptoms before or during an upgrade include `npm WARN deprecated`, `EBADENGINE`, `ERR_OSSL_EVP_UNSUPPORTED`, and `NODE_MODULE_VERSION` mismatch. Check deprecations with `node --trace-deprecation app.js` (or `--throw-deprecation` in tests) and review the release notes for the majors you skip.

## Solutions

### Safe default

1. Audit on a branch and record the baseline:

   ```sh
   git switch -c deps/audit-fixes
   npm ci
   npm audit --omit=dev
   npm audit fix --dry-run
   ```

   Use the manager's equivalents for pnpm (`pnpm audit --prod`, `pnpm audit --fix --dry-run`? use `pnpm audit --fix update` on the branch), Yarn 4 (`yarn npm audit --severity high`), or Bun (`bun audit --prod`, `bun audit fix --dry-run`).

2. Apply in increasing order of risk, checking the diff and running tests after each step:

   ```sh
   npm audit fix                      # compatible updates inside existing ranges
   npm install <pkg>@latest           # upgrade the direct dependency that pulls the vulnerable one
   npm ls <pkg> && npm explain <pkg>  # confirm one fixed version remains
   ```

   For a transitive dependency with no fixed parent, add an `overrides` entry (pnpm 11+: `overrides:` in `pnpm-workspace.yaml`; Yarn: `resolutions`):

   ```json
   { "overrides": { "<vulnerable-pkg>": "^<fixed-version>" } }
   ```

   Re-run `npm install` and the tests. Remove the override once the parent dependency ships a fixed range.

3. Add a CI gate that fails on high/critical production findings:

   ```sh
   npm ci
   npm audit --omit=dev --audit-level=high
   # pnpm: pnpm audit --prod --audit-level high
   # Yarn 4: yarn npm audit --environment production --severity high
   # Bun: bun audit --prod --audit-level=high
   ```

   Some teams keep the gate blocking only for high/critical and track moderate findings in an issue.

4. Harden installs: review build-script approvals (`pnpm ignored-builds`, `bun pm untrusted`), approve only required packages, keep `minimumReleaseAge` (pnpm default 1440 minutes; Bun supports `--minimum-release-age` and `bunfig.toml`) where your team can tolerate the delay, and use `--ignore-scripts` for untrusted code.

5. Registry authentication and publishing:

   ```sh
   npm whoami
   npm config get registry
   npm publish --provenance --access public   # CI with OIDC; attaches a verifiable provenance attestation
   ```

   Enable 2FA for maintainers (`npm profile enable-2fa auth-and-writes`), use granular tokens scoped to the needed packages, and revoke tokens that ever appeared in logs or repositories.

6. Node runtime upgrade, done as its own change:

   ```sh
   nvm install 26 && nvm use 26
   rm -rf node_modules && npm ci
   npm rebuild          # only if native packages need it
   node --trace-deprecation ./dist/server.js 2>&1 | head -30
   npm test
   ```

   Update `.nvmrc`/`.node-version`, `engines.node`, CI matrix, and Docker base image (`node:26-bookworm-slim`) in the same PR.

### Alternatives and trade-offs

- **Automated dependency bots (Dependabot, Renovate)**: group patch/minor updates, run CI on each PR, and let reviewers handle majors. Low effort, but noisy without grouping and auto-merge rules; still run `npm audit` as a gate because bots do not cover transitive advisories without releases.
- **`npm-check-updates` (`npx npm-check-updates -u`)**: rewrites `package.json` to latest versions in one pass. Fast for catching up, but it ignores peer compatibility and should be followed by a frozen install and full tests.
- **Overrides vs waiting for upstream**: overrides unblock a fix today; they can force a version untested against its parent and must be removed later. Prefer a direct parent upgrade when one exists.
- **`--ignore-scripts` globally**: strongest install-time protection, but breaks native modules and packages that generate code in `postinstall`. Prefer per-manager build approval (pnpm `allowBuilds`, Bun `trustedDependencies`) over a blanket switch.
- **pnpm/Bun security defaults**: pnpm 11/12 enables `minimumReleaseAge`, `blockExoticSubdeps`, and `strictDepBuilds` by default; Bun's `trustedDependencies` and `bun pm scan`/`bun audit` offer similar controls. Stronger defaults can block urgent security patches until the release-age window passes (`minimumReleaseAge: 0` or `--minimum-release-age=0` is the documented opt-out).
- **`npm audit signatures` / provenance**: verifies registry signatures and attestations for installed packages (`npm audit signatures`, `pnpm audit signatures`). Useful in CI as an extra integrity check; it proves origin and build provenance, not that the code is vulnerability-free.
- **SBOM generation**: `npm sbom` (CycloneDX or SPDX) and `pnpm sbom` produce a machine-readable dependency inventory for compliance and incident response. Adds a CI step and artifact storage; the SBOM is only as accurate as the lockfile.
- **Node permission model**: `node --permission --allow-fs-read=/app --allow-fs-write=/tmp` restricts filesystem, child-process, worker, and addon access for defense in depth. It is still evolving across Node majors; test your app against it before enabling in production.

## Verify the fix

```sh
npm ci && npm audit --omit=dev --audit-level=high && echo "audit gate ok"
npm ls <pkg> | head -20                      # one fixed version, no invalid peers
git diff --stat -- package-lock.json         # only intended dependency changes
rg -n "_authToken|_auth\b" .npmrc 2>/dev/null || echo "no tokens in project .npmrc"
node -v && node -p "process.versions.modules"
```

Passing result: the audit gate exits 0 for production dependencies, `npm ls <pkg>` shows the fixed version with no `invalid` markers, the lockfile diff contains only the intended upgrades, no credentials live in the repository, and the full test suite passes on the target Node LTS.

## Rollback and aftercare

- Restore the lockfile backup and `package.json` from git, delete `node_modules`, and run the frozen install. Do not hand-edit lockfiles to revert.
- If an override or `--force` upgrade broke runtime behavior, revert that commit as a unit and keep the vulnerable package pinned only with a documented, time-boxed risk acceptance.
- If you revoked tokens during an incident, update CI secrets and verify publishes and installs still authenticate (`npm whoami`, `npm ping`).
- Aftercare: schedule regular audit runs and dependency PRs, track Node EOL dates in the maintenance calendar, keep one lockfile per repo, and record deferred advisories with an owner and expiry date.

## Common mistakes

- Running `npm audit fix --force` directly on the main branch and committing the lockfile without reading which majors changed.
- Deleting the lockfile or running `npm install <pkg>@latest` for everything to "fix" audits, silently changing dozens of transitive versions.
- Approving all build scripts (`pnpm approve-builds --all`, `bun pm trust --all`) without checking package names and versions.
- Committing a project `.npmrc` with an auth token, or pasting a token into a CI variable visible to pull requests.
- Disabling `npm audit` in CI or ignoring dev-dependency findings on runners that hold production credentials.
- Leaving an `overrides` entry forever after upstream has shipped a fixed version.
- Upgrading Node and dependencies in the same PR, making rollback ambiguous when something breaks.
- Treating `npm audit signatures` or an SBOM as proof that the code is safe; they verify provenance and inventory, not behavior.

## Official documentation

- [npm audit](https://docs.npmjs.com/cli/v11/commands/npm-audit) — `audit`, `audit fix`, `audit signatures`, severity levels, `--omit`, and JSON output.
- [pnpm audit](https://pnpm.io/cli/audit) — pnpm audit flags, `--fix override|update`, severity filtering, and signatures.
- [Node.js: Security Best Practices](https://nodejs.org/en/learn/getting-started/security-best-practices) — runtime hardening, dependency and supply-chain guidance, and unsafe practices to avoid.

## Related pages

- [npm, pnpm, Yarn, and Bun: Package Managers, Lockfiles, and Installs](./package-managers-lockfiles-and-installs.md)
- [Install Node.js and Switch Versions](./install-and-switch-node.md)
- [Native Modules, node-gyp, and ABI Mismatch Errors](./native-modules-and-node-gyp.md)
- [Runtime Errors: Ports, OpenSSL, TLS, and Network](./runtime-network-tls-and-openssl-errors.md)
- [Norms: CI/CD and Release](../engineering/norms-ci-cd-release.md)
