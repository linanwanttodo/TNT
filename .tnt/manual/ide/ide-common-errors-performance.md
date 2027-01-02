---
title: IDE Common Errors, Performance, Language Servers, and WSL/Remote Issues
domain: ide
tags:
- ide
- intellij
- vscode
- performance
- language-server
- wsl
- remote
symptoms:
- IDE shows red errors that command-line builds do not
- language server crashes or stops responding
- IDE is slow in WSL or remote development
- need a cross-IDE troubleshooting checklist
risk: low
---

# IDE Common Errors, Performance, Language Servers, and WSL/Remote Issues

## When to use

Use this page for cross-IDE problems: stale diagnostics, language server failures, slow indexing/watchers, remote/WSL performance, and deciding whether the problem is the IDE or the toolchain.

## 30-second triage

1. Run the project build/typecheck from the terminal; if it passes, focus on IDE sync/interpreter/language server.
2. Check IDE logs and language server output (VS Code Output panel; IDEA Help > Show Log).
3. Compare IDE runtime/toolchain versions with terminal; check whether workspace is local, WSL or remote.

## Stop the bleeding

- Do not rewrite working code to satisfy stale IDE errors; verify with the command-line build first.
- Do not delete project configuration or caches before capturing logs and settings.
- Do not disable security features or workspace trust to make an IDE feature work.

## Root cause and investigation

### Stale index/language server

IDE hasn't reindexed or language server crashed; restart language server or IDE, check logs.

### Toolchain mismatch

IDE uses different SDK/interpreter/build tool version; align project SDK, language server and terminal.

### Generated/excluded files

Generated sources not marked or excluded; configure annotation processing/source roots or excludes.

### Remote/WSL filesystem overhead

Editing files across `/mnt/c` or network mounts is slow; keep code on the native filesystem and exclude large dirs.

### Resource limits

Too little RAM/inotify watchers/CPU causes freezes; adjust IDE heap and OS limits or close other heavy processes.

## Solutions

### Safe default

- Verify from terminal: build, test and typecheck the smallest failing file/module.
- Restart the language server/IDE and re-open the project; inspect logs for the first error.
- Align IDE toolchain with project files (`.java-version`, `.nvmrc`, `.python-version`, `go.mod`, build tool wrapper).
- For WSL, move the repo into the Linux filesystem (`~/src/...`), not `/mnt/c`, and exclude `node_modules`, `target`, `build` from watchers.
- Increase IDE memory only after measuring and confirming available RAM; keep OS inotify limits adequate.
### Alternatives and trade-offs

- Use command-line builds/tests as ground truth in CI and local verification.
- Use a lighter editor/IDE for huge repos or remote sessions; split monorepos if needed.
- Dev Containers provide a consistent toolchain for teams and reduce IDE/toolchain drift.

## Verify the fix

- IDE diagnostics match terminal build/typecheck results.
- Language server responds and logs show no repeated crash.
- Editing/navigation is responsive in WSL/remote workspace.

## Rollback and aftercare

- Restore IDE settings/workspace config from backup/VCS.
- Revert toolchain changes if they caused the mismatch.
- Reopen project and reindex; verify terminal and IDE agree.

## Common mistakes

- Trusting stale IDE squiggles over a successful build.
- Installing conflicting language server/extensions globally.
- Working on a large repo across `/mnt/c` in WSL and blaming the language server.
- Raising heap indefinitely without checking system memory.

## Official documentation

- [IntelliJ IDEA documentation](https://www.jetbrains.com/help/idea/) — IDE configuration, caches and diagnostics.
- [VS Code documentation](https://code.visualstudio.com/docs) — language servers, remote development and performance.
- [VS Code WSL](https://code.visualstudio.com/docs/remote/wsl) — WSL workspace and performance guidance.

## Related pages

- [IDEA performance](./intellij-indexes-caches-performance.md)
- [VS Code remote](./vscode-extensions-remote.md)
- [Dev environment manual](../dev/INDEX.md)
