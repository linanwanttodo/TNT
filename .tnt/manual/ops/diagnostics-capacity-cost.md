---
title: "Resource Diagnostics, Capacity Planning, and Cost Optimization"
domain: ops
tags: [cpu, memory, oom, load, iostat, network, ss, pressure, psi, sysstat, capacity, cost, rightsizing, finops]
symptoms:
  - "server is slow / high load average"
  - "CPU at 100% or iowait high"
  - "Out of memory / OOM killer killed a process"
  - "memory usage keeps growing (possible leak)"
  - "network slow, packet loss, connection timeouts, conntrack table full"
  - "how do I plan capacity and headroom"
  - "cloud bill too high / reduce AWS, GCP, or Azure cost"
  - "服务器卡顿 / 内存不足 / CPU 飙高 / 负载高 / 网络慢 / 容量规划 / 成本优化"
risk: medium
---

# Resource Diagnostics, Capacity Planning, and Cost Optimization

## When to use

Use this page when a host is slow or unresponsive, when OOM kills or latency spikes appear, when network throughput or connection limits look wrong, and when planning capacity or cutting cloud spend. It focuses on CPU, memory, I/O, network, and capacity/cost; disk space and inode exhaustion have a dedicated page at [Disk Space, Inodes, Mounts, and fstab](../linux/disk-space-inodes-mounts.md). Measure before changing anything, and change one variable at a time.

## 30-second triage

1. Get the one-screen health snapshot:
   ```sh
   uptime; nproc; free -h; df -h /; df -i /
   ps -eo pid,ppid,user,%cpu,%mem,rss,etime,cmd --sort=-%cpu | head -12
   cat /proc/pressure/cpu /proc/pressure/memory /proc/pressure/io 2>/dev/null
   ```
   Expected: load average below `nproc` (sustained), `available` memory comfortably above 10% of total, disk under 85%, and PSI `avg10` values near zero. Load far above core count, `available` near zero, or PSI `avg60`/`avg300` above ~5-10% means real saturation.
2. Check memory kills and I/O stalls in the kernel log:
   ```sh
   journalctl -k --since "24 hours ago" --no-pager | grep -iE 'oom|killed process|out of memory|I/O error' | tail -20
   vmstat 1 5
   ```
   Expected: no OOM lines; `wa` (iowait) low, `si`/`so` (swap in/out) zero on a healthy host.
3. Check network health and connection state:
   ```sh
   ss -s
   ip -s link | grep -E 'RX|TX|errors|dropped'
   ss -tan | awk 'NR>1{print $1}' | sort | uniq -c | sort -rn | head
   ```
   Expected: no growing `errors`/`dropped` counters, connection counts stable, no runaway `TIME-WAIT` or `CLOSE-WAIT` growth. For external slowness run `mtr -rwzbc 20 <host>` from the client side.
4. Decision: CPU saturated → CPU section; memory pressure/OOM → memory section; high iowait → I/O section; network drops/latency → network section; sustained >70% utilization or cost review → capacity/cost sections.

## Stop the bleeding

- **OOM / memory exhaustion:** identify the victim (`journalctl -k | grep -i 'killed process'`), restart the affected service, and stop the leak or runaway process. As a temporary buffer, add a small swap file on a non-critical host (containers and databases may perform poorly on swap; treat it as emergency headroom, not a fix):
  ```sh
  sudo fallocate -l 2G /swapfile && sudo chmod 600 /swapfile
  sudo mkswap /swapfile && sudo swapon /swapfile
  echo '/swapfile none swap sw 0 0' | sudo tee -a /etc/fstab
  ```
  Protect the host from one service with a cgroup limit: `sudo systemctl set-property myapp.service MemoryMax=512M` (persists as a drop-in), then restart the service.
- **Runaway CPU process:** confirm what it is before killing (`ps -fp <pid>`, `top -H -p <pid>`); lower priority with `renice 10 -p <pid>` or stop the service cleanly (`sudo systemctl stop myapp`). Do not kill a database backend mid-transaction; cancel the query or stop the app.
- **I/O saturation:** stop or pause batch jobs (`ionice -c 3`, `nice -n 19`), throttle backups, and check for a failing disk (`dmesg` I/O errors). Never run benchmarks or `dd` tests on a production host.
- **Connection exhaustion:** raise limits only after finding the cause (`ulimit -n`, `fs.file-max`, `net.core.somaxconn`, `net.netfilter.nf_conntrack_max`, application pool size). A leak that opens connections until the limit is hit will hit the next limit too.
- **DANGER:** do not `echo 3 > /proc/sys/vm/drop_caches` in production and expect better performance — it evicts useful cache and slows everything down; it is a diagnostic measurement only. Do not `kill -9` a database, do not disable the OOM killer (`vm.oom-kill=0`), and do not reboot before capturing `dmesg`, logs, and metrics. Do not run `stress`/load generators against production.

## Root cause and investigation

### CPU

- **Load average vs cores:** Linux load counts runnable tasks plus uninterruptible I/O waiters. `load 8` on 4 cores is queued work; high load with low CPU usage usually means I/O wait or D-state processes (`ps -eo stat,pid,cmd | awk '$1 ~ /D/'`).
- **Breakdown:** `top` shows `us` (user), `sy` (system), `wa` (iowait), `si` (softirq), `st` (steal). High `st` means the hypervisor is overcommitted or noisy neighbors — move the VM or resize. High `sy`/`si` suggests syscall/network overhead or a bug; high `wa` means storage.
- **Per-process and per-core:** `pidstat -u 1 5`, `mpstat -P ALL 1 5` (install `sysstat`), `top -H -p <pid>` for threads. Containers: check cgroup throttling (`cat /sys/fs/cgroup/cpu.stat` inside the container, `nr_throttled`/`throttled_usec`).
- **Hotspots:** `perf top` or `perf record -g -p <pid> -- sleep 10` if `perf` is installed; `strace -c -p <pid>` briefly (high overhead, avoid on latency-critical processes).

### Memory

- **`free` vs `available`:** `free` counts reclaimable page cache; judge health by `available`. A Linux server using most RAM for cache is normal and good.
- **Pressure:** `vmstat 1` shows `si`/`so` (swap-in/out); any sustained swap activity on a server is a problem. `/proc/pressure/memory` `some avg60` above 10% means tasks are stalling on memory reclaim.
- **Per-process:** `ps -eo pid,rss,vsz,comm --sort=-rss | head`, `smem -tk` or `ps_mem` for PSS (shared pages counted once). Compare RSS over hours/days to detect a leak; a leak is steady growth without plateau, not a one-time allocation.
- **Kernel and slab:** `/proc/meminfo` (`Slab`, `SReclaimable`, `Dirty`, `Committed_AS`), `slabtop -s c | head` for kernel memory hogs. Check `df -h /dev/shm /tmp` for tmpfs filling RAM.
- **cgroups/systemd:** `systemctl show myapp -p MemoryCurrent -p MemoryMax -p MemoryHigh`, or `cat /sys/fs/cgroup/system.slice/myapp.service/memory.current`. Container limits below app heap size cause OOM kills inside the container even when the host has free memory.
- **OOM victim selection:** the kernel picks the highest `oom_score` (often the largest RSS); inspect `journalctl -k | grep -iE 'oom-kill|killed process'` for the process, its RSS, and the cgroup. Tune `OOMScoreAdjust=` for critical services and set `MemoryMax=` on risky ones.

### Disk I/O

- `iostat -xz 1 5` (sysstat): `%util` near 100%, high `await` (ms per request), `aqu-sz` queue depth, `r/s`/`w/s`. `await` much higher than normal for the device points to saturation or a failing disk.
- `iotop -o` or `pidstat -d 1` shows which process is reading/writing. `dmesg -T | grep -iE 'I/O error|ata.*failed|nvme.*error'` indicates hardware trouble.
- Filesystem full or read-only → use the disk page.

### Network

- **Local sockets:** `ss -s`, `ss -tlnp` (listeners), `ss -tanp state established` (who is connected), `ss -tan state time-wait | wc -l`. A growing `CLOSE-WAIT` count usually means the application is not closing sockets.
- **Interface counters:** `ip -s link`, `ethtool -S eth0 | grep -iE 'drop|err|miss|over'` (ring-buffer drops), `nstat -az | grep -iE 'drop|overflow|retrans|timeout'`.
- **Conntrack:** `sysctl net.netfilter.nf_conntrack_count net.netfilter.nf_conntrack_max` and `dmesg | grep -i conntrack`; `nf_conntrack: table full, dropping packet` causes intermittent connection failures under load. Raise `nf_conntrack_max` modestly and check for connection leaks or a port scan.
- **Path:** `mtr -rwzbc 20 <host>` from client and server shows where loss/latency starts (first hop = local network, later = ISP/peer). `ping -M do -s 1472 <host>` tests 1500-byte MTU (fragmentation issues cause "hangs after TLS handshake").
- **DNS:** slow or failing resolution looks like network slowness; see [DNS Resolution and Caching](../network/dns-resolution-and-caching.md). Check `dig` timing and `/etc/resolv.conf`.
- **Bandwidth:** `iperf3 -s` / `iperf3 -c` between two controlled hosts measures throughput; check cloud instance network baseline (small instances have low or burst-limited bandwidth) and egress throttling.

### Capacity planning

- Track **peak** and p95/p99 over 2-4 weeks, not averages. A host running at 40% average can be at 95% every day at 10:00.
- Keep **headroom** of 30-50% on CPU/RAM and 20-30% free disk so a single node failure or traffic spike does not cascade. For N+1 redundancy, size so the remaining nodes can carry the load after one failure.
- Calculate **time to exhaustion** for disk growth (`predict_linear(node_filesystem_avail_bytes[6h], 86400*30)` in Prometheus, or compare weekly `df` deltas). Order capacity before the projected date, accounting for procurement/approval lead time.
- Load test new services before launch (k6, wrk, hey) against a staging environment sized like production; measure where latency knees, then set scaling triggers and alerts.

### Cost optimization

- **See the bill by service, tag, and account:** cloud cost explorers (AWS Cost Explorer, GCP Billing reports, Azure Cost Analysis) plus tags for owner/environment/project. Untagged spend cannot be attributed or challenged.
- **Find waste first:** unattached disks, old snapshots/images, idle load balancers, unused public IPs, stopped instances still paying for disks, oversized instances, over-replicated storage, dev/staging running 24/7, forgotten log buckets and NAT gateway traffic.
- **Rightsize from data:** compare 14-30 day p95 CPU/memory with instance size; target peak 50-70% utilization for steady workloads, then move down one size and watch for a week. Use provider recommendations (AWS Compute Optimizer, GCP Recommender, Azure Advisor) as hints, not commands.
- **Storage and logs:** object-storage lifecycle rules (hot → infrequent → archive → delete), delete old snapshots beyond retention, cap log retention, compress and deduplicate backups.
- **Traffic costs:** egress between regions/zones, NAT Gateway processing, cross-AZ traffic, CDN for static assets, keep chatty services in the same zone where HA allows.
- **Commitments and spot:** reserved instances/savings plans/committed use discounts only for a stable baseline you have measured for weeks; spot/preemptible for stateless batch and CI with checkpointing, never for single-instance stateful databases.
- **Scheduling:** auto-stop dev/test environments outside working hours (saves 60-70% on those instances); auto-scaling on real demand signals (queue depth, concurrency) rather than CPU alone.
- **Guardrails:** budgets with alerts at 50/80/100% of expected monthly spend, anomaly detection, and a monthly review. Do not cut backups, monitoring, redundancy, or security tooling to hit a number — the next outage costs more.

## Solutions

### Safe default

**1. Install history tools once, then diagnose with data:**
```sh
sudo apt install -y sysstat iotop linux-tools-common 2>/dev/null || sudo dnf install -y sysstat iotop
sudo systemctl enable --now sysstat        # sar keeps daily performance history
sar -u -r -d -n DEV 2>/dev/null | tail -40  # yesterday's CPU/memory/disk/network
```
Use `pidstat`, `iostat -xz 1`, `mpstat -P ALL 1`, `sar -n DEV 1` while the problem is happening; rely on `sar` and Prometheus history (see [Monitoring and Alerting](./monitoring-alerting.md)) when it has passed. Keep a 30-day window for rightsizing and capacity reviews.

**2. Apply targeted fixes based on the bottleneck:**
- **Memory leak / unbounded service:** cap it with `MemoryMax=` (and `MemoryHigh=` for soft throttling) in a systemd drop-in, fix the leak, set container/JVM/Node heap limits below the container limit, and restart on a schedule only as a stopgap with a ticket.
- **Batch load starving the app:** `Nice=19`/`CPUSchedulingPolicy=idle` and `IOSchedulingClass=idle` in the batch unit, or move batch jobs to off-peak hours.
- **CPU saturation on a single host:** profile first; then scale vertically (more cores) for single-threaded/stateful workloads or horizontally behind a load balancer for stateless services.
- **Network connection issues:** fix the leak or pool size in the app; raise `LimitNOFILE=` for the service; set sensible `net.core.somaxconn` and conntrack limits only after checking memory impact.
- **Capacity:** write a short capacity table per service (current peak, headroom, growth/month, exhaustion date, scale action). Review quarterly and before launches/marketing events.

**3. Run a monthly cost review** with a simple loop: export spend by service/tag → list top 5 cost drivers and their trend → find idle/orphaned resources → pick 1-3 rightsizing or lifecycle changes → apply with a rollback plan and watch SLOs for a week. Typical quick wins: delete unattached volumes/snapshots after verifying ownership and backups, set object-storage lifecycle rules, stop non-prod resources off-hours, downsize over-provisioned instances, move static traffic to CDN.

### Alternatives and trade-offs

- **Vertical vs horizontal scaling:** vertical is simpler (no app changes, no LB) but capped by instance size, single point of failure, and expensive at the top end; horizontal needs stateless design or shared state and a load balancer. Use vertical for databases/single-node tools, horizontal for stateless services.
- **Swap vs more RAM:** swap prevents instant OOM crashes on small VMs but destroys latency for databases and JVM heaps; use a small swap file as a safety net or zram, not as capacity.
- **cgroup limits vs overcommit:** limits protect the host from one noisy service but can cause container OOMs if set below the app's real peak; measure p99 RSS and add 20-30%.
- **Autoscaling vs pre-provisioned headroom:** autoscaling saves money on variable load but reacts slower than a spike and needs warm-up/health checks; keep a baseline and scale on queue/concurrency metrics.
- **Reserved/committed vs on-demand vs spot:** commitments save 30-60% on steady baseline but lock you in; spot is cheap for interruptible batch but can vanish with two minutes notice; keep stateful workloads on on-demand/reserved.
- **Self-hosted vs managed services:** managed databases/queues cost more on paper but remove patching, backups, and on-call load; compare total cost including engineering time. Conversely, self-hosting a small service on a shared VM can be far cheaper than a managed equivalent.

## Verify the fix

```sh
uptime; free -h; vmstat 1 5
cat /proc/pressure/cpu /proc/pressure/memory /proc/pressure/io
iostat -xz 1 5
ip -s link | grep -E 'RX|TX|errors|dropped'
ss -s
systemctl --failed --no-pager
journalctl -k --since "1 hour ago" | grep -iE 'oom|killed process' || echo "no OOM"
```
Passing state: load below core count at peak, PSI stalls under ~5%, `available` memory healthy, `%util` and `await` normal, no new interface errors/drops, no OOM events, and the service's own latency/error metrics back to baseline. For cost changes, confirm the next bill or cost-explorer projection reflects the saving and that performance SLOs and backups/monitoring are still intact.

## Rollback and aftercare

- Undo temporary changes: `sudo swapoff /swapfile` and remove the fstab line; `sudo systemctl revert myapp.service` or delete the `MemoryMax` drop-in and `daemon-reload`; revert sysctl files in `/etc/sysctl.d/` with `sudo sysctl --system`.
- If a resize/downgrade hurt performance, resize back up (keep the old snapshot/AMI until a week of stable metrics); if a cost change removed needed capacity, restore the previous instance type or autoscaling minimum first, then investigate.
- Aftercare: record the baseline and the bottleneck in the runbook; add a dashboard/alert for the resource that caused the incident; re-run capacity projection after traffic changes; keep cost review notes (what was changed, savings, owner) so future reviews do not re-litigate; never delete the last backup/snapshot as a "cost saving" without an approved alternative.

## Common mistakes

- Judging memory by `free` instead of `available`, then "fixing" a healthy page cache.
- Dropping caches in production, or setting `vm.swappiness=0` on a small-RAM host and hitting the OOM killer instead.
- Sizing capacity from averages or a single day of metrics instead of peak/p95 over weeks.
- Killing a random large process on high load instead of identifying the bottleneck; `kill -9` on databases.
- Ignoring steal time on a VM and trying to optimize the application.
- Raising `ulimit`/conntrack/somaxconn repeatedly without finding the leak.
- Rightsizing by CPU only on memory-bound services (or vice versa), causing OOMs or throttling.
- Deleting "idle" volumes, snapshots, or old log buckets without checking ownership and backups.
- Buying large reserved/committed capacity before usage is stable, or running stateful workloads on spot.
- Cutting backups, monitoring, redundancy, or security to lower the bill.
- Forgetting egress, NAT gateway, cross-AZ traffic, and storage request costs while optimizing compute.

## Official documentation

- [Linux Pressure Stall Information (PSI)](https://docs.kernel.org/accounting/psi.html) — meaning of `/proc/pressure/{cpu,memory,io}` fields and thresholds for stall detection.
- [The USE Method](https://www.brendangregg.com/USEmethod/use-linux.html) — checklist for utilization, saturation, and errors across CPU, memory, disk, and network.
- [systemd.resource-control](https://www.freedesktop.org/software/systemd/man/latest/systemd.resource-control.html) — `MemoryMax=`, `MemoryHigh=`, `CPUQuota=`, and related cgroup limits for services.

## Related pages

- [Monitoring and Alerting](./monitoring-alerting.md)
- [Logs: journald, rsyslog, and logrotate](./logs-journald-logrotate.md)
- [Incident Runbooks, Common Outage Patterns, and Postmortems](./incident-runbooks-postmortems.md)
- [Disk Space, Inodes, Mounts, and fstab](../linux/disk-space-inodes-mounts.md)
- [Processes, Signals, and Ports](../linux/processes-signals-ports.md)
- [Containers: Logs, Exec, Stats, and Exit Codes](../docker/containers-logs-exec-stats-exits.md)
- [DNS Resolution and Caching](../network/dns-resolution-and-caching.md)
