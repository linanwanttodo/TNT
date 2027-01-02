---
title: Modules — tidy, vendor, workspaces, and version selection
domain: go
tags: [go, go-mod, go-sum, tidy, vendor, go-work, replace, versions]
symptoms:
  - "missing go.sum entry or updates to go.mod needed"
  - "inconsistent vendoring in ... or vendor/modules.txt mismatch"
  - "go.work workspace selects the wrong module or replace is ignored"
  - "unexpected dependency version upgrades, conflicts, or module path mismatch"
risk: medium
---

# Modules — tidy, vendor, workspaces, and version selection

## When to use

Use this page when `go mod tidy`, `go build`, `go test`, or `go mod vendor` reports module graph errors, when `vendor/` is inconsistent, when a `go.work` workspace behaves unexpectedly, or when you need to upgrade, downgrade, replace, or exclude a dependency safely.

## 30-second triage

```bash
go version
go env GOWORK GOFLAGS GOMODCACHE
go mod tidy -diff
go list -m all | head -n 20
ls -l go.mod go.sum go.work vendor/modules.txt 2>/dev/null
```

Healthy state: `GOWORK` is empty (no workspace) or points to the intended `go.work`; `GOFLAGS` is empty; `go mod tidy -diff` prints nothing and exits `0`; `go list -m all` shows expected versions. Decision:

- `missing go.sum entry` or `updates to go.mod needed`: run `go mod tidy` locally, then inspect the diff.
- `inconsistent vendoring`: regenerate `vendor/` from the updated `go.mod` and commit both.
- Workspace surprises: check `go env GOWORK`, then test with `GOWORK=off`.
- Wrong/conflicting version: inspect `go mod graph`, `go mod why -m`, then pin with `go get module@version`.

## Stop the bleeding

Back up module files before any mutation so rollback is trivial:

```bash
cp go.mod go.mod.bak.$(date +%Y%m%d%H%M%S)
cp go.sum go.sum.bak.$(date +%Y%m%d%H%M%S) 2>/dev/null || true
[ -f go.work ] && cp go.work go.work.bak.$(date +%Y%m%d%H%M%S)
```

Keep CI read-only and ignore a local workspace while diagnosing:

```bash
GOWORK=off go test ./...
go test -mod=readonly ./...
```

**DANGER**: `rm -rf vendor` deletes the vendored dependency tree; only do it intentionally when dropping vendoring, since recovery needs `go mod vendor` plus working network/auth. **DANGER**: `go get -u ./...` upgrades many dependencies at once and can break APIs; do not use it as a quick fix for one error. Never set `GOFLAGS=-mod=mod` globally.

## Root cause and investigation

**1. `go mod tidy` and `go.sum` drift.** Since Go 1.16, build/test commands default to `-mod=readonly` and refuse to edit `go.mod`/`go.sum`; `missing go.sum entry` or `updates to go.mod needed` means the files are not tidy. Preview without writing, then inspect why a module is present:

```bash
go mod tidy -diff
go mod why -m example.com/module
go mod download example.com/module   # adds missing go.sum entries for that module
```

If `go mod tidy` keeps changing files, align the Go version used by developers and CI, check build-tagged files that import different packages, and commit `go.mod` and `go.sum` together.

**2. Vendoring consistency.** With a `vendor/` directory, Go 1.14+ automatically uses `-mod=vendor` and requires `vendor/modules.txt` to match `go.mod`. Editing `go.mod` without regenerating vendor triggers `inconsistent vendoring`. Inspect the mismatch, then regenerate:

```bash
grep -E '^# |^## ' vendor/modules.txt | head -n 20
go mod vendor
go test -mod=vendor ./...
```

Never edit files under `vendor/` by hand; `go mod vendor` overwrites them.

**3. Workspaces (`go.work`).** A `go.work` file lists local modules via `use` and optional `replace`; it overrides module resolution for every module in the workspace. `go env GOWORK` shows the active file (empty means none). Inspect and validate:

```bash
go env GOWORK
cat go.work
go work edit -json 2>/dev/null | head -n 20 || true
GOWORK=off go list -m
```

`go work sync` pushes the workspace build list versions back into member `go.mod` files, which can cause broad diffs; run `go work sync` deliberately and review the result.

**4. Version selection (MVS), major versions, and replaces.** Go uses minimal version selection: the selected version is the maximum explicitly required version across the graph. A higher transitive requirement can override your direct pin. Check who requires what, then upgrade or downgrade explicitly:

```bash
go mod graph | grep 'example.com/module' | head -n 20
go list -m -versions example.com/module | tr ' ' '\n' | tail -n 10
go get example.com/module@v1.2.3
go mod tidy
```

Major versions v2+ require a `/v2` (or higher) module and import path; a mismatch reports `module declares its path as ... but was required as ...` or `no required module provides package`. A `replace` directive applies only in the main module (or workspace) and is ignored when your module is used as a dependency, so never commit local `../` replaces in a published module.

## Solutions

### Safe default

Preview, tidy, verify, and test from a clean baseline:

```bash
go mod tidy -diff   # empty output means already tidy
go mod tidy
go mod verify       # expected: all modules verified
go test ./...
```

Add a missing checksum or regenerate vendor deterministically:

```bash
go mod download example.com/module
go mod tidy
go mod vendor
go test -mod=vendor ./...
```

Set up a multi-module workspace without polluting member `go.mod` files:

```bash
go work init ./svc-a ./svc-b
go work use ./shared
go work sync
go env GOWORK
go test ./svc-a/... ./svc-b/...
```

Pin, downgrade, or remove a dependency explicitly:

```bash
go get example.com/module@v1.2.3
go get example.com/module@none   # remove the requirement
go mod tidy
go mod graph | grep 'example.com/module' | head -n 20
```

For temporary local development, prefer a workspace over a committed replace:

```bash
go work use ../shared          # local override, no go.mod edit
go test ./...
# If a replace is truly needed:
go mod edit -replace=example.com/shared=../shared
go mod edit -dropreplace=example.com/shared
```

### Alternatives and trade-offs

- **Vendoring**: builds without network or private credentials and pins exact source; costs repository size, larger diffs, and a manual `go mod vendor` step after every dependency change.
- **Module cache + proxy**: smaller repository and easy upgrades; CI needs network/proxy and a warm `GOMODCACHE`.
- **`go get -u=patch ./...` or `-u ./...`**: bulk patch/minor upgrades save toil but can pull behavior changes; prefer targeted `go get module@version` and let tests gate upgrades.
- **`go mod tidy -compat=1.27`**: keeps checksums needed by an older Go version when your team or CI lags; trade-off is extra `go.sum` lines.
- **`go.work` vs `replace`**: workspaces keep member modules clean and are ideal for local multi-module development; `replace` is explicit and can be committed when a fork or unreleased dependency is genuinely required, but local-path replaces break downstream consumers.

## Verify the fix

```bash
go mod tidy -diff
go mod verify
go build ./...
go test ./...
```

Passing: `go mod tidy -diff` produces no output and exits `0`; `go mod verify` prints `all modules verified`; builds and tests pass. With vendoring, `go test -mod=vendor ./...` passes and `go build -mod=vendor ./...` reports no inconsistency. In a workspace, `go env GOWORK` points to the intended file and tests pass for each listed module.

## Rollback and aftercare

```bash
cp go.mod.bak.YYYYMMDDHHMMSS go.mod
cp go.sum.bak.YYYYMMDDHHMMSS go.sum
[ -f go.work.bak.YYYYMMDDHHMMSS ] && cp go.work.bak.YYYYMMDDHHMMSS go.work
go mod verify && go test ./...
```

Undo a single directive instead of restoring everything when appropriate:

```bash
go mod edit -dropreplace=example.com/shared
go work edit -dropuse=./shared 2>/dev/null || true
go mod tidy
```

After verification, delete old backups (`rm -f go.mod.bak.* go.sum.bak.*` is safe once committed) and commit `go.mod`, `go.sum`, `go.work`, and `vendor/` consistently. Add `go mod tidy -diff` and `go mod verify` as CI checks so drift is caught before review.

## Common mistakes

- Running `go mod tidy` mid-feature without committing or backing up, then mixing dependency churn with code changes.
- Hand-editing `go.sum` or copying checksum lines from another machine instead of `go mod download`/`go mod tidy`.
- Manually editing `vendor/` or committing `go.mod` changes without regenerating `vendor/modules.txt`.
- Setting `GOFLAGS=-mod=mod` globally in CI, letting builds silently mutate module files.
- Committing a local `replace ../shared` in a library that others import.
- Running `go get -u ./...` to fix a single error, or ignoring the `/v2` major-version path requirement.

## Official documentation

- [Go module reference](https://go.dev/ref/mod) — minimal version selection, `go.mod`/`go.sum`, `replace`/`exclude`, tidy, and vendoring rules.
- [Using workspaces](https://go.dev/doc/modules/workspaces) — `go.work`, `go work use`, `go work sync`, and multi-module workflows.
- [Vendoring dependencies](https://go.dev/doc/modules/vendoring) — when and how to vendor modules and keep `vendor/` consistent.

## Related pages

- [Install, upgrade, and select Go toolchains](./install-and-upgrade-go.md)
- [Go environment, caches, proxy, and checksum database](./go-env-paths-and-proxy.md)
- [Private modules and authentication](./private-modules-and-auth.md)
- [Build, test, vet, race, and CI caching](./build-test-vet-race-ci.md)
- [Cross-compilation, cgo, benchmarks, pprof, and trace](./cross-compile-cgo-and-performance.md)
