---
title: "Official Documentation: Node.js, Python and Go"
domain: official-docs
tags: [node, python, go, npm, pip, uv, modules, official-docs]
symptoms:
  - "need Node, Python or Go official docs"
  - "package manager or module reference"
  - "runtime install and version managers"
risk: low
---

# Official Documentation: Node.js, Python and Go

## When to use

Official documentation for Node.js, Python and Go toolchains and their package/module ecosystems. Check the runtime version first; language and package-manager behavior changes frequently.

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

#### Node.js

| Source | URL | What it covers |
| --- | --- | --- |
| Node.js documentation | https://nodejs.org/docs/latest/api/ | Runtime APIs, CLI options and environment variables. |
| Node.js releases | https://nodejs.org/en/about/previous-releases | LTS/Current schedule and supported versions. |
| Node.js downloads | https://nodejs.org/en/download | Official installers, binaries and package-manager instructions. |
| npm documentation | https://docs.npmjs.com/ | npm CLI, package.json, lockfiles, scopes and registry config. |
| pnpm documentation | https://pnpm.io/ | Workspaces, content-addressable store, catalogs and settings. |
| Yarn documentation | https://yarnpkg.com/getting-started | Yarn Berry install, PnP and configuration. |
| TypeScript documentation | https://www.typescriptlang.org/docs/ | Compiler options, module resolution and tsconfig reference. |
| Bun documentation | https://bun.sh/docs | Runtime, package manager, bundler and test runner. |

#### Python

| Source | URL | What it covers |
| --- | --- | --- |
| Python documentation | https://docs.python.org/3/ | Language, standard library, venv and platform setup. |
| pip documentation | https://pip.pypa.io/en/stable/ | Installation, dependency resolution, configuration and troubleshooting. |
| uv documentation | https://docs.astral.sh/uv/ | Python version management, environments, projects and package installs. |
| Python Packaging User Guide | https://packaging.python.org/en/latest/ | Packaging standards, pyproject.toml and publishing. |
| Poetry documentation | https://python-poetry.org/docs/ | Project dependency management, lockfile and environments. |
| Conda documentation | https://docs.conda.io/ | Environments, channels and package resolution. |
| PyPI | https://pypi.org/ | Package metadata, release files and project pages. |

#### Go

| Source | URL | What it covers |
| --- | --- | --- |
| Go documentation | https://go.dev/doc/ | Install, tutorials, modules, diagnostics and security. |
| Go module reference | https://go.dev/ref/mod | Modules, versioning, GOPROXY, checksum database and vendoring. |
| go command reference | https://pkg.go.dev/cmd/go | All go subcommands, flags and environment variables. |
| Go diagnostics | https://go.dev/doc/diagnostics | Profiling, tracing, execution traces and debugging. |
| Go security | https://go.dev/doc/security/ | Vulnerability database, govulncheck and release policy. |
| Go toolchains | https://go.dev/doc/toolchain | GOTOOLCHAIN selection and automatic toolchain downloads. |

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

- Installing global npm packages or pip packages into system directories when the project uses a version manager or virtual environment.
- Copying Go commands from an old blog without checking `go help` or the module reference for the installed version.
- Committing registry tokens or `.env` files while configuring private packages.
- Following a `latest` documentation page for an older installed release without checking the version selector.

## Official documentation

The tables above are the official sources for this page. Start with the product's main documentation site and use its version selector or search when a link moves.

## Related pages

- [Node manual](../node/INDEX.md)
- [Python manual](../python/INDEX.md)
- [Go manual](../go/INDEX.md)
- [Dev environment manual](../dev/INDEX.md)
