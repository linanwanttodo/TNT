---
title: Maven Build Lifecycle, Plugins, Profiles, Wrapper, and Multi-Module Builds
domain: maven-gradle
tags:
- maven
- lifecycle
- plugins
- profiles
- wrapper
- multi-module
- toolchains
symptoms:
- Maven runs the wrong plugin version or skips tests unexpectedly
- multi-module build fails in reactor order or cannot find sibling module
- wrapper downloads wrong Maven version or fails checksum
- profile activates on the wrong OS/JDK or properties do not apply
risk: medium
---

# Maven Build Lifecycle, Plugins, Profiles, Wrapper, and Multi-Module Builds

## When to use

Use this page to understand Maven phases/plugins, pin Maven with the wrapper, configure profiles/toolchains, or debug multi-module reactor builds.

## 30-second triage

1. Run `mvn -v` and `./mvnw -v` to compare wrapper vs system Maven and Java.
2. Inspect active profiles and properties: `mvn help:active-profiles` and `mvn help:evaluate -Dexpression=java.version -q -DforceStdout`.
3. Run the failing module alone with `-pl module -am` and capture the first `ERROR` line; use `-e` only when the summary is insufficient.

## Stop the bleeding

- Do not edit the shared parent POM to fix one module before checking module-specific overrides.
- Keep a backup or commit checkpoint before changing wrapper distribution URLs or plugin versions.
- Avoid running `mvn release:prepare`/`release:perform` on an unclean tree or without repository credentials configured.

## Root cause and investigation

### Plugin version drift

Unversioned plugins inherit defaults that vary across Maven versions; pin plugin versions in `<pluginManagement>` or `<build><plugins>`.

### Surefire vs Failsafe

`mvn test` runs surefire unit tests; integration tests bound to `verify` use failsafe. Skipped tests often come from `-DskipTests`, `maven.test.skip`, or profile settings.

### Reactor resolution

Sibling modules resolve from the reactor when included; running a single module without `-am` may resolve an old snapshot from the local repository.

### Profile activation

Profiles activate by property, JDK, OS or file; use `mvn help:active-profiles` rather than guessing. Explicit `-P` overrides activation.

### Wrapper distribution URL

The wrapper downloads Maven from `distributionUrl`; a wrong URL, proxy or checksum causes failures. Verify with `./mvnw -v` and check `.mvn/wrapper/maven-wrapper.properties`.

## Solutions

### Safe default

- Pin Maven in the repo with `mvn wrapper:wrapper -Dmaven=3.9.12` and commit `.mvn/wrapper/` + `mvnw`/`mvnw.cmd`; run builds with `./mvnw` (Windows `mvnw.cmd`).
- Pin key plugins in the parent POM: compiler, surefire, failsafe, jar and enforcer; align with the JDK via `<maven.compiler.release>`.
- For multi-module builds run `./mvnw -pl service-api -am clean verify` to build dependencies, and `./mvnw clean verify` for the full reactor.
- Use `toolchains.xml` when CI has multiple JDKs: configure `<toolchain><type>jdk</type>` and select with `maven-toolchains-plugin`.
### Alternatives and trade-offs

- `-T 4` parallel builds speed up independent modules; ensure plugins are thread-safe and memory limits are adequate.
- `-DskipTests` compiles tests but skips execution; `-Dmaven.test.skip=true` skips compilation too. Use only for quick checks, never as release proof.
- A dedicated release profile can attach sources/javadoc and sign artifacts; keep release settings out of local default builds.

## Verify the fix

- `./mvnw -v` reports the expected Maven and Java versions.
- `./mvnw help:active-profiles` lists the intended profile.
- `./mvnw clean verify` runs unit and integration tests and produces expected artifacts in `target/`.
- For a single module, `-pl <module> -am` succeeds without stale snapshot resolution.

## Rollback and aftercare

- Revert POM/plugin/profile edits and wrapper changes; delete partial `target/` only if needed.
- If wrapper files changed, restore `.mvn/wrapper/maven-wrapper.properties` and re-run `./mvnw -v`.
- Re-run the full reactor build to confirm the rollback.

## Common mistakes

- Leaving plugin versions unmanaged so different Maven versions behave differently.
- Using `maven.test.skip` and believing tests passed.
- Running `mvn release` with uncommitted changes or missing repository credentials.
- Forgetting `-am` when building one module and resolving stale snapshots from `~/.m2`.

## Official documentation

- [Maven lifecycle reference](https://maven.apache.org/guides/introduction/introduction-to-the-lifecycle.html) — phases and plugin bindings.
- [Maven profiles](https://maven.apache.org/guides/introduction/introduction-to-profiles.html) — activation and property overrides.
- [Maven Wrapper](https://maven.apache.org/wrapper/) — wrapper generation and distribution configuration.
- [Maven toolchains](https://maven.apache.org/guides/mini/guide-using-toolchains.html) — selecting JDKs in multi-JDK environments.

## Related pages

- [Maven settings](./maven-settings-mirrors-proxies-auth.md)
- [CI and performance](./maven-gradle-ci-performance-errors.md)
- [JDK manual](../jdk/INDEX.md)
