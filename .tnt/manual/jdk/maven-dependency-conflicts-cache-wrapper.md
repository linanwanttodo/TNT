---
title: Maven Dependency Conflicts, Cache and Wrapper
domain: jdk
tags: [maven, mvn, dependency-conflict, dependency-tree, m2, cache, wrapper, mvnw, pom, bom]
symptoms:
  - "Could not resolve dependencies"
  - "The following artifacts could not be resolved"
  - "Non-resolvable parent POM"
  - "NoSuchMethodError or NoClassDefFoundError after adding a dependency"
  - "dependencies.dependency.version is missing"
  - "was cached in the local repository, resolution will not be reattempted"
  - "Unsupported class file major version"
  - "PKIX path building failed during Maven download"
  - "Maven uses the wrong Java version"
  - "Maven 依赖冲突 / 本地仓库损坏 / mvnw 下载失败"
risk: medium
---

# Maven Dependency Conflicts, Cache and Wrapper

## When to use

Use this page when Maven fails to resolve dependencies, picks an unexpected library version, leaves stale or corrupt artifacts in `~/.m2/repository`, downloads slowly or not at all, or when you need a reproducible build with the Maven Wrapper (`mvnw`). As of early 2027 the stable lines are Maven 3.10.x and 3.9.x; Maven 4.0 was still at release-candidate stage, so keep production builds on Maven 3 unless you are deliberately testing Maven 4.

## 30-second triage

1. Check which Maven and JDK you are actually running:

   ```sh
   mvn -version
   ./mvnw -version 2>/dev/null || true
   ```

   Healthy: the output shows the Maven version, the Java version, and the runtime path (`runtime: /usr/lib/jvm/...`). If `runtime:` points at the wrong JDK, fix that first using the JDK switching page.

2. Locate the local repository and inspect the failing dependency tree:

   ```sh
   mvn -q help:evaluate -Dexpression=settings.localRepository -DforceStdout; echo
   mvn dependency:tree -Dincludes=com.fasterxml.jackson.core:jackson-databind > /tmp/mvn-tree.txt
   head -40 /tmp/mvn-tree.txt
   ```

   Healthy: one selected version per artifact, and no `omitted for conflict` line that disagrees with your expectation.

3. Decide the branch:

   - Resolution/download failure → check network, mirror, `.lastUpdated` files, and `-U`.
   - Runtime `NoSuchMethodError` / `NoClassDefFoundError` → dependency conflict; fix mediation.
   - Build only breaks on a new JDK with `Unsupported class file major version` → plugin or Maven version too old.
   - Need everyone to use the same Maven → wrapper section.

## Stop the bleeding

- Keep the full failure: rerun the failing command with `-e` for the stack trace and `-X` for debug output, saving to a file (`mvn -e -X clean verify > /tmp/mvn-debug.log 2>&1`). `-X` is noisy and may include repository URLs; strip credentials before sharing.
- Do not start by deleting all of `~/.m2/repository`. That forces a full re-download, breaks offline builds, and destroys locally installed SNAPSHOTs.
- Back up any POM or settings file before editing: `cp pom.xml /tmp/pom.xml.bak.$(date +%F)`.
- Never use `-Dmaven.wagon.http.ssl.insecure=true` or disable certificate checks to get past a corporate proxy; fix the truststore instead (see the TLS page).
- Use an isolated repository for experiments so the shared cache stays intact:

  ```sh
  mvn -Dmaven.repo.local=/tmp/m2-experiment -B clean verify
  ```

## Root cause and investigation

**How Maven chooses a version.** Maven uses nearest-wins mediation: the dependency closest to the project wins, and at equal depth the first declaration wins. `<dependencyManagement>` overrides transitive versions, and importing a BOM (`<type>pom</type>`, `<scope>import</scope>`) gives you a managed version table. A conflict that Maven resolves "successfully" often appears only at runtime as `NoSuchMethodError`, `AbstractMethodError`, `LinkageError`, or `ClassNotFoundException`.

```sh
mvn dependency:tree -Dverbose -Dincludes=com.fasterxml.jackson.core:jackson-databind
mvn dependency:tree -DoutputFile=/tmp/mvn-tree.txt
```

On Maven 3.x, `-Dverbose` also lists omitted and duplicate versions (`(version managed from ...)`, `(omitted for conflict with ...)`). Read the path from the root to the artifact: whoever introduces the unwanted version is the place to exclude or constrain it. `mvn help:effective-pom -Doutput=/tmp/effective-pom.xml` shows the merged POM after inheritance and BOM imports.

**Cache and `.lastUpdated` markers.** Failed downloads leave `*.lastUpdated` files next to the missing artifact, and Maven will not retry until the update interval elapses unless you pass `-U`.

```sh
find ~/.m2/repository -name '*.lastUpdated' | head -20
cat ~/.m2/repository/com/example/foo/1.2.3/foo-1.2.3.jar.lastUpdated 2>/dev/null
```

The file content records the repository URL and the error (for example `ConnectException` or `401`). `mvn -U clean verify` forces update checks and retries failed resolutions. `mvn -o clean verify` proves the build works entirely from cache; if it fails, some artifact was never downloaded or was deleted.

**Settings, mirrors, and proxies.** Maven reads the user settings (`~/.m2/settings.xml`) and the global settings (`$MAVEN_HOME/conf/settings.xml`). A misconfigured `<mirror>` can hide artifacts, and a proxy or missing CA causes TLS errors during downloads.

```sh
mvn help:effective-settings -Doutput=/tmp/effective-settings.xml
rg -n '<mirror>|<proxy>|<server>|localRepository' ~/.m2/settings.xml /tmp/effective-settings.xml 2>/dev/null
```

`MAVEN_OPTS` holds JVM options (memory, truststore, encoding), while `MAVEN_ARGS` (Maven 3.9+) adds CLI arguments. Project-level `.mvn/jvm.config` and `.mvn/maven.config` are committed and affect everyone.

**Old plugins on new JDKs.** Maven itself runs on Java 8+ in the 3.9/3.10 lines, but plugins embed old bytecode parsers. On JDK 25 a plugin may fail with `Unsupported class file major version 69` (or similar). Upgrade Maven and the plugin; if you cannot yet, run Maven with an older `JAVA_HOME` while compiling with `maven.compiler.release`.

**Wrapper downloads.** `./mvnw` downloads the Maven distribution named in `.mvn/wrapper/maven-wrapper.properties` into `~/.m2/wrapper/dists`. Failures come from no network or proxy, a bad `distributionUrl`, checksum mismatch after `wrapper:lockdown`, or running with a JRE when the wrapper type is `only-script` (it needs `javac` on first download). The `bin` type bundles `.mvn/wrapper/maven-wrapper.jar` and needs only `java`.

## Solutions

### Safe default

1. Diagnose the conflict, then pin the version centrally. Prefer importing the library's BOM in `<dependencyManagement>`; otherwise pin the single artifact:

   ```xml
   <dependencyManagement>
     <dependencies>
       <dependency>
         <groupId>com.fasterxml.jackson</groupId>
         <artifactId>jackson-bom</artifactId>
         <version>2.18.2</version> <!-- use the version your project targets -->
         <type>pom</type>
         <scope>import</scope>
       </dependency>
     </dependencies>
   </dependencyManagement>
   ```

2. Exclude a transitive dependency only when a specific path pulls in something unwanted:

   ```xml
   <dependency>
     <groupId>com.example</groupId>
     <artifactId>foo</artifactId>
     <version>1.2.3</version>
     <exclusions>
       <exclusion>
         <groupId>commons-logging</groupId>
         <artifactId>commons-logging</artifactId>
       </exclusion>
     </exclusions>
   </dependency>
   ```

3. Make convergence fail the build instead of discovering it in production. Bind `maven-enforcer-plugin` to `validate` (check the current plugin version before committing):

   ```xml
   <plugin>
     <groupId>org.apache.maven.plugins</groupId>
     <artifactId>maven-enforcer-plugin</artifactId>
     <version>3.5.0</version>
     <executions>
       <execution>
         <id>enforce</id>
         <goals><goal>enforce</goal></goals>
         <configuration>
           <rules><dependencyConvergence/></rules>
         </configuration>
       </execution>
     </executions>
   </plugin>
   ```

   `dependencyConvergence` fails when two paths resolve the same artifact to different versions. `requireUpperBoundDeps` is a stricter built-in alternative that often flags the same conflicts earlier.

4. Repair a bad cache entry surgically. First confirm the failure is a download problem, not a POM conflict, then remove only the affected version directory:

   ```sh
   ls -la ~/.m2/repository/com/example/foo/1.2.3/
   # DANGER: deletes the cached artifact for that version; requires network to re-download.
   # Do not do this for artifacts you installed locally with `mvn install` and cannot fetch again.
   rm -rf ~/.m2/repository/com/example/foo/1.2.3
   mvn -U -pl module -am clean verify
   ```

   The plugin equivalent is `mvn dependency:purge-local-repository -DincludeGroupIds=com.example -DincludeArtifactIds=foo -DreResolve=true` (also **DANGER**: removes those artifacts from the local repository and re-downloads them). After any cache repair, verify offline once: `mvn -o -B clean verify`.

5. Adopt the wrapper so every developer and CI job uses the same Maven:

   ```sh
   mvn wrapper:wrapper -Dmaven=3.9.16 -Dtype=only-script
   mvn wrapper:lockdown
   ./mvnw -v
   ./mvnw -B clean verify
   ```

   Use `-Dtype=bin` if the build machine has only a JRE or your project allows a committed binary JAR. `wrapper:lockdown` records `distributionSha256Sum` / `distributionSha512Sum` in `.mvn/wrapper/maven-wrapper.properties`, and the wrapper refuses to run anything else. Commit `mvnw`, `mvnw.cmd`, `.mvn/wrapper/maven-wrapper.properties`, and for `bin` also `.mvn/wrapper/maven-wrapper.jar`. Rerun `mvn wrapper:lockdown` whenever you change the Maven version.

6. Configure JVM-level settings through `MAVEN_OPTS` or `.mvn/jvm.config` instead of editing the Maven script:

   ```sh
   export MAVEN_OPTS="-Xmx1g -Dfile.encoding=UTF-8"
   ```

   For a corporate CA, add `-Djavax.net.ssl.trustStore=/opt/company/truststore.p12` (and password/type if needed) to `MAVEN_OPTS`; see the TLS page for creating the truststore safely.

### Alternatives and trade-offs

- **`dependencyManagement` / BOM import**: central, reviewable, and survives new transitive paths. Best default for multi-module projects. Risk: a BOM may lag behind the library version you need.
- **`<exclusions>`**: precise and minimal, but brittle when the dependency graph changes, and excluding too much causes runtime `NoClassDefFoundError`.
- **`resolutionStrategy`-style forcing**: Maven has no exact equivalent, but `<dependencyManagement>` entries override transitive versions; forcing without understanding can create binary incompatibility.
- **Maven 3.10.x vs 3.9.x vs 4.0**: 3.10 aligns with Maven 4's Resolver 2.0 while still running on Java 8+; 3.9.x is the conservative maintenance line. Maven 4 requires Java 17 and was still RC in early 2027; test it in CI, not as the only build.
- **Isolated local repository (`-Dmaven.repo.local`)**: proves a clean build and avoids polluting the shared cache; costs a full download and disk space.
- **Offline mode (`-o`)**: fast and deterministic in air-gapped CI when the cache is pre-populated; fails on any missing artifact or SNAPSHOT update.
- **Settings mirror / proxy**: required in many corporate networks; keep credentials out of the repository and prefer encrypted settings or environment-injected values.

## Verify the fix

```sh
mvn -B clean verify
mvn -o -B clean verify
mvn dependency:tree -Dincludes=com.fasterxml.jackson.core:jackson-databind
mvn dependency:build-classpath -Dmdep.outputFile=/tmp/mvn-cp.txt -q
tr ':' '\n' < /tmp/mvn-cp.txt | sort | uniq -d
./mvnw -v
```

Passing result: both online and offline builds succeed; the dependency tree shows exactly one intended version; the duplicate-JAR check prints nothing; `./mvnw -v` reports the pinned Maven and expected Java runtime. For runtime conflicts, start the application and exercise the code path that previously threw `NoSuchMethodError`.

## Rollback and aftercare

- Restore the previous `pom.xml` with `git diff pom.xml` / `git restore pom.xml` (or your backup copy); re-run `mvn -B clean verify`.
- If you deleted cached artifacts, re-download with `mvn -U`; if the artifact was a local-only `mvn install`, rebuild and reinstall that module.
- If the wrapper is broken or locked to a bad checksum, restore the wrapper files from version control, or regenerate them with `mvn wrapper:wrapper -Dmaven=3.9.16` (use your target version) and rerun `mvn wrapper:lockdown`.
- Restore `~/.m2/settings.xml` from backup if mirror/proxy changes caused failures.
- Aftercare: keep BOM versions in one place, run enforcer in CI, commit the wrapper, and avoid committing user-specific settings or credentials.

## Common mistakes

- Deleting `~/.m2/repository` as a first response; it hides the real error and wastes time re-downloading everything.
- Using `-Dmaven.wagon.http.ssl.insecure=true` or HTTP mirrors to silence TLS errors.
- Editing a transitive dependency by adding `<version>` at every call site instead of managing it once.
- Forgetting `-U` after a failed download, then blaming a "corrupt cache" while `.lastUpdated` markers remain.
- Committing `settings.xml` with credentials or a personal `localRepository` path.
- Running system `mvn` while the project expects `./mvnw`, so local and CI Maven versions differ.
- Adding exclusions without checking that another path still provides the class, causing runtime `NoClassDefFoundError`.
- Ignoring plugin/JDK compatibility and downgrading Java instead of upgrading the plugin.
- Sharing `mvn -X` logs without checking for repository credentials or tokens.

## Official documentation

- [Oracle JDK documentation](https://docs.oracle.com/en/java/javase/) — official JDK tool guides and release notes.
- [OpenJDK](https://openjdk.org/) — OpenJDK projects, JEPs and release information.
- [Maven guides](https://maven.apache.org/guides/) — official Maven dependency, plugin and build guides.
- [Gradle user guide](https://docs.gradle.org/current/userguide/userguide.html) — official Gradle build, dependency and toolchain reference.

## Related pages

- [Install and Switch JDKs](./jdk-install-and-switch.md)
- [Gradle Dependency Conflicts, Cache and Wrapper](./gradle-dependency-conflicts-cache-wrapper.md)
- [TLS, Truststores and Certificate Errors](./tls-truststore-cert-errors.md)
- [javac, java, jar, Classpath and Module Path](./javac-java-jar-classpath.md)
