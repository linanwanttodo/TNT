---
title: "Official Documentation: Standards, Security and Engineering References"
domain: official-docs
tags: [standards, security, owasp, semver, rfc, engineering, official-docs]
symptoms:
  - "engineering standards lookup"
  - "security baseline reference"
  - "semantic versioning, RFC 2119 or OWASP links"
risk: low
---

# Official Documentation: Standards, Security and Engineering References

## When to use

Standards, specifications and security guidance that the engineering manual relies on. Use these primary sources when a team decision needs a shared definition, normative requirement or security baseline.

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

#### Specifications and conventions

| Source | URL | What it covers |
| --- | --- | --- |
| RFC Editor | https://www.rfc-editor.org/ | Internet protocol specifications and errata. |
| RFC 2119 | https://www.rfc-editor.org/rfc/rfc2119 | Normative requirement keywords (MUST, SHOULD, MAY). |
| Semantic Versioning 2.0.0 | https://semver.org/ | MAJOR.MINOR.PATCH versioning rules. |
| Conventional Commits | https://www.conventionalcommits.org/en/v1.0.0/ | Commit message structure and tooling conventions. |
| Keep a Changelog | https://keepachangelog.com/en/1.1.0/ | Changelog structure and release notes practice. |
| The Twelve-Factor App | https://12factor.net/ | Configuration, logs, processes and deployment principles. |

#### Security and reliability

| Source | URL | What it covers |
| --- | --- | --- |
| OWASP Top Ten | https://owasp.org/www-project-top-ten/ | Web application security risk categories. |
| OWASP Cheat Sheet Series | https://cheatsheetseries.owasp.org/ | Implementation checklists for authentication, TLS, headers and more. |
| CWE Top 25 | https://cwe.mitre.org/top25/ | Most dangerous software weaknesses. |
| NIST SP 800-63B | https://pages.nist.gov/800-63-3/sp800-63b.html | Digital identity and authentication guidance. |
| Google SRE Book | https://sre.google/sre-book/table-of-contents/ | Reliability engineering practice and incident response. |
| Google SRE Workbook | https://sre.google/workbook/table-of-contents/ | SLOs, alerting and error-budget practice. |

#### Architecture and documentation

| Source | URL | What it covers |
| --- | --- | --- |
| Architecture Decision Records | https://adr.github.io/ | ADR formats, tooling and repository practice. |
| C4 model | https://c4model.com/ | Hierarchical architecture diagrams and notation. |
| The Documentation System (Diátaxis) | https://diataxis.fr/ | Tutorials, how-to guides, reference and explanation structure. |
| OpenAPI Specification | https://spec.openapis.org/oas/latest.html | API description format and tooling ecosystem. |
| JSON Schema | https://json-schema.org/ | Schema validation specifications and implementations. |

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

- Treating a blog summary as normative when an RFC or standard defines the exact requirement.
- Copying a security checklist without mapping it to the application, data and threat model.
- Writing ADRs without recording the rejected options, assumptions and consequences.
- Following a `latest` documentation page for an older installed release without checking the version selector.

## Official documentation

The tables above are the official sources for this page. Start with the product's main documentation site and use its version selector or search when a link moves.

## Related pages

- [Engineering manual](../engineering/INDEX.md)
- [Playbooks](../playbooks/INDEX.md)
- [Official docs index](../official-docs/INDEX.md)
