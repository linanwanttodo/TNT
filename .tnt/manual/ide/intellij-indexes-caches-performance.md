---
title: 'IntelliJ IDEA: Indexes, Caches, Plugins, and Performance Tuning'
domain: ide
tags:
- intellij
- idea
- indexes
- caches
- performance
- plugins
- memory
symptoms:
- IDEA is slow, freezes or constantly indexes files
- classes or methods show red after code changes
- Invalidate Caches did not fix errors
- high memory usage or heap warnings in IntelliJ
risk: low
---

# IntelliJ IDEA: Indexes, Caches, Plugins, and Performance Tuning

## When to use

Use this page when IntelliJ IDEA is slow, indexes endlessly, reports stale red errors, or runs out of memory. Exclude generated/vendor directories before increasing heap.

## 30-second triage

1. Check the status bar for indexing/background tasks and the Help > Activity Monitor (or `idea.log` for errors).
2. Inspect excluded directories: right-click generated/build/vendor folders > Mark Directory as > Excluded.
3. Check Help > Change Memory Settings and the IDE log for heap/OOM messages.

## Stop the bleeding

- Do not invalidate caches as the first step; capture the error and try a targeted file/index refresh.
- Do not exclude source directories; exclude only generated/build/vendor/log directories.
- Back up IDE settings (`File > Manage IDE Settings > Export Settings`) before major plugin/cache changes.

## Root cause and investigation

### Large generated/vendor directories indexed

Build outputs, `node_modules`, logs and virtualenvs trigger huge indexes; mark them Excluded.

### Plugin conflict or runaway plugin

Third-party plugins can cause freezes or stale PSI; disable suspicious plugins and restart.

### Corrupted caches/indexes

After crashes or IDE upgrades, indexes can be stale; use targeted invalidation, then full invalidation if needed.

### Low heap for large monorepos

Default heap may be insufficient; increase via Help > Change Memory Settings and restart.

### File watcher limits

Linux `fs.inotify.max_user_watches` too low causes indexing/file watcher warnings; raise with system configuration (requires admin).

## Solutions

### Safe default

- Mark generated directories excluded: right-click `target`, `build`, `node_modules`, `.gradle`, logs > Mark Directory as > Excluded.
- Restart IDE; if stale indexes persist, `File > Invalidate Caches...` and choose the smallest option that fits (invalidate and restart).
- Increase heap: `Help > Change Memory Settings` (e.g., 2048-4096 MB depending on project size and available RAM), then restart.
- Disable/update problematic plugins via `Settings > Plugins`; keep a list of disabled plugins for rollback.
- On Linux, inspect inotify limits: `cat /proc/sys/fs/inotify/max_user_watches`; increase via sysctl if needed.
### Alternatives and trade-offs

- Use a lighter IDE or disable unused bundled plugins for very large repositories.
- Split a huge monorepo into modules/projects if indexing remains slow.
- Command-line builds/tests are faster for verification; use the IDE for editing/debugging.

## Verify the fix

- Indexing finishes and does not restart in a loop.
- Navigation and code completion work; previously red valid code resolves.
- IDE memory usage stabilizes and no heap/OOM warnings appear in the log.

## Rollback and aftercare

- Restore IDE settings from backup if plugin/memory changes cause problems.
- Re-enable plugins one at a time to identify the culprit.
- Re-open the project and allow reindexing to complete.

## Common mistakes

- Excluding source folders or the entire repository.
- Setting an extremely large heap on a memory-constrained laptop.
- Disabling plugins without checking whether a project depends on them.
- Ignoring `idea.log` errors that identify the real cause.

## Official documentation

- [IntelliJ IDEA documentation](https://www.jetbrains.com/help/idea/) — indexes, caches, plugins and performance settings.
- [IntelliJ IDEA memory settings](https://www.jetbrains.com/help/idea/increasing-memory-heap.html) — heap configuration and restart.
- [IntelliJ IDEA caches](https://www.jetbrains.com/help/idea/invalidate-caches.html) — cache invalidation options.

## Related pages

- [IDEA JDK and sync](./intellij-jdk-project-sync.md)
- [Dev environment manual](../dev/INDEX.md)
- [Linux manual](../linux/INDEX.md)
