---
title: Install and Switch JDKs
domain: jdk
tags: [jdk, install, java-home, update-alternatives, sdkman, mise, asdf, path, version]
symptoms:
  - "java -version shows the wrong version"
  - "javac -version differs from java -version"
  - "JAVA_HOME is not set"
  - "The JAVA_HOME environment variable is not defined correctly"
  - "ERROR: JAVA_HOME is not set and no 'java' command could be found"
  - "update-alternatives: error: no alternatives for java"
  - "Maven or Gradle runs with a different JDK than the terminal"
  - "UnsupportedClassVersionError after installing a new Java"
  - "切换 JDK 不生效 / Java 环境变量配置"
risk: medium
---

# Install and Switch JDKs

## When to use

Use this page when you need to install a JDK, switch between Java versions for a project or CI job, or fix a mismatch where `java`, `javac`, Maven, Gradle, or an IDE each pick a different JDK. It covers Linux package managers and alternatives, per-user version managers, per-project pinning, and the macOS and Windows differences that matter. As of early 2027 the current LTS lines are JDK 25 (released September 2025) and JDK 21; JDK 27 is the latest non-LTS release.

## 30-second triage

1. Print every JDK entry point you actually have:

   ```sh
   java -version
   javac -version
   echo "JAVA_HOME=${JAVA_HOME:-<unset>}"
   which -a java javac
   ```

   Healthy output: both versions share the same major (for example `openjdk version "21.0.13.1"` and `javac 21.0.13.1`), and `JAVA_HOME` is the install root, not a `bin` directory.

2. Resolve the real binaries and list installed JVMs:

   ```sh
   readlink -f "$(command -v java)"
   readlink -f "$(command -v javac)"
   ls -1 /usr/lib/jvm 2>/dev/null || true
   update-alternatives --display java 2>/dev/null | head -12 || true
   ```

   Healthy output: `readlink -f` points into the same JDK directory for both commands, and the alternatives line `link currently points to` names the JDK you expect.

3. Ask the build tools which JVM they use, then branch:

   ```sh
   mvn -version 2>/dev/null | head -3 || true
   ./gradlew --version 2>/dev/null | grep -E 'Gradle |JVM:' || true
   ```

   Gradle prints `Launcher JVM:` and `Daemon JVM:` lines; the grep matches both. If `java` is right but `javac`, Maven, or Gradle is wrong, go to **Root cause and investigation**. If you just need to switch a project, jump to **Safe default**.

## Stop the bleeding

- Do not uninstall the old JDK yet. Keep at least one known-good JDK path until the new one is verified.
- Pin the current shell only, so you can test before making anything permanent:

  ```sh
  export JAVA_HOME=/usr/lib/jvm/java-21-openjdk-amd64
  export PATH="$JAVA_HOME/bin:$PATH"
  hash -r
  ```

- Before editing `~/.bashrc`, `~/.zshrc`, or `~/.profile`, copy it: `cp ~/.bashrc ~/.bashrc.bak.$(date +%F)`. A syntax error there breaks every new shell.
- Avoid switching the system default with `sudo update-alternatives` during a deployment or while other services are running. It changes the JDK for every user and every service on the host.
- Stop build daemons after a switch; they keep their original JVM: `./gradlew --stop` and, for Maven, no daemon exists by default.

## Root cause and investigation

Almost every "wrong Java version" has one of these causes.

**PATH order versus `JAVA_HOME`.** `java` and `javac` are resolved from `PATH`, while Maven, Gradle, and many scripts prefer `JAVA_HOME` when it is set. That is how you get `java 21` in the terminal and Maven running on Java 8.

```sh
printf '%s\n' "$PATH" | tr ':' '\n' | nl | head -20
type -a java javac
```

Interpretation: the first `java` and `javac` on `PATH` win. If `/usr/bin/java` appears before `$JAVA_HOME/bin/java`, either put `$JAVA_HOME/bin` first or stop exporting a conflicting `JAVA_HOME`.

**`JAVA_HOME` points at the wrong directory.** It must be the install root, for example `/usr/lib/jvm/java-21-openjdk-amd64` or `C:\Program Files\Eclipse Adoptium\jdk-21.0.x-hotspot`. Common wrong values are `.../bin`, `.../bin/java`, or a JRE directory (`.../jre`). Check with:

```sh
ls -l "$JAVA_HOME/bin/java" "$JAVA_HOME/bin/javac"
```

If `javac` is missing, you installed a JRE or `openjdk-21-jre-headless`, not a JDK. Install the `-devel` / `-jdk` package.

**Shell startup files disagree.** Login shells read `~/.profile` or `~/.bash_profile`; interactive non-login shells read `~/.bashrc`; zsh reads `~/.zshrc`. System-wide files under `/etc/profile.d/` or `/etc/environment` may set an older `JAVA_HOME`. Find the last writer:

```sh
rg -n 'JAVA_HOME|/bin/java|jdk' ~/.bashrc ~/.profile ~/.bash_profile ~/.zshrc /etc/environment /etc/profile.d 2>/dev/null
```

Then test a clean login shell:

```sh
bash -lc 'echo "$JAVA_HOME"; java -version; javac -version'
```

**`sudo` drops the environment.** `sudo` resets `JAVA_HOME` by default. Either use `sudo -E java ...`, pass it explicitly (`sudo JAVA_HOME="$JAVA_HOME" mvn ...`), or configure the system JDK with alternatives. Do not rely on your user shell profile for root commands.

**Alternatives, shims, and IDEs.** On Debian/Ubuntu, `/usr/bin/java` is an alternatives symlink and `/usr/lib/jvm/java-8-openjdk-amd64/bin/java` links to `../jre/bin/java`. Version managers (SDKMAN, mise, asdf, jenv) add shims earlier on `PATH`. IDEs and desktop launchers often keep their own JDK setting and do not read shell startup files at all. Gradle keeps a daemon alive with the old JVM until `./gradlew --stop` or `--no-daemon`.

**Platform notes.** macOS: `/usr/libexec/java_home -V` lists installed JDKs and `$(/usr/libexec/java_home -v 21)` prints the path for version 21. Windows: use `where.exe java` and `echo %JAVA_HOME%`; an Oracle shim in `C:\Program Files\Common Files\Oracle\Java\javapath` may precede your JDK on `PATH`.

## Solutions

### Safe default

1. Install a JDK with the platform package manager when a suitable version exists.

   ```sh
   # Debian/Ubuntu: confirm exact package names first
   apt-cache search '^openjdk-[0-9]+-jdk$'
   sudo apt update && sudo apt install -y openjdk-21-jdk
   ```

   ```sh
   # Fedora/RHEL
   dnf search openjdk | head
   sudo dnf install -y java-21-openjdk-devel
   ```

   ```sh
   # Arch
   sudo pacman -S jdk21-openjdk
   ```

   macOS (Homebrew): `brew install --cask temurin@21` (or `brew install openjdk@21`). Windows: `winget search Temurin` then `winget install --id EclipseAdoptium.Temurin.21.JDK` (confirm the id from the search output). If the distro lacks the version you need, install a tarball under `/opt/jdk-25` and register it manually as shown below.

2. Set `JAVA_HOME` and prepend its `bin` for the current shell, then verify.

   ```sh
   export JAVA_HOME=/usr/lib/jvm/java-21-openjdk-amd64
   export PATH="$JAVA_HOME/bin:$PATH"
   hash -r
   java -version
   javac -version
   ```

   Expected: both report the same major version. Make it persistent only after this works: add the same two `export` lines to the startup file your shell actually reads, then confirm with `bash -lc 'echo $JAVA_HOME; java -version'`.

3. For a manual JDK under `/opt`, register it with alternatives so it has a stable path and can be switched system-wide:

   ```sh
   sudo tar -xzf /tmp/jdk-25-linux-x64.tar.gz -C /opt
   JDK_DIR=$(ls -d /opt/jdk-25* | head -1)
   echo "$JDK_DIR"   # confirm the extracted directory name
   sudo update-alternatives --install /usr/bin/java java "$JDK_DIR/bin/java" 2500
   sudo update-alternatives --install /usr/bin/javac javac "$JDK_DIR/bin/javac" 2500
   sudo update-alternatives --config java
   sudo update-alternatives --config javac
   ```

   Verify the archive checksum before extracting when the vendor publishes one (`sha256sum -c jdk-25-linux-x64.tar.gz.sha256`). Remember that alternatives does not set `JAVA_HOME`; set that separately if Maven or Gradle needs it.

4. For per-user, per-project switching, use one version manager and commit its project file.

   - **mise**: `mise ls-remote java | tail` to see available versions, `mise use -g java@25` for the global default, `mise use java@21` inside a project to write `mise.toml`, then `mise install` and `mise current java`.
   - **SDKMAN**: `sdk list java` to pick an identifier (identifiers change over time), `sdk install java <identifier>`, `sdk default java <identifier>`, `sdk use java <identifier>`. For projects, create `.sdkmanrc` and run `sdk env` (enable `sdkman_auto_env=true` to switch on `cd`).
   - **asdf**: `asdf plugin add java`, `asdf list all java | tail -20` to pick a version, `asdf install java temurin-21.0.5+11` (example version), then `asdf global java temurin-21.0.5+11` or `asdf local java temurin-21.0.5+11` (writes `.tool-versions`).
   - **jenv**: `jenv add /path/to/jdk`, `jenv global 21`, `jenv local 21`; run `jenv enable-plugin export` if you also want `JAVA_HOME` managed.

5. Pin the JDK for the build, not only the shell. In Gradle, use a toolchain so any JDK can run Gradle while compiling with the right release:

   ```kotlin
   java {
       toolchain { languageVersion = JavaLanguageVersion.of(21) }
   }
   ```

   Check detection with `./gradlew -q javaToolchains`. In Maven, `maven.compiler.release` controls the bytecode level, but Maven itself runs on `JAVA_HOME`; start Maven with the desired `JAVA_HOME` or configure `maven-toolchains-plugin` plus `~/.m2/toolchains.xml`. In containers, pin the image tag (`FROM eclipse-temurin:21-jdk`) and set `JAVA_HOME` in the image rather than inheriting it from a shell.

### Alternatives and trade-offs

- **`update-alternatives --config java`** (and `javac`): system-wide, works for services and `sudo`, but changes every user at once and still does not set `JAVA_HOME`. Use for servers with one JDK; avoid on shared dev machines.
- **Shell `export JAVA_HOME`**: simplest per-user switch, zero install risk, but each shell and each IDE/launcher must be updated, and it leaks into terminals where you forgot it.
- **Version manager (mise/SDKMAN/asdf/jenv)**: best for several projects on one machine and for committing a project version file. Costs: an extra shell hook, shims can surprise scripts, and CI must install the manager or use a setup action.
- **Containers or CI images**: most reproducible, since the JDK is part of the image. Choose an explicit tag (`:21-jdk`, `:25-jdk`) and avoid `:latest`; watch image size for JDK versus JRE bases (JRE is fine for running, not for `javac` or `jlink`).
- **Full Maven toolchains**: lets one Maven JVM compile with another JDK, at the cost of maintaining `~/.m2/toolchains.xml` and plugin configuration. Gradle toolchains are simpler and usually the better choice for mixed-version builds.

## Verify the fix

Run these in a fresh shell, then in the build directory:

```sh
echo "JAVA_HOME=$JAVA_HOME"
readlink -f "$(command -v java)"
readlink -f "$(command -v javac)"
java -version
javac -version
mvn -version | head -3
./gradlew --version | grep -E 'Gradle |JVM:'
```

Passing result: `java` and `javac` report the same major version, `readlink -f` points into the expected JDK, `JAVA_HOME` is that JDK's root, Maven's `runtime:` line and Gradle's `Launcher JVM:`/`Daemon JVM:` lines show the expected version. If Gradle still shows the old JVM, run `./gradlew --stop` and check again. For an IDE, check its project SDK setting separately; shell changes do not affect it.

## Rollback and aftercare

- Shell exports: remove the `export JAVA_HOME` and `PATH` lines (or restore the `.bak` file) and open a new shell.
- Alternatives: `sudo update-alternatives --config java` and choose the previous JDK; verify with `update-alternatives --display java`.
- Version managers: `sdk default java <old>`, `mise use -g java@<old>`, `asdf global java <old>`, or delete the project's `.java-version` / `.tool-versions` / `mise.toml` pin.
- Stop build daemons with `./gradlew --stop` after any switch.
- Aftercare: record the required JDK in the README, CI matrix, and container base image; keep `JAVA_HOME` pointing at the install root; keep the old JDK installed until the new one has built and tested a release.

## Common mistakes

- Setting `JAVA_HOME` to `.../bin` or `.../bin/java`; it must be the directory that contains `bin/`.
- Exporting `JAVA_HOME` but not adding `$JAVA_HOME/bin` to `PATH` (or vice versa), so `java` and `javac` come from different JDKs.
- Installing only a JRE (`openjdk-21-jre-headless`) and then wondering why `javac` is missing.
- Editing `~/.bashrc` while the terminal or login shell reads `~/.profile` or `~/.zshrc`.
- Using `sudo update-alternatives` to change one project's JDK and breaking other services on the host.
- Forgetting `sudo` resets `JAVA_HOME`, or that an IDE, Gradle daemon, or systemd service kept the old JVM.
- Leaving a version manager's shim directory behind a hard-coded `/usr/bin/java` earlier on `PATH`.
- Uninstalling the old JDK before confirming the new one builds and runs the project.

## Official documentation

- [Oracle JDK documentation](https://docs.oracle.com/en/java/javase/) — official JDK tool guides and release notes.
- [OpenJDK](https://openjdk.org/) — OpenJDK projects, JEPs and release information.
- [Maven guides](https://maven.apache.org/guides/) — official Maven dependency, plugin and build guides.
- [Gradle user guide](https://docs.gradle.org/current/userguide/userguide.html) — official Gradle build, dependency and toolchain reference.

## Related pages

- [javac, java, jar, Classpath and Module Path](./javac-java-jar-classpath.md)
- [Maven Dependency Conflicts, Cache and Wrapper](./maven-dependency-conflicts-cache-wrapper.md)
- [Gradle Dependency Conflicts, Cache and Wrapper](./gradle-dependency-conflicts-cache-wrapper.md)
- [Encoding, Locale and Common Runtime Errors](./encoding-locale-runtime-errors.md)
