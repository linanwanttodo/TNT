# TNT host integration

How the CLI and the VS Code extension share one engine, and how another editor
connects without forking it.

## Architecture

TNT keeps the upstream project's shape: one engine in `core/` and thin hosts
around it. This repository contains two hosts - the CLI and the VS Code
extension - and ACP lets a third-party editor drive the CLI over stdio.

```text
                        core/  (shared engine)
                       /                      \
         extensions/vscode                      extensions/cli
  Core + VsCodeIde + gui/ webview        TUI / headless / serve / ACP
                                         turn loop in src/stream/
```

- **One engine.** `core/` owns provider streaming, configuration loading,
  codebase indexing, autocomplete, next edit, edit and diff primitives, MCP, and
  the messenger protocol in `core/protocol`.
- **Two hosts, one engine dependency.** Both hosts consume `core` as a `file:`
  dependency in their own `package.json`. A host implements the `IDE` interface
  and its native UI; it does not implement model calls, context assembly,
  indexing or the engine state machine.
- **Current cross-host reuse (A1).** The shared agent kernel is not entirely in
  `core/` yet, so `extensions/vscode` currently imports CLI engine modules
  directly by relative path: `session/controller` (`startAgentTurn`), the
  built-in tools under `tools/`, `permissions/`, `hooks/` (`HookService`,
  `fireHook`, `hookConfig`), `agent/systemMessage` and
  `agent/systemMessageSections`, `engine/context`,
  `services/MCPService`, `config/` (`settings`, `settingsFiles`, `mcpConfig`),
  `compaction/manual`, `mcp/marketplace`, the plugin modules (`plugins/loader`,
  `plugins/discover`, `plugins/marketplaceCommand`, `plugins/marketplaceManager`,
  `plugins/marketplaceRegistry`, `plugins/marketplaceTypes`,
  `plugins/pluginEnablementActions`, `plugins/pluginInstall`), `subagent/`
  (`agentState`, `markdownAgents`) and `utils/` (`memoryState`, `skillsState`).
  The exact module/importer ledger is frozen in
  `extensions/vscode/src/hostBoundary.test.ts`; it may only shrink as the shared
  kernel moves into `core/`. The CLI does not import `extensions/vscode`.
  The first batch of that move already landed: `config/env` and
  `config/globalDir` live in `core/util/`, and `utils/{urlGuard,workspaceScope}`,
  `plugins/{directories,installCounts}`, `tools/{toolsConfig,builtInToolNames}`
  and `subagent/backgroundRuns` moved with them, taking the ledger from 81
  modules and 89 edges to 73 and 80. The second batch took the tool contract and
  the tool leaves that only imported each other - `tools/types`,
  `tools/{stableOrder,writeChecklist,listFiles,abort,formatters,resultMarkers}`,
  `services/QuizService`, `hooks/types`, `subagent/builtInAgents`,
  `team/restrictions` and `utils/displayPath` - and deleted the
  `protocol/events` re-export shim, taking it to 63 modules and 69 edges.
- **The VS Code host** instantiates `Core` in-process in
  `extensions/vscode/src/extension/VsCodeExtension.ts`, with `VsCodeIde` as the
  editor implementation, and renders the React GUI in `extensions/vscode/gui`
  inside a webview. Its engine host (`VsCodeEngineHost.ts`) composes the
  built-in tool list and starts turns through the CLI `session/controller`
  import above until that code moves to `core/`.
- **The CLI host** adds the terminal turn loop in
  `extensions/cli/src/stream/streamChatResponse.ts` and the surfaces that
  present it: the Ink TUI, headless `-p`, `tnt serve` and ACP.
- **No shared browser UI.** The vendored ZCode tree, the `/webui` command and
  the `app-server` child-engine host have been removed. There is no
  `packages/zcode-ui`, no `tnt app-server`, and the VS Code extension does not
  start `tnt serve`.

## Hosts in this repository

| Host              | Entry point                            | Engine wiring                                                                                                                                      | UI / transport                                                                      |
| ----------------- | -------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------- |
| VS Code extension | `extensions/vscode/src/extension.ts`   | `VsCodeExtension` constructs `Core` with an `InProcessMessenger` and `VsCodeIde`; `VsCodeEngineHost` reuses CLI tools/controller/permissions/hooks | React webview from `extensions/vscode/gui`, loaded by `TntAgentWebviewViewProvider` |
| CLI TUI           | `extensions/cli/src/index.ts`          | `session/controller.ts` calls `streamChatResponse.ts`                                                                                              | Ink                                                                                 |
| Headless `-p`     | `extensions/cli/src/index.ts`          | same controller and loop                                                                                                                           | stdout, plain text or NDJSON                                                        |
| `tnt serve`       | `extensions/cli/src/commands/serve.ts` | same controller and loop                                                                                                                           | HTTP plus server-sent events                                                        |
| ACP               | `tnt --acp`                            | supervisor, one worker process per session                                                                                                         | Agent Client Protocol v1 over stdio                                                 |

## The VS Code extension

The extension follows the upstream editor extension's host design, renamed to
TNT and built against this repository's `core/`.

- Activation is `extensions/vscode/src/extension.ts`; it loads
  `src/activation/activate.ts`, which constructs `VsCodeExtension`.
- `VsCodeExtension` creates one `Core` and one `VsCodeMessenger`. The messenger
  connects the React webview (`VsCodeWebviewProtocol` in
  `extensions/vscode/src/webviewProtocol.ts`) to the in-process engine.
- `VsCodeIde` in `extensions/vscode/src/VsCodeIde.ts` implements the editor side
  of the `IDE` contract: file reads and writes, diffs and decorations, terminal,
  quick pick and workspace state.
- The GUI lives at `extensions/vscode/gui` and is built in place with Vite. The
  packaged extension loads `gui/assets/index.js` and `gui/assets/index.css`.
  `gui/assets`, `gui/fonts` and `gui/logos` are build output and stay out of
  version control; `npm run build:gui` in `extensions/vscode` regenerates them
  from `gui/src` and `gui/public`.
- Autocomplete and next edit run through the providers in `core/autocomplete`
  and `core/nextEdit`; they are not a second engine.
- Configuration is the same local state as the CLI: `~/.tnt/config.yaml`,
  `~/.tnt/settings.json` and a repository `.tnt/` directory. Activation
  registers the generated config YAML schema for `.tnt/**/*.yaml`.
- Composer context is body content. A highlighted selection is inserted as an
  editable code fence (`CodeFence`), file references as editable `@path` text,
  and pasted or picked images as inline image blocks. None of these are
  rendered as attachment chips above the input.
- A non-empty editor selection shows an inline hint with **Add to Chat**
  (`Ctrl/Cmd+L`) and **Edit** (`Ctrl/Cmd+I`). The editor context menu exposes
  the same two actions directly at the top (`0_tnt` group), and **Edit** runs
  the inline edit flow in place through the vertical diff instead of focusing
  the agent panel.
- Composer footer tooltips and icon buttons (including **Attach File**) use the
  Cursor-style elevated pill and ghost circular button treatment.

Build and package it from its own directories:

```bash
cd extensions/vscode
npm run build       # development build: extension bundle and gui/
npm run prepackage  # packaging prep: schemas, dependencies, native modules
npm run package     # produce build/tnt-agent-<version>.vsix
```

The release workflow builds CLI tarballs only. The extension is packaged from
`extensions/vscode`; it is not embedded in a CLI release asset.

## The CLI host

The CLI is a second host on the same engine. It does not reuse the webview or
the extension's messenger.

- `extensions/cli/src/session/controller.ts` is the only production importer of
  `streamChatResponse.ts`. It stamps each turn with a session id, a turn id and
  a monotonic sequence, then maps engine callbacks to the events in
  `core/protocol/agentEvents.ts`.
- The TUI, headless mode, `tnt serve` and each ACP worker all enter through that
  controller. No surface runs a tool itself.
- Core supplies configuration, providers, tokenization, indexing and shared
  types. The CLI's turn loop supplies the terminal-specific orchestration:
  tool rounds, permissions, compaction, subagents and session writes.

## The `tnt serve` HTTP surface

`tnt serve` exposes the CLI session over HTTP for automation and remote clients.
It is a CLI surface, not the VS Code transport.

```text
tnt serve [prompt] [--port N] [--host ADDR] [--token VALUE] [--timeout SECONDS] [--id SESSION_ID]
tnt remote <url> [--token VALUE]
```

Defaults: `127.0.0.1:8000`, inactivity timeout 300 seconds. `--timeout 0`
disables the idle shutdown, and the startup banner prints the session id so a
later `tnt serve --id <session-id>` can reopen it. `tnt remote` is the TUI
client: it connects to a served session, follows `/events`, resynchronizes
from `/state` after a reconnect, and answers tool permission requests through
`/permission`. See `docs/cli/remote.mdx` for the `ssh -L` setup and the
single-writer session lease. The endpoints are:

| Method | Path          | Purpose                                                                   |
| ------ | ------------- | ------------------------------------------------------------------------- |
| `GET`  | `/state`      | current session, processing state, queued messages and pending permission |
| `GET`  | `/events`     | engine events as server-sent events                                       |
| `GET`  | `/diff`       | git diff against the main branch                                          |
| `POST` | `/message`    | queue a message; body `{ "message": "..." }`                              |
| `POST` | `/permission` | answer a permission request; body `{ "requestId", "approved" }`           |
| `POST` | `/pause`      | abort the active turn                                                     |
| `POST` | `/exit`       | shut the server down                                                      |

The server rejects browser-originated cross-origin requests. Binding a
non-loopback `--host` requires `--token` or `TNT_SERVE_TOKEN`; a request presents
it as `Authorization: Bearer <token>` or `?token=<token>`. Keep the default
loopback bind unless a remote caller is deliberate.

Remote client notes: SSE events are live only and are not replayed, so a
reconnect refetches `/state`. A pending permission request lives on `/state`
and reappears after reconnect; any connected client may answer it. Sending an
empty `POST /message` is rejected with 400; interrupt with `POST /pause`.

## ACP editors

Zed and other Agent Client Protocol clients launch `tnt --acp` and speak
JSON-RPC over stdio. Each ACP session gets its own worker process and persisted
transcript. No HTTP listener is opened. The method and capability contract is in
`docs/cli/acp.mdx` and `extensions/cli/spec/acp.md`.

Use ACP when the editor already speaks the protocol. Implement a native
extension only when the editor needs its own UI, and then follow the VS Code
shape: depend on `core/`, implement `IDE`, and keep the engine callbacks inside
the host.

## Protocol boundaries

There are two protocols because there are two hosts:

| Protocol                                       | Owner      | Used by                                               |
| ---------------------------------------------- | ---------- | ----------------------------------------------------- |
| Core messenger contract in `core/protocol`     | the engine | VS Code webview and the extension host                |
| Agent events in `core/protocol/agentEvents.ts` | the engine | TUI, headless, `tnt serve`, ACP, and the VS Code host |

Do not translate one into the other inside a host. A host renders its own
protocol; the engine contract stays behind the `IDE` interface or the CLI
controller. The VS Code engine host consumes `AgentEvent` from
`core/protocol/agentEvents.ts`, the same contract every other surface renders.

## Adding a host

A new host should:

1. depend on `core` and implement `IDE` instead of copying engine code;
2. construct `Core` with its own messenger, or start `tnt --acp` if the editor
   speaks ACP;
3. keep native actions - diffs, decorations, quick pick, terminal, secrets - in
   the host process;
4. render its own UI; there is no shared web build to embed;
5. keep model traffic and credentials in the engine's configuration, not in
   renderer storage.

## What not to do

- Do not reintroduce a shared browser UI or an `app-server` daemon. The VS Code
  extension is a native host with an in-process engine.
- Do not add imports from `extensions/cli` into `extensions/vscode`, or from
  `extensions/vscode` into `extensions/cli`. The existing VS Code -> CLI
  imports are frozen debt in `extensions/vscode/src/hostBoundary.test.ts` and
  may only shrink as shared engine code moves into `core/` or `packages/`; new
  shared code belongs there.
- Do not give a host its own session model or transcript writer. Session state
  belongs to the engine path the host already uses.
- Do not put secrets in webview or browser storage; use the host credential
  channel or the local config.

## License

The engine and the VS Code extension derive from
[continuedev/continue](https://github.com/continuedev/continue) under Apache
2.0. Each ported component keeps its upstream license and copyright. The full
license text is `LICENSE` at the repository root.
