---
title: 'Maven and Gradle in CI: Caching, Parallelism, Reproducibility, and Common Errors'
domain: maven-gradle
tags:
- maven
- gradle
- ci
- cache
- performance
- reproducible
- errors
symptoms:
- CI builds are slow or download dependencies every run
- build passes locally but fails in CI
- Maven or Gradle fails with memory, lock or daemon errors in containers
- need reproducible builds and dependency caching guidance
risk: medium
---

# Maven and Gradle in CI: Caching, Parallelism, Reproducibility, and Common Errors

## When to use

Use this page to speed up Maven/Gradle CI builds, make them reproducible, and troubleshoot CI-only failures such as memory limits, cache misses, lock contention and JDK mismatch.

## 30-second triage

1. Compare local and CI versions: `./mvnw -v` or `./gradlew --version`, plus `java -version`.
2. Capture the failing task/phase with timings: Maven `-Dstyle.color=never` and Gradle `--profile`; inspect cache hit logs.
3. Check container memory/CPU limits and whether the build runs with a read-only home or missing cache directories.

## Stop the bleeding

- Do not cache credentials, `~/.m2/settings.xml` secrets or private keys in CI caches.
- Do not disable tests or verification to make CI green; fix the environment or test isolation.
- Pin tool versions before changing cache keys; mismatched keys cause slow or corrupt restores.

## Root cause and investigation

### Missing or miskeyed cache

Cache `~/.m2/repository` for Maven and `~/.gradle/caches` + wrapper for Gradle; include the lockfile/build files in the cache key.

### Daemon/container memory

Gradle daemon or Maven fork can exceed container limits; set `org.gradle.jvmargs`, `MAVEN_OPTS`, and surefire/failsafe forkCount appropriately.

### Parallel build races

Maven `-T` and Gradle `--parallel` require thread-safe plugins and isolated output dirs; flaky CI may be a race.

### JDK mismatch

CI may default to a different JDK than local; configure `JAVA_HOME`/toolchains explicitly and verify with `-v`.

### Reproducibility gaps

Timestamps, absolute paths, dependency ranges/snapshots and untracked generated files make outputs differ. Pin versions and use `SOURCE_DATE_EPOCH` where supported.

## Solutions

### Safe default

- Use the wrapper in CI (`./mvnw` / `./gradlew`), pin JDK via setup action or toolchain, and cache the dependency directory with a key that includes build files.
- Gradle CI baseline: `./gradlew --no-daemon --stacktrace build` (or `--daemon` with persistent cache) plus `--configuration-cache` only after verifying plugin compatibility.
- Maven CI baseline: `./mvnw -B -ntp clean verify` with `MAVEN_OPTS` sized to the runner and a `settings.xml` supplied via CI secrets/mirror.
- Keep `-DskipTests` out of release jobs; run unit/integration tests and archive test reports on failure.
- For reproducible Maven artifacts, set `project.build.outputTimestamp`; for Gradle, configure `AbstractArchiveTask` preserve timestamps and reproducible file order.
### Alternatives and trade-offs

- Remote Gradle build cache or Maven repository manager (Nexus/Artifactory) speeds multi-job CI; secure credentials and avoid caching untrusted artifacts.
- Test splitting across CI jobs improves wall time but requires isolated caches/ports; avoid parallel jobs writing the same local repository.
- Docker-based build images pin the toolchain but add image build/update overhead; keep the image versioned.

## Verify the fix

- CI logs show the intended Maven/Gradle and Java versions.
- Cache restore hits on repeat runs; build time improves without stale artifacts.
- `clean verify`/`clean build` passes in CI and produces reproducible artifacts (compare checksums across two clean runs).

## Rollback and aftercare

- Restore the previous CI config/cache key and rerun; clear the cache if it is corrupt.
- Revert toolchain/plugin version bumps if they introduced failures.
- Keep the failing CI log and environment details in the ticket for follow-up.

## Common mistakes

- Caching secrets or private settings.xml in a shared cache.
- Using a broad cache key that restores incompatible dependency caches after upgrades.
- Assuming `-DskipTests` is acceptable for release verification.
- Running parallel builds with plugins that share output directories.

## Official documentation

- [Maven CI guides](https://maven.apache.org/guides/) — build configuration and reproducible output guidance.
- [Gradle CI setup](https://docs.gradle.org/current/userguide/ci.html) — CI configuration, caching and daemon guidance.
- [Gradle build cache](https://docs.gradle.org/current/userguide/build_cache.html) — local/remote build cache setup.
- [Maven reproducible builds](https://maven.apache.org/guides/mini/guide-reproducible-builds.html) — outputTimestamp and reproducibility settings.

## Related pages

- [Maven lifecycle and wrapper](./maven-build-lifecycle-plugins-wrapper.md)
- [Gradle wrapper and daemon](./gradle-wrapper-daemon-cache-toolchains.md)
- [Engineering manual](../engineering/INDEX.md)
