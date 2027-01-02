---
title: 'IntelliJ IDEA: Run Configurations, Debugger, Breakpoints, and Remote Debug'
domain: ide
tags:
- intellij
- idea
- debugger
- run-configuration
- breakpoints
- remote-debug
- jvm
symptoms:
- IDEA debugger does not stop at breakpoints or cannot connect
- run configuration fails with classpath or main class errors
- remote JVM debug port not listening or connection refused
- hot swap / reload classes not working
risk: medium
---

# IntelliJ IDEA: Run Configurations, Debugger, Breakpoints, and Remote Debug

## When to use

Use this page when IntelliJ run/debug configurations fail, breakpoints are skipped, or remote JVM debugging cannot attach. Check the run configuration and JDK first.

## 30-second triage

1. Read the Run/Debug console first line: main class, classpath, module, JDK and VM options.
2. Check `Run > Edit Configurations` for module, main class, working directory, environment and VM options.
3. For remote debug, verify the target JVM has the JDWP agent listening (`ss -ltnp | grep 5005` or `jcmd <pid> VM.command_line`).

## Stop the bleeding

- Do not expose JDWP (`-agentlib:jdwp=...address=*:5005`) on untrusted networks; it grants code execution capability.
- Do not change production JVM flags for debugging without approval; use a local/staging instance.
- Back up run configurations (they live in `.idea/runConfigurations` or workspace.xml) before bulk edits.

## Root cause and investigation

### Wrong module or classpath

Run configuration uses a module that does not include the main class or dependencies; check module scope and Build > Rebuild Project.

### JDK mismatch

Run configuration uses a different JDK than project/build tool; verify SDK and VM options.

### Breakpoints skipped

Breakpoints may be muted, in excluded classes, or the debugger uses a different class version; rebuild and check breakpoint icons.

### Remote JDWP not listening

Target JVM missing `-agentlib:jdwp=transport=dt_socket,server=y,suspend=n,address=127.0.0.1:5005` or firewall blocks port; use SSH tunnel if remote.

### Hot swap limits

JVM HotSwap only supports limited method body changes; structural changes need restart or JRebel-like tools.

## Solutions

### Safe default

- Create a clean run configuration: `Run > Edit Configurations > + > Application`, select the correct module and main class, set JDK and working directory.
- Rebuild before debugging: `Build > Rebuild Project`; verify breakpoints are enabled and not muted.
- Remote debug safely: start target with `-agentlib:jdwp=transport=dt_socket,server=y,suspend=n,address=127.0.0.1:5005`, forward via `ssh -L 5005:127.0.0.1:5005 user@host`, then create a Remote JVM Debug config on localhost:5005.
- For tests, use the gutter run/debug icon or a Test run configuration; check test runner and working directory.
### Alternatives and trade-offs

- Use `jdb`/`jcmd` for minimal remote inspection when IDE attach is unavailable.
- Attach debugger with `suspend=y` only for startup issues; `suspend=n` avoids blocking the service.
- For containers, publish JDWP only to localhost or use `kubectl port-forward`; never expose publicly.

## Verify the fix

- Run configuration starts the expected main class with the intended JDK and classpath.
- Breakpoint hits and variables evaluate; stepping works.
- Remote debug connects and shows threads/variables; close the debug session when done.

## Rollback and aftercare

- Restore previous run configuration from backup/VCS.
- Stop remote debug agent/tunnel and restart the target without JDWP if it was temporary.
- Rebuild and rerun the app to confirm normal behavior.

## Common mistakes

- Exposing JDWP on `0.0.0.0` in production.
- Debugging stale compiled classes without rebuilding.
- Mixing test and application classpaths.
- Forgetting to remove temporary JVM debug flags after investigation.

## Official documentation

- [IntelliJ IDEA run/debug configurations](https://www.jetbrains.com/help/idea/run-debug-configuration.html) — application, test and remote configurations.
- [IntelliJ IDEA debugging](https://www.jetbrains.com/help/idea/debugging-code.html) — breakpoints, stepping, evaluate and hot swap.
- [JDK JPDA documentation](https://docs.oracle.com/javase/8/docs/technotes/guides/jpda/) — JDWP agent and transport options.

## Related pages

- [IDEA JDK and sync](./intellij-jdk-project-sync.md)
- [JDK manual](../jdk/INDEX.md)
- [JVM diagnostics](../jdk/stack-traces-thread-dumps.md)
