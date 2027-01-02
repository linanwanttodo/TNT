---
title: "Nothing Works: Universal Triage and Cross-Domain Error Finder"
domain: playbooks
tags: [triage, nothing-works, error-messages, finder, dns, disk-full, permissions, environment, clock]
symptoms:
  - "nothing works / everything suddenly fails"
  - "it worked yesterday and now every command errors"
  - "exact error message but I do not know which tool or domain owns it"
  - "No space left on device / Permission denied / Connection refused"
  - "Temporary failure in name resolution / command not found / bad interpreter"
  - "machine is slow or services fail after reboot"
  - "什么都跑不了 / 突然全部报错 / 报错大全 / 查错"
risk: low
---

# Nothing Works: Universal Triage and Cross-Domain Error Finder

## When to use

Use this page when several unrelated things fail at once, when a machine or app "suddenly broke", or when you have an exact error string and need the right domain page fast. Work bottom-up: hardware, disk, time, network, permissions, shell, config, then the application. If damage is actively spreading (disk filling, data being deleted, bad deploy rolling out), go to [Emergency Stop-Loss Checklist](./emergency-stop-loss.md) first. The error finder near the end routes exact messages to the [git](../git/INDEX.md), [docker](../docker/INDEX.md), [ssh](../ssh/INDEX.md), [jdk](../jdk/INDEX.md), [linux](../linux/INDEX.md), [dev](../dev/INDEX.md), [network](../network/INDEX.md), [data](../data/INDEX.md), and [engineering](../engineering/INDEX.md) manuals.

## 30-second triage

1. **Write down the exact error**, the command that produced it, the exit code (`echo $?`), the UTC time it started, and what changed since it last worked. Do not paraphrase the error.
2. **Run the big-five check** (read-only, safe on a sick host):

```sh
date -u; uptime; df -hT; df -i; free -h; systemctl --failed --no-pager
ip -br addr; ip route | head -3; getent hosts example.com
```

Healthy: clock within seconds, load below `nproc`, every filesystem under 90% blocks and inodes, available memory not near zero, no failed units, an IP and default route, and `getent hosts` resolving.

3. **Separate local from remote** with short timeouts so nothing hangs:

```sh
timeout 3 ping -c 1 1.1.1.1
getent hosts example.com
timeout 5 curl -fsSI https://example.com
```

4. **Pick a branch:** one command or repo fails → use the error finder below; one shell/user fails, others work → environment, PATH, shell rc, or permissions; everything fails → continue bottom-up; started right after a change → see "Broke right after X"; hanging command → re-run with `timeout 10 ...` and inspect with `strace -f -tt -o /tmp/trace.log <cmd>`.
5. **macOS / Windows equivalents:** use `ifconfig` or `ipconfig` instead of `ip -br addr`, `scutil --dns` or `Resolve-DnsName` instead of `resolvectl`, `log show --last 10m` or `Get-WinEvent` instead of `journalctl`, `launchctl list` or `Get-Service` instead of `systemctl`, and `lsof -iTCP -sTCP:LISTEN -nP` or `netstat -ano` instead of `ss`; Git Bash/WSL gives you the Linux commands on Windows.

## Stop the bleeding

- **Do not reboot, reinstall, or `rm -rf` caches** before capturing the failing state. Rebooting clears the evidence that explains the failure.
- **Capture a snapshot** (it includes environment variables, so treat it as sensitive):

```sh
mkdir -p /tmp/triage-$(date -u +%Y%m%dT%H%M%SZ) && T=$(ls -d /tmp/triage-* | tail -1)
{ date -u; uname -a; uptime; df -hT; df -i; free -h; systemctl --failed --no-pager; ip -br addr; ip route; } > "$T/system.txt" 2>&1
journalctl -b -p err --no-pager | tail -60 > "$T/journal-err.txt" 2>&1
```

- **Get a clean shell** if your shell itself is broken: `bash --noprofile --norc -i` or `zsh -f`. If a script aborts immediately, run `bash -x ./script.sh` (it may print secrets; use only on trusted scripts).
- **Never** `chmod -R 777`, disable SELinux/AppArmor, or delete lock files as a first move.
- **DANGER:** do not reboot a host showing disk I/O errors or a 100% full root filesystem until you have copied logs off it; it may not come back up.

## Root cause and investigation

### Layer 1: hardware, kernel, power

```sh
uptime; dmesg -T | tail -50
journalctl -k | grep -iE 'oom|killed process|i/o error|thermal|segfault|watchdog' | tail -20
```

`Out of memory: Killed process`, `I/O error`, `Read-only file system`, thermal throttling, or failing SMART (`sudo smartctl -H /dev/sda`) are hardware/kernel problems; no application fix will hold.

### Layer 2: disk and filesystem

```sh
df -hT; df -i; findmnt -o TARGET,SOURCE,FSTYPE,OPTIONS /
touch /tmp/write-test && rm /tmp/write-test && echo "filesystem writable"
du -xhd1 /var /home /tmp 2>/dev/null | sort -h | tail -15
lsof +L1 2>/dev/null | head -10
```

- `No space left on device` with free blocks → inodes are full (`df -i`).
- Writable test fails with `Read-only file system` → filesystem remounted read-only after an error, or disk is failing; check `dmesg -T | tail`.
- `du` small but `df` full → deleted file still open (`lsof +L1`).
- `Input/output error` → failing disk or cable; stop writing and copy data off.

### Layer 3: time, DNS, network, proxy, TLS

```sh
timedatectl; chronyc tracking 2>/dev/null || true
cat /etc/resolv.conf; resolvectl status 2>/dev/null | head -20
getent hosts example.com; ip route; env | grep -iE 'proxy|no_proxy'
curl -vI --max-time 10 https://example.com
openssl s_client -connect example.com:443 -servername example.com </dev/null 2>/dev/null | openssl x509 -noout -dates -subject
mtr -rwbc 10 1.1.1.1
```

A clock minutes or years off breaks TLS, OAuth, cookies, and logs (`timedatectl` should say synchronized). DNS is failing when `getent hosts` fails while `ping 1.1.1.1` works. `curl` failing while `ping` works often means proxy, firewall, or TLS. An expired `notAfter` explains sudden failures across every HTTPS client.

### Layer 4: permissions, credentials, identity

```sh
id; umask; ls -ld . "$HOME"; sudo -l
stat -c '%A %U:%G %n' /path/to/file; getfacl /path/to/file 2>/dev/null
ssh-add -l 2>&1; ls -ld ~/.ssh && ls -l ~/.ssh
```

"Permission denied" is not always file mode: check parent directory execute bits, `noexec` mounts, ACLs, SELinux/AppArmor (`ausearch -m avc -ts recent`), expired credentials, or a token lacking scope. `~/.ssh` must be `700` and private keys `600`, or SSH refuses them.

### Layer 5: shell, PATH, toolchain, locale

```sh
type -a python3; which -a node; echo "$PATH" | tr ':' '\n'
env | sort; ulimit -a; locale; hash -r
```

If a version manager (`mise`, `nvm`, `pyenv`, `asdf`) or a broken rc line is the cause, `bash --noprofile --norc -i` works while the normal shell does not. Compare `env` between a working and broken shell, redacting secrets first.

### Layer 6: config, dependencies, ports, processes

```sh
ss -ltnp | head -20
ps -eo pid,ppid,user,stat,%cpu,%mem,etime,cmd --sort=-%mem | head -15
journalctl -u <service> -n 100 --no-pager
git status && git diff --stat && git log -5 --oneline
```

Typical findings: port already in use (`EADDRINUSE` / `Address already in use`), config syntax error, unapplied migration, changed lockfile, a process in `D` state, or a service crash-looping (`systemctl status`).

### Layer 7: external dependency

Check the provider status page, registry, quota/billing, rate limits, and certificate transparency. A `502`/`503`/`504` from an upstream means the problem is behind the gateway. If only one external service fails while everything else works, it is probably not your machine.

### "Broke right after X" checklist

- **Package/OS update:** `grep -E 'Start-Date|Commandline' /var/log/apt/history.log | tail -20` (Debian/Ubuntu); `dnf history` (Fedora).
- **Kernel/reboot:** `uname -r`, `ls -l /boot/vmlinuz-*`, `systemd-analyze blame | head`.
- **Certificate or credential expiry:** `openssl s_client ... | openssl x509 -noout -dates`; compare token expiry, API key scopes, SSH agent keys.
- **Config/DNS/clock change:** `git diff`, `resolvectl status`, `/etc/hosts`, VPN status, `timedatectl`, `date -u`.
- **New deploy:** check rollback options in [Release Rollback](./release-rollback.md).

### Cross-domain error-message finder

Find the exact message or key phrase, then open the linked page for the full fix.

**git — [git manual index](../git/INDEX.md)**
- `fatal: not a git repository` / `detected dubious ownership` / `index.lock: File exists` / `cannot lock ref` → [git hygiene](../git/repo-hygiene-lfs.md), [git undo/recovery](../git/undo-recovery.md)
- `fatal: Authentication failed` / `Permission denied (publickey)` / `could not read Username` → [git remotes/auth](../git/remotes-auth.md), [ssh keys/agent](../ssh/ssh-keys-and-agent.md)
- `error: Your local changes ... would be overwritten` / `CONFLICT (content)` / `refusing to merge unrelated histories` → [merge conflicts](../git/merge-conflicts.md), [git undo/recovery](../git/undo-recovery.md)
- `fatal: unable to access ... Could not resolve host` / `remote end hung up unexpectedly` → [git remotes/auth](../git/remotes-auth.md), [network DNS](../network/dns-resolution-and-caching.md)

**docker — [docker manual index](../docker/INDEX.md)**
- `Cannot connect to the Docker daemon at unix:///var/run/docker.sock` / `permission denied ... docker.sock` → [docker daemon/socket](../docker/install-daemon-socket-permissions.md)
- `Bind for 0.0.0.0:8080 failed: port is already allocated` → [docker ports/networks](../docker/ports-networks-dns.md), [network ports/firewalls](../network/ports-listeners-and-firewalls.md)
- `pull access denied` / `manifest unknown` / `no matching manifest` / `exec format error` → [docker images/registries](../docker/images-registries-auth.md), [docker builds](../docker/builds-context-cache-dockerfile.md)
- `no space left on device` during build or pull / `unhealthy` / `CrashLoopBackOff` / `OOMKilled` → [docker disk cleanup](../docker/disk-cleanup-prune-safety.md), [docker containers/exits](../docker/containers-logs-exec-stats-exits.md)

**ssh — [ssh manual index](../ssh/INDEX.md)**
- `Permission denied (publickey)` / `Too many authentication failures` / `agent refused operation` → [ssh keys/agent](../ssh/ssh-keys-and-agent.md), [ssh connection debugging](../ssh/connection-debugging.md)
- `Host key verification failed` / `REMOTE HOST IDENTIFICATION HAS CHANGED` / `UNPROTECTED PRIVATE KEY FILE` → [ssh host keys](../ssh/host-keys-and-known-hosts.md), [ssh keys/agent](../ssh/ssh-keys-and-agent.md)
- `Connection refused` / `Connection timed out` / `No route to host` / `Could not resolve hostname` → [ssh connection debugging](../ssh/connection-debugging.md), [network routing](../network/routing-ping-traceroute-and-ipv6.md)
- `kex_exchange_identification: Connection closed by remote host` / `no matching host key type found` → [ssh connection debugging](../ssh/connection-debugging.md), [sshd hardening](../ssh/sshd-server-hardening.md)

**jdk — [jdk manual index](../jdk/INDEX.md)**
- `UnsupportedClassVersionError` / `invalid target release` / `JAVA_HOME is not defined correctly` → [jdk install/switch](../jdk/jdk-install-and-switch.md), [javac/java/classpath](../jdk/javac-java-jar-classpath.md)
- `NoClassDefFoundError` / `ClassNotFoundException` / `Could not find or load main class` → [javac/java/jar/classpath](../jdk/javac-java-jar-classpath.md)
- `OutOfMemoryError: Java heap space` / `Metaspace` / `GC overhead limit exceeded` / `StackOverflowError` → [JVM memory/GC](../jdk/jvm-memory-gc-diagnostics.md), [stack traces/thread dumps](../jdk/stack-traces-thread-dumps.md)
- `Address already in use` on startup / `PKIX path building failed` / `SSLHandshakeException` → [jdk TLS/truststore](../jdk/tls-truststore-cert-errors.md), [network TLS](../network/tls-certificate-errors.md), [linux ports](../linux/processes-signals-ports.md)

**linux — [linux manual index](../linux/INDEX.md)**
- `No space left on device` / `Disk quota exceeded` / `Read-only file system` / `Input/output error` → [linux disk/inodes/mounts](../linux/disk-space-inodes-mounts.md)
- `Permission denied` / `Operation not permitted` / `Too many open files` / `Cannot allocate memory` → [linux permissions/ACL](../linux/files-permissions-acl.md), [linux memory/CPU/swap](../linux/memory-cpu-load-swap.md)
- `Cannot fork` / `Argument list too long` / `Killed process ... out of memory` / `Segmentation fault` → [linux processes/signals/ports](../linux/processes-signals-ports.md), [linux memory/CPU/swap](../linux/memory-cpu-load-swap.md)
- `Stale file handle` / `Structure needs cleaning` / `UNEXPECTED INCONSISTENCY; RUN fsck MANUALLY` / `Address already in use` → [linux disk/inodes/mounts](../linux/disk-space-inodes-mounts.md), [linux processes/signals/ports](../linux/processes-signals-ports.md)

**dev — [dev manual index](../dev/INDEX.md)**
- `command not found` / `bad interpreter: No such file or directory` / `pkg-config: command not found` → [dev PATH/version managers](../dev/path-and-version-managers.md), [dev make/compiler/linker](../dev/make-compiler-linker-and-reproducible-builds.md)
- `ModuleNotFoundError` / `ImportError` / `externally-managed-environment` / `npm ERR! code ERESOLVE` → [dev package managers/lockfiles](../dev/package-managers-and-lockfiles.md)
- `npm ERR! code EACCES` / `Cannot find module` / `go: cannot find main module` / `missing go.sum entry` → [dev package managers/lockfiles](../dev/package-managers-and-lockfiles.md), [dev PATH/version managers](../dev/path-and-version-managers.md)
- `error: linker 'cc' not found` / `Cargo ... could not compile` / `make: *** [...] Error 1` / `EADDRINUSE` → [dev make/compiler/linker](../dev/make-compiler-linker-and-reproducible-builds.md), [dev ports/dev servers](../dev/ports-and-dev-servers.md)

**network — [network manual index](../network/INDEX.md)**
- `Connection refused` / `Connection timed out` / `Connection reset by peer` / `broken pipe` → [network ports/firewalls](../network/ports-listeners-and-firewalls.md), [network timeouts/retries](../network/connection-timeouts-retries-and-intermittent.md)
- `Temporary failure in name resolution` / `Could not resolve host` / `Network is unreachable` / `No route to host` → [network DNS](../network/dns-resolution-and-caching.md), [network routing](../network/routing-ping-traceroute-and-ipv6.md)
- `SSL certificate problem: certificate has expired` / `self-signed certificate` / `x509: certificate signed by unknown authority` → [network TLS/cert errors](../network/tls-certificate-errors.md), [dev proxy/TLS trust](../dev/proxy-and-tls-trust.md)
- `unable to verify the first certificate` / `502 Bad Gateway` / `503 Service Unavailable` / `504 Gateway Time-out` / `i/o timeout` → [network HTTP/curl](../network/http-debugging-with-curl.md), [network proxies](../network/proxies-and-no-proxy.md), [network timeouts](../network/connection-timeouts-retries-and-intermittent.md)

**data — [data manual index](../data/INDEX.md)**
- `FATAL: password authentication failed` / `role does not exist` / `ERROR 1045 (28000): Access denied` → [data connection/auth/TLS](../data/connection-auth-tls-charset.md)
- `FATAL: too many connections` / `remaining connection slots are reserved` / `ERROR 2002 (HY000): Can't connect ... socket` → [data connection/auth/TLS](../data/connection-auth-tls-charset.md), [data Redis operations/memory](../data/redis-operations-memory.md)
- `deadlock detected` / `could not serialize access due to concurrent update` / `duplicate key value violates unique constraint` → [data transactions/locks/deadlocks](../data/transactions-locks-deadlocks.md), [data safety rules](../data/data-safety-rules.md)
- `canceling statement due to statement timeout` / `relation ... does not exist` / `SQLITE_BUSY: database is locked` / `database disk image is malformed` → [data slow queries/explain/indexes](../data/slow-queries-explain-indexes.md), [data backups/restore/verify](../data/backups-restore-verification.md)

**engineering — [engineering manual index](../engineering/INDEX.md)**
- Hard to reproduce / flaky / works on my machine / works locally but fails in CI → [engineering testing/flaky tests](../engineering/norms-testing-flaky-tests.md), [scientific debugging](./scientific-debugging.md), [dev](../dev/INDEX.md)
- Race condition / deadlock / memory leak / retry storm / slow query → [engineering reliability/performance](../engineering/theory-reliability-performance.md), [performance debugging](./performance-debugging.md), [data transactions/locks](../data/transactions-locks-deadlocks.md)
- Merge conflict / bad revert / release train problem → [engineering CI/CD/release](../engineering/norms-ci-cd-release.md), [git merge conflicts](../git/merge-conflicts.md), [git undo/recovery](../git/undo-recovery.md)
- Need an incident, escalation, or bug report process → [engineering observability/incident](../engineering/norms-observability-incident.md), [incident and escalation](./incident-and-escalation.md)

## Solutions

### Safe default

1. **Capture first** (snapshot above). Note the exact failing command and exit code.
2. **Fix lower layers before upper ones.** Disk full, clock skew, DNS failure, and wrong permissions break everything above them; reinstalling never fixes a full disk.
3. **Isolate the scope.** Try a clean shell, a new user, a clean directory, and another machine:

```sh
env -i HOME="$HOME" PATH=/usr/bin:/bin TERM="${TERM:-xterm}" bash --noprofile --norc -i
git worktree add --detach /tmp/clean-wt HEAD    # known-good checkout without touching your dirty tree
docker run --rm -it -v "$PWD":/work -w /work ubuntu:24.04 bash   # clean container
```

4. **Bisect changes.** Use `git stash` / `git worktree` to test without destroying work; disable half the config/plugins/env; compare with a working peer (`diff -u`, same versions).
5. **Change one thing, re-run the exact failing command**, and record the result. If the symptom does not change, revert the change before trying the next idea.

### Alternatives and trade-offs

- **Reboot** clears state (stuck mounts, leaked locks, zombie processes) but erases evidence and may not fix the root cause. Capture logs first; use it as a test, not a fix.
- **Recreate the container/VM or restore a snapshot** gets back to a known state fast, but loses in-container changes and may hide a config bug that returns on the next deploy.
- **Roll back the last change** is usually fastest if the timing matches, but confirm it is safe (database migrations, config, shared services) in [Release Rollback](./release-rollback.md).
- **Compare against a working environment** (`diff`, `env`, versions, config) is slower but pinpoints differences; do not copy secrets between environments.
- **Ask for help with evidence** beats guessing alone; use the report template in [Incident First 15 Minutes, Escalation, and Asking for Help](./incident-and-escalation.md).

## Verify the fix

- Run the exact command that failed and check `echo $?` is `0`.
- Run the big-five check again: clock synchronized, disk/inodes under 90%, no failed units, route and DNS working.
- Watch logs for 5 minutes (`journalctl -f -u <service>` or `kubectl logs -f`), and test from a second shell/user or host.
- State the root cause in one sentence. If you cannot, the symptom may return.

## Rollback and aftercare

- Undo temporary diagnostics: remove `/tmp/triage-*` (it may contain secrets), revert temporary `chmod`, firewall, DNS, `/etc/hosts`, proxy, or env changes, and kill any `strace`/`tcpdump`/`perf` left running.
- Remove the temporary worktree (`git worktree remove /tmp/clean-wt`), record the fix in the runbook or ticket, and add a check or alert that would have caught it earlier.
- Fix the underlying cause (disk growth, clock sync, certificate renewal, token rotation, dependency pin) so the symptom does not return.

## Common mistakes

- **Rebooting or reinstalling before reading the error.** The fastest way to lose the evidence.
- **Changing several things at once.** You cannot tell what fixed it or what broke it next.
- **`chmod -R 777`, disabling SELinux/AppArmor, or `rm -rf` on caches/lock files.** Opens a security hole, hides the real permission problem, and often destroys the only clue or working copy.
- **Trusting `ping` alone or taking "Permission denied" literally.** Check DNS, parent directories, mount options, ACLs, and SELinux/AppArmor.
- **Pasting raw logs or `env` output into chat or a ticket.** Redact tokens, cookies, keys, and customer data first.

## Official documentation

- [Google SRE Book](https://sre.google/sre-book/table-of-contents/) — incident response, postmortems, monitoring and capacity practice.
- [OWASP Top Ten](https://owasp.org/www-project-top-ten/) — security incident and vulnerability context.
- [RFC 2119](https://www.rfc-editor.org/rfc/rfc2119) — normative requirement keywords for runbooks and specs.
- [Official documentation hub](../official-docs/INDEX.md) — curated official links for every domain.

## Related pages

- [Emergency Stop-Loss Checklist](./emergency-stop-loss.md)
- [Scientific Debugging Method](./scientific-debugging.md)
- [Incident First 15 Minutes, Escalation, and Asking for Help](./incident-and-escalation.md)
- [git manual](../git/INDEX.md) · [docker manual](../docker/INDEX.md) · [ssh manual](../ssh/INDEX.md) · [jdk manual](../jdk/INDEX.md) · [linux manual](../linux/INDEX.md) · [dev manual](../dev/INDEX.md) · [network manual](../network/INDEX.md) · [data manual](../data/INDEX.md) · [engineering manual](../engineering/INDEX.md)
- [How to use the manual](../00-how-to-use.md)
