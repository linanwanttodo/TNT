---
title: Memory, CPU, Load Average, Swap, and OOM Kills
domain: linux
tags: [memory, oom, swap, load-average, cpu, vmstat, free, killed, systemd-oomd, pressure, cgroup]
symptoms:
  - "Killed"
  - "Out of memory: Killed process"
  - "Memory cgroup out of memory"
  - "systemd-oomd killed ... due to memory pressure"
  - "exit code 137"
  - "high load average but CPU is mostly idle"
  - "system is slow and swapping"
  - "Cannot allocate memory"
  - "fork: Cannot allocate memory"
risk: medium
---

# Memory, CPU, Load Average, Swap, and OOM Kills

## When to use

Use this page when processes disappear with "Killed" or exit code 137, the host is slow, load average is high while CPU looks idle, swap is full, containers report `OOMKilled`, or applications fail with "Cannot allocate memory". It covers memory accounting, the kernel OOM killer, `systemd-oomd`, pressure stall information (PSI), load average versus CPU and I/O wait, swap configuration, and CPU/IO prioritization.

## 30-second triage

1. Read memory and pressure, not just `free`: `free -h`, `cat /proc/pressure/memory`, and `vmstat 1 5`. `available` is the number that matters; `buff/cache` is mostly reclaimable. In `vmstat`, `r` is runnable, `b` blocked, `si`/`so` swap pages per second, `wa` I/O wait percent. Sustained `si`/`so` with low `available` means memory pressure; high `b`/`wa` with low `us`/`sy` means I/O wait.

2. Compare load with CPU count and find top consumers:
   ```sh
   cat /proc/loadavg; nproc
   ps -eo pid,user,stat,pcpu,pmem,rss,cmd --sort=-%mem | head -12
   ps -eo pid,user,stat,pcpu,pmem,cmd --sort=-%cpu | head -12
   ```
   Expected: load near or below `nproc` on a CPU-bound host; `ps` shows the largest RSS (KB) and CPU hogs. Load far above `nproc` with idle CPU means many tasks are in `D` state (I/O) or a container/VM is throttled.

3. Look for OOM evidence from both the kernel and `systemd-oomd`:
   ```sh
   sudo journalctl -k -b --no-pager | grep -iE 'out of memory|killed process|oom-kill|memory cgroup out of memory' | tail -20
   journalctl -u systemd-oomd -b --no-pager | grep -iE 'killed|pressure' | tail -10
   systemctl is-active systemd-oomd; oomctl 2>/dev/null | head -20
   ```
   Expected: `Out of memory: Killed process 12345 (java) ...`, `Memory cgroup out of memory: Killed process ...`, or oomd lines like `Killed /user.slice/... due to memory pressure for ... being 52.3% > 50.0% for 20s`. No output means no kernel/oomd kill this boot; check app-level OOM instead.

4. Decision: kernel/cgroup OOM -> memory sections; oomd kill -> pressure and `ManagedOOMMemoryPressure`; high load with low CPU -> D-state/I/O section; swapping -> swap section; app exception -> app heap/limit section.

## Stop the bleeding

- Save evidence before killing anything:
  ```sh
  { free -h; cat /proc/pressure/memory; ps -eo pid,ppid,user,stat,rss,pmem,cmd --sort=-rss | head -20; } > /tmp/mem-snapshot.txt
  sudo journalctl -k -b > /tmp/kernel-$(date +%s).log
  ```
- Stop the largest offending consumer gracefully: `sudo systemctl stop <unit>` or `kill -TERM <pid>`. **DANGER** `kill -9` on a database or writer can corrupt data; give SIGTERM time first. If the process is in `D` state, SIGKILL will not take effect until the I/O completes.
- Do not run `echo 3 > /proc/sys/vm/drop_caches` to "free memory". It only discards useful page cache, makes the system slower, and does not stop an OOM killer.
- Do not run `swapoff -a` on a host that is already swapping; without enough free RAM this triggers an immediate OOM storm. **DANGER**
- Adding a temporary swapfile can relieve pressure if disk space exists: check `df -h /` first, then follow the swapfile steps under Solutions. On a nearly full disk this makes things worse.
- If a container is OOM-killed in a loop, stop it (`docker stop <name>` or scale down) before raising its memory limit, so the host stays responsive.

## Root cause and investigation

### Reading memory numbers correctly

`free -h` columns: `total`, `used`, `free`, `shared` (tmpfs), `buff/cache` (page cache and buffers), `available` (kernel estimate of memory available to new workloads without swapping). A host with `free` near zero and large `buff/cache` is normal; a host with low `available` and growing swap use is under pressure.

Key fields in `/proc/meminfo`: `MemAvailable`, `SwapTotal`/`SwapFree`, `Dirty`/`Writeback` (pending disk writes), `Slab`/`SReclaimable`/`SUnreclaim` (kernel caches), `Committed_AS`/`CommitLimit` (overcommit accounting). `/proc/vmstat` counters `pswpin`, `pswpout`, `pgscan`, `pgsteal` show swap and reclaim activity; `oom_kill` counts kernel OOM kills.

### Per-process and cgroup accounting

- RSS is resident memory; VSZ is virtual address space and is usually not a problem by itself. `ps -eo pid,user,rss,vsz,pmem,cmd --sort=-rss | head -15` ranks by RSS.
- cgroup v2 is the default on modern systemd hosts (`stat -fc %T /sys/fs/cgroup` -> `cgroup2fs`). Services and user sessions live in cgroups with their own limits:
  ```sh
  systemd-cgtop --order=memory | head -15
  systemctl show -p MemoryCurrent,MemoryPeak,MemoryMax user-1000.slice
  cat /sys/fs/cgroup/user.slice/user-1000.slice/memory.events   # oom_kill counter
  ```
  `systemctl show` prints bytes for `MemoryCurrent`/`MemoryPeak` and `infinity` when unlimited. `memory.events` lines `oom 0`, `oom_kill 0` increment when a cgroup hits its `memory.max` and the kernel kills a task inside it.
- A service with a cgroup limit logs `Memory cgroup out of memory: Killed process ...` even when the host has free memory; check `MemoryMax` on the unit (`systemctl show -p MemoryMax,MemoryHigh <unit>`).

### The kernel OOM killer

When the system or a cgroup cannot reclaim enough memory, the kernel OOM killer selects a victim by `oom_score` (based mainly on RSS, plus adjustments) and sends SIGKILL. Typical log sequence:

```text
kernel: java invoked oom-killer: gfp_mask=0x140cca(GFP_HIGHUSER_MOVABLE|__GFP_COMP), order=0, oom_score_adj=0
kernel: oom-kill:constraint=CONSTRAINT_NONE,...,task_memcg=/user.slice/...,task=java,pid=12345,uid=1000
kernel: Out of memory: Killed process 12345 (java) total-vm:8388608kB, anon-rss:6291456kB, file-rss:0kB, shmem-rss:0kB, oom_score_adj:0
```

The process exits with signal 9; a shell prints `Killed` and `$?` is `137`. Inspect a candidate's score with `cat /proc/<pid>/oom_score` and `cat /proc/<pid>/oom_score_adj` (range -1000 to 1000; more positive = more likely to be killed). Services can set `OOMScoreAdjust=` in `[Service]`; protecting a critical service with `-1000` makes the kernel prefer other victims, but it does not override a cgroup `MemoryMax` limit.

### systemd-oomd (PSI-based kills)

`systemd-oomd` is a userspace OOM killer that acts before the kernel, based on memory pressure (PSI) and swap usage in cgroups. It is enabled by default on Ubuntu desktop editions and shipped in Ubuntu/Fedora. `oomctl` prints the active settings (`Swap Used Limit: 90.00%`, `Default Memory Pressure Duration: 20s` on Ubuntu 26.04; the 20s duration comes from `/usr/lib/systemd/oomd.conf.d/10-oomd-defaults.conf`).

- `user@.service` sets `ManagedOOMMemoryPressure=kill` with `ManagedOOMMemoryPressureLimit=50%` (`/usr/lib/systemd/system/user@.service.d/10-oomd-user-service-defaults.conf`), so an application group exceeding 50% pressure for 20 seconds can be killed as a whole.

`journalctl -u systemd-oomd -b` shows lines like `Killed /user.slice/.../app.scope due to memory pressure for /user.slice/.../user@1000.service being 52.3% > 50.0% for > 20s with reclaim activity 12.3` (swap-based kills say `due to memory used (...) and swap used (...) being more than ...`). `oomctl` lists monitored cgroups and limits. Values vary; the unit name and percentage tell you which cgroup was killed.

### Pressure stall information (PSI)

```sh
cat /proc/pressure/cpu /proc/pressure/memory /proc/pressure/io
# some avg10=0.09 avg60=0.04 avg300=0.11 total=383050802
# full avg10=0.00 avg60=0.00 avg300=0.00 total=0
```

`some` is the percentage of time at least one task was stalled on that resource; `full` is the percentage of time all tasks were stalled (memory and io only). `avg10` sustained above roughly 10-20 for memory or io means real contention; `full` above zero for memory means the system is thrashing. PSI is what `systemd-oomd` monitors.

### Load average, CPU, and I/O wait

Linux load average (`uptime`, `/proc/loadavg`) counts tasks in `R` (runnable) **and** `D` (uninterruptible sleep) states. It is not a CPU percentage:

- Load near `nproc` with high `us`/`sy` in `top`/`vmstat` = CPU saturation. Find hogs with `top -o %CPU`, `ps -eo pid,user,pcpu,comm --sort=-pcpu | head`, or `pidstat -u 1`.
- Load high, CPU mostly idle, `vmstat` `b` high or `wa` > 10 = I/O wait or stuck I/O. Find `D` tasks:
  ```sh
  ps -eo state,pid,user,wchan:32,cmd | awk '$1 ~ /^D/'
  iostat -x 1 3        # sysstat; watch %util and await per device
  cat /proc/pressure/io
  ```
  Common causes: failing disk (`dmesg | grep -iE 'i/o error|nvme|ata'`), a hung NFS mount (processes stuck in `D` on `nfs_*`), a runaway backup or database checkpoint. See [disk-space-inodes-mounts.md](./disk-space-inodes-mounts.md).
- Inside a VM, check `%st` (steal) in `top` or `st` in `vmstat`: time the hypervisor gave to other guests; no amount of tuning inside the guest fixes CPU steal.
- Container CPU throttling: `cat /sys/fs/cgroup/<path>/cpu.stat` (`nr_throttled`, `throttled_usec`) or `systemctl show -p CPUQuotaPerSecUSec <unit>`; a container at its CPU quota shows high latency with idle host CPUs.

### Swap and overcommit

```sh
swapon --show
sysctl vm.swappiness vm.overcommit_memory
cat /proc/vmstat | grep -E 'pswpin|pswpout'
```

`swapon --show` lists devices/files with type, size, used, and priority (Ubuntu desktop editions may include a zram swap device; check `zramctl`). `vm.swappiness` (default 60) controls how eagerly the kernel reclaims anonymous pages versus page cache; lower values (for example 10) keep more in RAM and swap less on servers with enough memory, but do not prevent OOM when memory truly runs out. `si`/`so` in `vmstat` show active swapping.

`vm.overcommit_memory`: `0` (default) uses a heuristic, `1` always allows overcommit (applications like Redis recommend it; the OOM killer decides later), `2` refuses allocations beyond `CommitLimit` (strict; can cause allocation failures even with free swap). Understand the trade-off before changing it.

### Application-level OOM vs. kernel OOM

- Java `java.lang.OutOfMemoryError: Java heap space` or `Metaspace` is the JVM refusing to allocate inside its heap (`-Xmx`, `-XX:MaxMetaspaceSize`); the process usually exits 1, not 137. Fix heap sizing or leaks; the kernel OOM killer is not involved unless the container limit is below the JVM's total footprint.
- Node.js `JavaScript heap out of memory` (raise `--max-old-space-size`), Python `MemoryError`, and Go `fatal error: runtime: out of memory` are runtime-level failures; check cgroup limits and runtime settings.
- Containers: `docker inspect --format '{{.State.OOMKilled}}' <container>` prints `true` when the container hit its memory limit; Kubernetes pods show `Last State: Terminated`, `Reason: OOMKilled`, `Exit Code: 137`. Size the limit above the app's real peak (JVM heap + metaspace + off-heap + page cache).

### Other "Cannot allocate memory" errors

| Symptom | Check | Fix |
| --- | --- | --- |
| `fork: Cannot allocate memory` / `Resource temporarily unavailable` | `ulimit -u`, `systemctl show -p TasksMax <unit>`, `cat /sys/fs/cgroup/.../pids.max` | Raise `TasksMax=`/`pids.max` or fix process leak |
| Elasticsearch/Java `max virtual memory areas vm.max_map_count [65530] is too low` | `sysctl vm.max_map_count` | `vm.max_map_count=262144` in `/etc/sysctl.d/` then `sudo sysctl --system` |
| `Cannot allocate memory` with plenty of RAM | `dmesg` for cgroup OOM, `ulimit -v`/`ulimit -m`, `overcommit_memory=2` | Fix limits or overcommit policy |
| `No space left on device` from `/dev/shm` or `/tmp` | `df -h /dev/shm /tmp` | tmpfs is RAM-backed; clean files or move `TMPDIR` |

## Solutions

### Safe default

1. **Relieve memory pressure** by stopping the largest verified consumer (`ps -eo pid,user,rss,pmem,cmd --sort=-rss | head -10`; `sudo systemctl stop <unit>` or `kill -TERM <pid>`), then fix the application (heap size, worker count, cache limits, connection leaks) so it fits the budget.

2. **Put a memory budget on the service** so it cannot take down the host: `sudo systemctl edit myapp.service` and add:
   ```ini
   [Service]
   MemoryHigh=1500M
   MemoryMax=2G
   OOMScoreAdjust=500
   ```
   `MemoryHigh` throttles and reclaims; `MemoryMax` is a hard cgroup limit that triggers a cgroup OOM kill inside the unit. Restart the service and verify with `systemctl show -p MemoryHigh,MemoryMax,MemoryCurrent myapp.service`. For a one-off command: `systemd-run --user --scope -p MemoryMax=2G ./heavy-job.sh`.

3. **Add a swapfile** when the host needs breathing room (requires free disk space; check `df -h /` first):
   ```sh
   sudo fallocate -l 4G /swapfile && sudo chmod 600 /swapfile
   sudo mkswap /swapfile && sudo swapon /swapfile
   echo '/swapfile none swap sw 0 0' | sudo tee -a /etc/fstab
   swapon --show; free -h
   ```
   Expected: `swapon --show` lists `/swapfile` at 4G; `free -h` shows increased Swap total. If `fallocate` fails, use `sudo dd if=/dev/zero of=/swapfile bs=1M count=4096 status=progress` (on btrfs prefer `sudo btrfs filesystem mkswapfile --size 4G /swapfile`). Swapfiles on NFS or FAT are unsupported; permissions must be `600` or `swapon` refuses with "insecure permissions".

4. **Tune swap persistently**: `echo 'vm.swappiness=10' | sudo tee /etc/sysctl.d/99-swap.conf && sudo sysctl --system`. Lower swappiness reduces swap use; keep the default 60 on desktops with zram or if unsure.

5. **Reduce systemd-oomd aggressiveness for user sessions** if it kills legitimate builds before real kernel pressure: `sudo systemctl edit user@.service` and add `[Service]` with `ManagedOOMMemoryPressure=auto`. `auto` stops oomd from actively monitoring that cgroup (it can still be killed if an ancestor is `kill`). Prefer limiting the offending app with its own `MemoryMax` over disabling protection globally.

6. **Handle load and I/O contention**: stop or reschedule the heavy job, lower priority (`nice -n 10 <cmd>`, `renice -n 10 -p <pid>`, `ionice -c 3 -p <pid>` for idle I/O), or limit a service with `CPUQuota=50%` / `IOWeight=` in a systemd drop-in. For a hung NFS mount, fix or unmount the server path; `D`-state processes will not die until it recovers.

### Alternatives and trade-offs

- **zram swap.** Compressed RAM swap (Ubuntu desktop editions often configure it; check `swapon --show` and `zramctl`) is fast and avoids disk I/O, but consumes CPU and cannot exceed the RAM it compresses. Good for desktops and small VMs, not a substitute for real RAM on memory-heavy servers.
- **Swap partition vs. swapfile vs. zram.** Partitions avoid filesystem interactions and are slightly faster; swapfiles are flexible and resizable; zram is fastest but RAM-backed. Multiple swap devices are allowed with priorities (`swapon --priority`).
- **`vm.drop_caches`.** Only useful for benchmark reproducibility. It is not a fix and temporarily hurts performance.
- **`vm.overcommit_memory=1`.** Helps workloads that reserve large virtual memory (Redis `fork`, JVMs) but lets allocations succeed until the OOM killer acts. Strict mode `2` prevents overcommit but can break applications at startup.
- **OOMScoreAdjust=-1000.** Protects a critical daemon from the kernel OOM killer; if memory is truly exhausted, another process (possibly your shell or SSH daemon) gets killed instead. Use with cgroup limits rather than alone.
- **Userspace OOM helpers.** `systemd-oomd` (PSI-based, default on many desktops) or `earlyoom` kill early to keep the session responsive. They are heuristics; tune limits for your workload or disable for servers where the kernel policy is preferred.
- **Container limits.** Docker `--memory`/`mem_limit`, Compose `deploy.resources.limits.memory`, Kubernetes `resources.limits.memory`, and systemd `MemoryMax=` all create cgroup limits. Set the app's heap below the limit (for example JVM `-Xmx` ~70-75% of the container limit) to avoid `OOMKilled`.
- **macOS/Windows differences.** macOS Activity Monitor "Memory Pressure" and `vm_stat`/`sysctl vm.swapusage` replace PSI; Windows Task Manager "Commit size" and `Get-Counter` replace `free`/`vmstat`.

## Verify the fix

```sh
free -h; vmstat 1 5; cat /proc/pressure/memory
systemctl show -p MemoryHigh,MemoryMax,MemoryCurrent,MemoryPeak myapp.service
cat /sys/fs/cgroup/user.slice/user-1000.slice/memory.events
sudo journalctl -k -b --no-pager | grep -iE 'killed process|out of memory' | tail -5
journalctl -u systemd-oomd -b --no-pager | grep -i killed | tail -5
uptime
```

Passing means `available` stays comfortably above zero, `vmstat` shows `si`/`so` near 0 and `b` low, PSI memory `avg10` stays low, the unit's `MemoryCurrent` stays below `MemoryMax`, no new OOM/oomd kill lines appear, and load average trends down toward `nproc`. For a new swapfile, `swapon --show` lists it and `free -h` reflects it; for a cgroup limit, run the workload through its peak and confirm `memory.events` `oom_kill` stays 0.

## Rollback and aftercare

- Remove a memory-limit drop-in: delete the override file or run `sudo systemctl revert myapp.service`, then `sudo systemctl daemon-reload && sudo systemctl restart myapp.service`.
- Remove a swapfile you added: `sudo swapoff /swapfile` (**DANGER** requires enough free RAM; on a heavily used swapfile it can trigger OOM), delete the exact `/swapfile` line from `/etc/fstab`, then `sudo rm /swapfile`. Confirm path and fstab line first.
- Remove `/etc/sysctl.d/99-swap.conf` (or the edited value) and run `sudo sysctl --system` to restore defaults.
- Re-enable `systemd-oomd` if you disabled it: `sudo systemctl enable --now systemd-oomd`; remove the `user@.service` drop-in with `sudo systemctl revert user@.service` and `sudo systemctl daemon-reload`.
- Aftercare: right-size app heaps and container limits; set alerts on `MemAvailable`, PSI memory `avg10`, swap usage, and cgroup `oom_kill`; review `journalctl -k -g 'Killed process'` after incidents; keep a small emergency swap/zram reserve on desktops.

## Common mistakes

- Reading `free` instead of `available` and panicking about page cache.
- Running `echo 3 > /proc/sys/vm/drop_caches` as a fix for memory pressure.
- Running `swapoff -a` on a swapping host and triggering an OOM storm.
- Assuming load average is CPU-only; high load with idle CPU usually means `D`-state I/O or a hung mount.
- Blaming the kernel OOM killer when `systemd-oomd`, the JVM heap, or a container limit did the killing.
- Expecting `kill -9` to remove a `D`-state process instantly.
- Adding a large swapfile on a nearly full disk, or with permissions other than `600`.
- Setting a container/JVM memory limit below the app's real footprint and getting `OOMKilled`.
- Ignoring `%st` CPU steal in virtual machines.
- Forgetting that `/tmp` and `/dev/shm` tmpfs files consume RAM and swap.

## Official documentation

- [Linux man-pages](https://www.kernel.org/doc/man-pages/) — official manual pages for system calls, files and tools.
- [Linux kernel documentation](https://docs.kernel.org/) — kernel, cgroup, memory and filesystem reference.
- [systemd documentation](https://systemd.io/) — official systemd units, journal and service documentation.

## Related pages

- [Processes, Signals, Jobs, and Open Ports](./processes-signals-ports.md)
- [Disk Space, Inodes, Mounts, and fstab](./disk-space-inodes-mounts.md)
- [systemd Services, journald, and Log Locations](./systemd-services-journal.md)
