---
title: "Official Documentation: Databases, Networking and Web Servers"
domain: official-docs
tags: [postgresql, mysql, redis, sqlite, networking, nginx, tls, official-docs]
symptoms:
  - "database documentation lookup"
  - "DNS, HTTP, TLS or firewall reference"
  - "Nginx, Apache or Caddy official docs"
risk: low
---

# Official Documentation: Databases, Networking and Web Servers

## When to use

Official references for relational/Redis databases, network protocols, TLS tooling and web servers. Verify server versions and protocol details before applying changes to production.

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

#### Databases

| Source | URL | What it covers |
| --- | --- | --- |
| PostgreSQL documentation | https://www.postgresql.org/docs/ | SQL, configuration, roles, backups, replication and locking. |
| PostgreSQL current version | https://www.postgresql.org/docs/current/ | Latest supported release documentation. |
| MySQL documentation | https://dev.mysql.com/doc/ | MySQL server, client, replication, security and upgrades. |
| MySQL 8.4 reference | https://dev.mysql.com/doc/refman/8.4/en/ | LTS reference manual with removed/changed features. |
| Redis documentation | https://redis.io/docs/latest/ | Commands, persistence, replication, memory and security. |
| SQLite documentation | https://sqlite.org/docs.html | SQL syntax, pragmas, backup and concurrency. |

#### Network protocols and TLS

| Source | URL | What it covers |
| --- | --- | --- |
| RFC Editor | https://www.rfc-editor.org/ | Authoritative protocol specifications and errata. |
| RFC 9110 HTTP Semantics | https://www.rfc-editor.org/rfc/rfc9110 | HTTP methods, status codes, headers and semantics. |
| curl documentation | https://curl.se/docs/ | curl options, exit codes, protocols and TLS behavior. |
| OpenSSL documentation | https://docs.openssl.org/ | openssl CLI, certificates, verification and TLS configuration. |
| Mozilla SSL Configuration Generator | https://ssl-config.mozilla.org/ | TLS configuration templates for common servers. |

#### Web servers and proxies

| Source | URL | What it covers |
| --- | --- | --- |
| Nginx documentation | https://nginx.org/en/docs/ | Directives, modules, reverse proxy, TLS and rate limiting. |
| Apache HTTP Server documentation | https://httpd.apache.org/docs/ | Modules, virtual hosts, rewrite and TLS configuration. |
| Caddy documentation | https://caddyserver.com/docs/ | Caddyfile, automatic HTTPS and reverse proxy. |
| Certbot documentation | https://certbot.eff.org/docs/ | ACME certificate issuance, renewal and hooks. |
| HAProxy documentation | https://docs.haproxy.org/ | Proxy configuration, health checks and load balancing. |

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

- Running a destructive SQL command from an outdated tutorial without checking the current version reference and taking a backup.
- Disabling TLS verification or setting `sslverify false` globally instead of fixing the trust chain.
- Changing firewall rules over the only remote session without a rollback path or out-of-band console.
- Following a `latest` documentation page for an older installed release without checking the version selector.

## Official documentation

The tables above are the official sources for this page. Start with the product's main documentation site and use its version selector or search when a link moves.

## Related pages

- [Data manual](../data/INDEX.md)
- [Networking manual](../network/INDEX.md)
- [Deployment manual](../deploy/INDEX.md)
