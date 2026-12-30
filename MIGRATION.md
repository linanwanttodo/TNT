# TS → Go migration

TNT is being rewritten in Go, file by file, against the TypeScript source.
The machine-readable inventory is [`migration/batches.json`](migration/batches.json);
this document explains how to read it and the rules every batch follows.

## Source snapshot

- TS reference: `/home/lin/All_projects/GithubProjects/tnt-ts` (pure source, no
  `node_modules`, `.git` or build output; `git archive` of `tnt` main at
  `a6f4aec4e916c5f3eef943162d9ce49b7c6ddcf8`). The original tree stays in
  `/home/lin/All_projects/GithubProjects/tnt`.
- Module: `github.com/linanwanttodo/TNT` (this repository, `../tnt-go`).
- Scope: `core/`, `extensions/cli/`, `packages/` (all TS/TSX). The VS Code
  extension is out of scope and was removed from this inventory.

## 移植范围（只保留 CLI）

Go 版只实现 CLI（含 TUI）需要的全部功能：`extensions/cli/**`（CLI + TUI）、`packages/**`，
以及 `core/` 中 CLI 引用的部分。VS Code 扩展专用的 `core/autocomplete/**`（FIM tab 补全）
与 `core/nextEdit/**`（next edit）已从 Go 版移除（104 个文件、约 20,564 行；清单中 batch 13 /
sub-batch 13.1–13.3 标为 `exclude`），将来做 VS Code 扩展时再单独移植。注意
`internal/packages/config_yaml/schemas/data/{autocomplete,nexteditoutcome,nexteditwithhistory}`
是配置/遥测 schema，不是补全引擎，仍然保留。

## Totals

| | Files | LOC |
|---|---:|---:|
| TS/TSX files inventoried | 2,202 | — |
| Source files to port (`action: port`) | 1,559 | 302,689 |
| Vendored files to replace (`action: replace`) | 16 | 10,048 |
| Tests + test helpers + e2e/eval harness (`action: port-test`) | 1,244 | 232,155 |
| TS-repo tooling/guard tests dropped (`action: drop`) | 31 | — |
| Excluded: eval retrieval corpus fixtures | 10 | — |

Source LOC counts `port` + `replace`. Non-TS assets in scope (52 `.json`,
52 `.scm`, 18 `.diff`, 12 `.yaml`, snapshots, `.wasm`, …) are fixtures/config
and are not listed file by file; copy them into `testdata/` or `embed` them
when a ported file needs them.

## Repository layout and file mapping

| TS path | Go path (relative to this repo) |
|---|---|
| `core/<path>.ts(x)` | `internal/core/<path>.go` |
| `extensions/cli/src/<path>.ts(x)` | `internal/cli/<path>.go` |
| `extensions/cli/{e2e,test-utils,smoke-api,scripts,eval}/<path>.ts` | `internal/cli/<same dir>/<path>.go` |
| `packages/<pkg>/src/<path>.ts` | `internal/packages/<pkg>/<path>.go` |
| `packages/sdk/typescript/src/<path>.ts` | `internal/packages/sdk/<path>.go` |
| `packages/sdk/typescript/api/src/<path>.ts` | `internal/packages/sdk/api/<path>.go` |

Name rules:

- directories: lowercased, camelCase flattened, non-alphanumerics become `_`
  (`core/nextEdit` → `internal/core/nextedit`, `packages/config-yaml` →
  `internal/packages/config_yaml`); one Go package per directory, package
  clause = last directory segment;
- files: snake_case + `.go` (`TUIChat.tsx` → `tui_chat.go`,
  `readFileRange.ts` → `read_file_range.go`);
- `index.ts` → `<package-name>.go` (falls back to `index.go` when a sibling
  already owns that name, e.g. `core/commands/registry/`); `index.d.ts` →
  `<package-name>_types.go`;
- tests: `foo.test.ts` → `foo_test.go`; extra qualifiers are kept:
  `foo.vitest.ts` → `foo_vitest_test.go`, `foo.integration.vitest.ts` →
  `foo_integration_vitest_test.go`, `TUIChat.layout.test.tsx` →
  `tui_chat_layout_test.go`;
- test helpers (`__mocks__/`, `test-utils/`) → `<name>_helper_test.go`.

Every entry in `batches.json` already carries its exact `go` target, so
agents never have to re-derive a name.

## Inventory schema (`migration/batches.json`)

```
schemaVersion, generatedAt, module, sourceSnapshot, mapping, totals
batches[]:
  id, slug, title, status ("pending" | "in-progress" | "done"),
  dependsOn [batch ids], targetDirs [paths],
  counts {files, source, replace, tests, loc, sourceLoc},
  files [TS paths]
files[]:
  path      TS path relative to the snapshot
  kind      source | test | test-helper | harness | fixture | tooling
  action    port | port-test | replace | drop | exclude
  batch     "01".."20" or null (dropped tooling)
  go        Go target relative to this repo (null when dropped)
  loc, deps [local TS paths], ext [npm/builtin imports],
  tests [test files importing this file], note (replace/drop only)
excluded:
  evalFixtures       {reason, files}
  tsTooling          {reason, files}
```

`deps` are resolved local TS imports (`./`, `../`, `core/...`, `@tnt/...`);
`ext` are npm packages and Node built-ins (candidates for stdlib or Go
libraries). `dependsOn` is computed from cross-batch `deps`; entry/wiring
batches (`01`, `17`, `18`) import almost everything, so cycles are expected —
treat it as guidance, not a strict topological order.

## The 20 batches

| Batch | Slug | Scope | Source | Replace | Tests | Source LOC | Depends on |
|---|---|---|---:|---:|---:|---:|---|
| 01 | `foundation-cli-entry` | Foundation: module, CLI entry, flags, logging, env, i18n, platform | 34 | 0 | 71 | 8,268 | 02, 03, 04, 05, 06, 07, 08, 09, 11, 12, 13, 14, 15, 16, 17, 18, 20 |
| 02 | `shared-utils` | Shared utilities (core/util, core/utils): paths, logging, errors, process, streams | 116 | 0 | 65 | 19,091 | 01, 03, 04, 05, 06, 07, 08, 09, 11, 12, 13, 14, 16 |
| 03 | `config-settings` | Config, settings files, prompt files, profiles, workspace and data loading | 73 | 0 | 57 | 16,427 | 01, 02, 04, 05, 06, 07, 08, 09, 11, 12, 14, 16, 18 |
| 04 | `packages-config-fetch-security` | Packages: config-yaml, config-types, fetch, terminal-security | 66 | 0 | 27 | 7,046 | — |
| 05 | `packages-llm-adapters` | Packages: openai-adapters, llm-info, platform SDK client | 85 | 0 | 41 | 15,564 | 04 |
| 06 | `llm-providers` | LLM providers, model info/routing, advisor and quota | 105 | 0 | 53 | 18,728 | 01, 02, 03, 04, 05, 08, 11, 12, 13, 14 |
| 07 | `streaming-context-compaction` | Streaming, context providers, compaction, cache, agent loop | 108 | 0 | 13 | 19,565 | 01, 02, 03, 04, 05, 06, 08, 09, 10, 11, 12, 14, 16 |
| 08 | `prompt-agent-memory` | System prompt, agent briefs, memory, retrieval, slash commands, hooks, MCP, codemode, attachments | 57 | 0 | 29 | 11,039 | 01, 02, 03, 04, 06, 07, 09, 12, 14, 15, 16 |
| 09 | `permissions-security-ops` | Permissions/policies, audit, telemetry, usage accounting | 51 | 0 | 60 | 10,744 | 01, 02, 03, 07, 08, 11, 14, 16, 17, 18 |
| 10 | `tools-definitions-search` | Tool definitions, implementations, native search (grep/glob/walk), specs, system-message tools | 58 | 0 | 18 | 5,375 | 02, 03, 04, 06, 07, 09, 11, 12 |
| 11 | `tools-runtime` | Tool runtime: file edit/read/write, shell, patch, subagent/tool execution plumbing | 102 | 0 | 27 | 21,734 | 01, 02, 03, 04, 05, 06, 07, 08, 09, 10, 12, 14, 15, 16 |
| 12 | `edit-indexing-code-intel` | Edit engine, indexing, LSP, DAP, SSH, diff, code renderer, vendored embeddings | 74 | 16 | 52 | 27,113 | 01, 02, 03, 04, 06, 07, 10, 11, 14, 16, 18, 20 |
| 13 | `autocomplete-nextedit` | Autocomplete and next-edit (FIM) pipelines | 78 | 0 | 26 | 14,027 | 01, 02, 03, 06, 12 |
| 14 | `sessions-protocol-acp` | Sessions, storage, protocol, ACP, peer, realm, meeting, CLI session/ACP host | 81 | 0 | 47 | 20,968 | 01, 02, 03, 04, 05, 06, 07, 08, 09, 11, 12, 13, 15, 16, 17 |
| 15 | `subagent-team-workflow` | Subagents, teams, workflows, autonomous schedules | 61 | 0 | 45 | 14,761 | 01, 02, 03, 04, 07, 08, 09, 11, 12, 14, 16 |
| 16 | `plugins-services` | Plugins, long-lived services, MCP services, CLI plugins/memory | 52 | 0 | 23 | 14,536 | 01, 02, 03, 04, 05, 08, 09, 11, 14, 15, 17, 18 |
| 17 | `cli-host-subcommands` | CLI host: argv subcommands, services wiring, headless, export, voice, e2e/eval harness | 106 | 0 | 359 | 19,498 | 01, 02, 03, 04, 05, 06, 07, 08, 09, 10, 11, 12, 14, 15, 16, 18, 20 |
| 18 | `tui-core` | TUI core: app root, TUIChat, UserInput, theme, keybindings, contexts, vim, selection, test helpers | 88 | 0 | 119 | 18,661 | 01, 02, 03, 04, 05, 06, 07, 08, 09, 11, 14, 15, 16, 17, 19, 20 |
| 19 | `tui-components` | TUI components and UI utilities: selectors, markdown, diff, highlighters | 76 | 0 | 63 | 16,989 | 01, 02, 03, 04, 05, 07, 09, 11, 14, 15, 16, 17, 18, 20 |
| 20 | `tui-commands-hooks` | TUI slash commands, command palette and React hooks | 88 | 0 | 49 | 12,603 | 01, 02, 03, 04, 05, 07, 08, 09, 11, 12, 14, 15, 16, 17, 18, 19 |

Batch order is the intended migration order (foundation → packages → engine →
tools → sessions → CLI host → TUI). The TUI uses Bubble Tea + Lip Gloss and
must keep the TS terminal look (the TS TUI is Ink/React); the VS Code
extension is not part of this repo.

## Migration rules

1. **One TS file → one Go file at the mapped path.** Do not merge or split
   files without recording it in the batch report. `index.ts` barrels may
   become package-level `doc.go`/`<pkg>.go` re-exports only when the mapping
   says so.
2. **Parity first, enhancements second.** Port behavior and every test case
   1:1 before optimizing. List each enhancement explicitly with before/after
   (behavior, LOC, benchmark) in the batch report.
3. **Ponytail always on.** Smallest complete change; delete dead code; use the
   standard library or an existing Go package before adding a dependency; no
   abstraction, option or "for later" code nobody asked for; a known limit
   gets a `shortcut: <limit>, <when to upgrade>` comment. Never cut validation
   at trust boundaries, credential/path guards, permission checks, error
   handling that prevents data loss, or platform correctness.
4. **Algorithmic optimization is allowed and encouraged, with proof.** Keep
   search/edit/ranking/context behavior identical to TS while improving the
   algorithm (e.g. `rg` + optional zoekt, tree-sitter, LSP, fusion ranking,
   repo-map graph rank, context packing, parallel indexing, fsnotify
   incremental index). Every algorithmic change ships with golden replays:
   the same inputs through TS and Go produce the same normalized output, plus
   per-module benchmarks (cold/warm time, memory, allocs) before/after.
5. **Dependencies** are pinned in `go.mod`; adding one needs a one-line
   justification in the batch report. Prefer stdlib; do not add a dependency
   for a few lines.
6. **Tests.** Port the TS tests listed in `tests` to `<target>_test.go` with
   the same cases. `go test ./...`, `go vet ./...` and `gofmt` must pass on
   Linux and Windows (CI matrix). Anything Unix-specific (pty, signals, file
   modes, path separators) needs build tags or a portable fallback. Tests must
   not depend on the network or the developer's home directory.
7. **Windows parity.** Use `filepath`, avoid shelling out to POSIX-only tools
   without a Windows path, and keep process/signal handling behind build tags.
8. **Trust boundaries stay identical.** Permission/policy checks, credential
   file guards, workspace path boundaries, env filtering, hook trust rules and
   MCP tool-name resolution must behave the same or stricter — never weaker.
9. **Dropped files.** The 31 `action: drop` files are TS-repo tooling and
   guard/doc tests (`vitest.*.ts`, `namingLedger`, `docsAccuracy`,
   `testIsolation`, `repoLinks`, …). Do not port them literally; add a Go-side
   guard only when the invariant still applies to this repository.
10. **Vendored code.** `core/vendor/modules/@xenova` (transformers.js type
    surface) is `action: replace`: use a Go ONNX/embedding binding or an HTTP
    embedding provider instead of porting it.
11. **Status.** Flip `batches[].status` in `migration/batches.json` to
    `in-progress` / `done` as batches land, and keep the table above in sync.

## Definition of done per batch

- Every `port` / `replace` / `port-test` file in the batch has a Go file at
  its mapped `go` path (or a documented replacement for `replace` files).
- Ported tests pass locally and in CI on Ubuntu and Windows.
- `go vet ./...`, `gofmt -l .` clean; `make build` and `go run ./cmd/tnt
  --help` / `--version` still work.
- Batch report lists: files ported, parity tests, enhancements (before/after),
  benchmarks, shortcuts/debt, anything deferred.

## Not in Go

- `core/autocomplete/**`, `core/nextEdit/**` — 104 files (VS Code-only FIM tab
  autocomplete and next edit; batch 13 / 13.1–13.3, `action: exclude`).
- `extensions/cli/eval/retrieval/corpus/**` — 10 fixture files (eval corpus).
- TS-repo tooling/guard tests — 31 files (`excluded.tsTooling`).
