---
title: "Official Documentation Index"
domain: official-docs
tags: [official-docs, index, references, standards, security]
symptoms:
  - "find official documentation for a tool or platform"
  - "verify a command or configuration against the vendor docs"
risk: low
---

# Official Documentation Index

Curated official documentation links for every domain of the TNT engineering manual. These pages summarize what each source covers and when to consult it; they link to the publishers instead of copying long passages. Always match the documentation version to the installed tool version.

## Pages

| Page | Title | Use when / symptoms |
| --- | --- | --- |
| [git-docker-ssh](./git-docker-ssh.md) | Official Documentation: Git, Docker and SSH | need the canonical Git/Docker/OpenSSH documentation; a blog command disagrees with the official manual |
| [linux-macos-windows](./linux-macos-windows.md) | Official Documentation: Linux, macOS and Windows | operating-system documentation lookup; need systemd, Homebrew, PowerShell or WSL reference |
| [jvm-build-ides](./jvm-build-ides.md) | Official Documentation: JDK, Maven, Gradle and IDEs | need JDK, Maven, Gradle or IDEA documentation; build tool flags or compatibility matrix |
| [node-python-go](./node-python-go.md) | Official Documentation: Node.js, Python and Go | need Node, Python or Go official docs; package manager or module reference |
| [databases-networking](./databases-networking.md) | Official Documentation: Databases, Networking and Web Servers | database documentation lookup; DNS, HTTP, TLS or firewall reference |
| [deploy-ops](./deploy-ops.md) | Official Documentation: Deployment and Operations | deployment and operations documentation lookup; systemd, monitoring or backup reference |
| [learning-and-standards](./learning-and-standards.md) | Official Documentation: Standards, Security and Engineering References | engineering standards lookup; security baseline reference |

## Symptoms and keywords

- official docs, vendor documentation, manual, reference, versioned docs, release notes
- Git docs, Pro Git, Docker docs, Compose docs, OpenSSH man pages
- Linux man pages, systemd docs, Ubuntu/Debian/Fedora docs, Apple developer docs, Homebrew docs, Microsoft Learn, PowerShell, winget, WSL
- JDK docs, OpenJDK, Maven guides, Gradle user guide, IntelliJ IDEA help, VS Code docs
- Node.js docs, npm docs, pnpm docs, Python docs, pip docs, uv docs, Go docs, Go module reference
- PostgreSQL docs, MySQL docs, Redis docs, SQLite docs, RFC Editor, curl docs, OpenSSL docs, Nginx/Apache/Caddy docs
- systemd, Docker Compose, GitHub Actions, GitLab CI, Prometheus, Grafana, SRE Book, restic, OWASP
- 官方文档, 官网, 版本说明, 参考手册, 规范, 标准

## How to use these references

1. Confirm the installed version first.
2. Open the matching page above and choose the versioned official link.
3. Compare the command, flag or configuration with your local `--help` or config test.
4. Record the source URL and version in your change note or ADR.

## Related pages

- [Manual root index](../INDEX.md)
- [How to use the manual](../00-how-to-use.md)
