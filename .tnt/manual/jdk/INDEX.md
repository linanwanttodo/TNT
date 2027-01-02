# JDK Manual Index

This domain covers the JDK and JVM plus Java build tooling: installing and switching JDKs, `javac`/`java`/`jar` with classpath and module path, Maven and Gradle dependency conflicts, caches and wrappers, JVM memory flags and `OutOfMemoryError` variants, garbage collectors and JVM diagnostics, stack traces, thread dumps, `jstack`/`jmap`/`jcmd` and crash logs, TLS/truststore/certificate errors, and encoding, locale, timezone and common runtime errors. Every page follows the same triage-first structure so you can stop damage, find the root cause, apply a safe fix, verify it, and roll back.

## Pages

| Page | Title | Use when / symptoms |
| --- | --- | --- |
| [jdk-install-and-switch.md](./jdk-install-and-switch.md) | Install and Switch JDKs | `java -version` and `javac -version` differ; `JAVA_HOME is not set`; `The JAVA_HOME environment variable is not defined correctly`; Maven/Gradle/IDE uses a different JDK; switching JDKs with `update-alternatives`, SDKMAN, mise, asdf, jenv; macOS `/usr/libexec/java_home`; Windows `where java`; project toolchains |
| [javac-java-jar-classpath.md](./javac-java-jar-classpath.md) | javac, java, jar, Classpath and Module Path | `Error: Could not find or load main class`; `ClassNotFoundException`; `NoClassDefFoundError`; `no main manifest attribute, in app.jar`; `Invalid or corrupt jarfile`; `UnsupportedClassVersionError`; `error: class X is public, should be declared in a file named X.java`; `error: package ... does not exist`; `java.lang.module.FindException`; `InaccessibleObjectException`; building/running JARs and modular apps; `jdeps`, `jlink` |
| [maven-dependency-conflicts-cache-wrapper.md](./maven-dependency-conflicts-cache-wrapper.md) | Maven Dependency Conflicts, Cache and Wrapper | `Could not resolve dependencies`; `The following artifacts could not be resolved`; `Non-resolvable parent POM`; `NoSuchMethodError` after adding a dependency; `dependencies.dependency.version is missing`; `was cached in the local repository`; `.lastUpdated` files; `-U`, `-o`, `dependency:tree`, `dependency:purge-local-repository`; BOM/`dependencyManagement`/exclusions/enforcer; `mvnw`, `wrapper:wrapper`, `wrapper:lockdown`; Maven downloads failing with TLS |
| [gradle-dependency-conflicts-cache-wrapper.md](./gradle-dependency-conflicts-cache-wrapper.md) | Gradle Dependency Conflicts, Cache and Wrapper | `Could not resolve all files for configuration ':compileClasspath'`; `Could not find group:artifact:version`; `Unsupported class file major version 69`; `Could not determine java version from '25'`; `No matching toolchains found for requested specification`; `Timeout waiting to lock`; `dependencyInsight`/`dependencies`; `--refresh-dependencies`, `--offline`, `--stop`; wrapper upgrade with SHA-256; `javaToolchains`; Gradle/JDK compatibility matrix |
| [jvm-memory-gc-diagnostics.md](./jvm-memory-gc-diagnostics.md) | JVM Memory, GC and Diagnostics | `OutOfMemoryError: Java heap space`, `Metaspace`, `GC overhead limit exceeded`, `Direct buffer memory`, `unable to create new native thread`, `Compressed class space`; container `OOMKilled`/exit 137; long GC pauses; `-Xmx`/`-Xms`/`-XX:MaxRAMPercentage`; G1/Parallel/Serial/ZGC/Shenandoah; `-Xlog:gc*`; heap dumps; JFR; `jstat`; Native Memory Tracking |
| [stack-traces-thread-dumps.md](./stack-traces-thread-dumps.md) | Stack Traces, Thread Dumps, jstack, jmap and jcmd | `Exception in thread "main"` and `Caused by:` chains; application hangs; high CPU; deadlocks and `BLOCKED` threads; `jps -lv`, `jcmd Thread.print -l`, `jstack -l`, `Thread.dump_to_file`, `kill -3`; virtual threads; `jmap -histo:live`, heap dump; `hs_err_pid*.log` crashes; `-XX:+HeapDumpOnOutOfMemoryError` |
| [tls-truststore-cert-errors.md](./tls-truststore-cert-errors.md) | TLS, Truststores and Certificate Errors | `PKIX path building failed`; `SunCertPathBuilderException: unable to find valid certification path to requested target`; `No subject alternative names present`; `CertificateExpiredException`; `SSLPeerUnverifiedException`; `No appropriate protocol`; `keytool -printcert -sslserver`; importing a CA into a dedicated truststore or `cacerts`; `-Djavax.net.ssl.trustStore`; `-Djavax.net.debug=ssl,handshake`; Maven/Gradle truststore; SAN/hostname mismatch; legacy TLS 1.2 flags |
| [encoding-locale-runtime-errors.md](./encoding-locale-runtime-errors.md) | Encoding, Locale and Common Runtime Errors | `MalformedInputException: Input length = 1`; `unmappable character for encoding`; garbled Chinese/mojibake; JEP 400 UTF-8 default; `file.encoding`/`stdout.encoding`/`sun.jnu.encoding`; `LANG=C`; Turkish locale case bug; timezone drift; `UnsupportedClassVersionError`; `NoSuchMethodError`; `NoClassDefFoundError`; Security Manager error on JDK 24+; `--add-opens`; `invalid target release`; `BindException: Address already in use`; `Too many open files` |

## Symptoms and keywords

### JDK install and version switching

- Wrong `java -version`, `javac -version` mismatch, `javac: command not found`
- `JAVA_HOME is not set`, `The JAVA_HOME environment variable is not defined correctly`, `ERROR: JAVA_HOME is not set and no 'java' command could be found`
- `update-alternatives: error: no alternatives for java`
- `openjdk-21-jdk`, `openjdk-25-jdk`, Temurin, Adoptium, Corretto, `brew install temurin`, `winget Temurin`, `/usr/libexec/java_home`
- `update-alternatives --config java`, `/usr/lib/jvm`, `/opt/jdk-25`, `~/.bashrc`, `~/.profile`, `~/.zshrc`, `/etc/profile.d`
- SDKMAN (`sdk list java`, `sdk env`), mise (`mise use java@21`), asdf (`.tool-versions`), jenv
- Gradle toolchain (`JavaLanguageVersion.of`, `javaToolchains`), Maven `maven.compiler.release`, `maven-toolchains-plugin`
- `sudo` drops `JAVA_HOME`, IDE uses a different JDK, Gradle daemon keeps old JVM, Docker `eclipse-temurin:21-jdk`

### Compiling, running, JARs, classpath and modules

- `Error: Could not find or load main class`, `Caused by: java.lang.ClassNotFoundException`
- `no main manifest attribute, in app.jar`, `Error: Invalid or corrupt jarfile`, `Error: Unable to access jarfile`
- `ClassNotFoundException`, `NoClassDefFoundError`, `Could not initialize class`, `NoSuchMethodError`, `AbstractMethodError`, `LinkageError`
- `error: class X is public, should be declared in a file named X.java`, `error: package ... does not exist`, `cannot find symbol`
- `UnsupportedClassVersionError`, `compiled by a more recent version of the Java Runtime`, `class file version 65.0`, `69.0`
- `invalid target release`, `release version 21 not supported`, `javac: invalid flag: --release`
- `java -cp`, `-classpath`, `CLASSPATH`, wildcard `lib/*`, `-d out`, `--release`, `-source`, `-target`, `-encoding`
- `jar --create --file --main-class`, `jar tf`, `jar --describe-module`, `META-INF/MANIFEST.MF`, fat JAR/uber JAR
- `module-info.java`, `--module-path`, `-p`, `-m module/Main`, automatic module, split package, `FindException`
- `InaccessibleObjectException`, `--add-opens`, `--add-exports`, `jdeps --jdk-internals`, `jlink`, `java --list-modules`

### Maven

- `Could not resolve dependencies`, `The following artifacts could not be resolved`, `Non-resolvable parent POM`, `Could not transfer artifact`
- `was cached in the local repository, resolution will not be reattempted until the update interval`, `.lastUpdated`
- `dependencies.dependency.version is missing`, `dependencyManagement`, BOM import, `jackson-bom`, `<exclusions>`
- `mvn dependency:tree -Dverbose`, `-Dincludes`, `mvn help:effective-pom`, `mvn help:effective-settings`, `mvn dependency:analyze`
- `maven-enforcer-plugin`, `dependencyConvergence`, `requireUpperBoundDeps`
- `~/.m2/repository`, `~/.m2/settings.xml`, mirror, proxy, `MAVEN_OPTS`, `MAVEN_ARGS`, `.mvn/jvm.config`, `.mvn/maven.config`
- `mvn -U`, `mvn -o`, `-Dmaven.repo.local`, `dependency:purge-local-repository`, `-pl module -am`
- `mvnw`, `./mvnw`, `mvn wrapper:wrapper`, `-Dmaven=3.9.16`, `wrapper:lockdown`, `distributionSha256Sum`, `maven-wrapper.properties`, `~/.m2/wrapper/dists`
- `Unsupported class file major version 69` in Maven plugin, Maven 3.10.x, Maven 4 RC

### Gradle

- `Could not resolve all files for configuration ':compileClasspath'`, `Could not find org.example:foo:1.2.3`, `Could not get resource`
- `./gradlew dependencies --configuration runtimeClasspath`, `dependencyInsight --dependency ... --configuration ...`, `(n)`, `(c)`, `(*)`, `->`
- `resolutionStrategy.force`, `platform(...)`, `enforcedPlatform`, constraints, `exclude(group = ..., module = ...)`
- `dependencyLocking`, `--write-locks`, `gradle.lockfile`, version catalog `libs.versions.toml`
- `~/.gradle/caches/modules-2/files-2.1`, `~/.gradle/daemon`, `--refresh-dependencies`, `--offline`, `--stop`, `--no-daemon`, `GRADLE_USER_HOME`
- `Timeout waiting to lock`, `Incompatible because this component declares`, variant `org.gradle.jvm.version`
- `Unsupported class file major version 69`, `Could not determine java version from '25'`, Gradle/JDK compatibility, Gradle 8.14 on JDK 24, Gradle 9.1 on JDK 25, Gradle 9.8 on JDK 27
- `No matching toolchains found for requested specification`, `org.gradle.java.installations.paths`, `org.gradle.java.installations.auto-download`, `./gradlew -q javaToolchains`
- `gradle/wrapper/gradle-wrapper.properties`, `distributionUrl`, `distributionSha256Sum`, `./gradlew wrapper --gradle-version`, `services.gradle.org/distributions`
- `org.gradle.jvmargs`, `GRADLE_OPTS`, `systemProp.https.proxyHost`, `~/.gradle/init.d`

### JVM memory, GC and diagnostics

- `java.lang.OutOfMemoryError: Java heap space`, `Metaspace`, `GC overhead limit exceeded`, `Direct buffer memory`, `unable to create new native thread`, `Compressed class space`, `Requested array size exceeds VM limit`, `Map failed`
- `OOMKilled`, exit code 137, cgroup `memory.max`, `memory.current`, `memory.events`, `oom_kill`, `dmesg`
- `-Xms`, `-Xmx`, `-Xss`, `-XX:MaxMetaspaceSize`, `-XX:MaxDirectMemorySize`, `-XX:MaxRAMPercentage`, `-XX:InitialRAMPercentage`, `-XX:MaxGCPauseMillis`, `-XX:CompressedClassSpaceSize`
- `UseContainerSupport`, container awareness, heap 25% default, leave headroom for off-heap
- `-XX:+HeapDumpOnOutOfMemoryError`, `-XX:HeapDumpPath`, `-XX:+ExitOnOutOfMemoryError`, `-XX:+CrashOnOutOfMemoryError`, `-XX:OnOutOfMemoryError`
- GC choices: G1 (`-XX:+UseG1GC`), Parallel (`-XX:+UseParallelGC`), Serial (`-XX:+UseSerialGC`), ZGC (`-XX:+UseZGC`, `-XX:+ZGenerational` on JDK 21–22), Shenandoah, Epsilon
- Removed flags: `-XX:+UseConcMarkSweepGC`, `-XX:+UseCGroupMemoryLimitForHeap`, `Unrecognized VM option`
- `-Xlog:gc*:file=gc.log:time,uptime,level,tags:filecount=5,filesize=20m`, `jcmd GC.rotate_log`
- `jcmd GC.heap_info`, `jcmd VM.flags`, `jcmd VM.native_memory summary`, `jcmd VM.native_memory baseline`, `jstat -gcutil`, `jcmd JFR.start`, `jfr summary`, `jfr view gc-pauses`, `jfr print --events`
- Metaspace leak, classloader leak, `VM.classloader_stats`, `GC.class_histogram`, native memory tracking, `-XX:NativeMemoryTracking=summary`

### Stack traces, thread dumps and crashes

- `Exception in thread "main"`, `Caused by:`, `Suppressed:`, `... N more`, helpful `NullPointerException` message (JEP 358)
- Application hang, request timeout, thread pool exhaustion, deadlock, `Found one Java-level deadlock`, `BLOCKED`, `WAITING`, `TIMED_WAITING`, `RUNNABLE`, `parking to wait for`, `waiting to lock`, `locked <0x...>`
- `jps -lv`, `jcmd -l`, `ps -ef | grep java`, attach failure, same user, container PID namespace, `-XX:+DisableAttachMechanism`
- `jcmd PID Thread.print -l`, `jstack -l PID`, `kill -3 PID`, `Thread.dump_to_file -format=json`, virtual threads, carrier threads, `nid=0x...`, `top -H -p PID`, `printf '0x%x\n'`
- `jmap -histo:live`, `jcmd GC.class_histogram`, `jcmd GC.heap_dump`, `jmap -dump:live,format=b,file=`, Eclipse MAT, VisualVM
- `jcmd JFR.start`, `JFR.check`, `JFR.dump`, `JFR.stop`, `jdk.ExecutionSample`, high CPU profiling
- `hs_err_pid*.log`, `-XX:ErrorFile`, `Problematic frame`, `SIGSEGV`, core dump, `ulimit -c unlimited`, `replay_pid*.log`, `-XX:+CreateCoredumpOnCrash`
- `StackOverflowError`, `ConcurrentModificationException`, `IllegalMonitorStateException`, `UnsatisfiedLinkError`, `InterruptedException`

### TLS, truststore and certificates

- `javax.net.ssl.SSLHandshakeException: PKIX path building failed`, `sun.security.provider.certpath.SunCertPathBuilderException: unable to find valid certification path to requested target`
- `No subject alternative names present`, `No name matching ... found`, `CertificateExpiredException`, `NotAfter`, `NotBefore`, `SSLPeerUnverifiedException: peer not authenticated`
- `No appropriate protocol (protocol is disabled or cipher suites are inappropriate)`, `Received fatal alert: protocol_version`, `Remote host terminated the handshake`, `algorithm constraints check failed`, disabled SHA-1
- `keytool -printcert -sslserver host:443`, `openssl s_client -showcerts`, `-ext subjectAltName`
- `keytool -list -cacerts`, `keytool -importcert`, `keytool -delete`, `keytool -importkeystore`, `-storetype JKS/PKCS12`, `changeit`
- `$JAVA_HOME/lib/security/cacerts`, `/etc/ssl/certs/java/cacerts`, `update-ca-certificates`, `ca-certificates-java`
- `-Djavax.net.ssl.trustStore`, `-Djavax.net.ssl.trustStorePassword`, `-Djavax.net.ssl.trustStoreType`, `-Djavax.net.debug=ssl,handshake`
- `MAVEN_OPTS`, `org.gradle.jvmargs`, `GRADLE_OPTS`, `JAVA_TOOL_OPTIONS`
- Legacy TLS: `-Djdk.tls.client.protocols=TLSv1.2`, `-Dhttps.protocols=TLSv1.2`, `jdk.tls.disabledAlgorithms`, `jdk.certpath.disabledAlgorithms`
- Corporate proxy MITM, self-signed certificate, private CA, incomplete chain, SAN mismatch, trust-all anti-pattern

### Encoding, locale, timezone and common errors

- `java.nio.charset.MalformedInputException: Input length = 1`, `UnmappableCharacterException`, `error: unmappable character (0x..) for encoding US-ASCII/GBK`
- Mojibake, garbled Chinese, `中文乱码`, question marks in console, `GBK` vs `UTF-8`, `ISO-8859-1`, `file --mime-encoding`, `iconv -f GBK -t UTF-8`
- JEP 400, UTF-8 by default (JDK 18+), `file.encoding`, `native.encoding`, `stdout.encoding`, `stderr.encoding`, `sun.jnu.encoding`, `-Dfile.encoding=COMPAT`, `StandardCharsets.UTF_8`
- `LANG=C`, `LC_ALL`, `C.UTF-8`, `InvalidPathException: Malformed input or input contains unmappable characters`, `chcp 65001`
- `Locale.getDefault()`, `Locale.setDefault`, `Locale.ROOT`, `-Duser.language`, `-Duser.country`, Turkish `i`/`I` case bug, `String.format` decimal comma, CLDR, `java.locale.providers=COMPAT` removed in JDK 23
- `-Duser.timezone=UTC`, `TZ`, `TimeZone.setDefault`, `Instant`, `ZonedDateTime`, `LocalDateTime`, `Date.toString()`, JDBC `TIMESTAMP WITH TIME ZONE`
- Security Manager removed: `Error occurred during initialization of VM` + `java.lang.Error: A command line option has attempted to allow or enable the Security Manager. Enabling a Security Manager is not supported.`, `-Djava.security.manager=allow` rejected on JDK 24+ (JEP 486)
- `InaccessibleObjectException`, `--add-opens java.base/java.lang=ALL-UNNAMED`, `--add-exports`
- `java.net.BindException: Address already in use`, `ss -ltnp 'sport = :8080'`, `lsof -i :8080`
- `java.io.IOException: Too many open files`, `ulimit -n`, `/proc/PID/limits`, `LimitNOFILE`
- `Error: Unable to access jarfile`, `UnsupportedClassVersionError`, `NoSuchMethodError`, `NoClassDefFoundError: Could not initialize class`

### Chinese search terms / 中文关键词

- JDK 安装与切换：`切换 JDK`、`Java 版本不对`、`JAVA_HOME 配置`、`环境变量不生效`、`javac 找不到`、`多版本 Java`
- 编译运行：`找不到主类`、`打 jar 包`、`可执行 jar`、`classpath 配置`、`模块路径`、`依赖包找不到`、`版本不兼容`
- Maven / Gradle：`依赖冲突`、`本地仓库损坏`、`清理 maven 缓存`、`mvnw 下载失败`、`Gradle 缓存`、`gradlew 下载失败`、`构建失败`、`工具链找不到`
- JVM 内存与 GC：`内存溢出`、`堆内存不足`、`元空间溢出`、`OOM`、`容器 OOMKilled`、`GC 停顿`、`垃圾回收`、`堆转储`、`内存泄漏`、`线程数过多`
- 诊断：`线程卡死`、`进程假死`、`死锁`、`线程堆栈`、`高 CPU`、`jstack`、`jmap`、`jcmd`、`崩溃日志`、`hs_err`
- TLS / 证书：`证书不受信任`、`HTTPS 调用失败`、`PKIX`、`自签名证书`、`导入证书`、`信任库`、`握手失败`、`证书过期`、`域名不匹配`
- 编码与区域：`中文乱码`、`编码错误`、`字符集`、`时区不对`、`Locale 问题`、`土耳其`、`Security Manager 报错`
