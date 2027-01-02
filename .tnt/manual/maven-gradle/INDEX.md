---
title: "maven-gradle Manual Index"
domain: maven-gradle
tags: [maven-gradle, index, troubleshooting]
symptoms:
  - "find maven-gradle troubleshooting or configuration help"
risk: low
---

# maven-gradle Manual Index

Practical troubleshooting and configuration guides. Start with the page whose symptoms match, then follow its triage and safe default steps.

## Pages

| Page | Title | Use when / symptoms |
| --- | --- | --- |
| [maven-settings-mirrors-proxies-auth](./maven-settings-mirrors-proxies-auth.md) | Maven settings.xml: Mirrors, Proxies, Credentials, and Offline Builds | Maven cannot download dependencies or returns 401/403/407; repository blocked by mirror or HTTP blocked error |
| [maven-dependencies-conflicts](./maven-dependencies-conflicts.md) | Maven Dependency Conflicts, Exclusions, BOMs, and Classpath Errors | NoSuchMethodError or ClassNotFoundException at runtime; multiple versions of the same library on the classpath |
| [maven-build-lifecycle-plugins-wrapper](./maven-build-lifecycle-plugins-wrapper.md) | Maven Build Lifecycle, Plugins, Profiles, Wrapper, and Multi-Module Builds | Maven runs the wrong plugin version or skips tests unexpectedly; multi-module build fails in reactor order or cannot find sibling module |
| [gradle-wrapper-daemon-cache-toolchains](./gradle-wrapper-daemon-cache-toolchains.md) | Gradle Wrapper, Daemon, Caches, Toolchains, and Offline Builds | Gradle daemon fails to start or runs out of memory; Gradle wrapper downloads wrong version or checksum fails |
| [gradle-dependencies-and-multiproject](./gradle-dependencies-and-multiproject.md) | Gradle Dependencies, Conflicts, Version Catalogs, and Multi-Project Builds | Gradle resolves unexpected dependency versions; duplicate classes or NoSuchMethodError in a Gradle app |
| [maven-gradle-ci-performance-errors](./maven-gradle-ci-performance-errors.md) | Maven and Gradle in CI: Caching, Parallelism, Reproducibility, and Common Errors | CI builds are slow or download dependencies every run; build passes locally but fails in CI |

## Symptoms and keywords

- Maven settings.xml: Mirrors, Proxies, Credentials, and Offline Builds: Maven cannot download dependencies or returns 401/403/407; repository blocked by mirror or HTTP blocked error; need corporate proxy or private repository credentials in settings.xml; Maven ignores settings or uses the wrong local repository
- Maven Dependency Conflicts, Exclusions, BOMs, and Classpath Errors: NoSuchMethodError or ClassNotFoundException at runtime; multiple versions of the same library on the classpath; dependency:tree shows unexpected transitive versions; BOM or dependencyManagement not taking effect
- Maven Build Lifecycle, Plugins, Profiles, Wrapper, and Multi-Module Builds: Maven runs the wrong plugin version or skips tests unexpectedly; multi-module build fails in reactor order or cannot find sibling module; wrapper downloads wrong Maven version or fails checksum; profile activates on the wrong OS/JDK or properties do not apply
- Gradle Wrapper, Daemon, Caches, Toolchains, and Offline Builds: Gradle daemon fails to start or runs out of memory; Gradle wrapper downloads wrong version or checksum fails; Gradle uses the wrong JDK or toolchain is unavailable; Gradle build cache or dependency cache behaves unexpectedly
- Gradle Dependencies, Conflicts, Version Catalogs, and Multi-Project Builds: Gradle resolves unexpected dependency versions; duplicate classes or NoSuchMethodError in a Gradle app; version catalog or platform/BOM not applied; multi-project build cannot find a sibling project or task
- Maven and Gradle in CI: Caching, Parallelism, Reproducibility, and Common Errors: CI builds are slow or download dependencies every run; build passes locally but fails in CI; Maven or Gradle fails with memory, lock or daemon errors in containers; need reproducible builds and dependency caching guidance

- 官方文档, 报错, 配置, 构建失败, 依赖冲突, 调试, 性能优化

## Related pages

- [Manual root index](../INDEX.md)
- [Official docs index](../official-docs/INDEX.md)
