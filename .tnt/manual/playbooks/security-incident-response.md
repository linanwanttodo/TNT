---
title: Security Incident Response
domain: playbooks
tags: [security, incident, secret-leak, credential-rotation, compromise, forensics, containment]
symptoms:
  - "secret or API key committed to git"
  - "API key or token leaked in logs, CI, or a screenshot"
  - "suspicious login or unauthorized access"
  - "server or container compromised, crypto miner process"
  - "public bucket or exposed database"
  - "ransomware or malware on a host"
  - "密钥泄漏 / 被入侵 / 安全事件 / 账号被盗 / 轮换密钥"
risk: high
---

# Security Incident Response

## When to use

Use this page for suspected or confirmed security events: a leaked key, token, password, or certificate; a compromised host, container, or cloud account; unauthorized access to data or systems; malware or a crypto miner; an exposed database, bucket, or admin endpoint; or a malicious dependency. The order is non-negotiable: **contain, preserve evidence, revoke and rotate, evict, then verify**. Engage your security, legal, and management contacts early; this page is operational guidance, not a substitute for legal or compliance advice.

## 30-second triage

1. **Classify the event and scope:** what asset or credential, where it was exposed (public repo? CI log? screenshot? host?), for how long, who could see it, and what it can access (read vs write, production vs dev). Treat any credential exposed to an untrusted party as compromised now, even if you see no abuse yet.
2. **Snapshot current state (read-only)** before touching the host:

```sh
date -u; who; w; last -a | head -20; lastb 2>/dev/null | head -10
ps -eo pid,ppid,user,stat,lstart,cmd --forest | head -80
ss -tunap 2>/dev/null | head -60; ss -ltnp 2>/dev/null
crontab -l 2>/dev/null; systemctl list-units --type=service --state=running --no-pager
systemctl list-timers --all --no-pager | head -20
docker ps --no-trunc 2>/dev/null; kubectl get pods -A -o wide 2>/dev/null
```

3. **Decide the path:** leaked credential → revoke/rotate and audit usage; compromised host → isolate network, preserve evidence, rebuild; exposed service/bucket → close public access, check access logs; account takeover → reset from a clean device, revoke sessions, enable MFA; ransomware → disconnect network, preserve state, involve security/legal, restore from clean backup.
4. **Notify** your security owner/on-call and start an incident timeline in UTC. Do not investigate alone if customer data or regulated data may be involved.

## Stop the bleeding

### Leaked secret or credential

Revoke first, clean up later. A secret committed to git, printed in CI, or pasted in a ticket is compromised the moment it was exposed; deleting the file or rewriting history does not un-leak it.

1. **Revoke or rotate at the issuer** (cloud console/CLI, provider dashboard, database, SSH CA, certificate authority). Prefer revoke over rename.
2. **Invalidate sessions and derived credentials:** refresh tokens, personal access tokens, app passwords, SSH keys, signing keys, webhook secrets, database passwords, TLS certificates, cloud access keys.
3. **Check audit logs** for use of the credential since exposure: cloud audit logs, provider API logs, git/CI logs, database auth logs, `journalctl -u ssh --since "7 days ago" | grep -E 'Accepted|Failed'`.
4. **Deploy the replacement** to applications, CI variables, Kubernetes Secrets, and config files. Confirm the old value fails (`curl -sS -o /dev/null -w '%{http_code}\n' -H "Authorization: Bearer $OLD_TOKEN" https://api.example.com/me` should return `401`/`403`) and monitor for errors from missed consumers.
5. **Only then consider history cleanup** (see Root cause and investigation). Coordinate with the team; old clones, forks, caches, and CI artifacts can reintroduce or retain the secret.

### Compromised host or container

- **Isolate the network while keeping a way in.** In cloud: remove ingress/egress rules except your admin IP or move the instance to a quarantine security group. On a host: apply a default-deny firewall allowing only your management access (verify you will not lock yourself out before applying). `ip link set dev eth0 down` isolates completely but **DANGER:** it kills your SSH session and any remote management; only do it when you have console access or the host must be stopped from spreading.
- **Kubernetes:** `kubectl cordon <node>` prevents new pods; `kubectl taint nodes <node> quarantine=true:NoSchedule`; scale a suspicious deployment to zero (`kubectl scale deployment <name> --replicas=0`, **DANGER:** causes outage) or delete the pod (`kubectl delete pod <pod>`, which destroys volatile memory evidence). Prefer network policies and snapshotting first.
- **Preserve volatile evidence before reboot or wipe:** process list, network connections, loaded modules, cron/timers, SSH keys, users, firewall rules, shell history, `/tmp` and `/dev/shm`, and logs copied to a clean host. If the platform supports it, snapshot the disk/memory before changes.
- **DANGER:** powering off destroys volatile evidence (running processes, connections, memory-resident malware or keys). Wiping or reinstalling before preserving evidence destroys the investigation. Deleting suspicious files before copying them loses indicators. Do not keep a compromised host on the network while "watching it".
- **Ransomware:** disconnect the network immediately, do not pay by default, preserve the state, involve security/legal and law enforcement per policy, identify the initial access and whether backups are affected, and restore only from a verified offline/immutable backup onto clean infrastructure.

### Exposed service, bucket, or database

- Close public access first: security group/firewall rules, bucket policy or ACL, database bind address, reverse-proxy auth, or feature flag. Remove public DNS records if needed.
- Check access logs for downloads, writes, or scans since exposure; preserve them before rotating log credentials.
- Rotate any credentials that were reachable through the exposure (database passwords, API keys, IAM roles).
- Determine what data was accessible and whether exfiltration occurred; notify security/legal so disclosure obligations are assessed.

### Compromised account

- Reset the password from a known-clean device; revoke all active sessions and refresh tokens; enable MFA or passkeys.
- Check and update recovery email/phone, app-specific passwords, OAuth grants, SSH keys, personal access tokens, email forwarding rules, and delegated access.
- Review audit logs for rules, forwarding, new users, or messages sent during the compromise; notify contacts if the account was used to phish them.

### Persistence checks after containment

```sh
awk -F: '$3>=1000 {print $1}' /etc/passwd
sudo grep -vE '^\s*#|^\s*$' /etc/sudoers /etc/sudoers.d/* 2>/dev/null
cat ~/.ssh/authorized_keys /root/.ssh/authorized_keys 2>/dev/null
ls -la /etc/cron.* /var/spool/cron/crontabs 2>/dev/null
systemctl list-unit-files --state=enabled --no-pager
cat /etc/ld.so.preload 2>/dev/null; env | grep -i preload
find /tmp /var/tmp /dev/shm -maxdepth 2 -ls 2>/dev/null | head -40
ss -tunap 2>/dev/null | grep -vE '127\.0\.0\.1|\[::1\]'
sudo dpkg -V 2>/dev/null | head -20     # Debian/Ubuntu; rpm -Va on Fedora/RHEL
```

Look for unknown users, SSH keys with `command=` or unfamiliar comments, new cron jobs, suspicious systemd units, preloaded libraries, miners on high ports, modified system binaries, and unexpected outbound connections. Rebuild the host from a trusted image rather than cleaning in place when compromise is confirmed.

**macOS / Windows notes:** on macOS check `log show --last 1h --predicate 'process == "sshd"'`, `launchctl list`, `dscl . -list /Users`, `~/.ssh/authorized_keys`, and `socketfilterfw --listapps`; on Windows check `Get-WinEvent -LogName Security -MaxEvents 200`, `Get-LocalUser`, `Get-LocalGroupMember Administrators`, `Get-ScheduledTask`, `netstat -ano`, and Defender detections (`Get-MpThreatDetection`). Containment and credential rotation steps are the same.

## Root cause and investigation

### Build a timeline and scope

Record in UTC: initial access vector, time of compromise, credentials and hosts touched, data accessed or exfiltrated, persistence mechanisms, and containment actions. Keep evidence in a separate location from the compromised host.

### Logs and artifacts to collect

- Linux auth and access: `journalctl -u ssh --since "7 days ago" --no-pager | grep -E 'Accepted|Failed|Invalid'`, `last -a`, `lastb`, `/var/log/auth.log` or `/var/log/secure`, web server access logs.
- Process and file activity: `ps -eo pid,ppid,user,lstart,cmd`, `lsof -p <pid>`, `ls -l /proc/<pid>/exe /proc/<pid>/cwd`, `cat /proc/<pid>/environ | tr '\0' '\n'` (may contain secrets), `find /etc /usr/local /tmp /var/tmp -mtime -7 -type f 2>/dev/null | head -50`.
- Cloud: audit logs (console sign-ins, IAM changes, access key creation, security group changes, new instances, billing spikes), public buckets, IAM users without MFA, unexpected regions or instance types.
- Containers/Kubernetes: `docker ps --no-trunc`, `docker inspect`, `docker logs`, `kubectl get events`, RBAC (`kubectl auth can-i --list`), privileged pods, service accounts, secrets in env.
- Supply chain: lockfile diffs, new dependencies with install scripts, typosquatted package names, unusual registry URLs, unsigned images.
- Git history: `git log --all -p -S 'secret-fragment' -- .` (careful: output contains the secret; do not paste), `gitleaks git --redact` or `trufflehog git file:///path/to/repo --results=verified,unknown` to find other secrets in history.

### Removing a secret from git history (only after revocation)

Treat history rewriting as cleanup, not containment. Follow your repository host's guidance: once a secret is revoked, rewriting is often unnecessary and disruptive. Install `git-filter-repo` first if it is missing (distro package or `pip install git-filter-repo`). If policy or exposure requires removal:

```sh
# Work in a fresh clone; back up the repository first.
git clone --mirror https://example.com/org/repo.git repo.git
cd repo.git
printf 'LEAKED_VALUE_HERE==>REDACTED\n' > /tmp/replacements.txt   # replace with the real value
git filter-repo --replace-text /tmp/replacements.txt
# or remove a file from every commit:
# git filter-repo --invert-paths --path path/to/file
git push --force --mirror origin
```

**DANGER:** history rewriting changes every commit hash, breaks open pull requests and clones, and requires disabling branch protection temporarily. Anyone with an old clone who runs `git pull` then `git push` can reintroduce the secret; coordinate a re-clone. Forks, caches, pull-request refs, CI logs, release artifacts, and container layers can still retain the old value, which is why revocation is mandatory. After cleanup, verify `git log --all -p -S 'secret-fragment'` finds nothing and enable secret scanning and push protection so the next leak is blocked at commit time.

### Common root causes

Long-lived static keys in repos or `.env` files, no secret scanning, over-privileged tokens, exposed debug endpoints (`.env`, `/actuator`, `/debug/pprof`), default or reused passwords, unpatched internet-facing services, public buckets or databases, SSH password authentication enabled, CI logs printing secrets, secrets in screenshots or support tickets, compromised dependencies, and missing MFA.

## Solutions

### Safe default

Follow the eight-step runbook:

1. **Declare and notify:** security owner, incident channel, management, and legal/compliance if personal or regulated data may be involved. Preserve evidence under legal hold if instructed.
2. **Contain:** isolate hosts, close public exposure, revoke compromised credentials, disable compromised accounts, block attacker infrastructure.
3. **Preserve evidence:** copy logs and state to a clean host; snapshot disks/memory where available; record the timeline.
4. **Scope the damage:** audit logs, persistence checks, data access, lateral movement, other credentials reachable from the compromised system.
5. **Eradicate:** rebuild compromised hosts from a clean image, remove persistence, patch the entry point, replace compromised dependencies.
6. **Rotate everything exposed or reachable:** assume compromise for any credential the attacker could read; rotate, redeploy, verify old values fail.
7. **Recover and monitor:** restore data from a verified clean backup, watch for renewed attacker activity, confirm services work with new credentials.
8. **Close out:** disclosure/notification per policy and legal advice (for example, GDPR-style regimes may impose 72-hour notification deadlines; legal decides), blameless postmortem, hardening actions with owners.

### Alternatives and trade-offs

- **Clean in place vs rebuild:** cleaning is faster but can miss persistence; rebuilding from a trusted image is slower but far more trustworthy for a confirmed compromise.
- **Full network isolation vs quarantine ACL:** full isolation stops spread immediately but blocks remote investigation; an ACL that allows only admin access is usually better when you have out-of-band access.
- **Revoke all credentials vs targeted rotation:** when scope is unknown, rotate everything the host or account could reach; targeted rotation is faster but risks missing a stolen key.
- **History rewrite vs accept-and-revoke:** revocation is what actually protects you; rewriting history is disruptive cleanup only worth doing when policy, exposure, or tooling requires it.
- **Preserve vs wipe:** legal/compliance may require preserving evidence for a defined period; containment and eradication must not destroy it before the security team agrees.
- **Managed identity/short-lived credentials vs static keys:** short-lived tokens and workload identity reduce leak impact; migration effort and provider support vary.

## Verify the fix

- Old credentials fail: API calls with old tokens return `401`/`403`; old SSH keys are removed from `authorized_keys`; old database passwords fail authentication.
- No unknown processes, listening ports, outbound connections, cron jobs, systemd units, users, or SSH keys remain; `ss -tunap`, `ps`, and persistence checks are clean.
- Audit logs show no attacker activity after containment; cloud billing and resource lists show no unknown instances or IAM keys.
- Secret scanning is clean across history and current branches; CI logs and artifacts containing the secret are deleted.
- Restored services work with rotated credentials; monitoring and alerts are active; the security team signs off on closure.
- Affected users and regulators are notified as required by policy and legal advice.

## Rollback and aftercare

- Do not restore from a backup taken after compromise or from a snapshot that includes attacker persistence; verify the backup source and scan restored systems.
- Preserve evidence according to legal/retention instructions before deleting the quarantine environment.
- Update runbooks and contact lists; verify the incident channel and escalation paths worked.
- Harden: MFA/passkeys everywhere, least-privilege IAM, short-lived credentials and secret managers, pre-commit secret scanning, push protection, dependency pinning and review, patch SLAs, egress monitoring, offline/immutable backups, and regular restore drills.
- Rotate any remaining credentials that predate the incident, especially shared passwords and long-lived tokens.
- Share lessons in a blameless postmortem with concrete owners and dates.

## Common mistakes

- **Deleting the leaked commit or file without revoking.** The secret still exists in clones, caches, logs, and forks.
- **Rewriting history before revoking.** You spend hours on cleanup while the credential remains valid.
- **Assuming a private repository means safe.** Insiders, integrations, CI logs, and misconfigured visibility can expose it.
- **Powering off or wiping a compromised host before preserving evidence.** You lose the root cause and persistence details.
- **Cleaning in place and missing persistence.** Attackers commonly leave cron jobs, SSH keys, or systemd units behind.
- **Not checking audit logs for credential use.** You cannot assess scope or notification duties without them.
- **Pasting secrets into the incident channel or tickets.** Rotate anything that leaks there too.
- **Restoring from a backup that was also compromised.** Verify the backup predates the compromise and is clean.
- **Ignoring CI logs, artifacts, screenshots, and container layers.** They are common leak paths that history cleanup misses.

## Official documentation

- [Google SRE Book](https://sre.google/sre-book/table-of-contents/) — incident response, postmortems, monitoring and capacity practice.
- [OWASP Top Ten](https://owasp.org/www-project-top-ten/) — security incident and vulnerability context.
- [RFC 2119](https://www.rfc-editor.org/rfc/rfc2119) — normative requirement keywords for runbooks and specs.
- [Official documentation hub](../official-docs/INDEX.md) — curated official links for every domain.

## Related pages

- [Emergency Stop-Loss Checklist](./emergency-stop-loss.md)
- [Incident First 15 Minutes, Escalation, and Asking for Help](./incident-and-escalation.md)
- [Release Rollback](./release-rollback.md)
- [Data-Loss Prevention and Backup/Restore Drills](./data-loss-and-backup-drills.md)
- [ssh manual](../ssh/INDEX.md) · [git manual](../git/INDEX.md) · [docker manual](../docker/INDEX.md) · [linux manual](../linux/INDEX.md) · [network manual](../network/INDEX.md)
