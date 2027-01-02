---
title: Gradle Wrapper, Daemon, Caches, Toolchains, and Offline Builds
domain: maven-gradle
tags:
- gradle
- wrapper
- daemon
- cache
- toolchains
- offline
- java
symptoms:
- Gradle daemon fails to start or runs out of memory
- Gradle wrapper downloads wrong version or checksum fails
- Gradle uses the wrong JDK or toolchain is unavailable
- Gradle build cache or dependency cache behaves unexpectedly
risk: medium
---

# Gradle Wrapper, Daemon, Caches, Toolchains, and Offline Builds

## When to use

Use this page when Gradle wrapper, daemon, JVM toolchains, dependency/build caches or offline builds fail. Check `./gradlew --version` first; the wrapper version and Java version determine behavior.

## 30-second triage

1. Run `./gradlew --version` and inspect Gradle, Launcher JVM, Daemon JVM and Kotlin versions.
2. Run with `--info` or `--stacktrace` for the first failure; use `--no-daemon` to test whether the daemon is the problem.
3. Check toolchains: `./gradlew -q javaToolchains` (when the toolchains plugin is applied) and `org.gradle.java.home` in `gradle.properties`.

## Stop the bleeding

- Do not delete the entire `~/.gradle` directory; it holds wrappers, caches and credentials. Stop daemons first (`./gradlew --stop`).
- Back up `gradle.properties` before changing JVM memory or toolchain settings.
- Do not disable wrapper checksum verification to work around a download error; fix the URL/network or checksum.

## Root cause and investigation

### Daemon JVM mismatch

`org.gradle.java.home` or `JAVA_HOME` points at an unsupported JDK; Gradle compatibility matrix matters. Check `./gradlew --version`.

### Wrapper download failure

Proxy/TLS or a moved distribution URL; `gradle-wrapper.properties` should use `https://services.gradle.org/distributions/...`. Verify checksum with `./gradlew wrapper --gradle-version <ver> --gradle-distribution-sha256-sum <sha>`.

### Toolchain not found

Gradle needs a matching JDK in toolchains; auto-provisioning may be disabled or network-blocked. Configure `org.gradle.java.installations.paths` or install the JDK.

### Cache/daemon corruption

Interrupted builds can leave locked caches; `./gradlew --stop`, then retry. Use `--refresh-dependencies` for stale modules, and `--no-build-cache` to isolate build-cache issues.

### Memory pressure

Default daemon heap may be too small or container limits too low; set `org.gradle.jvmargs=-Xmx2g -Dfile.encoding=UTF-8` and ensure container memory headroom.

## Solutions

### Safe default

- Use the wrapper everywhere: `./gradlew` on Unix, `gradlew.bat` on Windows. Regenerate with `gradle wrapper --gradle-version 9.x --distribution-type bin`.
- Set explicit toolchain in `build.gradle.kts`:
```kotlin
java {
  toolchain { languageVersion.set(JavaLanguageVersion.of(21)) }
}
```

- Inspect and stop daemons: `./gradlew --status` then `./gradlew --stop`.
- Configure daemon memory in `gradle.properties` (use a value appropriate to the host/container): `org.gradle.jvmargs=-Xmx2g -Dfile.encoding=UTF-8`.
- For offline builds: warm the cache online, then run `./gradlew --offline build`; verify all plugins/dependencies are cached.
### Alternatives and trade-offs

- `--no-daemon` is useful for debugging or CI containers but slower; CI can use `--daemon` with a persistent Gradle home cache.
- Configuration cache (`--configuration-cache`) speeds repeat builds but exposes unsupported plugin tasks; test before enabling in CI.
- Build cache (`--build-cache`) can be local or remote; remote caches need credentials and trust configuration.

## Verify the fix

- `./gradlew --version` shows the expected Gradle and JVM.
- `./gradlew build` succeeds with the intended toolchain; `./gradlew -q javaToolchains` shows it detected.
- `./gradlew --offline build` succeeds if offline mode is required.

## Rollback and aftercare

- Restore `gradle.properties` and wrapper files from version control; run `./gradlew --stop` before retrying.
- If a toolchain was changed, restore the previous JDK path and run `./gradlew --version` again.
- Clear only the failing cache entry or run with `--refresh-dependencies` after rollback.

## Common mistakes

- Deleting `~/.gradle` wholesale and losing wrapper distributions/credentials.
- Mixing system Gradle with the wrapper; always use `./gradlew`.
- Setting `org.gradle.java.home` to a JDK unsupported by the Gradle version.
- Ignoring container memory limits and blaming the build.

## Official documentation

- [Gradle user guide](https://docs.gradle.org/current/userguide/userguide.html) — daemon, wrapper, caching and toolchains.
- [Gradle compatibility matrix](https://docs.gradle.org/current/userguide/compatibility.html) — supported JVM and Kotlin versions.
- [Gradle wrapper](https://docs.gradle.org/current/userguide/gradle_wrapper.html) — wrapper generation and verification.
- [Gradle toolchains](https://docs.gradle.org/current/userguide/toolchains.html) — toolchain configuration and auto-detection.

## Related pages

- [Gradle dependencies](./gradle-dependencies-and-multiproject.md)
- [JDK manual](../jdk/INDEX.md)
- [Maven/Gradle index](../maven-gradle/INDEX.md)
