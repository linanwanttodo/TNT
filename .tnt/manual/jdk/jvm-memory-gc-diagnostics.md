---
title: JVM Memory, GC and Diagnostics
domain: jdk
tags: [jvm, memory, oom, outofmemoryerror, gc, g1, zgc, heap-dump, jfr, jstat, native-memory, container]
symptoms:
  - "java.lang.OutOfMemoryError: Java heap space"
  - "java.lang.OutOfMemoryError: Metaspace"
  - "java.lang.OutOfMemoryError: GC overhead limit exceeded"
  - "java.lang.OutOfMemoryError: Direct buffer memory"
  - "java.lang.OutOfMemoryError: unable to create native thread"
  - "java.lang.OutOfMemoryError: Compressed class space"
  - "Container OOMKilled / exit code 137"
  - "long GC pauses / high CPU from GC"
  - "内存溢出 / 堆内存不足 / GC 停顿 / 容器 OOM"
risk: high
---

# JVM Memory, GC and Diagnostics

## When to use

Use this page to size JVM memory in containers or on hosts, identify which `OutOfMemoryError` variant you hit, collect a heap dump or GC log safely, choose a garbage collector, and diagnose high GC CPU or long pauses with `jcmd`, `jstat`, JFR, and Native Memory Tracking. Defaults quoted here were verified on OpenJDK 21 on Linux x86_64; JDK 25 LTS keeps the same ergonomics.

## 30-second triage

1. Ask the running JVM what it has and how it is using it (`PID=12345` is an example; replace it with the Java process ID from `jps -lv`):

   ```sh
   PID=12345
   jcmd "$PID" GC.heap_info
   jcmd "$PID" VM.flags
   jstat -gcutil "$PID" 1000 5
   ```

   `GC.heap_info` prints heap used/max and Metaspace used. `VM.flags` prints the effective flags. `jstat` prints percentages for survivor (`S0`/`S1`), Eden (`E`), old gen (`O`), Metaspace (`M`), and compressed class space (`CCS`), plus young/full GC counts (`YGC`/`FGC`) and times (`YGCT`/`FGCT`). A stable service has old gen well below 100% and `FGC` not climbing during the sample.

2. Check the container or host limit, because `OutOfMemoryError` is not the only way Java dies:

   ```sh
   java -XshowSettings:system -version 2>&1 | head -12
   cat /sys/fs/cgroup/memory.max 2>/dev/null; cat /sys/fs/cgroup/memory.current 2>/dev/null
   cat /sys/fs/cgroup/memory.events 2>/dev/null | grep -E 'oom|max'
   dmesg -T 2>/dev/null | grep -iE 'killed process|out of memory' | tail -5
   ```

   Healthy: the JVM sees the expected container memory; `memory.current` stays below `memory.max`; `oom_kill 0`. Exit code 137 with `oom_kill` incrementing means the kernel or cgroup killed the process, not a Java heap error.

3. Decide the branch: heap dump/leak → OOM variants; long pauses → GC logging and collector choice; RSS much larger than heap → native memory and container sizing.

## Stop the bleeding

- Preserve evidence before restarting. If the JVM is still alive and you have disk space, capture a heap dump:

  ```sh
  PID=12345
  df -h /var/log/myapp
  jcmd "$PID" GC.heap_dump /var/log/myapp/heap-$(date +%Y%m%d-%H%M%S).hprof
  chmod 600 /var/log/myapp/heap-*.hprof
  ```

  **DANGER / side effects**: a heap dump pauses the JVM, writes roughly the live-heap size to disk, and contains user data, credentials, and tokens. Do it on a replica or off-peak when possible, never into a RAM-backed `/tmp` on a memory-tight host, and restrict file permissions.

- If the service is down or thrashing, restart it with `-XX:+HeapDumpOnOutOfMemoryError -XX:HeapDumpPath=/var/log/myapp/` and a slightly higher limit, but keep total process memory below the container limit. Blindly doubling `-Xmx` turns a Java OOM into a kernel OOM kill.
- Enable GC logging at startup; it is cheap and tells you what happened before the crash:

  ```sh
  -Xlog:gc*:file=/var/log/myapp/gc.log:time,uptime,level,tags:filecount=5,filesize=20m
  ```

- Do not run `jmap -histo:live` or `GC.heap_dump` in a loop on a critical JVM; each live histogram triggers a full GC.

## Root cause and investigation

**Memory layout.** Java process RSS is more than the heap: heap (`-Xms`/`-Xmx`), Metaspace for class metadata (unlimited by default, elastic since JDK 17), code cache (`-XX:ReservedCodeCacheSize`, about 240 MB ergonomic), direct buffers (`-XX:MaxDirectMemorySize`, defaults to max heap when unset), thread stacks (`-Xss`, default 1 MB on Linux x86_64), GC structures, JIT compiler memory, and native libraries. In a container, the JVM defaults to 25% of the limit for max heap (`MaxRAMPercentage=25`), 1.5625% initial (`InitialRAMPercentage`), and 50% minimum (`MinRAMPercentage`). Setting `-Xmx` explicitly overrides the percentage.

**OOM variants and what they mean.**

| Error | Usual cause | First check |
| --- | --- | --- |
| `Java heap space` | Live set too large, leak, or heap too small | Heap dump, `jstat` old gen near 100%, full GC not reclaiming |
| `GC overhead limit exceeded` | GC spends almost all CPU reclaiming very little heap | Same as heap; raise heap only after checking for a leak |
| `Metaspace` | Classloader leak or `-XX:MaxMetaspaceSize` too low | `jcmd "$PID" GC.class_histogram`, `jcmd "$PID" VM.classloader_stats` |
| `Compressed class space` | Classloader leak, or `-XX:CompressedClassSpaceSize` too small | Metaspace/classloader diagnostics; default reserved space is 1 GB |
| `Direct buffer memory` | NIO/Netty buffers exceed `-XX:MaxDirectMemorySize` or leak | Check `-XX:MaxDirectMemorySize`, library buffer metrics and leak detection |
| `unable to create new native thread` | Thread limit, stack size, or too many threads | `ps -o nlwp= -p "$PID"`, `ulimit -u`, cgroup `pids.max`, `-Xss` |
| `Requested array size exceeds VM limit` | Allocation larger than ~2^31-1 elements | Application bug; not fixed by more heap |
| `Map failed` / native OOM | Address space, `vm.max_map_count`, overcommit, `ulimit -v` | `sysctl vm.max_map_count`, `ulimit -a`, `free -m` |
| Exit 137 / `OOMKilled` | Cgroup or kernel killed the process | `memory.max`, `memory.events`, `dmesg`; account for off-heap memory |

**Thread exhaustion.** Check limits before blaming memory:

```sh
PID=12345
ps -o nlwp= -p "$PID"
cat /sys/fs/cgroup/pids.max /sys/fs/cgroup/pids.current 2>/dev/null
ulimit -u
jcmd "$PID" Thread.print | grep -c '^"'
```

If the count is huge, find the unbounded executor or thread-per-request pattern. Reducing `-Xss` (for example `-Xss512k`) lowers per-thread memory only if your call stacks fit; it does not raise the thread count limit.

**GC basics and collector choice.** G1 is the default on server-class JDKs and targets `-XX:MaxGCPauseMillis=200`. ParallelGC (`-XX:+UseParallelGC`) favors throughput for batch jobs. SerialGC (`-XX:+UseSerialGC`) is fine for tiny heaps and single-CPU tools. ZGC (`-XX:+UseZGC`) targets very low pauses on large heaps: on JDK 21–22 add `-XX:+ZGenerational`; on JDK 23+ generational mode is the default, and JDK 24 removed non-generational ZGC (JEP 490), so drop `-XX:+ZGenerational` there. Shenandoah (`-XX:+UseShenandoahGC`) exists only in builds that include it. Epsilon (`-XX:+UseEpsilonGC`) never collects and is for testing only. Removed flags such as `-XX:+UseConcMarkSweepGC` (removed in JDK 14) and `-XX:+UseCGroupMemoryLimitForHeap` fail startup with `Unrecognized VM option`.

**GC logs, JFR, and NMT.** GC log lines look like:

```text
[2027-01-02T10:00:00.123+0000][0.456s][info][gc] GC(0) Pause Young (Normal) (G1 Evacuation Pause) 24M->3M(256M) 2.345ms
```

Read the before/after heap (`24M->3M`), total heap (`256M`), and pause (`2.345ms`). Frequent long `Pause Full` lines with little memory reclaimed point to a live-set problem, not a collector-tuning problem. For CPU, allocation, and pause details, record JFR:

```sh
PID=12345
jcmd "$PID" JFR.start name=profile settings=profile duration=60s filename=/var/log/myapp/profile.jfr
jcmd "$PID" JFR.check
jfr summary /var/log/myapp/profile.jfr
jfr view gc-pauses /var/log/myapp/profile.jfr
jfr print --events jdk.ExecutionSample /var/log/myapp/profile.jfr | head -60
```

For native memory, the JVM must be started with `-XX:NativeMemoryTracking=summary` (or `detail`, which has higher overhead). Then:

```sh
PID=12345
jcmd "$PID" VM.native_memory summary
jcmd "$PID" VM.native_memory baseline
# later, compare against the baseline
jcmd "$PID" VM.native_memory summary.diff
```

Without the startup flag, `VM.native_memory` reports that tracking is not enabled; you cannot turn it on at runtime.

## Solutions

### Safe default

Start services with a container-aware memory plan and evidence collection built in. Ensure `/var/log/myapp` exists and is writable by the app user first:

```sh
java -XX:MaxRAMPercentage=75.0 \
     -XX:+HeapDumpOnOutOfMemoryError \
     -XX:HeapDumpPath=/var/log/myapp/ \
     -XX:+ExitOnOutOfMemoryError \
     -Xlog:gc*:file=/var/log/myapp/gc.log:time,uptime,level,tags:filecount=5,filesize=20m \
     -jar /opt/myapp/app.jar
```

- If you set `-Xmx` explicitly, it wins over `MaxRAMPercentage`. A 4 GiB container with `-Xmx3g` leaves roughly 1 GiB for Metaspace, code cache, threads, direct buffers, and OS page cache; with hundreds of threads or heavy NIO, leave more.
- `MaxRAMPercentage` is a percentage of the memory limit the JVM detects: the container limit inside cgroups, or total host RAM on bare metal. Do not reuse `75.0` on a large shared host without an explicit `-Xmx`; 75% of a 64 GiB host is not a safe default heap.
- `-XX:HeapDumpPath` may be a directory (file named `java_pid<pid>.hprof`) or a file path. Check free space; the dump is about the live heap size.
- `-XX:+ExitOnOutOfMemoryError` exits after an OOM so your supervisor can restart the process. Do not pair it with `-XX:+CrashOnOutOfMemoryError` unless you specifically want a crash log/core dump; crash dumps in Kubernetes can fill node disks and cause crash loops.
- `-XX:OnOutOfMemoryError="<cmd>"` runs a shell command with `%p` replaced by the PID; avoid it in production unless the command is simple, absolute, and safe.

For a leak, capture a dump on OOM (or with `jcmd GC.heap_dump`), open it in Eclipse MAT or VisualVM, and read the leak suspects and dominator tree. Compare two dumps taken 10–30 minutes apart to see which classes keep growing. For long pauses, inspect `gc.log` first; if pauses are still unacceptable and the heap is large, evaluate ZGC in staging with realistic CPU and memory headroom.

### Alternatives and trade-offs

- **Percentage sizing (`-XX:MaxRAMPercentage=75.0`)** adapts to container limits and avoids stale `-Xmx` values. Risk: the percentage applies to the container limit, so leave room for off-heap memory and sidecars.
- **Explicit `-Xmx` / `-Xms` equal** gives predictable heap and avoids resizing, at the cost of hard-coding the value per environment and potentially overallocating when the container shrinks.
- **`-XX:MaxMetaspaceSize`** caps class metadata and makes leaks fail fast instead of consuming the container; set it only after observing normal Metaspace usage, because too low causes `Metaspace` OOM.
- **`-XX:MaxDirectMemorySize`** caps NIO direct buffers; needed for Netty-style services where off-heap usage is large. Too low causes `Direct buffer memory`; too high risks OOMKilled.
- **ParallelGC** for batch/throughput workloads; **SerialGC** for small single-purpose services; **ZGC** for latency-sensitive large heaps (JDK 21–22: `-XX:+UseZGC -XX:+ZGenerational`; JDK 23+: `-XX:+UseZGC`; JDK 24+: no `ZGenerational`). ZGC typically needs more CPU and memory headroom than G1.
- **`-XX:+HeapDumpOnOutOfMemoryError` only** (without exit) lets you inspect the JVM if it survives; **`+ExitOnOutOfMemoryError`** favors fast restart; **`+CrashOnOutOfMemoryError`** produces a fatal error log and core dump but is harsh in orchestrators.
- **NMT `summary` vs `detail`**: summary is lighter and enough for category-level leaks; detail gives call sites with more overhead, so enable in staging or short-lived investigations.
- **JFR `settings=profile` vs `default`**: profile collects more events (useful for CPU/allocation/latency) with modest overhead; default is lighter for continuous production recording.

## Verify the fix

```sh
PID=12345
jcmd "$PID" VM.flags | tr ' ' '\n' | grep -E 'MaxHeapSize|MaxRAMPercentage|HeapDump|ExitOnOutOfMemoryError|UseG1GC|UseZGC'
jcmd "$PID" GC.heap_info
jstat -gcutil "$PID" 1000 5
tail -5 /var/log/myapp/gc.log
ls -lh /var/log/myapp/*.hprof 2>/dev/null
jcmd "$PID" VM.native_memory summary 2>/dev/null | head -25
jfr summary /var/log/myapp/profile.jfr
```

Passing result: effective flags match your intended configuration; old gen stays bounded and `FGC` does not climb during the sample; GC log shows short pauses with memory reclaimed; after a staging OOM test, the `.hprof` file exists and is readable by MAT/VisualVM; NMT categories (Java Heap, Class, Thread, Code, GC) add up plausibly against RSS; JFR summary shows the expected events.

## Rollback and aftercare

- Revert JVM flags in the systemd unit, container manifest, or startup script, then restart the service; verify with `jcmd "$PID" VM.flags`.
- Heap dumps and JFR recordings contain secrets and personal data: keep them `chmod 600`, store them only as long as needed, and delete after analysis according to your data policy.
- If `ExitOnOutOfMemoryError` causes restart loops, fix the memory sizing first or remove the flag temporarily to capture a dump; do not leave a crash-looping service in production.
- Removing GC logging requires a restart; `jcmd "$PID" GC.rotate_log` rotates it on demand if file rotation is configured.
- Aftercare: set alerts on container memory usage, GC pause time, old-gen occupancy, and restart/OOM counts; review heap and Metaspace trends after each release.

## Common mistakes

- Setting `-Xmx` equal to the container limit, so off-heap memory triggers OOMKilled (exit 137).
- Setting `-Xmx` and expecting `-XX:MaxRAMPercentage` to still apply; explicit `-Xmx` wins.
- Using removed flags from old tuning guides: `-XX:+UseConcMarkSweepGC`, `-XX:+UseCGroupMemoryLimitForHeap`, `-XX:+AggressiveOpts`.
- Raising `-Xmx` without checking whether the live set actually grew, or whether the heap dump shows a leak.
- Assuming every `OutOfMemoryError` is heap; check Metaspace, direct buffers, threads, and container kills.
- Running `jmap -histo:live` or heap dumps repeatedly on a busy production JVM.
- Writing heap dumps to `/tmp` on a host where `/tmp` is tmpfs (the dump consumes RAM and can cause the kill you are investigating).
- Enabling NMT `detail` in production without checking overhead, or expecting `VM.native_memory` to work without the startup flag.
- `-XX:MaxMetaspaceSize` set too low, causing avoidable `Metaspace` OOMs; or leaving it unlimited in a container with a classloader leak.

## Official documentation

- [Oracle JDK documentation](https://docs.oracle.com/en/java/javase/) — official JDK tool guides and release notes.
- [OpenJDK](https://openjdk.org/) — OpenJDK projects, JEPs and release information.
- [Maven guides](https://maven.apache.org/guides/) — official Maven dependency, plugin and build guides.
- [Gradle user guide](https://docs.gradle.org/current/userguide/userguide.html) — official Gradle build, dependency and toolchain reference.

## Related pages

- [Stack Traces, Thread Dumps, jstack, jmap and jcmd](./stack-traces-thread-dumps.md)
- [Gradle Dependency Conflicts, Cache and Wrapper](./gradle-dependency-conflicts-cache-wrapper.md)
- [Maven Dependency Conflicts, Cache and Wrapper](./maven-dependency-conflicts-cache-wrapper.md)
- [Encoding, Locale and Common Runtime Errors](./encoding-locale-runtime-errors.md)
