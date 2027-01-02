---
title: Debugging, Profiling, Heap, and Memory Problems
domain: node
tags: [debugging, inspector, heap, memory, oom, max-old-space-size, profiling, cpu-prof, heap-snapshot, trace-gc, event-loop, worker-threads, performance, source-maps]
symptoms:
  - "FATAL ERROR: Reached heap limit Allocation failed - JavaScript heap out of memory"
  - "FATAL ERROR: Ineffective mark-compacts near heap limit Allocation failed"
  - "Process exits with code 134 or 137 / OOMKilled / Killed"
  - "RSS grows without bound; memory leak suspected"
  - "Event loop lag, high CPU, or a request that hangs under load"
  - "Debugger does not attach; Debugger listening on ws://127.0.0.1:9229"
  - "MaxListenersExceededWarning: Possible EventEmitter memory leak detected"
  - "Stack traces show bundled line numbers; unhandled rejection with no context"
  - "内存溢出 / 内存泄漏 / Node 进程被 kill / 性能分析 / 断点调试"
risk: medium
---

# Debugging, Profiling, Heap, and Memory Problems

## When to use

Use this page when a Node process crashes or is killed, memory or CPU keeps growing, the event loop stalls, a debugger will not attach, or stack traces point at the wrong lines. It covers the built-in inspector, diagnostic reports, heap snapshots, CPU and heap profiles, V8 heap sizing, container memory limits, and the performance work that follows the diagnosis. It applies to Node 22–26 on Linux, macOS, and Windows; some flags (`--max-old-space-size-percentage`, `NODE_COMPILE_CACHE`) need a recent Node LTS.

## 30-second triage

1. Classify the failure from the exit and the log:

   ```sh
   echo "last exit code: $?"
   node -p "JSON.stringify(process.memoryUsage(), null, 1)"
   node -p "Math.round(require('v8').getHeapStatistics().heap_size_limit / 1048576) + ' MB heap limit'"
   ```

   - `FATAL ERROR: Reached heap limit ... JavaScript heap out of memory` with exit code 134: V8 heap limit hit.
   - Exit code 137, `Killed`, or `OOMKilled` with no V8 message: the kernel or container killed the process (RSS or cgroup limit), not the V8 heap.
   - `Ineffective mark-compacts near heap limit`: older V8 wording for the same heap-limit failure.
   - Memory climbing across hours with no crash: leak or unbounded cache.

2. Check whether the host or container has a memory limit:

   ```sh
   cat /sys/fs/cgroup/memory.max 2>/dev/null || cat /sys/fs/cgroup/memory/memory.limit_in_bytes 2>/dev/null || true
   dmesg -T 2>/dev/null | rg -i "killed process|out of memory" | tail -5 || true
   cat /sys/fs/cgroup/memory.events 2>/dev/null | rg oom || true
   ```

   A cgroup limit well below the `heap_size_limit` means the container will be killed before V8 reaches its own limit.

3. Decide the branch:

   - Heap OOM or leak: **Heap and memory investigation**.
   - High CPU, slow requests, event loop lag: **CPU and event loop profiling**.
   - Wrong behavior, exception, or debugger: **Debugging with the inspector**.
   - Everything slow at startup: **Performance tuning**.

## Stop the bleeding

- Do not treat raising `--max-old-space-size` as a fix. It buys time for a leak to grow larger and, inside a container, usually converts a clean V8 error into a hard SIGKILL.
- Capture evidence before restarting, because a restart destroys the heap state:

  ```sh
  kill -USR2 <PID>      # writes a diagnostic report if started with --report-on-signal
  ```

  If the process runs with `--heapsnapshot-near-heap-limit=1`, a `.heapsnapshot` file is written next to the working directory just before the heap limit. For a live process with an inspector attached, use DevTools → Memory → "Save snapshot" or call `process.report.writeReport()` from the app.

- Heap snapshots are large (often 100 MB–1 GB+); check free space with `df -h` before taking one, and move snapshots out of the repo. Restart under your supervisor (systemd, Docker restart policy, PM2) with the same flags so the failure reproduces under observation.
- **DANGER:** never start `node --inspect=0.0.0.0:9229` on a shared or public network; the inspector allows arbitrary code execution. Keep the default `127.0.0.1` binding and tunnel over SSH if you need remote access.
- If a runaway process is filling disk or memory on a shared host, stop it gracefully first (`kill <PID>`), then force only after confirming it is yours (**DANGER:** `kill -9` skips cleanup and can corrupt files being written).

## Root cause and investigation

### Heap and memory investigation

Node's memory is split across spaces, and the one that grows tells you the cause:

| Metric (`process.memoryUsage()`) | What it measures | Typical growth cause |
| --- | --- | --- |
| `rss` | Total resident memory (what the OS and container limit) | Heap + external buffers + native code + allocator overhead |
| `heapUsed` / `heapTotal` | V8 old and new space | JS objects, arrays, strings, closures |
| `external` | C++ objects attached to JS, e.g. `Buffer`, sockets, native addons | Buffers, large strings, addon leaks |
| `arrayBuffers` | `ArrayBuffer` and `Buffer` backing stores (subset of external) | Large binary buffers kept alive |

V8's default old-space limit on 64-bit Node 24 with ample RAM is about 4 GB (`heap_size_limit` ~4288 MB); it is lower on 32-bit builds and in memory-constrained environments. The kernel or cgroup limit is usually lower than V8's heap limit in containers, and `external` memory is not bounded by `--max-old-space-size`, which is why container OOM kills happen with no V8 message.

Distinguish a leak from a healthy sawtooth:

```sh
node --trace-gc app.js 2>&1 | head -40
```

A healthy process alternates between growing `heapUsed` and dropping after Mark-Compact/Scavenge. A leak shows the post-GC baseline rising step by step until the limit. Add a periodic probe in staging:

```js
setInterval(() => {
  const m = process.memoryUsage();
  console.log(JSON.stringify({ rss: m.rss, heapUsed: m.heapUsed, external: m.external }));
}, 30000).unref();
```

Take three heap snapshots (before load, during load, after load and GC) and compare them in Chrome DevTools: load the `.heapsnapshot` in the Memory panel, switch to **Comparison**, and inspect **Retainers** for objects that keep growing. Common leak sources:

- Module-level `Map`, `Set`, or array caches without eviction or TTL.
- Event listeners added per request or per connection (`MaxListenersExceededWarning` is a hint; use `emitter.getEventListeners`/`listenerCount`).
- `setInterval` timers never cleared; `.unref()` if the timer should not keep the process alive.
- Closures capturing large request bodies, buffers, or responses in long-lived callbacks.
- Unbounded concurrency queues and promises that never settle.
- Native addons or `Buffer` slices retaining large backing `ArrayBuffer`s (copy with `Buffer.from(buf)` when keeping a small slice of a large buffer).
- Promise/async hooks and diagnostics channels storing history.

Generate a snapshot on demand without attaching a debugger:

```sh
node --heapsnapshot-signal=SIGUSR2 app.js     # then: kill -USR2 <PID>
node --heapsnapshot-near-heap-limit=1 app.js  # automatic snapshot near OOM
```

Or from code: `require('node:v8').writeHeapSnapshot('/tmp/app.heapsnapshot')`.

### CPU and event loop profiling

```sh
node --cpu-prof --cpu-prof-dir=./profiles app.js
node --heap-prof --heap-prof-dir=./profiles app.js
node --prof app.js && node --prof-process isolate-*.log > processed.txt
```

`--cpu-prof` writes a `.cpuprofile` file when the process exits; open it in Chrome DevTools → Performance → Load profile (or VS Code's profile viewer). Look for wide bars in sync functions (JSON parsing, crypto, regex, template rendering) and in `(garbage collector)`.

Measure event loop health from inside the app with `perf_hooks`:

```js
const { monitorEventLoopDelay, performance } = require('node:perf_hooks');
const h = monitorEventLoopDelay({ resolution: 20 });
h.enable();
setInterval(() => {
  console.log('loop p99 ms', (h.percentile(99) / 1e6).toFixed(1), 'elu', performance.eventLoopUtilization().utilization.toFixed(2));
  h.reset();
}, 10000).unref();
```

Sustained event loop utilization above ~0.8 or p99 delay in the hundreds of milliseconds means the loop is blocked. Frequent causes: `fs.*Sync`, `crypto.pbkdf2Sync`/`scryptSync`, `zlib` sync calls, huge `JSON.parse`/`JSON.stringify`, catastrophic regex backtracking, and CPU-heavy loops. `UV_THREADPOOL_SIZE` (default 4, set before the first async fs/crypto/zlib/DNS call) controls libuv worker threads for async fs/crypto/zlib/DNS; it does not help CPU-bound JS, which needs `worker_threads` or multiple processes (cluster, container replicas).

### Debugging with the inspector

```sh
node --inspect-brk=127.0.0.1:9229 app.js   # pause before the first line
node --inspect=127.0.0.1:9229 app.js       # attach without pausing
node inspect app.js                        # built-in CLI debugger (c, n, s, o, sb(), repl)
```

Healthy output includes `Debugger listening on ws://127.0.0.1:9229/<uuid>`; open `chrome://inspect` (or VS Code "Attach to Node Process") and select the target. On Linux/macOS, `kill -USR1 <PID>` starts the inspector on a running process unless it was started with `--disable-sigusr1`; under systemd or a supervisor, signals may be swallowed, so check the logs for the `Debugger listening` line. If port 9229 is busy, pass another port (`--inspect=127.0.0.1:9230`).

Useful runtime diagnostics:

```sh
node --enable-source-maps app.js      # map stack traces through source maps
NODE_DEBUG=module,http,net,tls,stream node app.js
node --trace-warnings --trace-uncaught app.js
node --report-on-fatalerror --report-dir=./reports app.js
node --unhandled-rejections=strict app.js   # default is throw; keep it strict in dev and CI
```

Async stack traces are on by default, so `await` chains appear in stack traces. For a crash with no JS stack (segfault, OOM), a diagnostic report contains environment, shared libraries, resource usage, stack, and JavaScript stack (`--report-on-fatalerror`, `--report-on-signal`, `--report-compact`, `--report-exclude-env`).

### Performance tuning

- **Startup**: Node 22+ can cache compiled code. Set `NODE_COMPILE_CACHE=/var/cache/node-app` (verified on Node 24: it creates a `<version>-<arch>-<hash>-<uid>` directory) or call `require('node:module').enableCompileCache()` at the top of the entry file. Use `node --run <script>` instead of `npm run` for CLI entry points, `node --watch` instead of nodemon, and `node --env-file=.env` instead of a dotenv dependency.
- **Runtime**: prefer async APIs and streams for large payloads, cap concurrency (`Promise.all` in batches or a pool), reuse HTTP connections with keep-alive agents, and avoid `--enable-source-maps` unless you need mapped stacks (it costs memory and startup time). Silence a specific known warning with `--disable-warning=DEP0040` or `--disable-warning=ExperimentalWarning` instead of `--no-warnings`, which hides everything.
- **Workers**: move CPU-bound work (image processing, encryption, parsing) to `worker_threads`, a child process, or a separate service; a single Node process uses one JS thread.

## Solutions

### Safe default

1. Reproduce under observation with evidence flags:

   ```sh
   node --heapsnapshot-near-heap-limit=1 --report-on-fatalerror --report-dir=./reports app.js
   ```

   Or, for a leak that does not crash, run a soak test in staging with the periodic `process.memoryUsage()` probe and take two snapshots at different times.

2. Read the evidence, then fix the root cause: bound or remove the cache, clear timers/listeners, copy retained buffers, break the closure, or move blocking work off the event loop. Keep one change per commit.

3. Give the process an explicit memory budget below the container limit, leaving room for RSS overhead, buffers, and native libraries (a common starting point is 60–75% of the container limit):

   ```sh
   node --max-old-space-size=1536 app.js        # MB; container limit 2 GB
   # Node 24+: size relative to available memory
   node --max-old-space-size-percentage=70 app.js
   ```

   Set the same value in `NODE_OPTIONS` for child processes and in the container spec, and raise the container limit only if the measured working set genuinely needs it.

4. Verify with the same load that triggered the failure, then keep `--report-on-fatalerror` enabled in production so the next crash leaves a report.

### Alternatives and trade-offs

- **Raise `--max-old-space-size` temporarily**: buys time for a slow leak to be fixed and is legitimate when the workload is genuinely large (big builds, in-memory indexes). Risk: higher RSS, longer GC pauses, and container OOM kills. Pair with a memory alert and a follow-up leak fix.
- **`--max-semi-space-size=64`** (MB): enlarges young-generation space, reducing scavenge frequency for allocation-heavy workloads at the cost of memory and slightly longer minor GCs. Measure before and after.
- **Worker threads vs cluster vs replicas**: `worker_threads` shares one process and is good for CPU-bound tasks with data transfer; `cluster` and container replicas scale HTTP servers across cores with separate heaps. Workers still share the same memory limit, so budget accordingly.
- **External profilers**: `clinic` (doctor/flame/heap), `0x`, and `perf`/`eBPF` give richer flame graphs and production sampling. They add install steps and, for `perf`, kernel permissions; start with `--cpu-prof` and DevTools before adding them. Similarly, `NODE_OPTIONS` applies to child processes and launchers but is inherited by unrelated tools; prefer explicit flags in the service unit.
- **`process.report.writeReport()` on a signal**: lets a running production process dump a report without a debugger. Requires a signal handler and disk space; restrict permissions on the report because it includes environment variables unless `--report-exclude-env` is set.

## Verify the fix

```sh
# no heap-limit or OOM events under the reproducing load
node --trace-gc app.js 2>&1 | rg "Mark-Compact" | tail -5
# memory stays flat across the soak test (run twice, 10+ minutes apart)
node -e "const m=process.memoryUsage(); console.log('rss MB', Math.round(m.rss/1048576))"
# profile confirms the hot path is gone
node --cpu-prof --cpu-prof-dir=./profiles app.js
```

Passing result: post-GC `heapUsed` and `rss` stay flat over the soak window, no `FATAL ERROR: Reached heap limit` or exit 137 appears in logs, event loop delay p99 stays low under load, and the CPU profile no longer shows the previously dominant function.

## Rollback and aftercare

- Remove experimental flags (`--heapsnapshot-near-heap-limit`, `--trace-gc`, `--cpu-prof`, `--inspect`) from production config once the investigation ends; each adds overhead or risk.
- Restore the previous `--max-old-space-size` and container limits if the change did not help, and delete large `.heapsnapshot` / `.cpuprofile` / report files from the working tree (keep them in a scratch directory outside the repo).
- Aftercare: add an RSS/heap alert, run a load test in CI or staging before releases, keep `--report-on-fatalerror` and structured memory logs in production, and document the container memory budget next to the start command.

## Common mistakes

- Raising `--max-old-space-size` to "fix" a leak; the leak grows until the container is OOM-killed with no V8 error.
- Setting `--max-old-space-size` above the container limit, so the kernel kills the process before V8 can GC or report.
- Taking one heap snapshot and guessing; you need a baseline and a comparison, ideally after forced GC.
- Leaving `--inspect` or `--inspect=0.0.0.0` enabled in production.
- Blaming V8 for "external" memory growth caused by buffers, sockets, or native addons; `--max-old-space-size` does not cap those.
- Using `--no-warnings` to hide one deprecation, losing all warning signal.
- Treating `--cpu-prof` on a different workload as evidence; profile the load that actually fails.
- Ignoring `MaxListenersExceededWarning`; it usually marks a real listener leak.

## Official documentation

- [Node.js: Command-line API](https://nodejs.org/api/cli.html) — `--inspect`, `--max-old-space-size`, `--heapsnapshot-near-heap-limit`, `--cpu-prof`, `--report-*`, `--enable-source-maps`, and other flags with defaults.
- [Node.js: Inspector](https://nodejs.org/api/inspector.html) — programmatic inspector sessions, `Session`, and heap snapshot APIs.
- [Node.js: Performance measurement APIs](https://nodejs.org/api/perf_hooks.html) — `performance.eventLoopUtilization()`, `monitorEventLoopDelay()`, histograms, and performance observers.

## Related pages

- [TypeScript, Vite, and webpack Build Errors](./typescript-vite-webpack-build-errors.md)
- [Runtime Errors: Ports, OpenSSL, TLS, and Network](./runtime-network-tls-and-openssl-errors.md)
- [ESM vs CommonJS, package.json exports, and Module Resolution Errors](./esm-cjs-and-package-exports.md)
- [Debuggers, Profilers, and IDE Diagnostics](../dev/debuggers-profilers-and-ide-diagnostics.md)
- [Processes, Signals, and Ports](../linux/processes-signals-ports.md)
