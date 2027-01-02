---
title: 'IntelliJ IDEA: JDK, Project SDK, Maven/Gradle Sync, and Module Resolution'
domain: ide
tags:
- intellij
- idea
- jdk
- maven
- gradle
- sync
- modules
symptoms:
- IDEA shows wrong Java version or language level
- Maven/Gradle sync fails or modules are missing
- classes resolve in terminal but not in IntelliJ
- Project SDK is not configured or cannot be found
risk: medium
---

# IntelliJ IDEA: JDK, Project SDK, Maven/Gradle Sync, and Module Resolution

## When to use

Use this page when IntelliJ IDEA cannot resolve imports, uses the wrong JDK/language level, or fails to sync Maven/Gradle projects. Applies to IntelliJ IDEA Community/Ultimate on Linux, macOS and Windows; menu paths may differ slightly by version.

## 30-second triage

1. Check `File > Project Structure > Project` for SDK and language level; `Project Structure > Modules` for per-module SDK/dependencies.
2. Open the Build tool window (Maven/Gradle) and read the first sync error; use Help > Show Log in Explorer/Finder for `idea.log`.
3. Confirm the terminal JDK (`java -version`, `./mvnw -v`, `./gradlew --version`) matches the IDE JDK.

## Stop the bleeding

- Do not delete `.idea` or invalidate caches before capturing the sync error and project SDK settings.
- Back up `.idea/` (or commit it if the team shares it) before changing module structure.
- Do not switch the project SDK and build-tool JDK at the same time; change one variable at a time.

## Root cause and investigation

### Wrong Project SDK

Project SDK is separate from the JDK used by Maven/Gradle. Set both: Project Structure > Project SDK and Build Tools > Maven/Gradle > Runner/Import JDK.

### Language level mismatch

Module language level may be inherited from the project or build tool; a mismatch causes syntax errors for valid code.

### Incomplete Maven/Gradle sync

A failed sync leaves stale modules; read the Build output first, fix the POM/build script or repository access, then reload.

### Excluded module or wrong source root

A module may not be imported or `src/main/java` not marked as Sources; check Modules > Sources and project tree.

### Annotation processing / generated sources

Lombok or annotation processors need plugin + annotation processing enabled; generated source roots must be recognized.

## Solutions

### Safe default

- Set Project SDK: `File > Project Structure > Project > SDK` and choose the project JDK; set language level to match (e.g., 21).
- Set Maven import JDK: `Settings/Preferences > Build, Execution, Deployment > Build Tools > Maven > Importing` (or `Runner`), then `Reload All Maven Projects`.
- Set Gradle JVM: `Settings > Build, Execution, Deployment > Build Tools > Gradle > Gradle JVM`, then `Reload All Gradle Projects`.
- Verify modules: `File > Project Structure > Modules`; mark `src/main/java` as Sources and `src/test/java` as Tests.
- For annotation processing enable `Settings > Build, Execution, Deployment > Compiler > Annotation Processors` and the Lombok plugin when used.
### Alternatives and trade-offs

- Use Maven/Gradle wrappers from the IDE so IDE and CI use the same tool version.
- For multi-JDK projects configure per-module SDKs and Maven toolchains instead of changing the global Project SDK.
- If `.idea` is corrupted, close IDEA and rename `.idea` to `.idea.bak`, then reopen the project as Maven/Gradle to regenerate; keep VCS history if shared.

## Verify the fix

- `Project Structure` shows the expected SDK/language level for project and modules.
- A clean Maven/Gradle reload completes with no errors and source folders resolve imports.
- Build and run a simple class/test from the IDE using the expected JDK.

## Rollback and aftercare

- Restore `.idea/` from backup/VCS and reopen the project.
- Restore build-tool JDK settings if the previous configuration worked.
- Re-run sync and verify the original failing import or build.

## Common mistakes

- Changing only the Project SDK while Maven/Gradle still runs on a different JDK.
- Invalidating caches repeatedly instead of fixing the sync error.
- Editing generated sources or marking the whole repository as Sources.
- Ignoring annotation-processing configuration with Lombok/mapstruct.

## Official documentation

- [IntelliJ IDEA documentation](https://www.jetbrains.com/help/idea/) — project SDK, modules, Maven and Gradle import.
- [IntelliJ IDEA Maven support](https://www.jetbrains.com/help/idea/maven-support.html) — Maven import, runner and sync settings.
- [IntelliJ IDEA Gradle support](https://www.jetbrains.com/help/idea/gradle.html) — Gradle JVM, import and sync.

## Related pages

- [IDEA indexes and caches](./intellij-indexes-caches-performance.md)
- [JDK manual](../jdk/INDEX.md)
- [Maven/Gradle manual](../maven-gradle/INDEX.md)
