# Host adapters and `prepareTurn`

All four surfaces (Ink TUI, headless, `tnt serve`, ACP) and the VS Code host run
the same engine turn through `startAgentTurn`. What a host may still differ in is
how it opens the session and what it hands the engine as the first request. That
seam is `prepareTurn` in `extensions/cli/src/session/prepareTurn.ts`.

## Contract

`prepareTurn(options)` returns:

- `session` — the engine session, created, loaded, or the one passed in.
- `systemMessage` — the text of the leading system item, when the session has one.
- `history` — the request history, without the leading system item. The stream
  re-injects the system prompt for every request, so a host that passes the
  seeded item again would send it twice. A history without a system item is
  returned as the same array, not a copy. The stream applies the same rule after
  reloading history from the live service, and ignores a leading system item
  when composing the request, so a seeded session cannot double the prompt.
- `resumed` — whether the session already carried a non-system message. Hooks use
  it to choose `startup` or `resume`.

Options:

- `session`, `sessionId`, `initialHistory`, `create` — open an existing session or
  create/load one. Without a session and without an id, a new session is created.
- `seedSystemMessage` — build the system prompt with the same
  `constructSystemMessage` inputs the stream uses and put it at the head of the
  history. `tnt serve` uses this so its `/state` snapshot and the request cannot
  disagree. Unknown stored profiles fall back to the default.
- `initializeChatHistory` — initialize the engine's chat history service with the
  session. A service refusal does not fail the turn; the array still runs.
- `history` — the caller's request history when it already applied compaction.

## Surface usage

| Surface  | Session opened by                       | System message seed | Request history                      |
| -------- | --------------------------------------- | ------------------- | ------------------------------------ |
| TUI      | session service / picker                | no                  | `requestHistory(chatHistory)`        |
| headless | `initializeChatHistory`                 | no                  | `requestHistory(history)`            |
| serve    | `prepareTurn`                           | yes                 | `requestHistory` in stream           |
| ACP      | `prepareTurn` + `initializeChatHistory` | no                  | `requestHistory(getHistoryForLLM())` |
| VS Code  | extension host                          | no                  | `requestHistory(getHistoryForLLM())` |

## Titles and hooks

Titles are engine-owned: `generateSessionTitle` and `titleSessionIfUntitled` in
`extensions/cli/src/session/title.ts`. Title generation routes through
`resolveRoleModel("title", …)` in `services/modelRouting.ts`, so a configured
title model is used while an unconfigured role keeps the caller's model. A
describer failure falls back to the first user prompt with hook notes stripped,
so an untitled session is still named. Every surface calls the same function
after the first response.

Lifecycle hooks fire on every surface. `SessionStart` runs when a session opens
(`startup` for a new one, `resume` otherwise), `UserPromptSubmit` runs before a
prompt reaches the history and may block it, and `Stop` runs when a turn ends by
itself. ACP used to fire none of these; it now matches the other surfaces.
