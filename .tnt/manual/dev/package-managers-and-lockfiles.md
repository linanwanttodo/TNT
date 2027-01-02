---
title: Package Managers and Lockfiles
domain: dev
tags: [npm, pnpm, yarn, pip, uv, go-modules, cargo, lockfile, dependencies, registry, cache, pep-668]
symptoms:
  - "npm error code ERESOLVE unable to resolve dependency tree"
  - "npm error code EINTEGRITY or EACCES or EUSAGE (npm ci can only install packages when package.json and package-lock.json are in sync)"
  - "ERR_PNPM_OUTDATED_LOCKFILE Cannot install with frozen-lockfile because pnpm-lock.yaml is not up to date"
  - "YN0028: The lockfile would have been modified by this install, which is explicitly forbidden"
  - "error: externally-managed-environment (pip install on Debian/Ubuntu/Fedora)"
  - "go: updates to go.mod needed / missing go.sum entry / checksum mismatch"
  - "cargo error: the lock file Cargo.lock needs to be updated but --locked was passed"
risk: medium
---

# Package Managers and Lockfiles

## When to use

Installs fail, CI rejects a lockfile, a dependency update breaks the build, or you are unsure which package manager and version a project expects. This page covers npm, pnpm, Yarn (Classic and Berry), pip, uv, Go modules, and Cargo: how to read the first error, fix resolution and lockfile drift without deleting lockfiles, repair local caches, and keep CI installs reproducible.

## 30-second triage

1. Identify the manager, its version, and whether it matches the project pin:
   ```sh
   node -v; npm -v; pnpm -v; yarn -v
   python3 --version; pip --version; uv --version
   go version; cargo --version
   rg -n '"packageManager"|"engines"' package.json 2>/dev/null
   ```
   Check for exactly one lockfile per project: `package-lock.json`, `pnpm-lock.yaml`, `yarn.lock`, `uv.lock`/`requirements*.txt`, `poetry.lock`, `go.sum`, `Cargo.lock`. Two JavaScript lockfiles in one repo is a smell.
2. Find the first real error. Output prefixes vary by version (`npm error` in npm 9+, `npm ERR!` in older npm); search for the code, not the prefix:
   ```sh
   npm install 2>&1 | rg -m1 'npm (error|ERR!) code|ERESOLVE|EINTEGRITY|EUSAGE'
   pnpm install 2>&1 | rg -m1 'ERR_PNPM_|WARN'
   yarn install 2>&1 | rg -m1 'YN[0-9]{4}|Error:'
   ```
3. Classify it:
   - Network, proxy, TLS, 401/403/404 from registry: fix connectivity first (see [Proxy and TLS Certificate Trust](./proxy-and-tls-trust.md)).
   - Lockfile out of sync or forbidden to change (`EUSAGE`, `ERR_PNPM_OUTDATED_LOCKFILE`, `YN0028`, `--locked` errors): update the lockfile intentionally in a separate commit.
   - Version resolution conflict (`ERESOLVE`, `ResolutionImpossible`, `failed to select a version`, `no matching package`): align constraints or use a scoped override.
   - Local cache or permissions (`EINTEGRITY`, `EACCES`, `ENOSPC`, pnpm store mismatch): repair cache or fix permissions.
   - Python `externally-managed-environment`: stop installing into system Python; use a virtual environment or `uv`.

## Stop the bleeding

Do not "fix" install failures by deleting lockfiles or disabling the lockfile check. Removing `package-lock.json`, `pnpm-lock.yaml`, `yarn.lock`, `uv.lock`, or an application `Cargo.lock` re-resolves every transitive dependency and silently ships versions nobody tested.

```sh
cp package-lock.json /tmp/package-lock.json.bak 2>/dev/null
cp pnpm-lock.yaml /tmp/pnpm-lock.yaml.bak 2>/dev/null
cp yarn.lock /tmp/yarn.lock.bak 2>/dev/null
cp uv.lock /tmp/uv.lock.bak 2>/dev/null
cp Cargo.lock /tmp/Cargo.lock.bak 2>/dev/null
git status --short
```

- Do not add `--force`, `--legacy-peer-deps`, `--no-frozen-lockfile`, or `--break-system-packages` to shared scripts or CI to make the error disappear.
- Do not run `sudo npm install -g`, `sudo pnpm add -g`, or `sudo pip install`; they create root-owned caches and hide the real problem.
- Do not mix managers in one checkout (`npm install` followed by `pnpm install`). Pick the one named in `packageManager` or the lockfile. Removing the generated `node_modules` directory is safe for source files but forces a full reinstall.
- Preserve the failing command output and lockfile diff before changing anything; reproduce in a fresh clone or container if the working tree is dirty.

**DANGER:** `pip install --break-system-packages` and `uv pip install --system --break-system-packages` modify the operating system's Python packages and can break system tools (`apt`, `dnf`, desktop utilities). Use them only inside a disposable container, never on a workstation or server you care about.

## Root cause and investigation

### npm

- `npm error code ERESOLVE`: peer dependency conflict. Read the `Found:` and `Could not resolve dependency:` blocks and the `peer ... from ...` line. The conflict is between the version you asked for and what a dependency expects, most often React or a plugin ecosystem.
  ```sh
  npm ls react            # shows installed versions and who requires them
  npm explain <package>   # why is this version in the tree
  ```
- `npm error code EUSAGE` with `npm ci can only install packages when your package.json and package-lock.json or npm-shrinkwrap.json are in sync`: `package.json` changed without regenerating the lockfile, or the lockfile was generated with different flags. Fix locally with `npm install`, inspect `git diff package-lock.json`, and commit both files together. CI should keep using `npm ci`, which deletes `node_modules` and installs exactly the lockfile.
- `npm error code EINTEGRITY`: the tarball hash does not match the lockfile. Causes: a mirror served different content, a corrupted cache, or a hand-edited lockfile. Try `npm cache verify`, then reinstall; if it persists, switch to the official registry or clear the specific package from the cache (`npm cache clean --force` is a last resort that forces re-downloading everything).
- `npm error code EACCES`: permission problem, usually from an earlier `sudo npm install -g`. Check `npm config get prefix`; if it points at `/usr` or `/usr/local`, switch to a user prefix or a version manager:
  ```sh
  npm config set prefix "$HOME/.npm-global"
  mkdir -p "$HOME/.npm-global"
  export PATH="$HOME/.npm-global/bin:$PATH"
  ```
- `npm error code ETARGET` / `E404`: the requested version does not exist on the configured registry. Check `npm config get registry`; mirrors lag behind upstream.
- `npm error code EBADENGINE`: the installed Node version does not satisfy `engines`. Use the version pinned in `.nvmrc` or `packageManager`.
- Workspaces: run installs from the workspace root; `npm install -w <workspace>` targets one package.

### pnpm

- `ERR_PNPM_OUTDATED_LOCKFILE` / `Cannot install with "frozen-lockfile" because pnpm-lock.yaml is not up to date with package.json`: pnpm enables `frozen-lockfile` by default in CI when a lockfile exists. Run `pnpm install` locally, review the lockfile diff, commit it. Do not pass `--no-frozen-lockfile` in CI.
- pnpm 11+ ignores the `pnpm` field in `package.json`, including `pnpm.overrides` and many settings. Move overrides to `pnpm-workspace.yaml` (`overrides:`), and network/build settings to the same file. Check the warning `The "pnpm" field in package.json is no longer read by pnpm`.
- Dependency lifecycle scripts (postinstall) are blocked by default. When a package legitimately needs one (native modules such as `esbuild`, `sharp`, `node-sass`), approve it explicitly and commit the result:
  ```sh
  pnpm approve-builds           # interactive; writes allowBuilds in pnpm-workspace.yaml
  pnpm ignored-builds           # list packages whose scripts are currently blocked
  ```
  Older pnpm 10 projects used `onlyBuiltDependencies`; pnpm 11+ uses `allowBuilds` in `pnpm-workspace.yaml`.
- `ERR_PNPM_UNEXPECTED_STORE`: `node_modules` was linked from a different pnpm store, usually after changing pnpm versions or `store-dir`. Reinstall (`pnpm install`) or remove `node_modules` and reinstall; do not delete the store unless you want to re-download everything.
- Tools that do not understand symlinked `node_modules` (some React Native, Electron, or legacy bundlers) can use `nodeLinker: hoisted` in `pnpm-workspace.yaml`. Trade-off: loses pnpm's strict dependency isolation and can hide undeclared dependencies.
- Inspect with `pnpm why <package>`, `pnpm list --depth 1`, `pnpm store path`, `pnpm store status`.

### Yarn

- Determine the major version first: `yarn --version`. Yarn 1 (Classic) uses `--frozen-lockfile`; Yarn 2+ (Berry, including 4.x) uses `yarn install --immutable` (default in CI) and `.yarnrc.yml`.
- `YN0028: The lockfile would have been modified by this install, which is explicitly forbidden`: `yarn.lock` is out of sync with `package.json` or the lockfile was generated with a different Yarn version. Run `yarn install` with the project's pinned Yarn version, inspect the diff, commit it. Check `yarn --version` matches `packageManager`; Corepack is no longer shipped with Node 25+, so install the pinned Yarn explicitly.
- `.yarnrc.yml` is YAML; `.yarnrc` (no extension) is ignored by Berry. Common settings: `nodeLinker: node-modules` (disable Plug'n'Play), `enableGlobalCache`, `npmRegistryServer`, `httpProxy`, `httpsProxy`, `httpsCaFilePath`.
- If `yarn` resolves to a different version than `packageManager`, use `yarn set version <version>` or a standalone install via mise/Volta; avoid mixing Corepack shims with global Yarn.

### pip and uv

- `error: externally-managed-environment` (`× This environment is externally managed`) is PEP 668: Debian, Ubuntu, Fedora, and Homebrew Python refuse `pip install` outside a virtual environment. Do not bypass it on system Python.
  ```sh
  python3 -m venv .venv && . .venv/bin/activate && pip install -r requirements.txt
  uv venv && uv pip install -r requirements.txt   # or: uv sync (pyproject.toml + uv.lock)
  ```
  For standalone CLI tools, use `uv tool install <tool>` or `pipx install <tool>`.
- `ResolutionImpossible` / `ERROR: Cannot install ... because these package versions have conflicting dependencies`: two requirements pin incompatible ranges. Read the conflict lines, relax the narrowest constraint, or separate conflicting tools into different environments.
- `ERROR: Could not find a version that satisfies the requirement` / `No matching distribution found`: package name typo, version not on the configured index, Python version too new or too old for the release, or platform without a wheel and no compiler for the source build. Check `pip config debug` to see which index and config files are active; mirrors often lack brand-new releases.
- `uv`: `uv lock` updates `uv.lock`; `uv sync --locked` fails if the lock is stale; `uv sync --frozen` installs the existing lock without checking freshness; `uv lock --check` is a read-only CI check. `uv add` updates `pyproject.toml` and the lock together. `uv cache dir`, `uv cache clean <pkg>`, `uv cache prune` manage the cache.
- Pin hash-checked installs for production when reproducibility matters: `pip install --require-hashes -r requirements.txt` or `uv sync --frozen` with a committed `uv.lock`.
- Never mix `pip install` into a `uv`-managed `.venv` or vice versa; pick one tool per environment.

### Go modules

- Default mode is `-mod=readonly` for builds and tests since Go 1.16. Errors tell you the module state is stale:
  - `go: updates to go.mod needed; to update it: go mod tidy` -> run `go mod tidy`, review `go.mod`/`go.sum`, commit. For a read-only check in CI: `go mod tidy -diff` (exits non-zero if changes are needed).
  - `missing go.sum entry for module providing package ...; to add it: go mod download ...` -> `go mod tidy` or `go mod download <module>`.
  - `verifying module: checksum mismatch` -> do not disable checksum verification for public modules. Clear the module cache entry (`go clean -modcache` removes all modules; re-downloading takes time) or check whether a `GOPROXY` mirror served altered content; re-fetch from the official proxy and compare `go.sum`.
- `go env GOPROXY GOSUMDB GOPRIVATE GONOPROXY GONOSUMDB GOFLAGS GOTOOLCHAIN` shows the active settings. `GOPROXY=https://proxy.golang.org,direct` is the default; in mainland China `https://goproxy.cn,direct` is a common mirror; private modules use `GOPRIVATE=corp.example.com/*` (which also sets `GONOPROXY` and `GONOSUMDB`).
- `GOTOOLCHAIN=auto` (default) may download a newer Go toolchain named in `go.mod`. Offline or proxied failures show `go: downloading go1.27.x` followed by a network error; set `GOTOOLCHAIN=local` to require the installed toolchain.
- `go mod verify` checks the module cache against `go.sum` and prints `all modules verified`.
- Vendored projects (`vendor/` present) build with `-mod=vendor` automatically; run `go mod vendor` after changing dependencies. `go.work` workspaces override module resolution across local directories; check `go env GOWORK` if a local replace is unexpectedly active.

### Cargo

- `error: the lock file .../Cargo.lock needs to be updated but --locked was passed to prevent this`: `Cargo.toml` changed or the lockfile is missing/stale. Run `cargo update` or `cargo build` locally, review the `Cargo.lock` diff, commit it. `--frozen` equals `--locked --offline`.
- `error: failed to select a version for the requirement` / `no matching package named`: a version range cannot be satisfied, often because two crates require incompatible major versions or the registry index is stale. `cargo tree -d` lists crates with duplicate versions; `cargo tree -i <crate>` shows reverse dependencies. Align versions or use `cargo update -p <crate> --precise <version>`.
- Registry mirrors go in `.cargo/config.toml` (or `~/.cargo/config.toml`): `[source.crates-io]` with `replace-with = "mirror"` and `[source.mirror]` with `registry = "sparse+https://mirrors.example.com/crates.io-index/"`. Vendor for fully offline builds with `cargo vendor`, commit `vendor/` and the generated source replacement.
- `error: linker 'cc' not found`: the Rust toolchain is installed but the C linker is not; install `build-essential` or `clang` (see the build tools page).

### Caches and offline installs

| Manager | Inspect | Repair (mutates cache) |
| --- | --- | --- |
| npm | `npm config get cache` | `npm cache verify`, then `npm cache clean --force` only if needed |
| pnpm | `pnpm store path`, `pnpm store status` | `pnpm store prune` (removes unreferenced packages) |
| Yarn Berry | `yarn config get cacheFolder` | `yarn cache clean` |
| pip | `pip cache dir`, `pip cache list` | `pip cache purge` or `--no-cache-dir` |
| uv | `uv cache dir`, `uv cache size` | `uv cache clean <pkg>`, `uv cache prune` |
| Go | `go env GOMODCACHE GOCACHE` | `go clean -modcache` (all modules), `go clean -cache` (build cache) |
| Cargo | `~/.cargo/registry`, `~/.cargo/git` | `cargo clean` removes `target/`, not the registry cache; delete specific registry dirs only when offline debugging |

## Solutions

### Safe default

1. Commit the lockfile for applications and services (and for libraries when the team wants CI parity), plus the tool version pin (`packageManager` for Node projects, `rust-toolchain.toml` for Rust, `go.mod` `toolchain` line for Go, `requires-python` and `uv.lock` for Python).
2. Make dependency changes through the manager so manifest and lockfile move together:
   ```sh
   npm install <pkg>@<version>
   pnpm add <pkg>@<version>
   yarn add <pkg>@<version>
   uv add <pkg>            # or: uv lock
   go get <module>@<version> && go mod tidy
   cargo add <crate>@<version>   # or: cargo update -p <crate> --precise <version>
   ```
3. Use frozen/locked installs in CI and Docker builds:
   ```sh
   npm ci
   pnpm install --frozen-lockfile
   yarn install --immutable
   uv sync --frozen
   pip install --require-hashes -r requirements.txt
   go mod download && go build -mod=readonly ./...
   cargo build --locked --release
   ```
4. For Python, always work inside a virtual environment or a uv-managed project; never install into system Python. Use `uv tool install` or `pipx` for CLI tools.
5. When a peer conflict blocks progress, choose the smallest scoped fix: upgrade the package that declares the outdated peer range, or pin the shared dependency to a version both accept. Otherwise add a scoped override in the project manifest (npm `overrides`, pnpm `overrides` in `pnpm-workspace.yaml`, Yarn `resolutions`) with a comment or commit message explaining why, and remove it once upstream supports the version.
6. In CI, verify the lockfile is unchanged after install:
   ```sh
   git diff --exit-code -- package-lock.json pnpm-lock.yaml yarn.lock uv.lock Cargo.lock go.mod go.sum
   ```
   A non-zero exit means the install modified tracked files and the job should fail.

### Alternatives and trade-offs

- **`npm install --legacy-peer-deps` and `--force`**: skip peer resolution or override safety checks, so they can produce a tree that breaks at runtime. Use once to bootstrap a legacy repo, not as a committed default; `overrides` is more precise.
- **pnpm `nodeLinker: hoisted`**: compatibility with tools that expect flat `node_modules`; loses strictness and increases phantom dependency risk.
- **Mirrors** (npmmirror, aliyun pip index, goproxy.cn, rsproxy): faster and reachable behind restrictive networks, but may lag behind upstream and change tarball availability. Lockfiles with integrity hashes protect you from silent content changes; keep `npm ci`/`uv sync --frozen`/`go mod verify` in CI.
- **Offline / vendored installs**: `npm ci --offline` with a warm cache, `pnpm install --offline --frozen-lockfile`, `uv sync --offline`, `go mod vendor`, `cargo vendor`, `pip download` + `--no-index --find-links`. Larger repositories or images, but builds survive network outages.
- **`pip install --break-system-packages`**: only inside a disposable container image where the base Python is dedicated to the app. On a workstation it can break OS tooling.
- **`go clean -modcache`**: fixes checksum/corruption issues at the cost of re-downloading every module. Try `go mod download <specific-module>` first.
- **Renovate/Dependabot-style automated updates**: keep lockfile changes in small reviewable PRs rather than one large update. Configure grouping and CI frozen installs so breakage is caught before merge.

## Verify the fix

```sh
# Node ecosystems: run only the one your project uses; frozen install leaves the lockfile untouched
rm -rf node_modules && npm ci
pnpm install --frozen-lockfile
yarn install --immutable
git status --short -- package-lock.json pnpm-lock.yaml yarn.lock
# Python
uv lock --check && uv sync --frozen
python3 -m pip check
# Go
go mod verify                 # all modules verified
go mod tidy -diff             # no output, exit 0
go build ./...
# Rust
cargo metadata --locked --offline >/dev/null && echo "lock ok"
cargo test --locked
# The original failing command now succeeds in a fresh clone or container
```

Passing result: every frozen install exits 0, `git status` shows no lockfile changes caused by the install, the test suite passes, and a fresh clone reproduces the same dependency tree.

## Rollback and aftercare

Restore the lockfile backup and reinstall (`cp /tmp/package-lock.json.bak package-lock.json && rm -rf node_modules && npm ci`, matching the ecosystem you changed), or revert the commit that changed the lockfile (`git revert <sha>`) and reinstall. For Python, recreate the virtual environment from the restored lock (`rm -rf .venv && uv sync --frozen` or `python3 -m venv .venv && pip install -r requirements.txt`). Delete temporary backups in `/tmp` after confirming the fix, check `git status` for stray lockfiles from another manager, and keep the failed command and error code in the commit message or incident notes when a dependency upgrade had to be reverted.

## Common mistakes

- Deleting the lockfile to resolve a conflict; this upgrades transitive dependencies and hides the real constraint.
- Committing both `package-lock.json` and `pnpm-lock.yaml` (or `yarn.lock`) and letting different developers use different managers.
- Adding `--legacy-peer-deps`, `--force`, `--no-frozen-lockfile`, or `--break-system-packages` to CI to make a red build green.
- Running `sudo pip install` or `sudo npm install -g`, mixing `pip` and `uv` in one `.venv`, or installing into system Python on a PEP 668 distro.
- Keeping `pnpm.overrides` in `package.json` after upgrading to pnpm 11+; it is silently ignored, and the vulnerable transitive version remains installed.
- Forgetting `pnpm approve-builds` for native dependencies, then debugging mysterious missing binaries.
- Editing `go.mod`/`go.sum` or `Cargo.lock` by hand instead of letting the manager resolve and then reviewing the diff.
- Treating `npm install` output as reproducible when `npm ci` was never run in CI; `npm install` can rewrite the lockfile.
- Ignoring mirror lag: a version available upstream may return `ETARGET` or `No matching distribution found` until the mirror syncs.

## Official documentation

- [GNU Make manual](https://www.gnu.org/software/make/manual/) — official Makefile syntax and build behavior.
- [curl documentation](https://curl.se/docs/) — official curl command and library documentation.
- [Official documentation hub](../official-docs/INDEX.md) — curated official links for every toolchain.

## Related pages

- [Proxy and TLS Certificate Trust](./proxy-and-tls-trust.md)
- [PATH and Version Managers](./path-and-version-managers.md)
- [Make, Compiler/Linker Errors, and Reproducible Builds](./make-compiler-linker-and-reproducible-builds.md)
- [Environment Variables and .env Files](./env-vars-and-dotenv.md)
