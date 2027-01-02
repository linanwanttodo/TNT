---
title: "Official Documentation: JDK, Maven, Gradle and IDEs"
domain: official-docs
tags: [jdk, maven, gradle, intellij, vscode, official-docs]
symptoms:
  - "need JDK, Maven, Gradle or IDEA documentation"
  - "build tool flags or compatibility matrix"
  - "IDE sync or debugger reference"
risk: low
---

# Official Documentation: JDK, Maven, Gradle and IDEs

## When to use

Official references for the JVM, Java build tools and popular IDEs. Use the versioned documentation that matches the installed JDK, Maven/Gradle and IDE release; compatibility matrices change between majors.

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

#### JDK and JVM

| Source | URL | What it covers |
| --- | --- | --- |
| Oracle JDK documentation | https://docs.oracle.com/en/java/javase/ | Versioned JDK tool guides, release notes and migration guides. |
| OpenJDK | https://openjdk.org/ | OpenJDK projects, JEPs, release cadence and source. |
| JDK tools reference | https://docs.oracle.com/en/java/javase/21/docs/specs/man/ | java, javac, jar, jcmd, jstack, jmap and keytool manuals. |
| Java SE specifications | https://docs.oracle.com/javase/specs/ | Language, VM and API specifications. |
| JDK security guide | https://docs.oracle.com/en/java/javase/21/security/ | TLS, trust stores, providers and security hardening. |

#### Maven

| Source | URL | What it covers |
| --- | --- | --- |
| Maven guides | https://maven.apache.org/guides/ | Dependency mechanism, plugin development and build lifecycle. |
| Maven POM reference | https://maven.apache.org/pom.html | POM structure, inheritance and properties. |
| Maven settings reference | https://maven.apache.org/settings.html | settings.xml mirrors, servers, proxies and profiles. |
| Maven dependency plugin | https://maven.apache.org/plugins/maven-dependency-plugin/ | dependency:tree, analyze and copy-dependencies. |
| Maven Wrapper | https://maven.apache.org/wrapper/ | Wrapper generation, distribution URL and verification. |

#### Gradle

| Source | URL | What it covers |
| --- | --- | --- |
| Gradle user guide | https://docs.gradle.org/current/userguide/userguide.html | Build lifecycle, dependency management, toolchains and caching. |
| Gradle DSL reference | https://docs.gradle.org/current/dsl/ | Build script API and task types. |
| Gradle compatibility matrix | https://docs.gradle.org/current/userguide/compatibility.html | Supported JVM, Kotlin and Android plugin versions. |
| Gradle wrapper | https://docs.gradle.org/current/userguide/gradle_wrapper.html | Wrapper generation and checksum verification. |
| Gradle dependency management | https://docs.gradle.org/current/userguide/dependency_management.html | Configurations, platforms, constraints and conflict resolution. |

#### IDEs

| Source | URL | What it covers |
| --- | --- | --- |
| IntelliJ IDEA documentation | https://www.jetbrains.com/help/idea/ | Project SDKs, Maven/Gradle sync, indexes, caches, debugger and plugins. |
| IntelliJ IDEA JVM memory | https://www.jetbrains.com/help/idea/increasing-memory-heap.html | Heap size and performance tuning. |
| VS Code documentation | https://code.visualstudio.com/docs | Extensions, tasks, debugging, Remote SSH/Containers/WSL and settings sync. |
| VS Code Remote Development | https://code.visualstudio.com/docs/remote/remote-overview | Remote SSH, containers and WSL workflows. |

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

- Mixing a Gradle version with an unsupported JDK; check the compatibility matrix before changing either.
- Pasting repository credentials into a committed settings.xml or build file; use per-user settings or CI secrets.
- Invalidating IDE caches repeatedly without checking the project SDK and build-tool sync logs.
- Following a `latest` documentation page for an older installed release without checking the version selector.

## Official documentation

The tables above are the official sources for this page. Start with the product's main documentation site and use its version selector or search when a link moves.

## Related pages

- [JDK manual](../jdk/INDEX.md)
- [Maven/Gradle manual](../maven-gradle/INDEX.md)
- [IDE manual](../ide/INDEX.md)
