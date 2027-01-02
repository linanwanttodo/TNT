---
title: Go environment, caches, proxy, and checksum database
domain: go
tags: [go, goenv, gopath, gomodcache, gocache, goproxy, gosumdb, checksum]
symptoms:
  - "go env -w setting has no effect or every go command fails"
  - "module download times out, returns 404/410, or checksum mismatch"
  - "disk full in GOPATH, GOMODCACHE, or GOCACHE; stale build or test cache"
  - "verifying module: checksum mismatch or SECURITY ERROR"
risk: medium
---

# Go environment, caches, proxy, and checksum database

## When to use

Use this page when module downloads fail or hang, `go env` settings do not stick, caches consume disk, offline builds are needed, or Go reports a checksum mismatch. It covers `GOENV`, `GOPATH`, `GOMODCACHE`, `GOCACHE`, `GOPROXY`, `GOSUMDB`, and safe cache cleanup.

## 30-second triage

```bash
go env GOENV GOPATH GOMODCACHE GOCACHE GOPROXY GOSUMDB GOPRIVATE GONOPROXY GONOSUMDB GOFLAGS
go env -changed
du -sh "$(go env GOCACHE)" "$(go env GOMODCACHE)" 2>/dev/null
env | grep -E '^(GO|CGO)' || true
```

Healthy Linux defaults: `GOENV=~/.config/go/env`, `GOPATH=~/go`, `GOMODCACHE=~/go/pkg/mod`, `GOCACHE=~/.cache/go-build`, `GOPROXY=https://proxy.golang.org,direct`, `GOSUMDB=sum.golang.org`. `go env -changed` lists only non-default values; an OS variable printed by `env | grep` overrides `go env -w`.

- Settings ignored: compare `env | grep` with `go env -changed`.
- Download timeout or 404/410: check `GOPROXY` reachability and private-module settings.
- `checksum mismatch`/`SECURITY ERROR`: stop and verify `GOPROXY`/`GOSUMDB` and `go.sum` before clearing anything.
- Disk pressure or stale build/test results: clear only the relevant cache below.

## Stop the bleeding

```bash
cp "$(go env GOENV)" "$(go env GOENV).bak.$(date +%Y%m%d%H%M%S)"
GOENV=off go env GOPROXY GOSUMDB
env -u GOPROXY -u GOFLAGS -u GOCACHE go env GOPROXY GOFLAGS GOCACHE
```

Undo a bad persisted setting by name; build and test caches are disposable:

```bash
go env -u GOFLAGS GOPROXY GOSUMDB GOPRIVATE
go clean -cache       # build cache only; safe, next build is slower
go clean -testcache   # cached test results only
```

**DANGER**: `go clean -modcache` deletes every downloaded module in `GOMODCACHE`. Offline builds and private modules without a reachable source fail until re-downloaded; never run it with `sudo`, and confirm network and private auth first.

**DANGER**: `go env -w GOSUMDB=off` or `GOFLAGS=-mod=mod` globally weakens supply-chain checks or forces module edits. Use scoped `GONOSUMDB` for private paths and fix the real cause.

## Root cause and investigation

**1. `go env -w` versus shell environment.** `go env -w` writes defaults to `GOENV`, but an OS variable takes precedence; Go warns `go env -w GOPROXY=... does not override conflicting OS environment variable`. Check both layers, and note `GOENV=off go env` ignores the file:

```bash
go env GOENV; cat "$(go env GOENV)" 2>/dev/null
env | grep -E '^(GO|CGO)' || true
```

Remove the variable from the shell profile or CI config, or unset it in the current shell.

**2. Cache and path layout.** `GOPATH` defaults to `~/go` (`bin/`, `pkg/mod/`); `GOMODCACHE` defaults to `$GOPATH/pkg/mod`; `GOCACHE` defaults to `~/.cache/go-build` on Linux. `GOCACHE` must be absolute and cannot be `off`. Check paths, permissions, and free space:

```bash
ls -ld "$(go env GOPATH)" "$(go env GOMODCACHE)" "$(go env GOCACHE)"
df -h "$(go env GOCACHE)" "$(go env GOMODCACHE)"
```

Root-owned files from `sudo go` cause `permission denied`; fix ownership instead of using `sudo go`.

**3. Proxy list semantics.** `GOPROXY` is comma- or pipe-separated. With `,`, Go falls back only on 404/410; with `|`, it falls back on any error. `direct` fetches from version control; `off` forbids downloads. A 404/410 usually means the module path/version does not exist, is private, or is missing from the proxy; timeout or 403 usually means network, firewall, or auth. Test routes without persisting:

```bash
GOPROXY=https://proxy.golang.org,direct go list -m -json golang.org/x/text@latest | head -n 8
GOPROXY=off go build ./...   # succeeds only from cache or vendor
```

**4. Checksum database and `go.sum`.** `GOSUMDB=sum.golang.org` verifies downloaded module hashes against the public checksum database; `go.sum` records expected hashes. `GOPRIVATE` paths default out of proxy and sumdb via `GONOPROXY`/`GONOSUMDB`. Diagnose a mismatch, reproduce in a clean cache without deleting yours, and look for a manually edited `go.sum`, corrupt cache, mutable branch/tag fetched via `direct`, or a proxy serving different bytes:

```bash
go env GOPROXY GOSUMDB GOPRIVATE GONOSUMDB
go mod verify; grep '^example.com/module ' go.sum
GOMODCACHE=/tmp/tnt-gomod-clean GOPROXY=https://proxy.golang.org,direct GOSUMDB=sum.golang.org \
  go mod download example.com/module@v1.2.3
```

## Solutions

### Safe default

Fix the layer that actually sets each value, then pin explicit trusted defaults in `GOENV` with absolute paths:

```bash
go env -u GOFLAGS GOPROXY GOSUMDB GOPATH GOMODCACHE GOCACHE GOPRIVATE
go env -w GOPROXY=https://proxy.golang.org,direct GOSUMDB=sum.golang.org
go env -w GOPATH="$HOME/go" GOMODCACHE="$HOME/go/pkg/mod" GOCACHE="$HOME/.cache/go-build"
go env GOPROXY GOSUMDB GOPATH GOMODCACHE GOCACHE
```

If Go warns about a conflicting OS variable, edit `~/.bashrc`, `~/.profile`, CI variables, or container env. Behind a restrictive network, use a trusted reachable mirror such as `go env -w GOPROXY=https://goproxy.cn,direct`, keeping checksum verification enabled with `sum.golang.org` or the mirror's documented configuration.

Clear a stale build cache, or verify then rebuild a suspect module cache:

```bash
go clean -cache && go test ./...
go mod verify
# DANGER: deletes all downloaded modules; ensure GOPROXY/private auth works first.
go clean -modcache
go mod download && go mod verify   # expected: all modules verified
```

For offline builds, pre-warm while online, then disable downloads; with a `vendor/` directory, Go 1.14+ uses it automatically and needs no network:

```bash
go mod download
GOPROXY=off go test ./...
```

### Alternatives and trade-offs

- **Comma vs pipe in `GOPROXY`**: comma (`a,b,direct`) fails fast on 5xx/timeouts from the first proxy; pipe (`a|b|direct`) retries any error, improving resilience but hiding auth/misconfiguration errors. Keep `direct` last.
- **Public proxy vs trusted mirror**: mirrors improve regional latency, but see requested module paths and must serve correct bytes; `GOSUMDB` still verifies public modules.
- **Scoped `GONOSUMDB`/`GOPRIVATE` vs global `GOSUMDB=off`**: scoped exclusions retain verification for public modules; global off is a **DANGER** supply-chain downgrade never to commit to shared config or CI.
- **Isolated `GOMODCACHE=/tmp/...`**: non-destructive diagnosis at the cost of re-downloading; confirm a corrupt cache before clearing the real one.

## Verify the fix

```bash
go env -changed
go env GOPROXY GOSUMDB GOMODCACHE GOCACHE
go mod download && go mod verify
go build ./... && go test ./...
```

Passing: `go env -changed` shows only intentional overrides; downloads complete without timeout or checksum errors; `go mod verify` prints `all modules verified`; build and tests exit `0`. Re-run in a clean shell to confirm shell variables and `GOENV` agree.

## Rollback and aftercare

```bash
ls -l "$(go env GOENV)"*
cp "$(go env GOENV).bak.YYYYMMDDHHMMSS" "$(go env GOENV)"   # restore triage backup
go env -u GOPROXY GOSUMDB GOPATH GOMODCACHE GOCACHE GOFLAGS
go env -changed
```

`go clean -cache` and `go clean -testcache` only cost rebuild/test time. After `go clean -modcache`, `go mod download && go mod verify` restores a verified cache. Keep the `GOENV` backup until builds pass, and document intentional proxy settings in the project README or CI config.

## Common mistakes

- Assuming `go env -w` beats `GOPROXY`, `GOFLAGS`, or `GOCACHE` exported in the shell or CI.
- Setting `GOCACHE=off` or a relative `GOCACHE`; modern Go requires an absolute cache directory.
- Running `go clean -modcache` while offline or before checking private-module auth.
- Disabling `GOSUMDB` globally or deleting `go.sum` lines instead of verifying the source.
- Running `go` with `sudo`, creating root-owned caches and modules.
- Editing `go.sum` by hand or caching `GOCACHE`/`GOMODCACHE` without keying on `go.sum` and Go version.

## Official documentation

- [Go environment variables](https://go.dev/ref/mod#environment-variables) — `GOPROXY`, `GOSUMDB`, `GOPRIVATE`, `GONOPROXY`, `GONOSUMDB`, and `GOFLAGS` semantics.
- [Go module reference: module cache](https://go.dev/ref/mod#module-cache) — `GOMODCACHE`, `GOCACHE`, and cache layout.
- [Go checksum database](https://go.dev/doc/security/checksum-database) — how `go.sum` and `sum.golang.org` protect module downloads.

## Related pages

- [Install, upgrade, and select Go toolchains](./install-and-upgrade-go.md)
- [Private modules and authentication](./private-modules-and-auth.md)
- [Modules: tidy, vendor, workspaces, and version selection](./modules-tidy-vendor-workspaces.md)
- [Build, test, vet, race, and CI caching](./build-test-vet-race-ci.md)
- [Cross-compilation, cgo, benchmarks, pprof, and trace](./cross-compile-cgo-and-performance.md)
