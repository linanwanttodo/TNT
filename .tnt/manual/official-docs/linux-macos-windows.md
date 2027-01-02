---
title: "Official Documentation: Linux, macOS and Windows"
domain: official-docs
tags: [linux, macos, windows, systemd, homebrew, powershell, official-docs]
symptoms:
  - "operating-system documentation lookup"
  - "need systemd, Homebrew, PowerShell or WSL reference"
  - "three-platform administration reference"
risk: low
---

# Official Documentation: Linux, macOS and Windows

## When to use

Official operating-system and platform documentation for Linux, macOS and Windows. Platform behavior differs for paths, permissions, services, package managers and process tools; always confirm the exact platform and version.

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

#### Linux

| Source | URL | What it covers |
| --- | --- | --- |
| Linux man-pages | https://www.kernel.org/doc/man-pages/ | System calls, library functions and command manuals. |
| Linux kernel documentation | https://docs.kernel.org/ | cgroups, memory, filesystems, networking and kernel parameters. |
| systemd documentation | https://systemd.io/ | Units, services, timers, journald and boot behavior. |
| Ubuntu documentation | https://documentation.ubuntu.com/ | Ubuntu server, packages, networking and security guides. |
| Debian documentation | https://www.debian.org/doc/ | Debian administration and package management manuals. |
| Fedora documentation | https://docs.fedoraproject.org/ | Fedora administration, SELinux and package tooling. |
| Arch Wiki | https://wiki.archlinux.org/ | Detailed, community-maintained Linux configuration references; verify against your distro. |

#### macOS

| Source | URL | What it covers |
| --- | --- | --- |
| Apple Developer Documentation | https://developer.apple.com/documentation/ | macOS frameworks, command-line tools and platform APIs. |
| Xcode documentation | https://developer.apple.com/xcode/ | Xcode, command-line tools and SDK requirements. |
| Apple Support | https://support.apple.com/ | Recovery, security, permissions, disk and account guidance. |
| Homebrew documentation | https://docs.brew.sh/ | Formulae, casks, services, upgrades and troubleshooting. |
| Homebrew FAQ | https://docs.brew.sh/FAQ | PATH, permissions, Apple Silicon prefixes and common failures. |

#### Windows

| Source | URL | What it covers |
| --- | --- | --- |
| Microsoft Learn Windows | https://learn.microsoft.com/en-us/windows/ | Windows administration, deployment and troubleshooting. |
| PowerShell documentation | https://learn.microsoft.com/en-us/powershell/ | Language, cmdlets, execution policy and remoting. |
| winget documentation | https://learn.microsoft.com/en-us/windows/package-manager/winget/ | Windows Package Manager install, upgrade and uninstall commands. |
| WSL documentation | https://learn.microsoft.com/en-us/windows/wsl/ | Installation, filesystem, networking and systemd support. |
| Sysinternals documentation | https://learn.microsoft.com/en-us/sysinternals/ | Process, handle, disk and network diagnostics tools. |
| Windows Server documentation | https://learn.microsoft.com/en-us/windows-server/ | Services, firewall, storage and server administration. |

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

- Applying Linux paths, signals or package commands unchanged on macOS or Windows; check the platform section before running them.
- Disabling Gatekeeper, SELinux or Windows Defender as a first fix; read the security docs and fix the signature, label or exclusion properly.
- Running an untrusted Homebrew tap or PowerShell script without checking its source and what it changes.
- Following a `latest` documentation page for an older installed release without checking the version selector.

## Official documentation

The tables above are the official sources for this page. Start with the product's main documentation site and use its version selector or search when a link moves.

## Related pages

- [Linux manual](../linux/INDEX.md)
- [macOS manual](../macos/INDEX.md)
- [Windows manual](../windows/INDEX.md)
- [Install/uninstall manual](../install-uninstall/INDEX.md)
