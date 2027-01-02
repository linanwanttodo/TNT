---
title: "Go Build, Test, Vet, Race Detector, and CI Caching"
domain: go
tags: [go, build, test, vet, race, ci, cache, linker]
symptoms:
  - "go build fails with undefined or package errors"
  - "go test is flaky, cached, or slow"
  - "DATA RACE or race detector requires cgo"
  - "go vet failures or linker out of memory in CI"
risk: medium
---

# Go Build, Test, Vet, Race Detector, and CI Caching

## When to use

Use this page when `go build`, `go test`, `go vet` or `go test -race` fails or behaves differently between local and CI, when tests appear cached or flaky, or when a Go pipeline needs reliable caching and resource settings. It covers Go 1.21+ module mode; verify with `go version` and `go env GOMOD`.

## 30-second triage

1. Check toolchain and module state: `go version`, `go env GOMOD GOFLAGS CGO_ENABLED`, and `git status --short go.mod go.sum`.
2. Reproduce the smallest failure: `go build ./...`, then `go test ./path/to/pkg -run TestName -v -count=1`.
3. For static or race issues run `go vet ./...` and `go test -race ./path/to/pkg -count=1`; capture the first error, not just the summary.

## Stop the bleeding

- Do not disable `go vet` or `-race` in CI to make a red pipeline green; isolate the failing package and fix it.
- Do not delete `go.sum` or run `go mod tidy` blindly on a dirty tree; keep the diff and review dependency changes.
- Clear only the test cache when diagnosing cache confusion: `go clean -testcache` (safe, does not delete module downloads).
- Do not commit generated binaries or cache directories; keep CI caches outside the repository.

## Root cause and investigation

### Build and package errors

`undefined: X` means the symbol is missing from the current package/build tags, not imported, or hidden behind a build constraint. `cannot find package` or `no required module provides package` means the module requirement is missing or the import path does not match `module` in `go.mod`. `build constraints exclude all Go files` means the selected `GOOS`/`GOARCH`/tags do not match any file. Check `go list -json ./path/to/pkg` and `go env GOOS GOARCH CGO_ENABLED`.

### Test cache and flaky tests

Go caches successful test results keyed by package inputs and environment. Use `-count=1` to bypass the cache, and `-shuffle=on` to expose order dependence. Run the failing test repeatedly with `-count=20` or `-race`; inspect `t.Parallel` sharing, timeouts, ports, temp directories and external services. `go test -v -run TestName -count=1 ./pkg` is the fastest reproduction.

### Vet failures

`go vet` catches format strings, suspicious locks, lost cancel functions, unreachable code and struct tag issues. Read the exact analyzer message and source line; fix the code or, only when the analyzer is genuinely wrong, use the documented narrow suppression rather than disabling vet globally.

### Race detector

`-race` requires cgo and a C toolchain on most platforms: if you see `-race requires cgo; enable cgo by setting CGO_ENABLED=1`, install `gcc`/`clang` and set `CGO_ENABLED=1` for the race job. Race reports identify conflicting accesses and stacks; fix synchronization rather than adding sleeps.

### CI cache and linker memory

Cache `GOMODCACHE` and `GOCACHE` with a key that includes `go.sum` and Go version; do not cache the entire `$HOME` or credentials. `GOFLAGS=-mod=readonly` prevents accidental `go.mod` edits in CI. Linker OOM often comes from low memory or many parallel builds; limit with `-p` or `GOMAXPROCS` and reduce debug info with `-ldflags="-s -w"` only when appropriate.

## Solutions

### Safe default

- Run the full local gate before pushing:
  ```sh
  gofmt -l .
  go vet ./...
  go test ./... -count=1
  go test -race ./... -count=1
  ```
- Reproduce a single failure with `go test ./pkg -run '^TestName$' -v -count=1 -race`.
- Bypass the test cache deliberately with `-count=1`; use `-short` only for tests that explicitly support it.
- In CI, pin Go with `actions/setup-go` (or the image version), cache `GOMODCACHE` and `GOCACHE`, and use `GOFLAGS=-mod=readonly`:
  ```yaml
  - uses: actions/setup-go@v6
    with:
      go-version-file: go.mod
      cache: true
  - run: go vet ./... && go test -race ./... -count=1
  ```
- For build failures, inspect build tags and environment: `go env GOOS GOARCH CGO_ENABLED`; `go list -f '{{.GoFiles}} {{.IgnoredGoFiles}}' ./pkg`.

### Alternatives and trade-offs

- `go test -failfast` stops at the first failure; faster feedback but hides later independent failures.
- `-p 1` serializes builds and reduces memory pressure at the cost of speed.
- `-mod=vendor` builds from `vendor/` for offline/reproducible CI; requires `go mod vendor` and keeping vendor in sync.
- `go test -cover` adds coverage but slows tests; run coverage in a separate job or package subset.
- A custom `GOMODCACHE`/`GOCACHE` under CI workspace simplifies caching but can bloat artifacts if not pruned.

## Verify the fix

- The original failing command now passes with `-count=1` and, for concurrency bugs, `-race`.
- `go vet ./...` and `go test ./...` pass from a clean cache (`go clean -testcache` first when validating cache behavior).
- CI logs show the expected Go version, cache restore hit, and no `go.mod`/`go.sum` drift after the build (`git diff --exit-code`).

## Rollback and aftercare

- Revert dependency/build changes with Git and re-run `go mod tidy` only if the rollback changes imports.
- Restore `go.mod`/`go.sum` from version control if `-mod=readonly` detected unintended edits.
- Document the flaky test root cause and add a regression test; keep race and vet jobs in CI.

## Common mistakes

- Adding `time.Sleep` to fix a race instead of synchronizing with channels/mutexes.
- Running `go test` without `-count=1` and believing a cached pass proves the current change.
- Disabling `CGO_ENABLED` for the race job and then disabling race detection.
- Deleting `go.sum` or running `go mod tidy` in CI with a writable tree and ignoring the diff.
- Caching `$HOME` or secrets in CI caches.

## Official documentation

- [Go documentation](https://go.dev/doc/) — installation, modules, diagnostics and testing guides.
- [go command reference](https://pkg.go.dev/cmd/go) — flags for build, test, vet and clean.
- [Go diagnostics](https://go.dev/doc/diagnostics) — profiling, tracing and debugging tools.
- [Go security](https://go.dev/doc/security/) — vulnerability database and `govulncheck`.

## Related pages

- [Modules: tidy, vendor, workspaces](./modules-tidy-vendor-workspaces.md)
- [Cross-compilation, cgo, benchmarks, pprof, and trace](./cross-compile-cgo-and-performance.md)
- [Go environment, caches, proxy, and checksum database](./go-env-paths-and-proxy.md)
- [Engineering manual](../engineering/INDEX.md)
