---
title: Gradle Dependency Conflicts, Cache and Wrapper
domain: jdk
tags: [gradle, gradlew, wrapper, dependency-insight, cache, daemon, toolchain, conflict, jvmargs]
symptoms:
  - "Could not resolve all files for configuration ':compileClasspath'"
  - "Could not find org.example:foo:1.2.3"
  - "Unsupported class file major version 69"
  - "Could not determine java version from '25'"
  - "No matching toolchains found for requested specification"
  - "Timeout waiting to lock"
  - "Gradle daemon keeps old JVM or stale cache"
  - "Gradle 依赖冲突 / gradlew 下载失败 / Gradle JDK 不兼容"
risk: medium
---

# Gradle Dependency Conflicts, Cache and Wrapper

## When to use

Use this page when Gradle picks an unexpected dependency version, fails to resolve or download artifacts, keeps a stale daemon or cache, or breaks after a JDK upgrade. It covers the `dependencies` and `dependencyInsight` reports, version constraints and exclusions, wrapper pinning with checksum verification, toolchain detection, and safe cache/daemon repairs. Examples use the Gradle 9.x line (9.9.4 was current in December 2026); the same commands work on 8.14.x with the compatibility differences noted below.

## 30-second triage

1. Identify the Gradle and JVM in use, and inspect the wrapper pin:

   ```sh
   ./gradlew --version 2>/dev/null || gradle --version
   cat gradle/wrapper/gradle-wrapper.properties 2>/dev/null
   ```

   Healthy: the Gradle version, launcher JVM, and `distributionUrl` match what the project expects. If the wrapper is missing, the project may intentionally rely on a system Gradle; check the README before generating one.

2. Ask Gradle who wins a dependency and why:

   ```sh
   ./gradlew -q dependencies --configuration runtimeClasspath > /tmp/gradle-deps.txt
   ./gradlew dependencyInsight --dependency jackson-databind --configuration runtimeClasspath
   ```

   Replace `jackson-databind` with the artifact you are investigating.

   Healthy: `dependencyInsight` shows one selected version with a clear `Selection reasons` section (for example `By conflict resolution` or `By constraint`). `->` in the tree marks the version that was selected, and `FAILED` marks an unresolved dependency.

3. Decide the branch:

   - Download/network failure (`Could not get resource`, `PKIX path building failed`) → network, proxy, or truststore.
   - Wrong version selected at runtime (`NoSuchMethodError`, `NoClassDefFoundError`) → conflict resolution section.
   - `Unsupported class file major version` or `Could not determine java version` → Gradle/JDK compatibility.
   - `No matching toolchains found` → toolchain section.
   - `Timeout waiting to lock` → daemon/cache section.

## Stop the bleeding

- Capture the real error with `./gradlew <task> --stacktrace` (add `--info` for download and configuration details; logs can be long and may contain internal repository URLs).
- Do not delete all of `~/.gradle`. It holds wrapper distributions, dependency caches, and daemon data; deleting it forces a complete re-download and may break offline builds.
- Stop stale daemons before changing JVM arguments or deleting locks: `./gradlew --stop`.
- Back up build files before editing: `cp build.gradle.kts /tmp/build.gradle.kts.bak.$(date +%F)` and `cp gradle.properties /tmp/gradle.properties.bak.$(date +%F)`.
- Do not disable TLS verification or add `--insecure` repository tricks for corporate proxies; fix the truststore (see the TLS page).

## Root cause and investigation

**Conflict resolution and variant selection.** By default Gradle resolves version conflicts by choosing the highest version. Constraints, platforms/BOMs, `force`, and strict versions change that. A second class of failure is variant matching: a library compiled for Java 21 declares `org.gradle.jvm.version=21`, and a consumer targeting Java 17 fails with a message starting `Incompatible because this component declares ... and the consumer needed ...`. The fix is to align toolchains or pick a library version built for your target.

`dependencyInsight` explains each selection:

```sh
./gradlew dependencyInsight --dependency jackson-databind --configuration runtimeClasspath
```

Read from the requested version down through the `Selection reasons` list: `Was requested by ...`, `By conflict resolution`, `By constraint`, `By rule`, or `Selected by rule`. The `dependencies` report annotates nodes with `(n)` (not resolved), `(c)` (constraint), `(*)` (subtree already shown), and `->` (version selected).

**Caches, metadata, and daemons.** Downloaded modules live under `~/.gradle/caches/modules-2/files-2.1/GROUP/ARTIFACT/VERSION/`. Gradle also caches resolved metadata and build state. `--refresh-dependencies` re-checks remote metadata and missing artifacts; `--offline` forbids network access and fails if anything is missing. The project-local `.gradle/` directory stores task history and caches for that checkout; it can be deleted safely when Gradle is not running. Daemon logs are under `~/.gradle/daemon/VERSION/daemon-*.log`. `Timeout waiting to lock` means another Gradle process (or a stuck daemon) holds a cache lock; check `ps -ef | grep -i gradle`, then `./gradlew --stop`.

**JVM arguments and proxies.** `org.gradle.jvmargs` in `gradle.properties` configures the build daemon (heap, encoding, truststore). `GRADLE_OPTS` and `JAVA_OPTS` affect the launcher process, including the wrapper's distribution download. Proxy settings use `systemProp.http.proxyHost`, `systemProp.https.proxyHost`, `systemProp.https.proxyPort`, and `systemProp.http.nonProxyHosts`. Init scripts under `~/.gradle/init.gradle` or `~/.gradle/init.d/` can inject repositories, mirrors, or resolution rules; check them when a build behaves differently on one machine.

**Gradle and JDK compatibility.** Gradle 9.9.x runs on JVM 17 through 27; JVM 28+ is not supported. The minimum Gradle version for running on a given JDK is:

| Running on JDK | 17 | 21 | 24 | 25 | 26 | 27 |
| --- | --- | --- | --- | --- | --- | --- |
| Minimum Gradle | 7.3 | 8.5 | 8.14 | 9.1 | 9.4 | 9.8 |

Gradle 8.14.x supports running on up to JDK 24, not 25. Toolchains decouple the JDK used to run Gradle from the JDK used to compile and test, so a Gradle 9.9.4 launcher on JDK 25 can still compile with a JDK 21 toolchain.

**Wrapper distribution.** `gradle/wrapper/gradle-wrapper.properties` pins `distributionUrl` (for example `https\://services.gradle.org/distributions/gradle-9.9.4-bin.zip`) and optionally `distributionSha256Sum`. The wrapper caches distributions under `~/.gradle/wrapper/dists`. Without a checksum, a tampered or truncated download may go unnoticed; a checksum mismatch fails the build immediately. Use `-bin` unless you need sources and docs (`-all`).

## Solutions

### Safe default

1. Inspect and pin a dependency with a platform/BOM or constraint. Kotlin DSL:

   ```kotlin
   dependencies {
       implementation(platform("com.fasterxml.jackson:jackson-bom:2.18.2"))
       implementation("com.fasterxml.jackson.core:jackson-databind")
   }
   ```

   Groovy DSL alternative when only one artifact needs forcing:

   ```groovy
   configurations.all {
       resolutionStrategy {
           force 'com.fasterxml.jackson.core:jackson-databind:2.18.2'
       }
   }
   ```

   Prefer a BOM or constraints over `force`; `force` hides conflicts instead of explaining them. Use `enforcedPlatform(...)` only when you intentionally want to reject any override.

2. Exclude an unwanted transitive dependency at the declaration site:

   ```kotlin
   implementation("com.example:foo:1.2.3") {
       exclude(group = "commons-logging", module = "commons-logging")
   }
   ```

3. Refresh or isolate caches:

   ```sh
   ./gradlew --refresh-dependencies build
   ./gradlew --offline build
   ```

   For a clean-room test that leaves your real cache untouched:

   ```sh
   GRADLE_USER_HOME=/tmp/gradle-home ./gradlew -B build
   ```

   To repair one artifact, remove only its version directory under `~/.gradle/caches/modules-2/files-2.1/GROUP/ARTIFACT/VERSION/`, then run `./gradlew --refresh-dependencies build`. **DANGER**: this forces a re-download and fails if you are offline; never delete the whole cache as a first step.

4. Update and lock the wrapper:

   ```sh
   SHA=$(curl -fsSL https://services.gradle.org/distributions/gradle-9.9.4-bin.zip.sha256)
   ./gradlew wrapper --gradle-version 9.9.4 --distribution-type bin \
     --gradle-distribution-sha256-sum "$SHA"
   ./gradlew wrapper --gradle-version 9.9.4
   cat gradle/wrapper/gradle-wrapper.properties
   ```

   Running the wrapper task twice matches the instructions on gradle.org/releases and updates both the properties and the wrapper scripts/JAR. Commit `gradlew`, `gradlew.bat`, `gradle/wrapper/gradle-wrapper.jar`, and `gradle/wrapper/gradle-wrapper.properties`. Verify the checksum line is present in the properties file.

5. Configure a toolchain so the compile JDK is explicit, and check what Gradle detects:

   ```kotlin
   java {
       toolchain { languageVersion = JavaLanguageVersion.of(21) }
   }
   ```

   ```sh
   ./gradlew -q javaToolchains
   ```

   If a JDK is installed in a non-standard location, list it explicitly in `gradle.properties`:

   ```properties
   org.gradle.java.installations.paths=/usr/lib/jvm/java-21-openjdk-amd64,/opt/jdk-21
   ```

   In restricted networks disable auto-download (`org.gradle.java.installations.auto-download=false`) and install the required JDK on the machine. Auto-provisioning otherwise requires configuring a toolchain download repository (for example the Foojay resolver plugin) in `settings.gradle.kts`.

6. Recover from daemon and lock problems:

   ```sh
   ./gradlew --stop
   ps -ef | grep -i gradle | grep -v grep
   ./gradlew --no-daemon -B build
   ```

   If the project-local `.gradle/` is corrupt, stop daemons and remove only that directory (`rm -rf .gradle`; generated project state only, it regenerates on the next build — make sure no Gradle process is running first).

### Alternatives and trade-offs

- **Constraints / platforms**: declarative and reviewable; best for multi-module builds. `enforcedPlatform` is stricter but can break libraries that legitimately need a newer patch.
- **`resolutionStrategy.force` / `eachDependency`**: quick and global, but can mask incompatible APIs and make builds harder to reason about. Keep it documented and temporary.
- **Dependency locking**: add `dependencyLocking { lockAllConfigurations() }` and generate `gradle.lockfile` with `./gradlew dependencies --write-locks`. Reproducible builds, at the cost of re-locking whenever dependencies change.
- **Version catalogs** (`gradle/libs.versions.toml`): central version declarations for the build; they do not resolve conflicts themselves but make upgrades one-line changes.
- **Gradle 8.14.9 maintenance line**: choose it if you must stay on JDK 24 or older plugins; it will not run on JDK 25. Gradle 9 requires JDK 17+ to run.
- **`--no-daemon`**: useful for CI or debugging stale daemon state, slower for repeated local builds.
- **`--offline` / isolated `GRADLE_USER_HOME`**: deterministic CI and clean-room diagnosis; requires a populated cache or network access respectively.

## Verify the fix

```sh
./gradlew --version
./gradlew -q javaToolchains
./gradlew dependencyInsight --dependency jackson-databind --configuration runtimeClasspath
./gradlew -B build
./gradlew --offline -B build
cat gradle/wrapper/gradle-wrapper.properties
```

Passing result: `--version` shows the pinned Gradle and expected JVM; `javaToolchains` lists the required JDK; `dependencyInsight` shows a single selected version with an understandable reason; online and offline builds pass; `gradle-wrapper.properties` contains the expected `distributionUrl` and `distributionSha256Sum`. For runtime conflicts, run the application and exercise the code path that failed.

## Rollback and aftercare

- Restore wrapper files from version control (`git restore gradlew gradlew.bat gradle/wrapper`) and revert `build.gradle.kts`, `settings.gradle.kts`, or `gradle.properties` changes; then run `./gradlew --stop` and rebuild.
- If you deleted cached artifacts, rerun with `--refresh-dependencies` while online; verify with `--offline` afterward.
- If a toolchain path or `org.gradle.jvmargs` change broke the daemon, remove the property and run `./gradlew --stop`.
- Aftercare: commit the wrapper with its checksum, keep `org.gradle.jvmargs` in project `gradle.properties` (no secrets), document required JDKs, and avoid machine-specific paths in committed files.

## Common mistakes

- Deleting all of `~/.gradle` to "fix" a cache issue; you lose wrapper distributions and trigger a full re-download.
- Running system `gradle` instead of `./gradlew`, so local and CI versions diverge.
- Updating `distributionUrl` by hand without updating the checksum, or writing a checksum for `-bin` while downloading `-all`.
- Running Gradle 8.x on JDK 25 (`Unsupported class file major version 69`); upgrade the wrapper or run Gradle on JDK 21.
- Setting `JAVA_HOME` for the whole machine when only the compile toolchain needed to change.
- Adding `force` for every conflicting dependency instead of finding the path with `dependencyInsight`.
- Ignoring `--stacktrace` and guessing from the single summary line.
- Deleting lock files while another Gradle process is still running; stop daemons first.
- Putting proxy credentials or truststore passwords in a committed `gradle.properties`.

## Official documentation

- [Oracle JDK documentation](https://docs.oracle.com/en/java/javase/) — official JDK tool guides and release notes.
- [OpenJDK](https://openjdk.org/) — OpenJDK projects, JEPs and release information.
- [Maven guides](https://maven.apache.org/guides/) — official Maven dependency, plugin and build guides.
- [Gradle user guide](https://docs.gradle.org/current/userguide/userguide.html) — official Gradle build, dependency and toolchain reference.

## Related pages

- [Install and Switch JDKs](./jdk-install-and-switch.md)
- [Maven Dependency Conflicts, Cache and Wrapper](./maven-dependency-conflicts-cache-wrapper.md)
- [TLS, Truststores and Certificate Errors](./tls-truststore-cert-errors.md)
- [JVM Memory, GC and Diagnostics](./jvm-memory-gc-diagnostics.md)
