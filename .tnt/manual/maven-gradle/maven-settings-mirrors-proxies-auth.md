---
title: 'Maven settings.xml: Mirrors, Proxies, Credentials, and Offline Builds'
domain: maven-gradle
tags:
- maven
- settings
- mirror
- proxy
- repository
- auth
- offline
symptoms:
- Maven cannot download dependencies or returns 401/403/407
- repository blocked by mirror or HTTP blocked error
- need corporate proxy or private repository credentials in settings.xml
- Maven ignores settings or uses the wrong local repository
risk: medium
---

# Maven settings.xml: Mirrors, Proxies, Credentials, and Offline Builds

## When to use

Use this page when Maven resolves from the wrong repository, fails through a proxy or mirror, rejects private-repository credentials, or needs an offline/reproducible local repository. Applies to Maven 3.9+ and Maven 4; verify the exact version with `mvn -v`.

## 30-second triage

1. Check which settings are active: `mvn help:effective-settings -DshowPasswords=false` and `mvn -X validate 2>&1 | grep -E "settings|mirror|proxy|repository" | head -40`.
2. Check the local repository location: `mvn help:evaluate -Dexpression=settings.localRepository -q -DforceStdout`.
3. Reproduce with a minimal POM or `mvn -o dependency:get` to separate network/auth from project configuration.

## Stop the bleeding

- Do not paste passwords or tokens into a project `pom.xml` or commit `settings.xml` with credentials; use `~/.m2/settings.xml` or CI secrets with restricted permissions.
- Before deleting `~/.m2/repository`, back up or rename it; deleting only `.lastUpdated` files is safer.
- If a mirror breaks every build, keep a backup of `settings.xml` so you can restore it immediately.

## Root cause and investigation

### Mirror matches too broadly

A `<mirrorOf>*</mirrorOf>` entry redirects every repository, including plugin repositories. Use `central` or a specific id, or add `<mirrorOf>*,!private-repo</mirrorOf>`. Inspect with `mvn help:effective-settings`.

### Proxy configuration not inherited

Settings proxies need `<active>true</active>`, protocol/host/port and nonProxyHosts; check environment `HTTP_PROXY`/`HTTPS_PROXY` too. Maven uses Java proxy properties; `-Dhttps.proxyHost` can override for a run.

### Credentials not attached to the repository id

A `<server><id>` in settings.xml must exactly match the repository or mirror `<id>`. Password encryption with `mvn --encrypt-password` requires the same `settings-security.xml`.

### Stale `.lastUpdated` and partial artifacts

Failed downloads leave `*.lastUpdated` and corrupt jars; remove those markers or use `mvn -U` for snapshots. Verify checksums and avoid deleting the whole cache unless necessary.

### HTTP blocked or TLS trust failure

Maven 3.8.1+ blocks HTTP repositories by default; use HTTPS or explicitly configure a mirror. Java TLS errors need the corporate CA imported into the JDK truststore used by Maven.

## Solutions

### Safe default

- Back up the current settings: `cp ~/.m2/settings.xml ~/.m2/settings.xml.bak`.
- Edit `~/.m2/settings.xml` with mirrors, proxies and servers; keep secrets out of the project repo:
```xml
<settings>
  <mirrors>
    <mirror>
      <id>corp-mirror</id>
      <mirrorOf>central</mirrorOf>
      <url>https://artifactory.example.com/maven-central</url>
    </mirror>
  </mirrors>
  <servers>
    <server>
      <id>private-repo</id>
      <username>${env.MAVEN_USER}</username>
      <password>${env.MAVEN_TOKEN}</password>
    </server>
  </servers>
</settings>
```

- Verify effective settings and download one dependency: `mvn help:effective-settings -DshowPasswords=false` then `mvn -U dependency:get -Dartifact=org.slf4j:slf4j-api:2.0.17`.
### Alternatives and trade-offs

- Project `.mvn/maven.config` can pass `-s` or `-gs` for a repository-specific settings file, but never commit credentials.
- A dedicated local repository (`-Dmaven.repo.local=/path/repo`) isolates CI or experimental builds; expect larger disk usage.
- Offline mode (`mvn -o`) works only when all dependencies/plugins are already cached; use `dependency:go-offline` beforehand.

## Verify the fix

- `mvn -v` shows the intended Maven and Java versions.
- `mvn help:effective-settings` shows the expected mirror, proxy and local repository.
- A clean build (`mvn -U clean verify`) resolves dependencies without authentication or TLS errors.

## Rollback and aftercare

- Restore `~/.m2/settings.xml` from the backup and rerun the build.
- If you removed `.lastUpdated` markers or artifacts, rerun `mvn -U` to repopulate them.
- Document any repository/mirror id and credential source in the project README or CI configuration.

## Common mistakes

- Using `<mirrorOf>*</mirrorOf>` and accidentally mirroring private repositories to a public mirror.
- Committing plaintext credentials in `settings.xml` or `pom.xml`.
- Deleting the entire `~/.m2/repository` instead of the specific corrupt artifact or `.lastUpdated` files.
- Assuming Maven uses the shell proxy when Java has separate proxy properties.

## Official documentation

- [Maven settings reference](https://maven.apache.org/settings.html) — mirrors, proxies, servers and profiles.
- [Maven guides](https://maven.apache.org/guides/) — repository and dependency resolution behavior.
- [Maven Wrapper](https://maven.apache.org/wrapper/) — pinning Maven versions in a repository.

## Related pages

- [Maven dependency conflicts](./maven-dependencies-conflicts.md)
- [JDK manual](../jdk/INDEX.md)
- [Networking manual](../network/INDEX.md)
