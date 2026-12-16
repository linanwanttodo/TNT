# @tnt/engine

The shared TNT agent engine: turn loop, context preparation and compaction,
tool execution, permissions, sessions, services, hooks, plugins, retrieval,
LSP, subagents and telemetry. Both hosts depend on it:

- `extensions/cli` keeps the CLI surfaces (Ink TUI, headless `-p`, `tnt serve`,
  ACP), commands, startup and UI, and imports the engine through this package.
- `extensions/vscode` imports the engine through this package as well.

The CLI keeps a re-export shim at every path the engine modules used to live
under (`src/stream/...`, `src/tools/...`, ...), so existing relative imports
keep resolving to the same module instance. New host code imports
`@tnt/engine/...` directly.

## Public API

The package root (`@tnt/engine`) exports the service context and agent events:

- `engineServices()` and `runWithEngineServices()` plus the `EngineServices` type
- everything re-exported by `protocol/events.js`

Hosts import the rest through explicit subpaths, always with the `.js`
extension:

- `@tnt/engine/stream/streamChatResponse.js` - the turn loop
- `@tnt/engine/session/controller.js` - `startAgentTurn`, `runAgentTurn`
- `@tnt/engine/loop/termination.js` - termination reasons and exit codes
- `@tnt/engine/compaction/index.js` - history compaction
- `@tnt/engine/permissions/permissionManager.js`, `defaultPolicies.js`, `types.js`
- `@tnt/engine/tools/index.js` and individual tool modules
- `@tnt/engine/agent/systemMessage.js`, `systemMessageSections.js`
- `@tnt/engine/services/index.js`, `ServiceContainer.js`
- `@tnt/engine/config/loader.js`, `providerSetup.js`, `env.js`
- `@tnt/engine/protocol/eventBus.js`, `events.js`
- `@tnt/engine/utils/...` (logger, version, safeOutput, workspaceScope, ...)

## Boundaries

- The engine does not import `ui/`, `commands/`, `acp/` or any CLI host module.
- The hosts do not import engine source by relative path; they import
  `@tnt/engine/...`.
- `src/boundaries.test.ts` enforces the engine side and
  `extensions/cli/src/engineImportBoundary.test.ts` enforces both host sides.

## Scripts

```bash
npm ci
npm run build          # tsc -p tsconfig.build.json -> dist/
npm test               # vitest run (418 files)
npm run test:coverage  # vitest run --coverage
npm run lint           # tsc --noEmit -p tsconfig.json (includes tests)
```

`core` and the local `@tnt/*` packages are file dependencies; the engine build
expects their built declarations (the CLI's `build:local-deps` builds them in
order before the engine).
