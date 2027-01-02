---
title: TNT Engineering Manual
domain: root
tags: [index, manual, troubleshooting, engineering, operations]
symptoms:
  - "where do I start in the TNT manual"
  - "find the right troubleshooting page"
risk: low
---

# TNT Engineering Manual

A large, on-demand field guide for humans and AI agents covering development environments, operating systems, toolchains, troubleshooting, deployment, operations, engineering practice and architecture. Pages are in English and are not loaded into the model context automatically.

## Start here

- **AI:** call the always-attached `Manual` tool with the symptom, error text, command or topic (optional `domain`). It searches the compact JSON metadata index and returns up to five matching page paths with short excerpts; read only the chosen page with `Read`.
- **TUI:** `/manual` prints this root index; `/manual <topic or error>` asks the model to consult the manual through the `Manual` tool.
- **Terminal:** `tnt manual` prints this index; `tnt manual <keywords>` and `tnt manual --domain <domain> <keywords>` search page metadata and paths.
- **Editor/shell:** open a domain `INDEX.md` or run `rg -n -i "your error text" ~/.tnt/manual`.
- Project `.tnt/manual/` pages override global `~/.tnt/manual/` pages with the same path.

## Domains

| Domain | Index | What it covers |
| --- | --- | --- |
| Git | [git/INDEX.md](./git/INDEX.md) | Undo/recovery, conflicts, rebase vs merge, remotes/auth, history rewrite, leaked secrets, LFS/hooks, submodules/worktrees |
| Docker & Compose | [docker/INDEX.md](./docker/INDEX.md) | Install/daemon, builds/cache, containers/logs, ports/networking/DNS, volumes/permissions, images/registries, cleanup, OOM, security |
| SSH & remote access | [ssh/INDEX.md](./ssh/INDEX.md) | Keys/agent/config, auth and host-key failures, sshd hardening, tunnels/ProxyJump, scp/sftp/rsync, timeouts |
| JDK & JVM | [jdk/INDEX.md](./jdk/INDEX.md) | JDK switching, classpath/jar, Maven/Gradle basics, dependency conflicts, JVM memory/OOM/GC, thread dumps, TLS/truststore, encoding |
| Maven & Gradle | [maven-gradle/INDEX.md](./maven-gradle/INDEX.md) | Deep Maven/Gradle settings, mirrors/repos, dependency conflicts, wrappers, multi-module builds, caches/offline, CI performance |
| Node.js | [node/INDEX.md](./node/INDEX.md) | Node version managers, npm/pnpm/yarn/bun, lockfiles, ESM/CJS, native modules, TypeScript/Vite/webpack, heap/OOM, common errors |
| Python | [python/INDEX.md](./python/INDEX.md) | Python versions, venv/uv/poetry/conda, pip/pipx, SSL, wheels/C extensions, imports/PATH, packaging, Jupyter, common errors |
| Go | [go/INDEX.md](./go/INDEX.md) | Go install/upgrade, modules, GOPROXY/GOSUMDB/private modules, build/test/vet/race, cgo, cross-compile, pprof, common errors |
| Linux | [linux/INDEX.md](./linux/INDEX.md) | Files/permissions/ACLs, processes/signals/ports, disk/inodes/mounts, memory/CPU/load, systemd/journald, shell/PATH, users/sudo, cron |
| macOS | [macos/INDEX.md](./macos/INDEX.md) | Homebrew, zsh/PATH, Xcode CLT, permissions/privacy/Gatekeeper, ports/processes, launchd, disk, uninstall, Apple Silicon/Rosetta |
| Windows | [windows/INDEX.md](./windows/INDEX.md) | PowerShell/cmd, PATH, winget/Chocolatey/Scoop, services/ports/firewall, ACLs, WSL, long paths, line endings, Docker Desktop |
| Install & uninstall | [install-uninstall/INDEX.md](./install-uninstall/INDEX.md) | apt/dnf/pacman/zypper/snap/flatpak, Homebrew, winget/Choco/Scoop, broken installs, leftovers, PATH conflicts, safe removal |
| Dev environment | [dev/INDEX.md](./dev/INDEX.md) | PATH/version managers, env/.env, proxies/TLS trust, encodings/CRLF, package managers, Make/compilers, profilers, dev ports |
| IDEs & editors | [ide/INDEX.md](./ide/INDEX.md) | IntelliJ IDEA JDK/Maven/Gradle sync, indexes/caches, plugins, debugger, memory; VS Code extensions, Remote SSH/WSL, tasks/debug |
| Networking | [network/INDEX.md](./network/INDEX.md) | DNS, curl/HTTP, TLS certificates, ports/firewalls, routing, proxies/NO_PROXY, tcpdump, IPv6, timeouts, rate limits, WebSocket |
| Data & databases | [data/INDEX.md](./data/INDEX.md) | PostgreSQL/MySQL connections/TLS/charset, slow queries/EXPLAIN, indexes, locks/deadlocks, migrations, backups/restore, Redis |
| Deployment | [deploy/INDEX.md](./deploy/INDEX.md) | Static sites, Nginx/Apache/Caddy, reverse proxy, HTTPS/certbot, DNS, systemd, Docker/Compose, CI/CD, zero-downtime, 403/404/413/502/504 |
| Operations & DevOps | [ops/INDEX.md](./ops/INDEX.md) | Server hardening, users/SSH/firewall, systemd, logs, backups, monitoring/alerting, updates, capacity/cost, incident runbooks |
| Engineering norms & theory | [engineering/INDEX.md](./engineering/INDEX.md) | Code review, workflow, testing, CI/CD, releases, observability, incidents, security, docs; coupling/cohesion, architecture, refactoring, reliability, trade-offs |
| Playbooks & stop-loss | [playbooks/INDEX.md](./playbooks/INDEX.md) | Emergency stop-loss, universal triage, scientific debugging, incident first 15 minutes, data-loss prevention, rollback, escalation, error finder |
| Official documentation | [official-docs/INDEX.md](./official-docs/INDEX.md) | Curated official documentation links for every domain, what each source covers, and how to verify version-specific behavior |

## Symptom finder

| Symptom or question | Start with |
| --- | --- |
| Undo a commit, recover a deleted branch, resolve a conflict | [git/INDEX.md](./git/INDEX.md) |
| `port is already allocated`, image build fails, permission denied on docker.sock | [docker/INDEX.md](./docker/INDEX.md) |
| `Permission denied (publickey)`, host key changed, tunnel or jump host | [ssh/INDEX.md](./ssh/INDEX.md) |
| Wrong Java version, `OutOfMemoryError`, classpath or truststore error | [jdk/INDEX.md](./jdk/INDEX.md) |
| Maven/Gradle dependency conflict, mirror, wrapper or slow build | [maven-gradle/INDEX.md](./maven-gradle/INDEX.md) |
| `EACCES`, `ERR_MODULE_NOT_FOUND`, OpenSSL error, Node heap OOM | [node/INDEX.md](./node/INDEX.md) |
| `ModuleNotFoundError`, pip SSL, venv/conda/uv confusion | [python/INDEX.md](./python/INDEX.md) |
| `go mod` download/proxy error, cgo, race, cross-compile | [go/INDEX.md](./go/INDEX.md) |
| IDEA cannot sync Maven/Gradle, indexes broken, VS Code remote issue | [ide/INDEX.md](./ide/INDEX.md) |
| Linux permission denied, disk full, systemd service, OOM killer | [linux/INDEX.md](./linux/INDEX.md) |
| Homebrew, Gatekeeper, Xcode CLT, Apple Silicon/Rosetta | [macos/INDEX.md](./macos/INDEX.md) |
| PowerShell execution policy, Windows port/PATH/WSL | [windows/INDEX.md](./windows/INDEX.md) |
| Uninstall leftover, broken package, PATH conflict | [install-uninstall/INDEX.md](./install-uninstall/INDEX.md) |
| PATH, proxy, TLS trust, encoding, Make or local dev port | [dev/INDEX.md](./dev/INDEX.md) |
| DNS, timeout, connection refused, TLS verify failed, firewall | [network/INDEX.md](./network/INDEX.md) |
| MySQL/Postgres connection, slow query, deadlock, migration, backup | [data/INDEX.md](./data/INDEX.md) |
| 502/504/403, Nginx/Caddy config, HTTPS certbot, zero-downtime deploy | [deploy/INDEX.md](./deploy/INDEX.md) |
| Server hardening, backup, monitoring, cron/systemd, outage | [ops/INDEX.md](./ops/INDEX.md) |
| Code review, testing, CI/CD, architecture, refactoring, tech debt | [engineering/INDEX.md](./engineering/INDEX.md) |
| Emergency stop-loss, unknown error, incident, data-loss risk | [playbooks/INDEX.md](./playbooks/INDEX.md) |
| Official docs and version-specific references | [official-docs/INDEX.md](./official-docs/INDEX.md) |

## How the index works

- Human navigation uses Markdown: this root `INDEX.md` and each domain's `INDEX.md` with a page table plus grouped symptoms and keywords.
- Machine search uses JSON metadata: root `index.json` and each domain's `INDEX.json` store `path`, `domain`, `title`, `tags`, `symptoms`, `risk`, `summary` and `keywords` only — never full page bodies. This keeps retrieval cheap: the `Manual` tool reads the JSON index and returns compact matches; the model reads only the selected Markdown page.
- If `index.json` is absent or a query only matches body text, the tool falls back to scanning the Markdown pages locally; only the compact result list is sent to the model.
- Rebuild the JSON indexes after editing pages: `python3 scripts/build-manual-index.py`.

## Page contract

Every page starts with YAML frontmatter (`title`, `domain`, `tags`, `symptoms`, `risk`) and follows the section order in [_TEMPLATE.md](./_TEMPLATE.md): when to use, 30-second triage, stop the bleeding, root cause and investigation, solutions, verify, rollback and aftercare, common mistakes, official documentation, related pages. Commands are copy-pasteable and safe by default; destructive actions carry a clear **DANGER** warning.

See [00-how-to-use.md](./00-how-to-use.md) for the full usage guide and update notes.
