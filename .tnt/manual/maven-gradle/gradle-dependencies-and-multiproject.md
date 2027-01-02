---
title: Gradle Dependencies, Conflicts, Version Catalogs, and Multi-Project Builds
domain: maven-gradle
tags:
- gradle
- dependencies
- conflict
- dependencyInsight
- catalog
- multi-project
- publishing
symptoms:
- Gradle resolves unexpected dependency versions
- duplicate classes or NoSuchMethodError in a Gradle app
- version catalog or platform/BOM not applied
- multi-project build cannot find a sibling project or task
risk: medium
---

# Gradle Dependencies, Conflicts, Version Catalogs, and Multi-Project Builds

## When to use

Use this page when Gradle dependency resolution or multi-project structure misbehaves: conflicting versions, missing transitive dependencies, version catalog issues, composite builds or publishing.

## 30-second triage

1. Inspect a dependency: `./gradlew dependencyInsight --dependency <name> --configuration runtimeClasspath`.
2. List the dependency graph: `./gradlew dependencies --configuration runtimeClasspath` (or `testRuntimeClasspath`).
3. Check project layout and settings: `./gradlew projects` and inspect `settings.gradle.kts` includes.

## Stop the bleeding

- Capture the dependencyInsight output before changing constraints or versions.
- Do not use `force` everywhere; it hides the reason a version was selected.
- Avoid editing multiple subproject build files at once; isolate the failing configuration.

## Root cause and investigation

### Highest-version default

Gradle selects the highest version by default; a transitive dependency can win. Use constraints/platforms or explicit dependency declarations to control it.

### Platform/BOM not applied

A platform must be added to a configuration: `implementation(platform("group:bom:version"))` or `enforcedPlatform(...)`. Check the configuration name.

### Version catalog accessors

Catalog entries in `gradle/libs.versions.toml` need correct aliases; generated accessors change when aliases change. Run `./gradlew projects` or sync after editing.

### Missing `include` or wrong path

A subproject must be included in `settings.gradle.kts`; task paths and project dependencies use `:module` notation.

### Duplicate classes from fat jars

Shading or packaging plugins can bundle dependencies; inspect runtime classpath and jar contents.

## Solutions

### Safe default

- Use a version catalog in `gradle/libs.versions.toml` and reference `libs.<alias>` in build scripts; keep versions in one place.
- Use constraints/platforms instead of blanket `force`:
```kotlin
dependencies {
  implementation(platform("com.fasterxml.jackson:jackson-bom:2.18.2"))
  implementation("com.fasterxml.jackson.core:jackson-databind")
  constraints {
    implementation("org.slf4j:slf4j-api:2.0.17") { because("align logging API") }
  }
}
```

- Inspect resolution per configuration; prefer `runtimeClasspath`/`testRuntimeClasspath` over deprecated `compile`.
- For multi-project builds use `implementation(project(":core"))` and `./gradlew :app:test` to run a targeted task.
### Alternatives and trade-offs

- Composite builds (`includeBuild("../other")`) replace published artifacts with local builds; useful for cross-repo development, but can confuse dependency substitution.
- `dependencyLocking` records resolved versions for reproducible builds; enable per configuration and commit lockfiles.
- `maven-publish` publishes to local or remote repositories; use credentials from Gradle properties/env, never committed.

## Verify the fix

- `dependencyInsight` shows the intended version and explains why it was selected.
- `./gradlew clean test` passes and the runtime smoke test no longer shows duplicate/missing classes.
- `./gradlew projects` lists the expected subprojects and task paths resolve.

## Rollback and aftercare

- Revert build script/catalog changes and rerun `./gradlew clean test`.
- If a local publish was overwritten, republish the previous version or clean the local Maven repository entry.
- Re-run `dependencyInsight` to confirm the previous resolution.

## Common mistakes

- Using `force` as the default fix and hiding version conflicts.
- Forgetting `platform(...)` and expecting a BOM to manage versions automatically.
- Mixing `compile`/`implementation`/`api` incorrectly in library modules.
- Assuming a sibling project is included without checking `settings.gradle.kts`.

## Official documentation

- [Gradle dependency management](https://docs.gradle.org/current/userguide/dependency_management.html) — configurations, platforms, constraints and locking.
- [Gradle dependencyInsight](https://docs.gradle.org/current/userguide/inspecting_dependencies.html) — inspecting why versions were selected.
- [Gradle multi-project builds](https://docs.gradle.org/current/userguide/multi_project_builds.html) — settings includes and project dependencies.
- [Gradle version catalogs](https://docs.gradle.org/current/userguide/version_catalogs.html) — libs.versions.toml syntax and accessors.

## Related pages

- [Gradle wrapper and daemon](./gradle-wrapper-daemon-cache-toolchains.md)
- [Maven dependency conflicts](./maven-dependencies-conflicts.md)
- [Maven/Gradle index](../maven-gradle/INDEX.md)
