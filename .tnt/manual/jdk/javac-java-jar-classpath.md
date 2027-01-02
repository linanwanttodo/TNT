---
title: javac, java, jar, Classpath and Module Path
domain: jdk
tags: [javac, java, jar, classpath, module-path, main-class, packages, jdeps, jlink]
symptoms:
  - "Error: Could not find or load main class"
  - "java.lang.ClassNotFoundException"
  - "java.lang.NoClassDefFoundError"
  - "no main manifest attribute, in app.jar"
  - "Error: Invalid or corrupt jarfile"
  - "error: class X is public, should be declared in a file named X.java"
  - "error: package com.example does not exist"
  - "java.lang.module.FindException: Module not found"
  - "InaccessibleObjectException: module java.base does not opens"
  - "打 jar 包找不到主类 / classpath 配置 / 模块路径"
risk: low
---

# javac, java, jar, Classpath and Module Path

## When to use

Use this page for plain-JDK work without Maven or Gradle: compiling with `javac`, running with `java`, packaging an executable JAR with `jar`, and diagnosing classpath or module-path failures. It explains how package directories map to classpath roots, why `-jar` ignores `-cp`, how `--release` prevents version mismatches, and how modules change both compile and run commands.

## 30-second triage

1. Confirm the JDK and inspect the build layout:

   ```sh
   java -version
   javac -version
   find . -maxdepth 3 -name '*.java' -o -name '*.class' | head -20
   head -5 src/com/example/Main.java 2>/dev/null || head -5 Main.java 2>/dev/null
   ```

   Healthy: `java` and `javac` share a major version, and the `package` declaration in the source matches its directory path under the source root.

2. Check what is inside the output directory or JAR:

   ```sh
   find out -name 'Main.class' 2>/dev/null
   jar tf app.jar 2>/dev/null | head -20
   unzip -p app.jar META-INF/MANIFEST.MF 2>/dev/null
   ```

   Healthy: `out/com/example/Main.class` exists, and the manifest contains `Main-Class: com.example.Main`.

3. Reproduce with the exact failing command, then branch:

   - `Could not find or load main class` → classpath root or class name is wrong.
   - `NoClassDefFoundError` at runtime → a dependency is missing or its static initializer failed.
   - `UnsupportedClassVersionError` → compile and runtime JDK versions disagree.
   - `FindException` / `InaccessibleObjectException` → module path or strong encapsulation.

## Stop the bleeding

- Keep the full command and the entire stack trace, including every `Caused by:` line; the first line is often generic, the last `Caused by:` names the real problem.
- Do not edit the global `CLASSPATH` environment variable to make one command work. Check whether it is set (`echo "${CLASSPATH:-<unset>}"`) and prefer an explicit `-cp` per command.
- Do not delete `out/` or rebuild blindly before inspecting the layout; a stale class in `out/` can also hide a source error.
- For a quick experiment, write to a fresh directory (`-d /tmp/out-test`) instead of overwriting the project's build output.
- Never "fix" `InaccessibleObjectException` by adding broad `--add-opens` flags before checking whether a newer library version already supports your JDK.

## Root cause and investigation

**Packages map to directories.** A class `com.example.Main` must live at `com/example/Main.class` under a classpath root. Running `java Main` from inside `out/com/example` fails, and `java out/com/example/Main.class` is invalid: `java` takes a class name, not a file path.

```sh
find out -name '*.class' | head -20
javap -cp out com.example.Main | head -10
```

If `javap` cannot find the class, the classpath root is wrong. If it prints the class, the problem is the class name or a missing runtime dependency.

**`-cp` ordering, wildcards, and `-jar`.** Classpath entries are directories or JARs separated by `:` on Linux/macOS and `;` on Windows. Wildcards are expanded by the JVM, not the shell, so quote them: `-cp "out:lib/*"`. A wildcard includes only JAR files directly in that directory, not subdirectories. The first entry that contains a class wins, so duplicate JAR versions are a common source of `NoSuchMethodError`. `-cp` overrides the `CLASSPATH` environment variable, and `java -jar app.jar` ignores both `-cp` and `CLASSPATH`; only the manifest's `Class-Path` is honored.

**JAR packaging.** A JAR is executable only when its manifest has `Main-Class` and all dependencies are available. `jar --create --file app.jar --main-class com.example.Main -C out .` adds the manifest attribute. Dependencies are not bundled automatically. To run with dependencies, either skip `-jar` and name the main class:

```sh
java -cp "app.jar:lib/*" com.example.Main
```

or build a fat/uber JAR with Maven Shade or the Gradle Shadow plugin.

**Compile target versus runtime.** `--release 21` compiles against the JDK 21 API signatures and emits class file version 65, so code cannot accidentally use JDK 25 APIs. `-source 21 -target 21` only sets language and bytecode levels and does not restrict the API. `UnsupportedClassVersionError` reports both numbers; map them with this table:

| JDK | 8 | 11 | 17 | 21 | 25 | 26 | 27 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| Class file major | 52 | 55 | 61 | 65 | 69 | 70 | 71 |

**Modules.** A `module-info.java` at the source root declares `module com.example.app { requires java.sql; exports com.example.api; }`. Compile with `--module-path` for required modules, and run with `-m module/mainClass`. JARs without `module-info.class` placed on the module path become automatic modules; their name comes from `Automatic-Module-Name` in the manifest or is derived from the file name. Inspect with `jar --describe-module --file lib/foo.jar`. Split packages (the same package in two modules) fail resolution; that is a packaging problem, not a flag problem.

**Encapsulation.** `InaccessibleObjectException: Unable to make ... accessible: module java.base does not "opens java.lang" to unnamed module` means reflection or a library reaches into JDK internals. Prefer upgrading the library. As a last resort, open only the named package: `--add-opens java.base/java.lang=ALL-UNNAMED` at runtime, or `--add-exports java.base/sun.nio.ch=ALL-UNNAMED` for compile-time access.

## Solutions

### Safe default

1. Compile all sources into a clean output directory, then run by class name:

   ```sh
   mkdir -p out
   find src -name '*.java' > sources.txt
   javac --release 21 -encoding UTF-8 -cp "lib/*" -d out @sources.txt
   java -cp "out:lib/*" com.example.Main
   ```

   Expected: no compiler output, and the program runs. `@sources.txt` avoids argument-list limits and quoting problems with many files. On Windows use `;` as the classpath separator (`"out;lib/*"`). If you renamed or deleted classes, clear stale output first with `rm -rf out` (generated class files only; never point it at `src/`).

2. Build an executable JAR when dependencies are not needed or are supplied separately:

   ```sh
   jar --create --file app.jar --main-class com.example.Main -C out .
   java -jar app.jar
   ```

   Check the manifest with `unzip -p app.jar META-INF/MANIFEST.MF`. For dependencies, run `java -cp "app.jar:lib/*" com.example.Main` instead of `-jar`, or build a fat JAR with your build tool.

3. For a modular project, compile and run with the module path:

   ```sh
   mkdir -p out-mod
   javac --release 21 -encoding UTF-8 --module-path lib -d out-mod $(find src -name '*.java')
   java --module-path "out-mod:lib" -m com.example.app/com.example.Main
   ```

   Package the module with `jar --create --file app.jar --main-class com.example.Main -C out-mod .`, inspect it with `jar --describe-module --file app.jar`, and run `java --module-path "app.jar:lib" -m com.example.app/com.example.Main`. Validate the module graph with `java --validate-modules --module-path "app.jar:lib"` and list JDK modules with `java --list-modules`.

4. Diagnose dependencies before guessing flags:

   ```sh
   jdeps -s app.jar
   jdeps --jdk-internals app.jar
   ```

   `jdeps -s` prints the module/package dependency summary; `--jdk-internals` lists use of unsupported internal APIs and the exact `--add-exports` or `--add-opens` they would require.

### Alternatives and trade-offs

- **Single-file source launch**: `java Hello.java` (JDK 11+) compiles and runs one file in memory. Convenient for small programs, but not for multi-file projects or packaging.
- **Fat JAR** (Maven Shade, Gradle Shadow): one file to deploy and run with `java -jar`; downsides are larger artifacts, merged service files (`META-INF/services`) that may need transformers, and license/duplicate-class checks.
- **Manifest `Class-Path`**: lets `java -jar` find sibling JARs (`Class-Path: lib/foo.jar lib/bar.jar`), but paths are relative to the JAR and fragile when moved.
- **`--add-opens` / `--add-exports`**: quick compatibility bridge for libraries that use internal APIs. Risk: breaks on future JDKs, weakens encapsulation, and can hide an upgrade you actually need. Keep them in one documented JVM args list.
- **`jlink`**: `jlink --add-modules java.base,java.sql --output myjre` builds a small runtime image for modular applications. Good for containers; requires resolving all modules and adds a build step.
- **Maven or Gradle**: use them for any project with dependencies, tests, and reproducible builds; see the Maven and Gradle pages.

## Verify the fix

```sh
javap -verbose -cp out com.example.Main | grep 'major version'
java -cp "out:lib/*" com.example.Main
jar tf app.jar | head
unzip -p app.jar META-INF/MANIFEST.MF
jar --describe-module --file app.jar
```

Passing result: the `major version` matches the runtime JDK's maximum (for example `65` on JDK 21), the program starts and exercises the failing code path, the JAR contains the expected classes and `Main-Class`, and `jar --describe-module` succeeds without errors. For module runs, `java --validate-modules --module-path "app.jar:lib"` prints no errors.

## Rollback and aftercare

- Remove generated artifacts (`out/`, `out-mod/`, `app.jar`, `sources.txt`) or keep them out of version control.
- If you changed `CLASSPATH`, unset it (`unset CLASSPATH`) and remove any line that exported it.
- Revert any `--add-opens` / `--add-exports` you added after upgrading the library that needed them.
- Aftercare: pin `--release` (or a Gradle toolchain / Maven `maven.compiler.release`) to the oldest JDK you support, and test the built JAR on that runtime.

## Common mistakes

- Running `java -jar app.jar -cp lib/*`; `-jar` ignores `-cp` and `CLASSPATH`, so dependencies silently disappear.
- Passing a `.class` file path to `java` instead of a fully qualified class name.
- Running from inside the package directory, or setting `-cp` to `out/com/example` instead of the package root `out`.
- Forgetting to quote wildcards (`-cp lib/*` gets expanded by the shell to matching files, or left literal by accident depending on shell settings).
- Compiling with a newer JDK without `--release`, then running on an older JDK (`UnsupportedClassVersionError`).
- Treating `NoClassDefFoundError: Could not initialize class X` as a missing JAR; it usually means a static initializer failed earlier, so search the logs for the first `ExceptionInInitializerError`.
- Using `-source`/`-target` and expecting the compiler to reject newer APIs.
- Adding broad `--add-opens` flags permanently instead of upgrading the library that reflects into JDK internals.

## Official documentation

- [Oracle JDK documentation](https://docs.oracle.com/en/java/javase/) — official JDK tool guides and release notes.
- [OpenJDK](https://openjdk.org/) — OpenJDK projects, JEPs and release information.
- [Maven guides](https://maven.apache.org/guides/) — official Maven dependency, plugin and build guides.
- [Gradle user guide](https://docs.gradle.org/current/userguide/userguide.html) — official Gradle build, dependency and toolchain reference.

## Related pages

- [Install and Switch JDKs](./jdk-install-and-switch.md)
- [Maven Dependency Conflicts, Cache and Wrapper](./maven-dependency-conflicts-cache-wrapper.md)
- [Gradle Dependency Conflicts, Cache and Wrapper](./gradle-dependency-conflicts-cache-wrapper.md)
- [Encoding, Locale and Common Runtime Errors](./encoding-locale-runtime-errors.md)
