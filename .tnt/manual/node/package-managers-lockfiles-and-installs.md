---
title: "npm, pnpm, Yarn, and Bun: Package Managers, Lockfiles, and Installs"
domain: node
tags: [npm, pnpm, yarn, bun, lockfile, package-lock.json, pnpm-lock.yaml, yarn.lock, bun.lock, eresolve, peer-dependencies, workspaces, corepack, install]
symptoms:
  - "npm error code ERESOLVE / ERESOLVE unable to resolve dependency tree"
  - "npm error code EUSAGE: `npm ci` can only install packages when your package.json and package-lock.json are in sync"
  - "ERR_PNPM_IGNORED_BUILDS: Ignored build scripts"
  - "ERR_PNPM_FROZEN_LOCKFILE_WITH_OUTDATED_LOCKFILE or ERR_PNPM_OUTDATED_LOCKFILE"
  - "YN0028: The lockfile would have been modified by this install, which is explicitly forbidden"
  - "npm error code EINTEGRITY / integrity checksum failed"
  - "Cannot find module after install, or works locally but fails in CI"
  - "package.json and lockfile changed after every install; pnpm-lock.yaml and package-lock.json both present"
  - "依赖冲突 / 锁文件不一致 / 安装依赖报错 / ERESOLVE / 切换包管理器"
risk: medium
---

# npm, pnpm, Yarn, and Bun: Package Managers, Lockfiles, and Installs

## When to use

Use this page when an install fails or produces a different dependency tree than expected: peer conflicts (`ERESOLVE`), lockfile drift, frozen-lockfile failures in CI, pnpm build-script approval errors, corrupted caches, or a project where two package managers fight over the same directory. It covers npm 11 (bundled with Node 24/26), pnpm 11 and 12, Yarn Classic 1.22 and Yarn Berry 4, and Bun 1.3+. Publishing and monorepo release tooling are out of scope.

## 30-second triage

1. Find which package manager the project actually uses:

   ```sh
   ls -1 package-lock.json npm-shrinkwrap.json pnpm-lock.yaml yarn.lock bun.lock bun.lockb 2>/dev/null
   node -p "const p=require('./package.json'); JSON.stringify({packageManager:p.packageManager, workspaces:p.workspaces, engines:p.engines}, null, 1)"
   ```

   Healthy output: exactly one lockfile, and a `packageManager` field (for example `pnpm@12.21.0`) when the team pins one. Two lockfiles means the wrong manager may be running.

2. Confirm the running manager versions and registry:

   ```sh
   node -v && npm -v
   pnpm -v 2>/dev/null; yarn -v 2>/dev/null; bun -v 2>/dev/null
   npm config get registry
   ```

   Healthy output: manager versions match the project's expectations and the registry is the one you intend.

3. Ask the tree why:

   ```sh
   npm ls --depth=0 2>&1 | head -20     # or: pnpm list --depth 0; yarn list --depth=0; bun pm ls
   ```

   - `ERESOLVE` or peer warnings: read **Peer dependency conflicts** below.
   - Lockfile out of sync or frozen-lockfile error: read **Lockfile mismatch**.
   - `ERR_PNPM_IGNORED_BUILDS`: read **pnpm 11/12 build approvals**.
   - Hash or network errors (`EINTEGRITY`, `ETARGET`, `E404`, `E401`): read the error table.

## Stop the bleeding

- Do not delete `package-lock.json` or `pnpm-lock.yaml` to "make it install". That silently upgrades transitive dependencies for everyone.
- Save the current lockfiles before experimenting:

  ```sh
  mkdir -p /tmp/lock-backup
  cp package-lock.json npm-shrinkwrap.json pnpm-lock.yaml yarn.lock bun.lock /tmp/lock-backup/ 2>/dev/null || true
  ```

- Do not reach for `--force` or `--legacy-peer-deps` as a first response; both hide real version conflicts. `--force` also overrides cache and peer protections and can install a broken tree.
- Stop mixing managers in one checkout. If `pnpm install` ran in an npm project, remove the generated `node_modules` before going back rather than layering a second manager on top.
- **DANGER:** `rm -rf node_modules` destroys locally patched packages and forces a full rebuild; do it only after backing up lockfiles, and never when `node_modules` is a symlink to something else.

## Root cause and investigation

### Lockfile mismatch

`npm ci`, `pnpm install --frozen-lockfile`, `yarn install --immutable`, and `bun install --frozen-lockfile` refuse to change the lockfile. They fail when `package.json` asks for something the lockfile does not record:

```text
npm error code EUSAGE
npm error `npm ci` can only install packages when your package.json and package-lock.json
npm error or npm-shrinkwrap.json are in sync. Please update your lockfile with `npm install`
npm error before continuing.
```

```text
ERR_PNPM_OUTDATED_LOCKFILE  Cannot install with "frozen-lockfile" because pnpm-lock.yaml is not up to date with package.json
YN0028: The lockfile would have been modified by this install, which is explicitly forbidden.
```

Root cause: a dependency was added, removed, or re-ranged in `package.json` without regenerating the lockfile, or the lockfile came from a different manager version or registry. Check what would change with `npm install --package-lock-only --dry-run` or `pnpm install --lockfile-only`. If there is no lockfile at all, `npm ci` fails with `EUSAGE` ("The `npm ci` command can only install with an existing package-lock.json..."); generate and commit one with `npm install`.

### Peer dependency conflicts (`ERESOLVE`)

npm 7+ installs peer dependencies automatically and errors when no version satisfies all ranges:

```text
npm error code ERESOLVE
npm error ERESOLVE unable to resolve dependency tree
npm error While resolving: my-app@1.0.0
npm error Found: react@18.3.1
npm error   react@"^18.3.1" from the root project
npm error Could not resolve dependency:
npm error peer react@"^19.0.0" from some-ui@2.0.0
```

Find who requires what with `npm explain react`, `npm ls react`, `pnpm why react`, `yarn why react`, or `bun pm why react`. The conflict is real: `some-ui@2` expects React 19 while the app pins React 18. Choose an aligned set: upgrade the app to React 19, downgrade `some-ui` to a version that accepts React 18, or force one transitive version with `overrides`.

### Package manager mismatch

- A `packageManager` field (for example `"packageManager": "pnpm@12.21.0"`) plus Corepack decides which binary runs. Corepack is bundled through Node 24 and removed in Node 25+; on Node 25+ install it with `npm install -g corepack`. Check `corepack --version` and `which pnpm` (a Corepack shim lives in the Node `bin` directory).
- If `pnpm install` created `pnpm-lock.yaml` but CI runs `npm ci`, CI looks for `package-lock.json` and fails. Commit exactly one lockfile and delete the others.
- Hoisting differences: npm and Yarn Classic hoist dependencies flat; pnpm and Bun's isolated linker use symlinks and expose only declared dependencies. Code that imports an undeclared transitive package works under npm and fails under pnpm with `ERR_MODULE_NOT_FOUND`. Declare the dependency instead of enabling hoisting.

### pnpm 11/12 build approvals and config changes

pnpm 11 (April 2026) and pnpm 12 tightened defaults and moved configuration:

- `allowBuilds` in `pnpm-workspace.yaml` replaces `onlyBuiltDependencies`, `neverBuiltDependencies`, `ignoredBuiltDependencies`, and `onlyBuiltDependenciesFile`. Dependency lifecycle scripts do not run unless approved, and `strictDepBuilds` is on by default, so an unapproved build fails with `ERR_PNPM_IGNORED_BUILDS` (or lists "Ignored build scripts").
- `.npmrc` is read for registry and auth settings only. Settings such as `node-linker`, `hoist-pattern`, and `save-exact` belong in `pnpm-workspace.yaml` or the global `~/.config/pnpm/config.yaml`; environment variables use `pnpm_config_*`, not `npm_config_*`.
- `minimumReleaseAge` defaults to 1440 minutes (one day), `blockExoticSubdeps` is on, and `verifyDepsBeforeRun` defaults to `install`.
- `pnpm install -g` without arguments is no longer supported; use `pnpm add -g <pkg>`. Global installs are isolated per package.

Inspect and approve pending builds with `pnpm ignored-builds`, then `pnpm approve-builds <pkg>` (or `pnpm approve-builds --all` after reviewing the list), or declare them explicitly in `pnpm-workspace.yaml`:

```yaml
allowBuilds:
  esbuild: true
  sharp: true
  core-js: false
```

### Yarn Classic vs Berry, and Bun

Check the Yarn version with `yarn -v`. Yarn 1.22 uses `.yarnrc` and `yarn.lock` v1 (`yarn install --frozen-lockfile`, `yarn audit`, `yarn upgrade`). Yarn 4 uses `.yarnrc.yml`, `yarn install --immutable`, `yarn npm audit`, `yarn up`, and `yarn dlx`; a project pinned with `yarn set version 4.x` stores `yarnPath` in `.yarnrc.yml`, so a global Yarn 1 fails on `--immutable`. Run the pinned version via `corepack yarn` or from the repo root.

Bun never runs dependency lifecycle scripts unless the package is listed in `trustedDependencies` in `package.json`. List pending packages with `bun pm untrusted` and approve specific ones with `bun pm trust <name>`. `bun.lock` is the text lockfile since Bun 1.2; migrate old `bun.lockb` with `bun install --save-text-lockfile --frozen-lockfile --lockfile-only`, then delete `bun.lockb`. `bun ci` equals `bun install --frozen-lockfile`.

### Registry, auth, cache, and engine errors

| Error | Usual cause | First check |
| --- | --- | --- |
| `E401` / `E403` | Missing, expired, or wrong-scope auth token | `npm whoami`; check `@scope:registry` and auth config without printing tokens |
| `E404` | Wrong package name or scope registry, or private package unpublished | `npm view <pkg> version` |
| `ETARGET` | Version range does not exist in the registry | `npm view <pkg> versions --json` |
| `EINTEGRITY` | Tarball hash differs from lockfile: corrupted cache, proxy, or edited lockfile | `npm cache verify`, then retry |
| `ENOTFOUND` / `ETIMEDOUT` | DNS, proxy, or mirror outage | `npm ping`; see `../dev/proxy-and-tls-trust.md` |
| `EBADENGINE` | Package's `engines.node` excludes the current Node | Upgrade Node or pin an older package; a warning unless `engine-strict=true` |
| `EJSONPARSE` | Invalid JSON in `package.json` | Fix the syntax at the reported position |

`npm cache verify` checks cache integrity and garbage-collects stale entries. Only if corruption persists, use `npm cache clean --force` (**DANGER:** wipes the whole npm cache; the next install re-downloads everything). pnpm's equivalents are `pnpm store status` and `pnpm store prune`.

## Solutions

### Safe default

1. Work on a clean git state (commit or stash local changes) and keep the lockfile backup from **Stop the bleeding**.

2. Fix the lockfile with the project's own manager, then verify with its frozen command:

   ```sh
   npm install && npm ci                              # npm
   pnpm install && pnpm install --frozen-lockfile     # pnpm (or: pnpm ci)
   yarn install && yarn install --frozen-lockfile     # Yarn Classic
   yarn install && yarn install --immutable           # Yarn Berry
   bun install && bun ci                              # Bun
   ```

   Expected: the install completes, `git diff --stat` shows only intended lockfile changes, and the frozen command succeeds without modifying the lockfile.

3. Resolve `ERESOLVE` by aligning versions, not by force. Run `npm explain <pkg>`, then either upgrade the direct dependency that declares the older peer range (`npm install <pkg>@latest`) or pin the conflicting transitive dependency with `overrides` in `package.json`:

   ```json
   { "overrides": { "react": "^19.0.0" } }
   ```

   Run `npm install` and `npm ls <pkg>` to confirm one consistent version. In pnpm 11+ put overrides under `overrides:` in `pnpm-workspace.yaml`; in Yarn use `resolutions`; Bun reads both `overrides` and `resolutions`.

4. Approve only the build scripts you need: `pnpm approve-builds <pkg>` writes `allowBuilds`; `bun pm trust <pkg>` writes `trustedDependencies`; npm runs lifecycle scripts by default and can re-run one with `npm rebuild <pkg>`. Review package name and version first, because lifecycle scripts run arbitrary code.

5. Remove a dependency with `npm uninstall <pkg>`, `pnpm remove <pkg>`, `yarn remove <pkg>`, or `bun remove <pkg>`.

6. Rebuild a broken `node_modules` from the lockfile: `rm -rf node_modules` followed by the frozen install (`npm ci`, `pnpm install --frozen-lockfile`, `yarn install --immutable`, or `bun ci`).

### Alternatives and trade-offs

- **`--legacy-peer-deps`** (npm): restores npm 4–6 behavior and skips automatic peer installation. It gets the install through but leaves missing or duplicated peers that fail at runtime. Use only for legacy projects that cannot upgrade, and put `legacy-peer-deps=true` in `.npmrc` so every install matches.
- **`--force`** (npm): bypasses conflict and cache checks and may install an inconsistent tree. Diagnostic last resort only, never in CI.
- **`overrides` / `resolutions`**: fix transitive vulnerabilities or peer conflicts without waiting for upstream. Risk: the forced version may be untested against its dependents; remove the override once upstream catches up.
- **Manager choice**: npm is always present and simplest; pnpm is fast, disk-efficient, and strict about undeclared dependencies; Yarn Berry adds Plug'n'Play (`.pnp.cjs`, no `node_modules`) and zero-install caches; Bun is fastest and runs TypeScript directly with stricter default scripts. Pick one per repo and pin it with `packageManager`.
- **pnpm `nodeLinker: hoisted`** or Bun `--linker=hoisted`: flattens the tree for tools that need it, losing strictness and disk savings.
- **`--omit=dev` / `--production`**: skips `devDependencies` for production installs. In npm, `NODE_ENV=production` also implies `omit=dev`; pass `--omit=dev` explicitly in CI. In Bun, `--production` also implies `--frozen-lockfile`.

## Verify the fix

```sh
npm ls --depth=0 >/dev/null && echo "tree ok"
npm ci && git diff --exit-code -- package-lock.json && echo "lockfile stable"
node -e "require('<pkg>')" && echo "require ok"
pnpm ignored-builds 2>/dev/null || true
bun pm untrusted 2>/dev/null || true
```

Passing result: `npm ls` exits 0, the frozen install succeeds, `git diff --exit-code` prints nothing, and the app's startup or test command passes. For pnpm, `pnpm install --frozen-lockfile` must finish without touching `pnpm-lock.yaml`; for Yarn Berry, `yarn install --immutable`; for Bun, `bun ci`.

## Rollback and aftercare

- Restore the lockfile backup (`cp /tmp/lock-backup/package-lock.json package-lock.json`), delete `node_modules`, and reinstall with the frozen command.
- Revert `overrides`, `resolutions`, or `allowBuilds` edits in the commit that introduced them, or revert that commit as a unit.
- When abandoning a manager switch, remove its artifacts (`pnpm-lock.yaml`, `node_modules/.pnpm`, `.yarn/cache`, `bun.lock`) and delete `node_modules` so the next install rebuilds cleanly.
- Aftercare: commit one lockfile, pin `packageManager`, use the frozen install in CI and Docker builds, and let Renovate or Dependabot update the lockfile through reviewed pull requests. Keep `engines.node` aligned with CI.

## Common mistakes

- Deleting the lockfile because install fails; this turns a reproducible build into "whatever latest is today".
- Running `npm install --force` or `--legacy-peer-deps` and committing the result without checking `npm ls` for invalid or missing peers.
- Mixing package managers in one checkout (for example `pnpm add` in a repo that still commits `package-lock.json`).
- Approving every build script (`pnpm approve-builds --all`, `bun pm trust --all`) without reading the package list.
- Expecting npm's hoisting under pnpm or Bun's isolated linker, then importing undeclared transitive packages.
- Editing a lockfile by hand or resolving merge conflicts in it; regenerate it with the manager instead.
- Running `npm ci` with no lockfile, or after editing `package.json` without updating the lockfile.
- Leaving secrets in a committed project `.npmrc`; reference `${NPM_TOKEN}` from the environment instead.

## Official documentation

- [npm ci](https://docs.npmjs.com/cli/v11/commands/npm-ci) — behavior, requirements, and flags of the clean reproducible install.
- [pnpm: Migrating from v10](https://pnpm.io/migration) — pnpm 11/12 configuration split, `allowBuilds`, and renamed settings.
- [Bun: Lockfile](https://bun.com/docs/pm/lockfile) — `bun.lock` format, frozen installs, and lockfile migration.

## Related pages

- [Install Node.js and Switch Versions](./install-and-switch-node.md)
- [ESM vs CommonJS, package.json exports, and Module Resolution Errors](./esm-cjs-and-package-exports.md)
- [Security Audits, Dependency Upgrades, and Supply-Chain Hardening](./security-audit-and-upgrades.md)
- [Native Modules, node-gyp, and ABI Mismatch Errors](./native-modules-and-node-gyp.md)
- [Package Managers and Lockfiles](../dev/package-managers-and-lockfiles.md)
