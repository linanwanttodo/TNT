---
title: Debuggers, Profilers, and IDE Diagnostics
domain: dev
tags: [debugging, profiling, gdb, lldb, dlv, pprof, perf, strace, sanitizers, node-inspect, py-spy, gopls, tsserver, rust-analyzer, ide]
symptoms:
  - "process hangs or spins at 100% CPU and you need stack traces without restarting it"
  - "memory grows until the OOM killer stops the service"
  - "ptrace: Operation not permitted when attaching gdb or dlv"
  - "IDE shows red errors that do not exist when running go build, tsc, cargo check, or python"
  - "go tool pprof or node --inspect produces no data or connection refused"
  - "crash leaves no stack trace and no core dump (ulimit -c 0)"
risk: medium
---

# Debuggers, Profilers, and IDE Diagnostics

## When to use

A process hangs, burns CPU, leaks memory, or crashes without a useful trace; you need to profile a hot path; or your editor reports errors that the command line does not. This page covers native debuggers (gdb, lldb), Go (Delve, pprof), Node (`--inspect`, CPU/heap profiles), Python (py-spy, faulthandler, cProfile), sanitizers, system tracing (strace, perf), and how to reconcile language-server diagnostics with the real toolchain.

## 30-second triage

1. Identify what kind of problem you have:
   ```sh
   ps -eo pid,ppid,stat,pcpu,pmem,rss,etime,cmd --sort=-pcpu | head -15
   free -h
   ```
   High `%CPU` with low progress: CPU profile or thread dump. High `RSS` growth: heap profile. `stat` `D` (uninterruptible I/O) or `Z` (zombie): I/O wait or parent not reaping. Missing process: crash, check `dmesg -T | tail -20`.
2. Check whether you can attach a debugger or profiler at all:
   ```sh
   cat /proc/sys/kernel/yama/ptrace_scope      # 1 = restricted attach on Ubuntu/Debian
   cat /proc/sys/kernel/perf_event_paranoid    # 2 or higher restricts perf
   ulimit -c                                   # 0 means no core dumps
   ```
   On this common Ubuntu setup (`ptrace_scope=1`, `perf_event_paranoid=4`, `ulimit -c 0`), direct `attach` fails with `ptrace: Operation not permitted`, `perf` reports permission errors, and crashes leave no core until you enable them.
3. For IDE complaints, reproduce the same check in a terminal first:
   ```sh
   go build ./... && go vet ./...
   npx tsc --noEmit -p .
   cargo check
   .venv/bin/python -c "import your_package"
   ```
   If the CLI also fails, fix the project; if only the IDE fails, jump to the IDE diagnostics section.

## Stop the bleeding

**DANGER:** attaching a debugger or sending crash signals stops or kills the target process. On production services, collect evidence with low-impact tools first (profiling endpoints, `py-spy dump`, `strace -p` briefly, `ss`/`lsof`), and schedule anything that pauses the process.

- `gdb -p PID`, `dlv attach PID`, and `debugpy` pause all threads while stopped. Keep the session short and detach cleanly (`detach`, `quit`).
- `kill -QUIT PID` on a Go process dumps goroutine stacks **and exits** the process; `kill -ABRT PID` (or `GOTRACEBACK=crash`) also terminates it while producing a core dump. Both are for staging and local reproduction, never production.
- `kill -USR1 PID` on Node starts the inspector without stopping the event loop; `py-spy dump --pid PID` samples without pausing the target (still needs ptrace permission).
- Before restarting a crashed service, preserve evidence: copy the binary and build ID, collect the core dump if present (`coredumpctl info <pid>` when systemd-coredump is installed, otherwise check `/proc/sys/kernel/core_pattern` for the location), and save the logs (`journalctl -u <service> -n 200 --no-pager`).
- Never expose debugging or profiling ports on `0.0.0.0`: pprof (`:6060`), Node inspector (`:9229`), Delve (`:2345`), debugpy (`:5678`). Bind to `127.0.0.1` and use an SSH tunnel if remote access is needed.

## Root cause and investigation

### Pick the tool by symptom

| Symptom | First tool | Command |
| --- | --- | --- |
| Hang, deadlock, all threads stuck | debugger stack dump or runtime dump | `gdb -p PID -batch -ex 'thread apply all bt'`, `curl 'http://127.0.0.1:6060/debug/pprof/goroutine?debug=2'`, `py-spy dump --pid PID` |
| High CPU, slow endpoint | sampling profiler | `perf top -p PID`, `go tool pprof -http=:8081 http://127.0.0.1:6060/debug/pprof/profile?seconds=30`, `node --cpu-prof app.js` |
| Memory growth, leaks | heap profiler or leak sanitizer | pprof `/debug/pprof/heap`, `node --heap-prof`, Python `tracemalloc`, `-fsanitize=address` |
| Crash, segfault, abort | core dump plus debugger, sanitizers | `gdb ./app core`, `coredumpctl debug`, `RUST_BACKTRACE=1`, `GOTRACEBACK=all` |
| Slow syscalls, file/network issues | syscall tracer | `strace -f -tt -T -e trace=file,network ./app` |
| Data race, undefined behavior | sanitizers and race detector | `go test -race ./...`, `-fsanitize=address,undefined`, `-fsanitize=thread` |
| Wrong environment, missing file | process inspection | `tr '\0' '\n' < /proc/PID/environ`, `ls -l /proc/PID/fd`, `lsof -p PID` |

### Native debugging with gdb and lldb

Build with symbols and minimal optimization first (`-g -O0` or `-Og -g -fno-omit-frame-pointer`). Release binaries without debug info produce `??` frames and optimized-out variables.

```sh
gdb --args ./build/app --port 8080
# inside gdb:
#   run
#   bt                 backtrace of the crashing thread
#   thread apply all bt   all threads (use for hangs)
#   frame 3            select frame 3
#   info locals        local variables (needs debug info)
#   break file.c:42    breakpoint by file and line
#   watch var          stop when var changes
#   detach / quit
```

Batch mode for scripts and incident notes:

```sh
gdb -p <PID> -batch -ex 'thread apply all bt' > /tmp/stacks.txt 2>&1
gdb ./build/app core -batch -ex 'bt full' -ex 'info registers'
```

- `ptrace: Operation not permitted` when attaching: with `ptrace_scope=1`, a process may only trace its own descendants. Workarounds: start the program under the debugger (`gdb --args ./app`), run the attach with `sudo`, grant `CAP_SYS_PTRACE` (`sudo setcap cap_sys_ptrace+ep ./app` is not typical for the traced process; containers need `--cap-add=SYS_PTRACE`), or temporarily relax `sudo sysctl -w kernel.yama.ptrace_scope=0` (security trade-off; revert after debugging).
- macOS uses lldb (`lldb -- ./app`, `process attach --pid PID`, `bt all`). Debugging other processes requires Xcode Command Line Tools and may need `sudo DevToolsSecurity -enable`.
- Core dumps: `ulimit -c unlimited` in the shell that launches the program (or `LimitCORE=infinity` in a systemd unit). Check where cores go: `cat /proc/sys/kernel/core_pattern`. On systems with systemd-coredump, `coredumpctl list` and `coredumpctl debug <pid>`.

### Go: Delve and pprof

```sh
dlv debug ./cmd/server          # compile with debug info and start debugging
dlv test ./internal/pkg         # debug tests
dlv attach <PID>                # pause and inspect a running process (needs ptrace permission)
go build -gcflags="all=-N -l" -o /tmp/app-debug ./cmd/server   # if using dlv exec on a binary
```

Runtime diagnostics without a debugger:

- CPU profile: import `_ "net/http/pprof"` on a private admin mux, then `go tool pprof -http=:8081 'http://127.0.0.1:6060/debug/pprof/profile?seconds=30'`.
- Heap: `go tool pprof -http=:8081 'http://127.0.0.1:6060/debug/pprof/heap'`; compare `-alloc_space` (allocations) with `-inuse_space` (live memory).
- Goroutines: `curl -s 'http://127.0.0.1:6060/debug/pprof/goroutine?debug=2' | head -80` shows every goroutine stack; look for many goroutines blocked on the same channel or mutex.
- Block and mutex contention need `runtime.SetBlockProfileRate(1)` and `runtime.SetMutexProfileFraction(1)`; then fetch `/debug/pprof/block` or `/debug/pprof/mutex`.
- CLI or test profiles: `go test -bench . -benchmem -cpuprofile /tmp/cpu.out -memprofile /tmp/mem.out ./pkg && go tool pprof -top -nodecount=20 /tmp/cpu.out`.
- `GOTRACEBACK=all` includes all goroutines in crash output; `GODEBUG=gctrace=1` prints garbage-collection pauses; `go tool trace` records scheduler and latency traces. Race detector: `go test -race ./...` (supported platforms only; several times slower and more memory-hungry; run it in CI on a subset if the full suite is too slow).

### Node.js

```sh
node --inspect=127.0.0.1:9229 app.js      # attach Chrome DevTools or VS Code; --inspect-brk stops at start
kill -USR1 <PID>                           # start inspector on an already running process
node --cpu-prof --cpu-prof-dir=./profiles app.js   # writes .cpuprofile; open in DevTools Performance
node --heap-prof --heap-prof-dir=./profiles app.js
node --report-on-fatalerror --report-dir=./reports app.js
node --enable-source-maps app.js           # map stack traces through source maps
NODE_DEBUG=http,net node app.js            # low-level debug output
```

- A running process that ignores `SIGUSR1` or runs under a supervisor may not open the inspector; check stderr/logs for `Debugger listening on ws://127.0.0.1:9229/...`. `--heapsnapshot-signal=SIGUSR2` writes a heap snapshot on signal, and `process.report.writeReport()` produces a diagnostic report (environment, libraries, stack) from inside the app.

### Python

```sh
python3 -X faulthandler app.py              # dump tracebacks on fatal signals
python3 -m cProfile -o /tmp/app.prof app.py && python3 -m pstats /tmp/app.prof
py-spy top --pid <PID>                      # sampling profiler, no code change, needs ptrace
py-spy dump --pid <PID>                     # current stack of every thread (hangs)
python3 -X dev app.py                       # development mode: extra warnings and checks
```

In long-running services, enable `faulthandler.dump_traceback_later(30, repeat=True)` behind an admin flag to log stacks during hangs, and use `tracemalloc.start()` / `tracemalloc.take_snapshot()` for allocation tracking. `python3 -m debugpy --listen 127.0.0.1:5678 app.py` provides a DAP endpoint for editors.

### Rust

- `RUST_BACKTRACE=1` (or `full`) on panic; debug builds keep symbols and overflow checks, release builds strip them by default.
- `cargo build` with `[profile.release] debug = 1` or `debug = "line-tables-only"` when you need symbols in a release-like build.
- `cargo flamegraph` (requires `perf` permissions) or `perf record -F 99 -g -- ./target/release/app`.
- `RUST_LOG=debug` when the app uses `env_logger`/`tracing-subscriber` with an env filter; `RUST_LOG` is ignored unless the app installs a logger that reads it.

### C/C++ and systems tracing

- Sanitizers: compile a separate debug build with `-fsanitize=address,undefined -fno-omit-frame-pointer -g -O1` (AddressSanitizer finds use-after-free, buffer overflows, leaks; UBSan finds undefined behavior). Use `-fsanitize=thread` for data races in a separate build; do not combine TSan with ASan. Set `ASAN_OPTIONS=abort_on_error=1:detect_leaks=1` when you want a non-zero exit on the first error.
- `strace`: `strace -f -tt -T -e trace=file ./app` (which files it opens), `strace -f -e trace=network -s 200 ./app` (connect/send/recv), `strace -c -f ./app` (syscall summary). `-p PID` attaches to a running process. Containers may block `ptrace` via seccomp; `ltrace` traces library calls when installed.
- `perf`: `perf stat ./app`, `perf record -F 99 -g -- ./app && perf report`, `perf top -p PID`. With `perf_event_paranoid` at 2 or higher, run with `sudo` or lower the setting temporarily (`sudo sysctl -w kernel.perf_event_paranoid=1`; revert afterwards).

### IDE and editor diagnostics

Language servers read the workspace, toolchain, and config. Phantom errors almost always come from one of these mismatches:

1. **Wrong toolchain**: the IDE uses a different Go, Python, Node, or Rust version than the terminal (often because GUI apps do not inherit shell `PATH`). Check the IDE's selected interpreter/toolchain and compare its path with `command -v`.
2. **Missing environment variables**: language servers do not read `.env` or shell rc files. Configure them explicitly (`go.toolsEnvVars` in VS Code, `python.envFile` for Python tools, `rust-analyzer.cargo.extraEnv`, or set the variables in the IDE's environment before launching it).
3. **Dependencies not installed in the selected environment**: gopls needs `go list ./...` to succeed; tsserver needs `node_modules`; pyright needs the venv where packages are installed; rust-analyzer needs `cargo metadata`.
4. **Generated files or build metadata missing**: TypeScript project references need `tsc -b`; C/C++ with clangd needs `compile_commands.json` (generate with `cmake -DCMAKE_EXPORT_COMPILE_COMMANDS=ON` or `bear -- make`, then symlink it at the repo root: `ln -sf build/compile_commands.json .`).
5. **Wrong workspace root**: open the repository root containing `go.mod`, `tsconfig.json`, `Cargo.toml`, `pyproject.toml`, and `pnpm-workspace.yaml`. Multi-root workspaces and symlinked directories confuse module resolution.
6. **Stale server cache or crashed server**: restart the language server, then reload the window. Look at the Output panel for the server's own error (for example `gopls: no views`, `cargo metadata failed`, `err: go list`). Clear caches only when restart fails (`rm -rf ~/.cache/gopls` while the editor is closed; gopls rebuilds it).

CLI checks that reproduce IDE diagnostics:

```sh
go list ./... && go build ./... && go vet ./...     # gopls prerequisites
gopls check main.go 2>/dev/null                      # if gopls is on PATH
npx tsc --version && npx tsc --noEmit -p .           # match workspace TypeScript version
cargo metadata --no-deps >/dev/null && cargo check   # rust-analyzer prerequisites
clangd --check=src/main.c 2>/dev/null                # shows compile command and diagnostics
.venv/bin/python -c "import package; print(package.__file__)"
```

## Solutions

### Safe default

1. Reproduce locally with a debug build: `-g -O0`/`-Og` for C/C++, `dlv debug` or `go build -gcflags="all=-N -l"` for Go, default dev profile for Rust, `--inspect-brk` for Node.
2. Add profiling where it is safe: mount `net/http/pprof` on a `127.0.0.1`-only admin server in Go, run `node --cpu-prof`/`--heap-prof` for Node, `py-spy` for Python. Collect a profile during the problem window and inspect the top entries:
   ```sh
   go tool pprof -top -nodecount=20 'http://127.0.0.1:6060/debug/pprof/profile?seconds=30'
   go tool pprof -http=:8081 /tmp/cpu.out
   ```
3. For crashes, enable core dumps for the debugging session and analyze the core with the exact binary that produced it (keep unstripped copies and build IDs):
   ```sh
   ulimit -c unlimited
   ./build/app
   gdb ./build/app core -batch -ex 'thread apply all bt full'
   ```
4. Run sanitizers and race detection in CI on a dedicated job: `go test -race ./...`, a `-fsanitize=address,undefined` build running the test suite, or `RUSTFLAGS="-Z sanitizer=address"` on nightly. Treat findings as bugs, not warnings.
5. For IDE mismatches: select the project's interpreter/toolchain, pass the required environment variables in the IDE settings, make the CLI check pass first, then restart the language server and reload the window. Verify the Problems panel matches the CLI output.

### Alternatives and trade-offs

- **eBPF tools (`bpftrace`, `bcc`)**: low-overhead production tracing without stopping the process. Needs kernel support and root/CAP_BPF; more complex syntax.
- **`gcore` plus offline gdb**: snapshots a live process's memory while pausing it briefly, then you analyze the core elsewhere. Still a pause; large cores for big heaps.
- **`rr` record and replay**: deterministic replay of a failing execution. Needs hardware performance counters and permissive `perf_event_paranoid`.
- **`valgrind`**: detailed memory checking without recompilation; 10-50x slowdown and x86-focused, so use ASan for routine work.
- **Remote debugging over SSH**: forward only the local debug port (`ssh -L 6060:127.0.0.1:6060 host`, `ssh -L 9229:127.0.0.1:9229 host`) rather than binding to `0.0.0.0`.
- **Sampling vs instrumentation profilers**: sampling (`perf`, pprof CPU, py-spy) has low overhead and is safe for long runs; instrumentation (`cProfile`, `go test -cpuprofile` on benchmarks) is precise but distorts timing.
- **`dlv --headless --listen=127.0.0.1:2345`** with `dlv connect`: lets a terminal or editor attach to a headless debug server; keep it on localhost and stop it when done.

## Verify the fix

```sh
# Crash or hang no longer reproduces under the debug build / sanitizer
go test -race ./... && go build ./... && ./build/app --version
RUST_BACKTRACE=1 cargo test
# Profile confirms the hot path is gone (top entries are the expected functions)
go tool pprof -top -nodecount=10 /tmp/cpu-after.out
# Core dump flow works when needed
ulimit -c unlimited; ulimit -c        # unlimited
# IDE and CLI agree
go build ./... && go vet ./...
npx tsc --noEmit -p .
cargo check
```

Passing result: the reproduction case completes, the profiler shows the previously hot function reduced or gone, sanitizer/race jobs pass, and the editor's Problems panel lists the same errors (or none) as the CLI commands.

## Rollback and aftercare

- Remove or guard profiling endpoints before deploying (`net/http/pprof` on a public mux exposes profiles to anyone; put it on a localhost-only admin server behind a build tag or config flag).
- Remove sanitizer and debug flags from production build configs; keep them in a separate test job.
- Restore system settings changed for debugging: `sudo sysctl -w kernel.yama.ptrace_scope=1`, `sudo sysctl -w kernel.perf_event_paranoid=<previous value>`, and `ulimit -c` defaults. If you added a `sysctl.d` file for a permanent change, remove it and run `sudo sysctl --system`.
- Stop headless debug servers (`dlv --headless`, `debugpy --listen`, `node --inspect`) and close SSH tunnels.
- Delete large core dumps, `.cpuprofile`, `.heapprofile`, and `pprof` files from `/tmp` and the repository; ensure `*.prof`, `*.cpuprofile`, `core`, and `report.*.json` are gitignored.
- Remove temporary debug logging that prints secrets, tokens, or full request bodies.

## Common mistakes

- Attaching a debugger to a production process without expecting it to pause all threads, or using `kill -QUIT` on a live Go service to "just get stacks" (it terminates the process).
- Debugging an optimized, stripped binary and concluding variables are "missing".
- Running `perf` without checking `perf_event_paranoid` and assuming the app is slow only in weird ways.
- Exposing pprof, Node inspector, Delve, or debugpy on `0.0.0.0` or forwarding them through a public load balancer.
- Blaming the IDE before running `go build`, `tsc --noEmit`, or `cargo check` in the same directory.
- Deleting `go.sum`, lockfiles, or `node_modules` to make gopls or tsserver quiet.
- Changing `ptrace_scope` or `perf_event_paranoid` permanently on a shared host for one debugging session.
- Profiling a debug build and treating its timings as production performance.

## Official documentation

- [GNU Make manual](https://www.gnu.org/software/make/manual/) — official Makefile syntax and build behavior.
- [curl documentation](https://curl.se/docs/) — official curl command and library documentation.
- [Official documentation hub](../official-docs/INDEX.md) — curated official links for every toolchain.

## Related pages

- [PATH and Version Managers](./path-and-version-managers.md)
- [Ports and Dev Servers](./ports-and-dev-servers.md)
- [Make, Compiler/Linker Errors, and Reproducible Builds](./make-compiler-linker-and-reproducible-builds.md)
- [Environment Variables and .env Files](./env-vars-and-dotenv.md)
