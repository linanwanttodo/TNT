---
title: Go toolchain manual
domain: go
tags: [go, golang, toolchain, modules, build, index]
symptoms:
  - "go command not found or wrong Go version in use"
  - "go.mod requires go >= ... or toolchain not available"
  - "module download, checksum, proxy, or private repository failures"
  - "go mod tidy, vendor, workspace, build, test, race, cgo, or performance problems"
risk: low
---

# Go toolchain manual

This domain covers installing and upgrading Go, toolchain selection, Go environment and cache layout, module proxy and checksum settings, private module authentication, module maintenance (`go mod tidy`, vendoring, workspaces), build/test/vet/race workflows and CI caching, cross-compilation, cgo, and profiling/optimization.

Every page follows the same structure: triage first, then safe mitigation, root-cause checks, solutions, verification, rollback, and official references.

## Pages

| Page | What it covers | Risk |
| --- | --- | --- |
| [Install, upgrade, and select Go toolchains](./install-and-upgrade-go.md) | Official install/upgrade, tarball checksum checks, `PATH`/`GOROOT`, `GOTOOLCHAIN`, per-module `go`/`toolchain` directives, multi-version setups | medium |
| [Go environment, caches, proxy, and checksum database](./go-env-paths-and-proxy.md) | `go env -w/-u`, `GOPATH`, `GOMODCACHE`, `GOCACHE`, `GOENV`, `GOPROXY`, `GOSUMDB`, cache cleanup, offline builds, checksum mismatch | medium |
| [Private modules and authentication](./private-modules-and-auth.md) | `GOPRIVATE`/`GONOPROXY`/`GONOSUMDB`, SSH and HTTPS git auth, credential helpers, private proxies, vendoring private dependencies, 401/403/404/410 diagnosis | high |
| [Modules: tidy, vendor, workspaces, and version selection](./modules-tidy-vendor-workspaces.md) | `go mod tidy`, `go get`, `go mod graph/why`, `replace`/`exclude`, `vendor/`, `go.work`, `go.sum` consistency, MVS upgrades/downgrades | medium |
| [Build, test, vet, race, and CI caching](./build-test-vet-race-ci.md) | `go build/test/vet`, test flags and caching, race detector, common compile/test/linker errors, reproducible CI caches and module downloads | medium |
| [Cross-compilation, cgo, benchmarks, pprof, and trace](./cross-compile-cgo-and-performance.md) | `GOOS`/`GOARCH`/`CGO_ENABLED`, cross builds, cgo toolchains, static linking, benchmarks, `pprof`, execution traces, allocation and optimization workflow | high |

## Symptom and keyword finder

Search the symptom text below (English and Chinese) to jump to the right page.

### Install, upgrade, and version selection

- `go: command not found` / `-bash: go: command not found` / `go 命令找不到`
- `go: go.mod requires go >= 1.26.0 (running go 1.25.0; GOTOOLCHAIN=local)` / `Go 版本过低`
- `go: downloading go1.27.2` hangs or fails / `toolchain not available` / `自动切换 Go 工具链失败`
- Multiple Go versions, `which go` points at an old install, `GOROOT` mismatch / `多版本 Go`、`升级 Go`
- Installing Go from tarball or package manager / `安装 Go`、`Go 下载校验`

### Environment, proxy, cache, and checksums

- `GOPATH`/`GOMODCACHE`/`GOCACHE` location, disk full, stale build cache / `Go 环境变量`、`清缓存`、`缓存目录`
- `dial tcp: i/o timeout`, `proxyconnect tcp: connection refused`, `410 Gone`, `404 Not Found` / `Go 代理超时`、`GOPROXY 配置`
- `verifying module: checksum mismatch` / `SECURITY ERROR` / `校验和不匹配`
- `GOSUMDB=off`, `GONOSUMDB`, `sum.golang.org` lookup failures / `校验数据库`、`离线构建`
- `go env -w` wrote a bad setting and every command fails / `恢复 go env`

### Private modules and authentication

- `fatal: could not read Username for 'https://github.com': terminal prompts disabled` / `拉取私有模块失败`
- `401 Unauthorized`, `403 Forbidden`, `404 Not Found`, `410 Gone` for an internal module / `私有仓库`、`权限不足`
- `Permission denied (publickey)`, `ssh: handshake failed`, `Host key verification failed` / `SSH 认证失败`
- `GOPRIVATE` not set, private path sent to public proxy, `sumdb` rejection / `私有模块代理泄露`
- Git token, credential helper, `.netrc`, private module proxy, vendored private dependencies / `Git 凭据`、`私有模块代理`

### Modules, tidy, vendor, and workspaces

- `missing go.sum entry` / `updates to go.mod needed` / `go mod tidy` keeps changing files / `依赖校验失败`、`go.sum 缺失`
- `inconsistent vendoring` / `go: inconsistent vendoring in ...` / `vendor 不一致`
- `go.work` with multiple modules, `use`/`replace` in workspace, `go work sync` / `多模块工作区`
- Version conflicts, unexpected upgrades, major-version suffix errors, `module declares its path as` / `依赖冲突`、`版本选择`、`模块路径不匹配`
- `replace` directive not taking effect, local module development / `本地 replace`

### Build, test, vet, race, and CI caching

- `undefined: ...`, `cannot find package`, `no required module provides package`, `build constraints exclude all Go files` / `编译报错`、`找不到包`
- `go vet` failures, `printf` format errors, lock-copy warnings / `vet 静态检查`
- `-race requires cgo; enable cgo by setting CGO_ENABLED=1` / `DATA RACE` / `竞态检测`
- `go test` cache confusion, `-count=1`, flaky or slow tests, `testing: warning: no tests to run` / `测试缓存`、`测试不稳定`
- CI cache misses, `GOMODCACHE`/`GOCACHE` not cached, repeated downloads, linker out-of-memory / `CI 缓存`、`链接内存不足`

### Cross-compilation, cgo, benchmarks, and profiling

- `exec format error`, wrong `GOOS`/`GOARCH` binary, cross-build tags / `交叉编译`、`平台不匹配`
- `cgo: C compiler "gcc" not found`, missing headers/libraries, `CGO_ENABLED=0` differences / `cgo 编译失败`、`C 依赖`
- Static binary, `-tags netgo`, DNS resolver differences in containers / `静态链接`、`musl`
- Benchmarks (`go test -bench`), `pprof` CPU/heap/block/mutex profiles, `go tool trace` / `性能分析`、`内存泄漏`、`CPU 占用高`
- Optimizing allocations, inlining, escape analysis, GC tuning (`GOGC`, `GOMEMLIMIT`) / `性能优化`、`GC 调优`

## How to use this domain

1. Start with the page matching the error text or symptom.
2. Run the read-only checks in **30-second triage** before changing anything.
3. Use **Safe default** first; take alternatives only when their trade-off is acceptable.
4. Record what you changed (environment file, `go.mod`, CI config) so **Rollback and aftercare** is possible.

## Related domain pages

- [Manual home](../INDEX.md)
- [How to use this manual](../00-how-to-use.md)
