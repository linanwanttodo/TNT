---
title: Maven Dependency Conflicts, Exclusions, BOMs, and Classpath Errors
domain: maven-gradle
tags:
- maven
- dependencies
- conflict
- dependency-tree
- enforcer
- bom
- classpath
symptoms:
- NoSuchMethodError or ClassNotFoundException at runtime
- multiple versions of the same library on the classpath
- dependency:tree shows unexpected transitive versions
- BOM or dependencyManagement not taking effect
risk: medium
---

# Maven Dependency Conflicts, Exclusions, BOMs, and Classpath Errors

## When to use

Use this page when a Maven build succeeds but runtime fails with missing/duplicate classes or methods, when transitive dependencies pull conflicting versions, or when a BOM/exclusion does not behave as expected.

## 30-second triage

1. Show the resolved tree for the failing module: `mvn dependency:tree -Dverbose -Dincludes=groupId:artifactId`.
2. Check the effective POM for dependencyManagement/BOM import: `mvn help:effective-pom -Doutput=/tmp/effective-pom.xml`.
3. List duplicate classes on the classpath with `mvn dependency:build-classpath -Dmdep.outputFile=/tmp/cp.txt` and inspect the runtime classpath.

## Stop the bleeding

- Do not blindly add random exclusions until the runtime error is reproduced and the tree is captured.
- Keep the failing dependency tree output (`mvn dependency:tree > tree.txt`) before changing versions.
- Avoid upgrading several libraries at once; isolate one conflict at a time.

## Root cause and investigation

### Nearest-wins mediation

Maven selects the closest declaration; a direct dependency overrides a deeper transitive one. Check whether the version you expect is actually direct or managed.

### BOM import scope

A BOM must be imported with `<type>pom</type><scope>import</scope>` inside `<dependencyManagement>`; importing it as a normal dependency does not manage versions.

### Exclusions hide required transitive deps

Excluding a group/artifact removes the whole subtree; verify runtime needs and add explicit dependencies for required modules.

### Classpath ordering and provided scope

`provided` and `test` dependencies are not on the runtime classpath; application servers may supply different versions than your build.

### Duplicate classes from shaded/uber jars

A fat jar plus individual dependencies can load different versions. Inspect `jar tf` and use dependency analysis tools.

## Solutions

### Safe default

- Use `dependencyManagement` or a BOM to pin versions centrally; example:
```xml
<dependencyManagement>
  <dependencies>
    <dependency>
      <groupId>com.fasterxml.jackson</groupId>
      <artifactId>jackson-bom</artifactId>
      <version>2.18.2</version>
      <type>pom</type>
      <scope>import</scope>
    </dependency>
  </dependencies>
</dependencyManagement>
```

- Exclude a specific transitive dependency only where needed:
```xml
<dependency>
  <groupId>com.example</groupId>
  <artifactId>service</artifactId>
  <version>1.2.3</version>
  <exclusions>
    <exclusion>
      <groupId>org.slf4j</groupId>
      <artifactId>slf4j-simple</artifactId>
    </exclusion>
  </exclusions>
</dependency>
```

- Enforce convergence with `maven-enforcer-plugin` (`dependencyConvergence`) in CI; run `mvn -Dverbose dependency:tree` and verify the expected versions.
### Alternatives and trade-offs

- Use `mvn dependency:analyze` to find used-undeclared and declared-unused dependencies; treat its output as a lead, not a command to delete blindly.
- For plugin/library conflicts, isolate in a minimal reproduction POM; this is faster than debugging a large reactor.
- Gradle users can inspect `dependencyInsight`; see the Gradle pages for equivalent workflows.

## Verify the fix

- `mvn dependency:tree -Dincludes=<group>:<artifact>` shows exactly one expected version per artifact.
- `mvn clean verify` and the runtime smoke test both pass; reproduce the original NoSuchMethodError case.
- `mvn enforcer:enforce` (or the full build with the enforcer plugin) reports no convergence violation.

## Rollback and aftercare

- Revert the POM changes with `git diff`/`git checkout -- pom.xml` only if the POM was clean before; otherwise reverse the specific edit.
- Re-run the dependency tree and runtime smoke test after rollback.
- Record the conflicting versions and chosen resolution in the PR/commit message.

## Common mistakes

- Adding exclusions for everything instead of fixing the version declaration.
- Importing a BOM as a regular dependency and expecting version management.
- Testing only `mvn package` while the failure occurs at runtime with a different classpath.
- Ignoring `provided`/container classpath differences.

## Official documentation

- [Maven dependency mechanism](https://maven.apache.org/guides/introduction/introduction-to-dependency-mechanism.html) — mediation, scopes, exclusions and BOM imports.
- [Maven dependency plugin](https://maven.apache.org/plugins/maven-dependency-plugin/) — dependency:tree, analyze and build-classpath.
- [Maven Enforcer](https://maven.apache.org/enforcer/) — dependency convergence and banned dependencies.

## Related pages

- [Maven settings](./maven-settings-mirrors-proxies-auth.md)
- [Gradle dependencies](./gradle-dependencies-and-multiproject.md)
- [JDK manual](../jdk/INDEX.md)
