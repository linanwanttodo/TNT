---
title: Encoding, Locale and Common Runtime Errors
domain: jdk
tags: [encoding, utf-8, charset, locale, timezone, mojibake, runtime-errors, unsupported-class-version, security-manager, add-opens]
symptoms:
  - "java.nio.charset.MalformedInputException: Input length = 1"
  - "error: unmappable character (0x..) for encoding US-ASCII or GBK"
  - "garbled Chinese text / 乱码 / 中文变问号"
  - "UnsupportedClassVersionError: class file version 69.0"
  - "java.lang.NoSuchMethodError"
  - "java.lang.NoClassDefFoundError"
  - "InaccessibleObjectException: Unable to make ... accessible"
  - "java.lang.Error: A command line option has attempted to allow or enable the Security Manager. Enabling a Security Manager is not supported."
  - "invalid target release / release version not supported"
  - "BindException: Address already in use / Too many open files"
risk: medium
---

# Encoding, Locale and Common Runtime Errors

## When to use

Use this page when text is garbled or cannot be decoded, formatting/case conversion behaves differently on a server, timestamps shift by hours, or you need the concrete fix for a common Java compile/runtime error message. It covers JDK 18+ UTF-8 defaults (JEP 400), console encoding, locale and timezone traps, and a quick-reference table of errors that are not covered on the dedicated pages.

## 30-second triage

1. Print the JVM's effective encoding, locale, and timezone:

   ```sh
   java -XshowSettings:properties -version 2>&1 | grep -E \
     'file.encoding|native.encoding|stdout.encoding|stderr.encoding|sun.jnu.encoding|user.language|user.country|user.timezone'
   locale
   ```

   On JDK 18+, `file.encoding=UTF-8` is expected everywhere. If `native.encoding`, `stdout.encoding`, or `sun.jnu.encoding` show `ANSI_X3.4-1968` or `US-ASCII`, the process started under a C/POSIX locale; see the locale section.

2. Check what encoding a data file actually uses:

   ```sh
   file --mime-encoding data.txt
   xxd -l 32 data.txt
   ```

   `file --mime-encoding` reports `utf-8`, `iso-8859-1`, or `unknown-8bit`; for Chinese legacy files try `iconv -f GBK -t UTF-8 data.txt > /tmp/data.utf8.txt` on a copy and inspect the result.

3. For class-version errors, read the bytecode version:

   ```sh
   javap -verbose -cp out com.example.Main | grep 'major version'
   ```

   Map it: 52 = Java 8, 55 = 11, 61 = 17, 65 = 21, 69 = 25, 70 = 26, 71 = 27. The error message itself states both the class version and the runtime's maximum.

## Stop the bleeding

- Do not "fix" garbled files by repeatedly re-saving them in different encodings; you can destroy the original bytes. Work on copies and keep the source file unchanged until you confirm the encoding.
- Do not set `-Dfile.encoding=COMPAT` globally to silence a problem; it restores OS-dependent behavior and reintroduces portability bugs. Use it only as a short migration bridge.
- Do not add blanket `--add-opens` flags to every Java command; open only the package named in the error and prefer upgrading the library.
- Never work around the JDK 24+ Security Manager error by patching the JDK or downgrading blindly; remove the flag and upgrade the library that installs a Security Manager.
- Capture the exact exception, `java -version`, and the failing command before changing environment variables; encoding and locale bugs often depend on how the JVM was launched.

## Root cause and investigation

**Encoding on JDK 18 and later.** JEP 400 made UTF-8 the default charset for standard Java APIs in JDK 18. `file.encoding` is UTF-8 by default; `native.encoding` reflects the OS locale; `sun.jnu.encoding` is used for file *names* (not contents) and follows the OS locale. On JDK 19+, console streams use `stdout.encoding` and `stderr.encoding`, which also default to `native.encoding`. On JDK 17 and earlier, the default charset followed the platform (Windows `cp1252`/`GBK`, Linux usually UTF-8), so code that omitted a charset produced different bytes on different machines or JDKs.

The trap is that `-Dfile.encoding=UTF-8` does not change `stdout.encoding` or `sun.jnu.encoding`. On a Linux host with `LANG=C`, `file.encoding` is UTF-8 but `native.encoding`, `stdout.encoding`, and `sun.jnu.encoding` are `ANSI_X3.4-1968`; non-ASCII file names then fail with `InvalidPathException: Malformed input or input contains unmappable characters`, and console output turns into `?`. Set a UTF-8 locale (`LANG=C.UTF-8` or `en_US.UTF-8`) in the service environment before the JVM starts.

**Decode and encode failures.** `java.nio.charset.MalformedInputException: Input length = 1` means strict decoding hit bytes that are invalid for the charset, most often a GBK or Latin-1 file read as UTF-8 with `Files.readString` / `Files.readAllLines` (UTF-8 by default on JDK 18+). `UnmappableCharacterException` means the opposite: characters in memory cannot be represented in the target charset, for example an emoji written with `US-ASCII`. `javac` reports `error: unmappable character (0x..) for encoding ...` when a source file contains bytes not valid for the compile encoding. Fix by making the charset explicit at every boundary and matching the producer's encoding, rather than relying on defaults.

**Locale traps.** `Locale.getDefault()` comes from `user.language`/`user.country` (or the OS locale). Locale affects case conversion, number and date formatting, and resource bundle lookup. The classic bug is Turkish: `"I".toLowerCase()` returns `"ı"` (dotless i) and `"i".toUpperCase()` returns `"İ"`, breaking protocol names, file names, and identifiers. Similarly, `String.format("%.2f", 1.5)` uses a comma decimal separator in `de_DE`/`fr_FR`. Use `Locale.ROOT` for protocol/machine-readable strings and explicit locales for user-facing text. CLDR has been the default locale data since JDK 9; JDK 23 removed the legacy COMPAT/JRE locale data, so `-Djava.locale.providers=COMPAT` no longer has any effect there.

**Timezones.** The JVM default timezone comes from `user.timezone`, then the `TZ` environment variable, then the OS. `Date.toString()`, `SimpleDateFormat`, and `LocalDateTime.now()` use that default, so logs and APIs can shift by hours between a developer laptop and a UTC server. `LocalDateTime` has no zone; `Instant`, `ZonedDateTime`, and `OffsetDateTime` carry one. For servers, set `-Duser.timezone=UTC` and format timestamps with an explicit zone; for database columns, distinguish `TIMESTAMP` from `TIMESTAMP WITH TIME ZONE` and check the JDBC driver's timezone settings.

**Common error decoder.** The table below maps messages that are not covered in depth elsewhere to their usual fix; follow the linked page for build-tool or JVM-memory variants.

| Message | Usual cause | Fix |
| --- | --- | --- |
| `UnsupportedClassVersionError: ... class file version 69.0 ... up to 65.0` | Compiled with JDK 25, running on JDK 21 (or a dependency built for a newer JDK) | Run on JDK 25 or rebuild with `--release 21` / matching toolchain |
| `NoSuchMethodError`, `AbstractMethodError`, `LinkageError` | Two versions of a library on the classpath | Inspect Maven/Gradle dependency tree; align versions |
| `NoClassDefFoundError: Could not initialize class X` | A static initializer failed earlier | Find the first `ExceptionInInitializerError` in the logs |
| `ClassNotFoundException` | Missing JAR or wrong classpath/module path | Fix `-cp`/`--module-path`; see javac page |
| `invalid target release: 25` / `release version 25 not supported` | `javac` or compiler plugin older than the target | Use a matching JDK or lower `--release`/`maven.compiler.release` |
| `javac: invalid flag: --release` | JDK 8 `javac` has no `--release` | Use JDK 9+ or `-source 8 -target 8` |
| `Error occurred during initialization of VM` followed by `java.lang.Error: A command line option has attempted to allow or enable the Security Manager. Enabling a Security Manager is not supported.` | `-Djava.security.manager*` on JDK 24+ (JEP 486) | Remove the flag and upgrade libraries that install a Security Manager |
| `InaccessibleObjectException: Unable to make ... accessible: module X does not "opens Y" to unnamed module` | Reflection into JDK internals under strong encapsulation | Upgrade library; last resort `--add-opens X/Y=ALL-UNNAMED` |
| `java.net.BindException: Address already in use` | Port already bound | `ss -ltnp 'sport = :8080'`; stop the other process or change the port |
| `java.io.IOException: Too many open files` | File descriptor limit or leak | Check `ulimit -n`, `/proc/$PID/limits`, `lsof -p "$PID" \| wc -l`; raise limit and fix leak |
| `Error: Unable to access jarfile app.jar` | Wrong path, missing file, or permissions | `ls -l app.jar`; use the correct absolute path |
| `java.lang.UnsatisfiedLinkError` | Native library missing or built for another architecture/libc | `ldd`, `file`, check `java.library.path` and OS/arch |

For `OutOfMemoryError` variants see the memory page; for `StackOverflowError`, deadlocks, and thread states see the thread-dump page; for `Unsupported class file major version` inside Maven/Gradle see the build-tool pages.

## Solutions

### Safe default

1. Make encoding explicit from source to output:

   ```sh
   javac --release 21 -encoding UTF-8 -d out $(find src -name '*.java')
   java -Dfile.encoding=UTF-8 -Dstdout.encoding=UTF-8 -Dstderr.encoding=UTF-8 -jar app.jar
   ```

   On Linux, also ensure a UTF-8 locale is set in the service unit or container (`LANG=C.UTF-8`, `LC_ALL=C.UTF-8`). On Windows, `-Dstdout.encoding=UTF-8` (JDK 19+) or `chcp 65001` fixes console mojibake. In Maven set `<project.build.sourceEncoding>UTF-8</project.build.sourceEncoding>` and `<project.reporting.outputEncoding>UTF-8</project.reporting.outputEncoding>`; in Gradle set `tasks.withType<JavaCompile>().configureEach { options.encoding = "UTF-8" }`.

2. In code, pass `StandardCharsets.UTF_8` (or the real source charset) to every text API that touches external bytes:

   ```java
   String text = Files.readString(path, StandardCharsets.UTF_8);
   Files.writeString(out, text, StandardCharsets.UTF_8);
   // Reading a legacy GBK export:
   String legacy = new String(Files.readAllBytes(path), Charset.forName("GBK"));
   ```

   Convert files on disk with `iconv -f GBK -t UTF-8 legacy.txt > legacy.utf8.txt` after confirming the source encoding with `file --mime-encoding`. Avoid `new String(bytes)` and `String.getBytes()` without a charset.

3. Make locale and timezone deterministic for services:

   ```sh
   java -Duser.language=en -Duser.country=US -Duser.timezone=UTC -jar app.jar
   ```

   Or set them at startup before any formatting or logging occurs:

   ```java
   Locale.setDefault(Locale.ROOT);
   TimeZone.setDefault(TimeZone.getTimeZone("UTC"));
   ```

   Use `toLowerCase(Locale.ROOT)` / `toUpperCase(Locale.ROOT)` for identifiers and protocol values, `String.format(Locale.ROOT, ...)` for machine-readable numbers, and explicit `ZoneId`/`DateTimeFormatter` for timestamps.

4. Fix class-version and compiler-target mismatches at the build level:

   ```xml
   <!-- Maven -->
   <properties><maven.compiler.release>21</maven.compiler.release></properties>
   ```

   ```kotlin
   // Gradle
   java { toolchain { languageVersion = JavaLanguageVersion.of(21) } }
   ```

   Run the application on a JDK at least as new as the highest class file version in its dependencies, or upgrade the dependency that was compiled for a newer JDK.

5. Remove Security Manager usage on JDK 24+:

   ```sh
   # Find flags and code references
   rg -n 'java\.security\.manager|setSecurityManager|SecurityManager' /etc/myapp /opt/myapp 2>/dev/null
   ```

   Delete `-Djava.security.manager*` from startup scripts, and upgrade libraries that call `System.setSecurityManager`. JDK 17–23 can use `-Djava.security.manager=allow` temporarily, but the API is deprecated for removal and JDK 24+ refuses to start with it.

6. Fix encapsulation errors minimally:

   ```sh
   java --add-opens java.base/java.lang=ALL-UNNAMED -jar app.jar
   ```

   Replace `ALL-UNNAMED` with the module name if the caller is a named module, and add only the package named in the exception. Use `jdeps --jdk-internals app.jar` to list internal API usage, then upgrade the library or replace the internal call.

### Alternatives and trade-offs

- **`-Dfile.encoding=COMPAT`** (JDK 18+): restores pre-JDK-18 OS-dependent default charset. Useful only to keep a legacy app running while you fix explicit charsets; it makes output depend on the host again.
- **`-Duser.language=zh -Duser.country=CN`**: appropriate for localized UI and user-facing messages, not for servers that parse/store identifiers, numbers, or dates. Prefer `Locale.ROOT` internally and pass locales explicitly to formatters.
- **`LANG=C.UTF-8` vs `en_US.UTF-8`**: both give UTF-8 `sun.jnu.encoding` on Linux; `C.UTF-8` is widely available in minimal images. Avoid `LANG=C`/`POSIX` in containers and systemd units.
- **`-Dstdout.encoding=UTF-8` / `-Dstderr.encoding=UTF-8`** (JDK 19+): fixes console/log encoding independent of `file.encoding`; on JDK 18 use `chcp 65001` on Windows or redirect output to a UTF-8 consumer.
- **`--add-opens` / `--add-exports`**: unblock legacy libraries quickly, but they are unsupported at compile time, can break on future JDKs, and should be tracked as debt with an upgrade ticket.
- **`-Djava.security.manager=allow`** on JDK 17–23: temporary only; plan migration because JDK 24+ rejects it and later releases remove the API.
- **JDBC/JSON timezone settings**: prefer UTC everywhere (`-Duser.timezone=UTC`, store `Instant`, send ISO-8601 with offset) rather than converting in multiple layers; changing an existing database's timezone convention is a migration, not a quick fix.

## Verify the fix

```sh
java -XshowSettings:properties -version 2>&1 | grep -E \
  'file.encoding|native.encoding|stdout.encoding|stderr.encoding|sun.jnu.encoding|user.language|user.timezone'
printf '中文' > /tmp/utf8-check.txt
file --mime-encoding /tmp/utf8-check.txt
xxd /tmp/utf8-check.txt
javap -verbose -cp out com.example.Main | grep 'major version'
```

Passing result: all encoding properties show `UTF-8` (or the intended explicit charset), `file --mime-encoding` reports `utf-8`, `xxd` shows `e4 b8 ad e6 96 87` for `中文`, and the class file major version is supported by the runtime. Run the affected endpoint or test and confirm Chinese/emoji round-trip unchanged, dates render in the expected zone, and the previously failing startup command now completes. For a port conflict, `ss -ltnp 'sport = :8080'` shows the expected listener; for file descriptors, `/proc/$PID/limits` shows the raised `Max open files`.

## Rollback and aftercare

- Remove JVM properties from service units, Dockerfiles, and build scripts; revert `Locale.setDefault`/`TimeZone.setDefault` if they changed behavior for existing tests or callers.
- Undo `--add-opens` only after confirming the upgraded library no longer needs it; keep a note if it must stay.
- Restore the original files from version control if an encoding experiment modified data; never overwrite the only copy of a file while diagnosing its charset.
- Aftercare: enforce UTF-8 in build settings, run tests under `LANG=C.UTF-8` and with a non-UTC timezone to catch hidden dependencies, and document locale/timezone conventions in the service README.

## Common mistakes

- Reading or writing text with default-charset APIs (`new String(bytes)`, `FileReader`, `FileWriter`) and assuming it behaves the same on JDK 8, 17, and 21.
- Setting `LANG=C` in a systemd unit or slim Docker image, producing `sun.jnu.encoding=ANSI_X3.4-1968` and broken non-ASCII file names.
- Expecting `-Dfile.encoding=UTF-8` to change console output or file-name encoding; use `stdout.encoding`/`stderr.encoding` and a UTF-8 locale.
- Calling `toLowerCase()`/`toUpperCase()` without `Locale.ROOT` and breaking on Turkish servers.
- Using `Date.toString()` or `LocalDateTime.now()` in logs and APIs without a zone, then debugging hour offsets.
- Trying `-Djava.locale.providers=COMPAT` on JDK 23+; legacy locale data was removed.
- Compiling with a newer JDK without `--release`, then blaming the runtime for `UnsupportedClassVersionError`.
- Treating `NoClassDefFoundError: Could not initialize class` as a missing JAR instead of a failed static initializer.
- Leaving `-Djava.security.manager=allow` in startup scripts and upgrading to JDK 24+, where the JVM refuses to start.
- Using `--add-opens` everywhere instead of upgrading the one library that reflects into JDK internals.
- Changing `ulimit -n` only in the current shell while the service runs under systemd or a container with its own limit.

## Official documentation

- [Oracle JDK documentation](https://docs.oracle.com/en/java/javase/) — official JDK tool guides and release notes.
- [OpenJDK](https://openjdk.org/) — OpenJDK projects, JEPs and release information.
- [Maven guides](https://maven.apache.org/guides/) — official Maven dependency, plugin and build guides.
- [Gradle user guide](https://docs.gradle.org/current/userguide/userguide.html) — official Gradle build, dependency and toolchain reference.

## Related pages

- [javac, java, jar, Classpath and Module Path](./javac-java-jar-classpath.md)
- [JVM Memory, GC and Diagnostics](./jvm-memory-gc-diagnostics.md)
- [Stack Traces, Thread Dumps, jstack, jmap and jcmd](./stack-traces-thread-dumps.md)
- [Install and Switch JDKs](./jdk-install-and-switch.md)
