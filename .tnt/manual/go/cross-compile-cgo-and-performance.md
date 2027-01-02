---
title: "Go Cross-Compilation, cgo, Benchmarks, pprof, and Trace"
domain: go
tags: [go, cross-compile, cgo, benchmarks, pprof, trace, performance, profiling]
symptoms:
  - "exec format error or wrong GOOS/GOARCH binary"
  - "cgo: C compiler gcc not found or missing headers"
  - "need static binary or DNS resolver differences in containers"
  - "CPU or memory high; need benchmarks, pprof or execution trace"
risk: medium
---

# Go Cross-Compilation, cgo, Benchmarks, pprof, and Trace

## When to use

Use this page when building Go binaries for another OS/architecture, when cgo or C libraries fail, when a container binary needs static linking or a specific DNS resolver, or when profiling CPU, memory, allocation and latency with benchmarks, pprof and `go tool trace`. It applies to Go 1.21+; verify `go version`, `go env GOOS GOARCH CGO_ENABLED` and the target platform.

## 30-second triage

1. Check target and host: `go env GOOS GOARCH CGO_ENABLED` and `go tool dist list | grep <target>`.
2. Inspect a binary: `file ./app`, `ldd ./app` (Linux), and confirm the target architecture before running it.
3. For performance work, reproduce with a benchmark or profile: `go test -bench . -benchmem ./pkg` and capture `go tool pprof` before changing code.

## Stop the bleeding

- Do not set `CGO_ENABLED=0` to silence a cgo failure without checking whether the app needs C libraries, DNS resolver behavior or race detection.
- Do not tune `GOGC`/`GOMEMLIMIT` before measuring allocations and heap profiles; keep a baseline benchmark.
- Do not cross-compile with the wrong architecture and deploy it; verify with `file` and a smoke test in the target environment.
- Do not expose pprof/debug endpoints publicly in production; bind to localhost or protect them.

## Root cause and investigation

### Wrong binary or `exec format error`

`exec format error` means the binary architecture/OS does not match the host or container. Cross-compilation uses `GOOS` and `GOARCH`; if cgo is enabled, the C toolchain must match the target. `go env GOOS GOARCH` shows defaults; `file ./app` and `go version -m ./app` confirm build settings.

### cgo failures

`cgo: C compiler "gcc" not found` means no C compiler or `CC` is unavailable; install the compiler or set `CGO_ENABLED=0` only if the app has a pure-Go path. Missing headers/libraries mean `pkg-config`/`CFLAGS`/`LDFLAGS` are wrong or the target sysroot is missing. Cross-compiling cgo requires a cross compiler (`CC=...`, `CGO_ENABLED=1`) and target libraries; many projects prefer pure Go or container-based cross builds.

### Static linking and DNS

With `CGO_ENABLED=0`, Go uses the pure-Go resolver and produces static binaries on Linux; `-tags netgo,osusergo` can force pure-Go networking/user lookup even when cgo is enabled. With cgo enabled, glibc/musl links dynamically and DNS uses the system resolver; test in the target container because resolver behavior and `/etc/nsswitch.conf` differ.

### Performance investigation

Start with a benchmark (`go test -bench=. -benchmem -count=5 ./pkg`) and `benchstat` for comparison. CPU profile: `go test -bench=. -cpuprofile=cpu.out ./pkg` then `go tool pprof -http=:0 cpu.out`; heap: `-memprofile=mem.out`; block/mutex: `-blockprofile`/`-mutexprofile` with `runtime.SetBlockProfileRate`/`SetMutexProfileFraction`. Execution trace: `go test -trace=trace.out ./pkg` then `go tool trace trace.out`. Escape analysis: `go build -gcflags='-m' ./pkg`; check allocations with `-benchmem` and heap profiles.

## Solutions

### Safe default

- Cross-compile a pure-Go binary explicitly:
  ```sh
  CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o dist/app-linux-amd64 ./cmd/app
  file dist/app-linux-amd64
  ```
- For static Linux binaries with cgo disabled, verify runtime dependencies with `ldd dist/app-linux-amd64` (expect "not a dynamic executable").
- For cgo builds, install the compiler and headers first:
  ```sh
  sudo apt-get install -y gcc libc6-dev pkg-config
  go env -w CGO_ENABLED=1
  go build ./...
  ```
  For another architecture use a cross compiler or a container/buildx; do not fake `GOARCH` with a host compiler.
- Benchmark baseline and compare:
  ```sh
  go test -bench=. -benchmem -count=5 ./pkg | tee before.txt
  # change code
  go test -bench=. -benchmem -count=5 ./pkg | tee after.txt
  benchstat before.txt after.txt
  ```
- Capture profiles only on a representative workload; inspect top CPU/allocation call paths, fix the dominant cost, then re-measure.

### Alternatives and trade-offs

- `CGO_ENABLED=0` gives portable static binaries but loses race detection, some database drivers and system resolver behavior.
- `-tags netgo,osusergo` keeps cgo available for other libraries while forcing pure-Go DNS/user lookup; test against your actual container DNS.
- `GOGC`/`GOMEMLIMIT` can reduce memory spikes or GC CPU but require benchmarks and load tests; start with defaults and profile first.
- `-ldflags="-s -w"` reduces binary size and debug info; keep separate debug symbols/builds if you need symbolization.
- Cross-build in Docker/buildx when cgo and target libraries are needed; reproducible and closer to production than ad-hoc cross compilers.

## Verify the fix

- `file` and a smoke test on the target OS/architecture pass; the binary starts and handles a request/task.
- `go test ./...` and `go test -race ./...` pass for cgo/race changes.
- Benchmarks show the intended improvement (or no regression) with `benchstat`; heap/CPU profiles confirm the bottleneck moved or disappeared.
- Container DNS/static binary behavior is tested in the actual container image.

## Rollback and aftercare

- Revert cgo/build-tag changes and rebuild for the previous target; keep old binaries until the new one is verified.
- Restore previous `GOGC`/`GOMEMLIMIT`/build flags and re-run benchmarks.
- Document the target matrix (`GOOS`, `GOARCH`, `CGO_ENABLED`, tags) in CI/release notes.

## Common mistakes

- Cross-compiling a cgo binary with a host compiler and expecting it to run on another architecture.
- Assuming `CGO_ENABLED=0` binaries behave identically for DNS and user lookup.
- Tuning GC flags without a benchmark baseline.
- Profiling a toy workload and optimizing the wrong path.
- Leaving pprof endpoints exposed in production.

## Official documentation

- [Go cross-compilation guide](https://go.dev/doc/install/source#environment) — `GOOS`, `GOARCH` and cgo environment variables.
- [Go diagnostics](https://go.dev/doc/diagnostics) — profiling, tracing and execution traces.
- [go command reference](https://pkg.go.dev/cmd/go) — build, test, bench and tool flags.
- [Go tool pprof](https://pkg.go.dev/cmd/pprof) — profile formats and commands.

## Related pages

- [Build, test, vet, race, and CI caching](./build-test-vet-race-ci.md)
- [Go environment, caches, proxy, and checksum database](./go-env-paths-and-proxy.md)
- [Dev manual: debuggers, profilers and diagnostics](../dev/debuggers-profilers-and-ide-diagnostics.md)
- [Go manual index](./INDEX.md)
