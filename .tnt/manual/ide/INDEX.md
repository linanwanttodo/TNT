---
title: "ide Manual Index"
domain: ide
tags: [ide, index, troubleshooting]
symptoms:
  - "find ide troubleshooting or configuration help"
risk: low
---

# ide Manual Index

Practical troubleshooting and configuration guides. Start with the page whose symptoms match, then follow its triage and safe default steps.

## Pages

| Page | Title | Use when / symptoms |
| --- | --- | --- |
| [intellij-jdk-project-sync](./intellij-jdk-project-sync.md) | IntelliJ IDEA: JDK, Project SDK, Maven/Gradle Sync, and Module Resolution | IDEA shows wrong Java version or language level; Maven/Gradle sync fails or modules are missing |
| [intellij-indexes-caches-performance](./intellij-indexes-caches-performance.md) | IntelliJ IDEA: Indexes, Caches, Plugins, and Performance Tuning | IDEA is slow, freezes or constantly indexes files; classes or methods show red after code changes |
| [intellij-run-debug-configs](./intellij-run-debug-configs.md) | IntelliJ IDEA: Run Configurations, Debugger, Breakpoints, and Remote Debug | IDEA debugger does not stop at breakpoints or cannot connect; run configuration fails with classpath or main class errors |
| [intellij-plugins-licensing-offline](./intellij-plugins-licensing-offline.md) | IntelliJ IDEA: Plugins, Licensing, Offline Use, Proxy, and Settings Sync | plugin marketplace does not load or plugin is incompatible; IDEA license activation fails or offline activation needed |
| [vscode-extensions-remote](./vscode-extensions-remote.md) | VS Code: Extensions, Remote SSH/Containers/WSL, Tasks, and Debugging | VS Code extension cannot connect to Remote SSH or install on remote host; interpreter/runtime not found in VS Code terminal or debugger |
| [ide-common-errors-performance](./ide-common-errors-performance.md) | IDE Common Errors, Performance, Language Servers, and WSL/Remote Issues | IDE shows red errors that command-line builds do not; language server crashes or stops responding |

## Symptoms and keywords

- IntelliJ IDEA: JDK, Project SDK, Maven/Gradle Sync, and Module Resolution: IDEA shows wrong Java version or language level; Maven/Gradle sync fails or modules are missing; classes resolve in terminal but not in IntelliJ; Project SDK is not configured or cannot be found
- IntelliJ IDEA: Indexes, Caches, Plugins, and Performance Tuning: IDEA is slow, freezes or constantly indexes files; classes or methods show red after code changes; Invalidate Caches did not fix errors; high memory usage or heap warnings in IntelliJ
- IntelliJ IDEA: Run Configurations, Debugger, Breakpoints, and Remote Debug: IDEA debugger does not stop at breakpoints or cannot connect; run configuration fails with classpath or main class errors; remote JVM debug port not listening or connection refused; hot swap / reload classes not working
- IntelliJ IDEA: Plugins, Licensing, Offline Use, Proxy, and Settings Sync: plugin marketplace does not load or plugin is incompatible; IDEA license activation fails or offline activation needed; corporate proxy/TLS blocks plugin downloads or updates; settings sync or backup/restore issues
- VS Code: Extensions, Remote SSH/Containers/WSL, Tasks, and Debugging: VS Code extension cannot connect to Remote SSH or install on remote host; interpreter/runtime not found in VS Code terminal or debugger; debug configuration fails or tasks do not run; remote container/WSL file watcher or extension issues
- IDE Common Errors, Performance, Language Servers, and WSL/Remote Issues: IDE shows red errors that command-line builds do not; language server crashes or stops responding; IDE is slow in WSL or remote development; need a cross-IDE troubleshooting checklist

- 官方文档, 报错, 配置, 构建失败, 依赖冲突, 调试, 性能优化

## Related pages

- [Manual root index](../INDEX.md)
- [Official docs index](../official-docs/INDEX.md)
