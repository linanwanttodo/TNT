---
title: Stack Traces, Thread Dumps, jstack, jmap and jcmd
domain: jdk
tags: [stack-trace, thread-dump, jstack, jmap, jcmd, jps, deadlock, heap-dump, hs-err, crash, high-cpu]
symptoms:
  - "Exception in thread \"main\" ..."
  - "Caused by: ..."
  - "application hangs or requests time out"
  - "high CPU in a Java process"
  - "deadlock / BLOCKED threads"
  - "hs_err_pid log / JVM crash"
  - "OutOfMemoryError needs a heap dump"
  - "线程卡死 / 死锁 / 线程堆栈 / 进程假死 / 高 CPU"
risk: medium
---

# Stack Traces, Thread Dumps, jstack, jmap and jcmd

## When to use

Use this page to read Java exceptions correctly, capture and interpret thread dumps for hangs, deadlocks, and high CPU, collect heap histograms or heap dumps with `jmap`/`jcmd`, and inspect JVM crash logs (`hs_err_pid*.log`). It assumes a HotSpot/OpenJDK JDK 17+; virtual-thread notes apply to JDK 21+.

## 30-second triage

1. Find the JVM and confirm you can attach to it:

   ```sh
   jps -lv
   jcmd -l
   ps -ef | grep '[j]ava'
   ```

   Healthy: the target PID is listed with its main class or JAR and JVM arguments. In a container, run the same commands inside the container namespace (`docker exec <container> jcmd -l`, or `kubectl exec <pod> -- jcmd -l`). If `jps`/`jcmd` list nothing but `ps` shows Java, you are probably a different user, in a different PID namespace, or the JVM has `-XX:+DisableAttachMechanism`.

2. Capture a thread dump twice, 5–10 seconds apart:

   ```sh
   PID=12345   # replace with the Java process ID from jps -lv
   jcmd "$PID" Thread.print -l > /tmp/td1.txt
   sleep 10
   jcmd "$PID" Thread.print -l > /tmp/td2.txt
   wc -l /tmp/td1.txt /tmp/td2.txt
   ```

   Two dumps distinguish a transient slow call from a stuck thread: a thread at the same frame in both dumps is stuck or waiting; threads moving through different frames are just busy.

3. Check CPU and deadlocks, then branch:

   ```sh
   top -H -p "$PID" | head -15
   grep -n -A 25 'Found one Java-level deadlock' /tmp/td1.txt || true
   ```

   High CPU with a hot thread → map the OS thread ID to the dump. `BLOCKED` threads on one lock → contention or deadlock. All pool threads in `WAITING` → downstream or pool exhaustion.

## Stop the bleeding

- Thread dumps via `jcmd`/`jstack` are low-impact and safe on a running JVM; take them before restarting so evidence is not lost.
- Do not `kill -9` the process before capturing a dump and, for crashes, the `hs_err` log and core file.
- Heap dumps and `jmap -histo:live` pause the JVM and may trigger a full GC. On a critical instance, capture from a replica or during a maintenance window, and check disk space first (`df -h /var/log/myapp`).
- Heap dumps, `VM.system_properties`, and `hs_err` logs can contain credentials, tokens, and environment variables. Restrict permissions (`chmod 600`), avoid pasting them into tickets or chat, and sanitize before sharing.
- Prefer `jcmd "$PID" Thread.print -l` over `kill -3 "$PID"` when you can attach; `kill -3` writes the dump to the process's stdout, which may be lost if logs are rotated or closed.

## Root cause and investigation

**Reading a stack trace.** Start at the exception line, find the first frame in your application code (skip `java.base/...` and framework internals), then follow the `Caused by:` chain to the deepest cause. `... N more` means N frames are identical to the enclosing trace; `Suppressed:` comes from try-with-resources or explicit `addSuppressed`. On JDK 15+ the JVM prints helpful `NullPointerException` messages such as `Cannot invoke "String.length()" because "name" is null` (JEP 358; on JDK 14 enable `-XX:+ShowCodeDetailsInExceptionMessages`). In thread pools, the top frames are often `ThreadPoolExecutor`/`FutureTask`; keep reading until you reach the task code.

**Thread dump anatomy.** Each thread block starts with a header such as:

```text
"http-nio-8080-exec-3" #42 prio=5 os_prio=0 cpu=1830.12ms elapsed=912.34s tid=0x00007f8c1c1a2000 nid=0x3a4b waiting on condition  [0x00007f8c0d7f6000]
   java.lang.Thread.State: WAITING (parking)
        at jdk.internal.misc.Unsafe.park(java.base@21.0.13/Native Method)
        - parking to wait for  <0x0000000701a2b3c0> (a java.util.concurrent.locks.AbstractQueuedSynchronizer$ConditionObject)
        at java.util.concurrent.locks.LockSupport.park(java.base@21.0.13/LockSupport.java:371)
        ...
```

Key fields: `nid` is the OS thread ID in hex (take the decimal TID from `top -H` and run `printf '0x%x\n' 1234`, replacing `1234` with that TID); `java.lang.Thread.State` shows `RUNNABLE`, `BLOCKED`, `WAITING`, or `TIMED_WAITING`; `- locked <0x...>` means holding a monitor, `- waiting to lock <0x...>` means blocked on a monitor, `- waiting on <0x...>` is `Object.wait`, and `- parking to wait for <0x...>` is a `LockSupport`/AQS wait. With `-l`, each thread also lists `Locked ownable synchronizers` (for example `ReentrantLock` instances).

Common patterns:

- **Hang**: all request threads sit at the same read/await frame across both dumps; look for the shared dependency (database pool, HTTP client, lock).
- **Pool exhaustion**: every worker is `WAITING` on a queue or connection pool while callers wait; find what holds the scarce resource.
- **High CPU**: a `RUNNABLE` thread whose `nid` matches the top CPU thread; sample stacks with JFR if the hot path moves between frames. `RUNNABLE` can also be a blocking socket read, so do not assume CPU from state alone.
- **Deadlock**: `Found one Java-level deadlock:` names the threads and monitor addresses. This JVM detection covers monitor (`synchronized`) deadlocks; `ReentrantLock`/AQS deadlocks usually must be inferred from `parking to wait for` chains or found with JFR and analysis tools.
- **Virtual threads (JDK 21+)**: `jstack` and `Thread.print` show carrier threads, not individual virtual threads. Use `jcmd "$PID" Thread.dump_to_file -format=json /tmp/threads.json` (JDK 19+); lock and monitor details are included in `Thread.dump_to_file` starting with JDK 25.

**Heap histogram and heap dump.** Find what is consuming the heap:

```sh
PID=12345   # replace with the Java process ID
jcmd "$PID" GC.class_histogram > /tmp/histo.txt
head -30 /tmp/histo.txt
```

The first columns are instance count and bytes; the last column is the class name. `GC.class_histogram` counts live objects after a full GC by default; `jmap -histo:live "$PID"` does the same. Add `-all` to include unreachable objects when you need the raw heap picture. For deeper analysis, dump the heap:

```sh
jcmd "$PID" GC.heap_dump /tmp/heap.hprof
# or force a full GC and dump live objects only:
jmap -dump:live,format=b,file=/tmp/heap.hprof "$PID"
```

`GC.heap_dump` writes live objects by default (append `-all` for unreachable ones); `jmap -dump:live` forces a full GC first. Both pause the JVM and contain sensitive data; check disk space, restrict permissions, and prefer a replica or off-peak window (see **Stop the bleeding**). Open the `.hprof` in Eclipse MAT (leak suspects, dominator tree) or VisualVM. For recurring OOMs, start the JVM with `-XX:+HeapDumpOnOutOfMemoryError -XX:HeapDumpPath=/var/log/myapp/` instead of dumping manually.

**Crash logs.** When the JVM dies from a native fault, it writes `hs_err_pid<PID>.log` in the working directory (or `-XX:ErrorFile=/var/log/myapp/hs_err_pid%p.log`). Read the top sections first: the signal (`SIGSEGV`, `SIGBUS`, `SIGFPE`), `Problematic frame` (which native library or JIT-compiled method), then `Java frames`, `VM Arguments`, and `Dynamic libraries`. `Out of Memory` / `Native memory allocation` lines point to native memory, not the Java heap. Core dumps require `ulimit -c unlimited` and a writable `kernel.core_pattern`; `-XX:+CreateCoredumpOnCrash` is on by default on Linux. For non-crashing high CPU, JFR (`jcmd "$PID" JFR.start name=profile settings=profile duration=60s filename=/tmp/profile.jfr`) gives sampled stacks; inspect with `jfr print --events jdk.ExecutionSample /tmp/profile.jfr`.

## Solutions

### Safe default

1. Capture a consistent evidence bundle for hangs or high CPU:

   ```sh
   PID=12345   # replace with the Java process ID
   jcmd "$PID" VM.command_line > /tmp/jvm-info.txt
   jcmd "$PID" VM.flags >> /tmp/jvm-info.txt
   jcmd "$PID" Thread.print -l > /tmp/td1.txt
   sleep 10
   jcmd "$PID" Thread.print -l > /tmp/td2.txt
   top -H -b -n 1 -p "$PID" | head -20 > /tmp/top-threads.txt
   ```

   Review `/tmp/td1.txt` and `/tmp/td2.txt` together. For high CPU, convert the hottest TID from `top -H` to hex (`TID=1234; printf '0x%x\n' "$TID"`, replacing `1234` with that TID) and search `/tmp/td1.txt` for `nid=0x...`; read its frames and locks.

2. For virtual threads, structured JSON, or lock-heavy systems on JDK 25+:

   ```sh
   jcmd "$PID" Thread.dump_to_file -format=json /tmp/threads.json
   # plain text variant:
   jcmd "$PID" Thread.dump_to_file -format=plain /tmp/threads.txt
   ```

   The JSON includes virtual threads and is easier for tooling to compare across dumps. On JDK 21–24, lock information is limited compared with `Thread.print -l`; capture both when diagnosing lock issues.

3. When `jcmd` cannot attach, use `jstack` or `kill -3`:

   ```sh
   jstack -l "$PID" > /tmp/td-jstack.txt
   kill -3 "$PID"    # dump goes to the JVM's stdout (journalctl, container logs, catalina.out)
   ```

   Check why attach failed: run as the same user as the JVM (`sudo -u appuser jcmd ...`), run inside the same container/PID namespace, and verify `-XX:+DisableAttachMechanism` is not set.

4. Capture a heap dump with preconditions checked:

   ```sh
   df -h /var/log/myapp
   jcmd "$PID" GC.heap_dump /var/log/myapp/heap.hprof
   chmod 600 /var/log/myapp/heap.hprof
   ls -lh /var/log/myapp/heap.hprof
   ```

   **DANGER / side effects**: stops the JVM while writing, needs free disk roughly equal to the live heap, and contains sensitive data. Do not dump to a RAM-backed filesystem on a memory-tight host.

5. For crashes, collect the right files before restarting: the `hs_err_pid*.log`, any `replay_pid*.log` (compiler replay data), and the core file if enabled. Check `dmesg -T | tail -50` for kernel OOM kills or segmentation faults, and confirm the JVM architecture matches the native library (`uname -m`, `file libfoo.so`).

### Alternatives and trade-offs

- **`jcmd Thread.print -l` vs `jstack -l`**: equivalent dumps; `jcmd` also exposes many other diagnostic commands and is the better default. `jstack` is familiar and works on older JDKs.
- **`kill -3`**: works when attach fails and needs no tools inside the container, but output goes to process stdout and may be hard to find or already rotated.
- **`Thread.dump_to_file -format=json`**: essential for virtual threads and diffing; on JDK 21–24 it lacks some lock detail, so pair it with `Thread.print -l`.
- **JFR vs repeated thread dumps**: JFR samples CPU, allocation, lock, and I/O events over time with low overhead and finds hot methods that move between frames; thread dumps are instant snapshots and better for deadlocks and stuck requests.
- **`jcmd GC.heap_dump` vs `jmap -dump:live`**: both pause the JVM; `jmap -live` forces a full GC first, while `jcmd` dumps live objects by default and supports `-all`. Use `-XX:+HeapDumpOnOutOfMemoryError` for OOMs so you do not have to catch the process alive.
- **`jmap -histo:live` vs `GC.class_histogram`**: both give class-level counts; the histogram is a quick first look and is no substitute for a heap dump when you need reference chains.
- **Native stack tools** (for example `perf`, `sample` on macOS, async-profiler): needed when CPU is spent in JNI/native code or you need off-CPU flame graphs; they complement JFR rather than replace it.

## Verify the fix

```sh
jcmd "$PID" Thread.print -l | grep -c 'Found one Java-level deadlock' || true
jcmd "$PID" Thread.print -l > /tmp/td-after.txt
diff <(grep '^"' /tmp/td1.txt) <(grep '^"' /tmp/td-after.txt) || true
top -H -p "$PID" | head -12
curl -fsS http://127.0.0.1:8080/health
```

Passing result: no deadlock section; the previously stuck frames no longer appear in two dumps taken 10 seconds apart; the hot OS thread is gone or back to idle; health checks and the failing request succeed. For a crash, the app stays up under load and no new `hs_err_pid*.log` appears. For a memory issue, the heap histogram top classes match expectations and old-gen usage stays bounded.

## Rollback and aftercare

- Diagnostic commands themselves do not change configuration; remove temporary JFR recordings, heap dumps, and `hs_err` logs after analysis (or retain per your incident policy, with restricted permissions).
- If you changed JVM flags while debugging (`-Xss`, `-XX:ErrorFile`, `-XX:+HeapDumpOnOutOfMemoryError`), keep the ones you want permanently in the service unit and revert the rest; restart and verify with `jcmd "$PID" VM.flags`.
- If a heap dump caused a timeout or pause, note it in the incident timeline and schedule future dumps on a replica.
- Aftercare: add alerting for thread pool saturation, deadlocks, high CPU, and repeated restarts; ship JFR or thread-dump collection steps in the runbook so evidence is captured before a restart.

## Common mistakes

- Taking only one thread dump; transient slow calls look identical to hangs in a single snapshot.
- Looking only at `"main"` and ignoring pool threads where the real work waits.
- Mapping `tid` (Java thread ID) instead of `nid` (OS thread ID in hex) to `top -H`.
- Running `jcmd` as a different user or outside the container namespace, then concluding the JVM is broken.
- Running `jmap -histo:live` or heap dumps repeatedly on a busy production JVM.
- Dumping a heap into `/tmp` on a tmpfs host, or when disk is nearly full.
- Sharing heap dumps, `hs_err` logs, or `VM.system_properties` output without removing secrets.
- Treating `RUNNABLE` as proof of CPU-bound work; socket reads and native calls can appear `RUNNABLE`.
- Expecting `jstack` to list virtual threads on JDK 21+.
- "Fixing" `StackOverflowError` by only increasing `-Xss` instead of finding the recursion or cycle.
- Calling `kill -9` first and losing the thread dump, heap state, and crash evidence.

## Official documentation

- [Oracle JDK documentation](https://docs.oracle.com/en/java/javase/) — official JDK tool guides and release notes.
- [OpenJDK](https://openjdk.org/) — OpenJDK projects, JEPs and release information.
- [Maven guides](https://maven.apache.org/guides/) — official Maven dependency, plugin and build guides.
- [Gradle user guide](https://docs.gradle.org/current/userguide/userguide.html) — official Gradle build, dependency and toolchain reference.

## Related pages

- [JVM Memory, GC and Diagnostics](./jvm-memory-gc-diagnostics.md)
- [javac, java, jar, Classpath and Module Path](./javac-java-jar-classpath.md)
- [Encoding, Locale and Common Runtime Errors](./encoding-locale-runtime-errors.md)
- [Install and Switch JDKs](./jdk-install-and-switch.md)
