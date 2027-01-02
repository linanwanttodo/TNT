---
title: "Official Documentation: Git, Docker and SSH"
domain: official-docs
tags: [git, docker, ssh, official-docs, reference]
symptoms:
  - "need the canonical Git/Docker/OpenSSH documentation"
  - "a blog command disagrees with the official manual"
  - "check current Git, Docker or SSH flags"
risk: low
---

# Official Documentation: Git, Docker and SSH

## When to use

Canonical documentation for Git, Docker/Compose and OpenSSH. Use these sources to confirm flags, configuration precedence, error meanings and version-specific behavior before changing a repository, container host or remote access setup.

## 30-second triage

1. Confirm the exact tool and version you are running (`--version` or the product About/Help screen).
2. Open the official page for that version below; check whether the page documents an older or newer release.
3. Compare the relevant command, flag, configuration key or error text with your local setup before changing anything.

## Stop the bleeding

- Do not run a destructive command copied from an unofficial post until the official page confirms its effect and rollback path.
- Keep the current working configuration backed up before applying an official migration or hardening guide.
- If a fix requires disabling security controls (TLS verification, authentication, firewall), stop and fix the underlying trust or configuration instead.

## Root cause and investigation

Most wrong answers in troubleshooting come from version drift, platform differences or applying a command from a different tool. Locate the official documentation section for your exact major version, read the options and precedence rules, then reproduce the behavior in a safe environment.

## Solutions

### Safe default

Use the official documentation links below; prefer versioned reference pages over unversioned blog posts. For a production change, record the source URL and version in the change note.

#### Git

| Source | URL | What it covers |
| --- | --- | --- |
| Git Reference | https://git-scm.com/docs | All Git commands, options, exit codes and configuration variables. |
| Pro Git book (official) | https://git-scm.com/book/en/v2 | Conceptual chapters on branching, rewriting, remotes and internals. |
| git reflog | https://git-scm.com/docs/git-reflog | Recovery of local history after reset, rebase or amend. |
| git filter-repo | https://git-scm.com/docs/git-filter-repo | History rewriting entry point; check whether your distribution ships it separately. |
| GitHub authentication | https://docs.github.com/en/authentication | SSH keys, personal access tokens and credential helpers for GitHub remotes. |
| GitHub push protection | https://docs.github.com/en/code-security/secret-scanning/introduction/about-push-protection | Secret-scanning push rejection and remediation workflow. |

#### Docker and Compose

| Source | URL | What it covers |
| --- | --- | --- |
| Docker Docs | https://docs.docker.com/ | Engine install, CLI, networking, storage, security and troubleshooting. |
| Docker Compose Docs | https://docs.docker.com/compose/ | Compose file syntax, merge rules, profiles, healthchecks and lifecycle commands. |
| Docker Engine security | https://docs.docker.com/engine/security/ | Daemon exposure, socket permissions and host hardening. |
| Docker networking | https://docs.docker.com/network/ | Bridge, host, overlay, published ports and embedded DNS. |
| Docker storage | https://docs.docker.com/engine/storage/ | Volumes, bind mounts, tmpfs and storage drivers. |
| Docker Build | https://docs.docker.com/build/ | BuildKit, cache, multi-stage and multi-platform builds. |

#### SSH and remote copy

| Source | URL | What it covers |
| --- | --- | --- |
| OpenSSH ssh | https://man.openbsd.org/ssh | Client flags, config precedence, escape sequences and exit codes. |
| OpenSSH ssh_config | https://man.openbsd.org/ssh_config | Client configuration keywords, Match blocks, ProxyJump and multiplexing. |
| OpenSSH sshd_config | https://man.openbsd.org/sshd_config | Server authentication, forwarding and hardening directives. |
| OpenSSH ssh-keygen | https://man.openbsd.org/ssh-keygen | Key generation, fingerprints, known_hosts management and signature verification. |
| OpenSSH ssh-agent | https://man.openbsd.org/ssh-agent | Agent lifecycle, key loading and forwarding safety. |
| OpenSSH sftp | https://man.openbsd.org/sftp | Batch transfers, resume and permissions. |
| rsync documentation | https://rsync.samba.org/documentation.html | rsync syntax, trailing-slash semantics, filters and delete behavior. |

### Alternatives and trade-offs

- **Vendor/community docs:** official manuals are authoritative for flags and behavior; community wikis and Q&A sites are useful for examples but must be checked against the official source.
- **Offline copies:** download or mirror the versioned docs for air-gapped hosts; accept that they go stale after upgrades.
- **Local `--help`/man pages:** fastest and matches the installed binary; they may omit conceptual guidance and migration notes.

## Verify the fix

- Re-run the command or health check that failed and capture its exit status and output.
- Confirm the installed version matches the documentation version you followed.
- For service or security changes, verify with the tool's config test (`sshd -t`, `nginx -t`, `systemd-analyze verify`, `docker compose config`) before relying on it.

## Rollback and aftercare

- Restore the backed-up configuration and restart the service if verification fails.
- Record the documentation URL and version in the ticket/ADR so the next operator knows which behavior was verified.
- Review release notes after upgrading the tool; bookmarked links to `latest` may describe a different version.

## Common mistakes

- Using `git push --force` on a shared branch after reading a blog; confirm safe force options and protection rules in the Git and hosting docs first.
- Adding a user to the `docker` group without reading the Docker security page: group membership is effectively root-equivalent.
- Copying an `sshd_config` hardening snippet that locks out key authentication; verify with `sshd -t` and a second session before disconnecting.
- Following a `latest` documentation page for an older installed release without checking the version selector.

## Official documentation

The tables above are the official sources for this page. Start with the product's main documentation site and use its version selector or search when a link moves.

## Related pages

- [Git manual](../git/INDEX.md)
- [Docker manual](../docker/INDEX.md)
- [SSH manual](../ssh/INDEX.md)
