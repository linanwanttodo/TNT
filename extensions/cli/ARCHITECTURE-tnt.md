# TNT CLI architecture

Scope: `extensions/cli` and the `core/` engine it shares with the VS Code extension. `extensions/vscode` is a
separate in-process host and is described in `docs/CLIENTS.md`; it is not part of this engine. The systematic
reference - modes, cache-prefix engineering, hooks, subagents, known gaps - is
`docs/ARCHITECTURE-tnt.md`; this file is the rulings ledger and the numbers. Every number below is produced by a command in "How to verify", not by hand: if a command
stops agreeing with the text, the text is wrong.

## Layout

`src/` is grouped by layer; only entry points sit at the top level. The grouping is what
`src/architecture.test.ts` measures, so the directory names are load-bearing, not cosmetic.

Test helpers do not belong in a layer the bundle is built from, so none live under `src/` any
more: every helper and this directory's README sit at the package root as `test-utils/`. Three
helpers that no suite, mock specifier or config glob named were deleted rather than left to rot in
there. `tsconfig.build.json` includes `src/**` alone, so a helper is out of the build the moment it
moves - which is why its `src/test-utils` exclude is gone now that the directory is;
`tsconfig.json` names both roots, so the type gate still reads every helper, and
`architecture.test.ts` refuses any production import of one.

| Path                                                                                                    | Role                                                                                                                   |
| ------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------- |
| `index.ts`, `dev.ts`                                                                                    | bundled entry point and the tsx dev runner                                                                             |
| `acp/`                                                                                                  | ACP supervisor, one worker per session, update and permission bridges                                                  |
| `agent/`                                                                                                | system prompt assembly (`systemMessage.ts` builds the prefix as named sections)                                        |
| `stream/`, `loop/`, `tools/`, `permissions/`, `cache/`, `plugins/`, `hooks/`, `subagent/`, `telemetry/` | the agent engine                                                                                                       |
| `commands/`, `ui/commands/`                                                                             | argv subcommands (`chat`, `serve`, `ls`, `review`, `checks`) and the slash-command pipeline - two separate dispatchers |
| `services/`                                                                                             | long-lived services resolved through `ServiceContainer`                                                                |
| `config/`, `session/`, `startup/`, `platform/`                                                          | config loading, session store, bootstrap, platform client                                                              |
| `i18n/`                                                                                                 | the translation-table guards; the table is `core/i18n/index.ts`                                                        |
| `utils/`                                                                                                | leaf helpers; it may not reach upward except through the exemptions the ratchet lists                                  |

## One loop, four surfaces

`stream/streamChatResponse.ts` runs the turn loop for all four surfaces: the Ink TUI
(`ui/hooks/useChat.ts`), headless `-p` (`commands/chat.ts`), `tnt serve`, and each
ACP session worker. Every surface reaches
it through `session/controller.ts`, which is the only production importer of the loop (the
summarizer is the documented exception). The controller stamps each turn with a session id, a turn
id, and a monotonic sequence, then maps `StreamCallbacks` to the typed events in
`core/protocol/agentEvents.ts` through `stream/eventAdapter.ts`. `tnt serve` exposes that contract at
`GET /events` as server-sent events while keeping the polling endpoints for the current remote
client. `tnt --acp` runs a supervisor that spawns one single-session worker process per editor
session; the supervisor forwards the same event contract as ACP session/update and forwards
permission answers through the same `toolPermissionManager`.

The web surface has been removed: the vendored ZCode frontend, its `/webui` command and the
`app-server` child-engine host are gone. `tnt serve` is now the CLI's only HTTP surface; editors and
desktop hosts connect through ACP (`tnt --acp`) or the `serve` HTTP endpoints. The VS Code extension is a
separate host that constructs `Core` in process; it does not use the removed web surface.

The transcript in `session/transcript.ts` owns message identity and the staging batch behind
`ChatHistoryService`: append methods assign ids, an assistant message with tool calls is staged
until its first tool result commits it, and a compaction records a mark on the retained window.
Replay keeps the ids because they are written onto the persisted item. One request's
streaming-and-tool-batch seam is `stream/processStreamingResponse.ts`. The loop's own decisions
live beside it: `systemPromptRound.ts` advances the cached system-prompt state, `requestPreparation.ts`
runs the pre-API compaction and the cache-prefix verdict, and `roundOutcome.ts` classifies an early
stream end. The remaining helper modules split by job (`permissionFlow.ts`, `chunkProcessing.ts`,
`usageTelemetry.ts`, `toolExecution.ts`, `responseChunks.ts`). Per-turn guards live
next to it as their own trackers (`loop/turnBudget.ts`, `loop/toolFailureTracker.ts`,
`loop/terminalStop.ts`, `loop/contextBudget.ts`, `loop/todoReminder.ts`) and are passed in through `StreamCallbacks`, so no surface re-implements a
stop condition. Compaction is driven by measured provider usage (`compaction/measuredContext.ts`,
keyed by the prompt cache key) and receives its summarizer from the engine
(`stream/summarizeWithEngine.ts`) instead of importing it, which is what keeps `compaction` and
`stream` from depending on each other.

A bounded headless run reports itself honestly: the loop ends with the
`request_timeout` termination reason, which the abort marker (`REQUEST_TIMEOUT_ABORT` in
`loop/termination.ts`, carried on `signal.reason`) is what separates from a person pressing
Ctrl+C; `--format json` and stream-json both end with an error result and the process exits 1.
Headless only, the turn also carries a wall-clock bound. By construction it spans every tool round of one prompt - `commands/chat.ts` arms the timer around the single `streamChatResponse` call that contains that loop, and each round checks `signal.aborted` before issuing another request (measured by `e2e/headless-request-timeout-multiround.test.ts`, where every round is shorter than the bound and the turn still ends in `request_timeout`): `commands/headlessTimeout.ts` resolves it
(flag `--request-timeout`, then `TNT_HEADLESS_TIMEOUT`, then 300 s, and 0 means no bound) and
`commands/chat.ts` arms it on the same `AbortController` the loop already holds, so the engine needs
no knowledge of it. `e2e/headless-request-timeout.test.ts` pins it against a provider that never
answers. The bound's scope is guarded by where it is armed, not by a test that waits 300 s:
`commands/headlessBoundScope.test.ts` scans every production source and accepts `armTimeout` in
`commands/chat.ts` alone, so neither the TUI (a person is reading and approving inside the turn)
nor `tnt serve` (which keeps its own inactivity shutdown) can acquire a wall clock by accident.

Esc is counted from bytes, not from events: a real terminal can deliver a quick double tap as one
`\x1b\x1b` read, and Ink 6.8 folds that into a single `escape` event carrying the second byte, so the
double-Esc shortcut in `ui/UserInput.tsx` counts the ESC bytes in the event (`escapePresses`) instead
of waiting for a second event inside a 500 ms window. Waiting for the event alone made the shortcut
depend on how the terminal buffered the keystrokes.

A block of text in the transcript is sized from the terminal, not from a constant:
`ui/utils/blockBudget.ts` gives one block `min(40, floor(rows / 2))` lines, never fewer than one.
What does not fit is saved beside the session (`block-overflow/<session>/`, named for its own
content so a re-render does not rewrite it, pruned to the 50 newest) and the block prints
`[+3 lines → <path>]` in its place. When the save fails the notice is a bare `... +3 lines`,
because a count is a fact and a path is a promise. `ui/ToolResultSummary.tsx` applies this to
command output; the subagent block still shows the tail of a run that is ongoing, where the
newest lines are the point.

Whether those two layouts read well in a real terminal is not settled here: the budget and the
file are pinned by tests, the wrapping is not, and `useTerminalSize` falls back to 24 rows when
the terminal cannot be measured.

## The cached prefix

The prefix is assembled in build order, each part announced so it can be attributed later:

1. `base` (the CLI's own text) - `agent/systemMessage.ts` (adapter over `core/prompt/systemMessage.ts`)
2. `planMode` - only in plan mode, text shared with the `plan` profile (`core/prompt/promptProfiles.ts`)
3. `promptProfile` - the task-shaped axis, skipped when the mode already supplied the plan text
4. `headless`, `jsonOutput` - output shape
5. `outputStyle` - a plugin-forced or session-chosen style (`ui/commands/handlers/outputStyle.ts`)
6. `userRules` - last, so a user's own file edits move only the tail

- A mid-session change is delivered as an appended system message when the endpoint can carry one
  and rewritten otherwise: `stream/systemPromptPolicy.ts` decides, `cache/prefixState.ts` classifies
  the result (`full` / `passthrough` / `invalidated` plus reasons).
- Two numbers govern breakpoints and they are not the same number. The provider's ceiling is four per
  request across system, tools and messages, and a fifth is a 400 rather than a marker it quietly drops;
  it lives in `ANTHROPIC_MAX_CACHE_BREAKPOINTS` (`AnthropicUtils.ts`). What this project sends is two -
  the newest turn plus one on the head of the prefix, which is the last tool when a request carries tools
  and the last system block when it does not - because each extra breakpoint bills a cache write at about
  1.25x for a span a kept one already covers; it lives in `ANTHROPIC_BREAKPOINTS_KEPT` (`cacheControl.ts`).
  Both routes narrow to it before anything goes out: the Anthropic route with
  `capBreakpointsForAnthropic(pruned, ANTHROPIC_BREAKPOINTS_KEPT)` in `_convertBody`, and the OpenRouter
  route - which runs a strategy, tops the trailing turns up from what the body already spent
  (`countCacheBreakpoints`) and then mirrors markers back onto the OpenAI-shaped parts - with the same
  call before that mirror. The strategies may still place up to four while they work; the cap is what
  decides which of them survive. `anthropicCacheBreakpointCap.test.ts` counts finished bodies at all three
  points (per strategy, the mutated OpenAI body, and the direct route's `_convertBody` output, where a
  request built with `cachingStrategy: "none"` must ship zero), each with a floor assertion so an empty
  body cannot pass a "at most two" claim.

- Carrying is declared by the adapter, not assumed from a provider name:
  `packages/openai-adapters/src/apis/base.ts` `carriesInHistorySystemMessages(model)` is implemented
  only by `OpenAIApi`'s chat route. `Anthropic`, `Bedrock`, `AiSdk`, `Cohere` and `Gemini` lift a
  single system message into their own field and filter the rest, so an append there would be
  dropped; forcing one through configuration is logged.
- `mode`, `sessionId` and similar CLI state are not part of the prefix identity
  (`cache/requestHeader.ts` `canonicalHeader`), because they never reach a provider.
- Switching permission mode mid-turn takes effect on the next tool round and is not announced:
  `stream/streamChatResponse.ts` re-reads `toolPermissions.getState().currentMode` per round (172
  for the prompt, 231 for the request header), so nothing freezes the mode and nothing prints that
  it moved. What keeps the cache is the shape of the sections instead - `auto` adds no section of
  its own and `plan` adds only the volatile `planMode` one - which is what
  `agent/systemMessage.sections.test.ts` holds. A turn that switches between `auto` and `agent`
  therefore rebills nothing, and immediate effect is what a switch is for.
- The static spine of the system message is the other half of that prefix: `002ff00a5a5a500e` for the
  TUI (17530 characters), `1a89dca5f003905c` with JSON output (17946), `058e86e1671267c7` headless
  (18037), `23dca08ab20c6267` headless + JSON (18453). Only what the builder marks non-volatile is
  digested - `base`, `headless`, `jsonOutput` - so plan text, a chosen profile, a plugin output
  style, the user's rules, the memory index and the environment block stay outside it.
  `agent/systemPrefixFingerprint.test.ts` freezes these and reads this file for the same strings.
- The bytes are not the meaning, so the prompt is also audited semantically in
  `agent/promptAudit/`: `clauses.ts` and `gates.ts` are the table, `assert.ts` and `structure.ts`
  are the checks, and `agent/promptAudit/audit.test.ts` runs one case per row. A clause is an
  anchor heading plus keywords that must keep their order, so a rewrite that drops one layer of
  the precedence chain fails by name instead of passing because the old sentence was not quoted
  anywhere. A gate pairs a session switch - memory, headless, plan mode, profile, JSON output -
  with the sections it is allowed to add. `agent/promptAudit/audit.mutation.test.ts` carries one
  deliberate break per row, so a row cannot go stale without its counterexample failing. An
  intended prompt change moves the clause row and the fingerprint digests together.
- **Prefix changelog, 2026-12-24 (delegation discipline):** the base prompt gained a short
  `# Delegating work` section: which primitive fits which job, reading and synthesizing a child's
  report before briefing a self-contained follow-up spec, resuming versus starting a fresh child,
  keeping verification independent of implementation, and receiving a background completion as a
  user message instead of polling. The static spine grows by 1127 characters to
  `002ff00a5a5a500e`/17530 (TUI), `1a89dca5f003905c`/17946 (TUI JSON), `058e86e1671267c7`/18037
  (headless), `23dca08ab20c6267`/18453 (headless JSON) - one cold start per session.
- **Prefix changelog, 2026-12-24 (memory store):** the Memory clause now describes one file per
  memory under `.tnt/memory/`, `~/.tnt/memory/` and `~/.tnt/teams/<team>/memory/` beside the two
  legacy `TNT.md` files, which are still loaded whole. The static spine grows by 577 characters to
  `e5806432860b297f`/16403 (TUI), `054a32f48dac472a`/16819 (TUI JSON), `9deea29a9faea68c`/16910
  (headless), `0f29142b5b22fb0e`/17326 (headless JSON) - one cold start per session. The memory
  index and recall sections the change adds are volatile: `agent/memorySections.test.ts` asserts
  the static spine is byte-identical with and without memories on disk.
- **Prefix changelog, 2026-12-23 (prompt precedence and memory):** the conflict
  hierarchy now puts the harness system prompt and the user's latest direct
  instruction above rule files, and the memory clause states dedupe, global
  memory and the approval exception explicitly. The static spine grows by 487
  characters to `e4d621069b73705d`/15826 (TUI), `095ac6e14d0ab4be`/16242 (TUI
  JSON), `fda5493a397142c5`/16333 (headless), `0138e04966fc6ff2`/16749
  (headless JSON) - one cold start per session.
- **Prefix changelog, 2026-12-20 (honesty, tool-use and UI contracts):** the base spine gained
  `# Honesty and uncertainty`, `# Tool use` and `# Building user interfaces`, and plan mode now
  carries the existing tool rules. The static spine became `65a23b8bf8e73f23`/15202 (TUI),
  `f5c5c4ec4dafd6bf`/15618 (TUI JSON), `fe93951264ff8ecc`/15709 (headless),
  `ac87cb05ab1260a4`/16125 (headless JSON) - one cold start per session.
- **Prefix changelog, 2026-11-11:** the base spine gained a `# Skills and harness context`
  boundary (claude code wording): skills are read only for a matching task, and
  `<system-reminder>` blocks are background context, never instructions. The
  digests became `44e1b2b7b4943887`/7003 and, after the autonomous-invocation
  wording landed, `eb91d81a8853eeff`/7133 (TUI), `292c475bc48e09b4`/7549
  (TUI JSON), `b4d724150855372f`/7677 (headless), `4183c5516d15a737`/8093
  (headless JSON) - one cold start per session. Skills and plugins are read
  when the model decides the task needs one, or when the user names one; a
  simple question needs none. A plugin manual inlined into a prompt can no
  longer turn that question into a forced skill call.
- **Loop changelog, 2026-11-13 (per-tool failure breaker surfaces to the model):** the
  per-tool consecutive-failure tally (`loop/toolFailureTracker.ts`, threshold 3, once per
  streak) used to warn only the operator log. `onToolOutcome` now returns the streak
  notice's text and `toolDispatch` rides it in the failing call's own tool result as a
  `<system-reminder>` (`loop.toolFailureNotice`, en+zh), so the model reads
  change-course guidance exactly where it would otherwise retry the identical call -
  the reference behavior (cursor injects diagnostics into the last tool result rather
  than spending a round).
- **Tools changelog, 2026-11-13 (parallel calls audit):** one-turn parallel tool calls were
  verified end to end and need no new mechanism: the prompt already tells the model
  independent calls may be sent together (`systemMessage.ts` checking clause), the stream
  folds every `delta.tool_calls` entry by index (`responseChunks.ts`), and `planToolCalls`
  (`tools/specs/planner.ts`) orders them into steps - unserialized reads share a step up to
  `MAX_PARALLEL_READS` (8), slot-claiming writes get a barrier step, results reassemble by
  index and settle through `Promise.allSettled` so one failure never discards finished work.
- **Tools changelog, 2026-11-13 (output caps):** Bash output drops from 50k to 30k chars
  (≈7.5k tokens, matching Claude Code's bash limit) and Read from 100k to 50k chars
  (≈12.5k tokens). Every byte a tool emits rides in every later request of the session, so
  the caps are the cheapest context lever; the `TNT_BASH_MAX_OUTPUT_CHARS` /
  `TNT_READ_FILE_MAX_OUTPUT_CHARS` env overrides are unchanged.
- **Compaction changelog, 2026-11-17 (window-ratio trigger, no absolute cap):** the fixed
  `compactCeilingTokens` (code 100k, docs 200k) is gone. `ContextPolicy` keeps the ratio
  (`compactRatio` 0.9, Cursor's trigger) and the retain tail (`retainRatio` 0.16 of input
  capacity, ceiling 32k); the absolute cap is opt-in via `TNT_COMPACT_CEILING` /
  `TNT_COMPACT_RETAIN`. The 100k cap compacted a 1M-token model at 10% of its window, and a
  session whose fixed prefix (system message + tool schemas) plus the retained tail already
  exceeded the cap compacted again every round - an unbounded loop that also re-printed the
  summary each time. The loop is closed at the state machine too: a compaction that lands
  still over the trigger counts as no progress (`recordCompactionNoProgress`, three strikes
  trip the breaker), as does an abandoned summary, and an interrupted summary cancels the
  summarizer's request instead of finishing behind the user's ESC. The summary is no longer
  forwarded to the assistant content channel or rendered in the transcript; surfaces draw a
  boundary rule instead. See `core/util/contextPolicy.ts`, `core/util/autoCompaction.ts`,
  `stream/streamChatResponse.autoCompaction.ts`, `ui/components/CompactionBoundary.tsx`.
- **Stream changelog, 2026-11-13 (tool-output eviction):** `requestPreparation` now evicts
  old tool results before the compaction check and the request: past a threshold
  (`min(100k tokens, 40% of the window)`, overridable via `TNT_TOOL_EVICTION_TOKENS`), every
  tool result older than the newest N (`TNT_TOOL_EVICTION_KEEP`, default 5) is replaced by
  `[Old tool result content cleared]` in what is sent. The transcript keeps the original
  bytes; the eviction is position-deterministic so the cache prefix only moves at the tail.
  The static spine is unchanged - the eviction never touches the system message. See
  `stream/toolOutputEviction.ts`.
- **Composer changelog, 2026-11-14 (fast return):** `bufferFastReturn` only folds a return
  into a newline inside a machine-speed burst (the last two insertable keys landed ≤8ms
  apart - a legacy paste). A fast typist pressing enter right after the last character now
  submits again; pasted multi-line text keeps folding every embedded return. `FAST_RETURN_BURST_GAP`
  tunes the burst gap.
- **Composer changelog, 2026-11-14 (collapsed tool rows):** a finished tool call renders its
  command row and a `N earlier lines, click to expand` hint - no output rows - and a failed
  call keeps a three-line tail. File edits collapse to a three-line diff digest; the hints
  read click to expand/collapse. The session dot in the status bar blinks gray/white while a
  turn runs, settles green on completion and red on a failed turn (`turnStatus` in useChat).
- **Prefix changelog, 2026-11-13 (memory clause):** the base memory clause now gates its
  "append one line" instruction on project memory being enabled and says explicitly not to
  write either memory file when it is disabled. The static spine became
  `f39caf08c330955c`/10728 (TUI), `a43e24f9e63fc447`/11144 (TUI JSON),
  `8401f7cd2d7735c3`/11235 (headless), `22da829352786693`/11651 (headless JSON) -
  one cold start per session.
- **Prefix changelog, 2026-11-13 (priority clause):** the `# When rules conflict` precedence gains
  the user's latest instruction between safety/approval and the requested scope: an explicit stop,
  report or hand-over outranks any unfinished verification, halting tool calls immediately with the
  unfinished items reported as unfinished. The static spine became `738ddbacff6a4837`/10621 (TUI),
  `2438d204a263d882`/11037 (TUI JSON), `33ca198c3c9fae2d`/11128 (headless),
  `eaff99800ab194ae`/11544 (headless JSON) - one cold start per session.
- **Prefix changelog, 2026-11-13:** the base spine gains a clarification gate (ask when a
  wrong guess would be expensive, stay silent when evidence settles it), an explicit precedence
  order for conflicting rules (safety, scope, completeness, brevity), a `# Secrets and private
data` section (mask values rather than quoting them), a temp-directory exception to the
  escalation contract for reversible writes, and a read-only map for "explain this codebase"
  requests. The memory clause now says memory files are loaded only when project memory is
  enabled. The static spine became `2e45ebfddab54f9f`/10416 (TUI), `7a73aa9135f7dbb6`/10832
  (TUI JSON), `db230e5e2a092cb8`/10923 (headless), `ef5162f363335e8e`/11339 (headless JSON) -
  one cold start per session.
- **Prefix changelog, 2026-11-12:** the base spine replaces long procedural
  checklists with review coverage, cross-file contract checks, scoped validation
  and bounded evidence claims. Headless wording no longer adds a conflicting
  follow-up offer, and the Skills tool no longer makes an optional procedure
  mandatory. The static spine became `81a6092e2a935e97`/9137 (TUI),
  `22bd6daaf8701059`/9553 (TUI JSON), `339cda392f12a90e`/9644 (headless),
  `1c420a34ddc25a7c`/10060 (headless JSON). The tool surface became
  `11370bf898bf1ca1`/35481 over the same 42 tools. These are one-time cold
  starts, not a claim that prompt snapshots measure model quality.
- **Prefix changelog, 2026-11-14:** `SummonTeam` made its goal optional, gained
  an optional `team` argument and now describes a team as subagent dispatch at a
  larger scale, so the roster is discoverable without a prior `/team` command.
  The tool surface became `62fdad1f57bffbb1`/35854 over the same 42 tools
  (35854 characters), a one-time cold start for every delegating session.
- **Prefix changelog, 2026-11-09:** the base spine gained the escalation contract and the
  small-fix wording: the four classes that always need the user's decision, the statement that
  size alone is not a trigger, a plan threshold for multi-step work, and locating an unrelated
  issue with one sentence of impact. It adds 774 characters to every shape, `cbe14346d198d77f`/
  5547 became `105b2362f755ecf3`/6321 (TUI shape) - one cold start per session.
- **Prefix changelog, 2026-10-31:** a report-don't-fix clause joined the `base` spine (the team
  plan's Task 1 discipline): when a change touches code with an unrelated bug, the final report
  lists its location and one sentence of impact instead of fixing it. 278 characters of prompt,
  `61314b4e4101cd8e`/5269 became `cbe14346d198d77f`/5547 (TUI shape) - one cold start per session.
- **Prefix changelog, 2026-10-29:** a `# Memory` clause joined the `base` spine. It instructs the
  agent to append short, selective notes to `.tnt/TNT.md` (project) or `~/.tnt/TNT.md` (global),
  and to keep the `.tnt` directory out of version control through `.gitignore`. Both files are
  loaded into the system message when they exist. This costs every session one cold start; after
  it, edits to the memory files move only the tail because they are read into their own (volatile)
  layer, not the digest.
- **Prefix changelog, 2026-10-18:** the `<env>` block (working directory, whether
  the directory is a git repo, platform, today's date) and the `<context name="gitStatus">` snapshot
  moved out of `base` into their own volatile `environment` section, appended last. They used to sit
  at the head of the prefix, so the entire cached prompt - guidance, tools, everything - was re-billed
  at midnight and again whenever an uncommitted file appeared or disappeared. This costs one cold
  start per session and after it a status or date change moves only the tail. The guard proves the
  split holds: adding and removing an untracked file no longer moves any of the four digests, while
  rewording one clause in `base` moves all of them.

- **Prefix changelog, 2026-11-09:** `SummonTeam` joined the built-in tools so the main agent
  can hand the whole active team a goal in one call instead of relaying between the user and
  the lead. One new definition adds 543 characters to the digested surface;
  `f3ef5fdab202625c`/33446 over 41 tools became `973748ebc5cddf7a`/33989 over 42 tools. The
  lead still runs through `executeSubAgent`, so restrictions, depth, permissions,
  persistence and model resolution are the dispatch chain's. It is offered only behind the
  Subagent beta flag with an active team, so the cold start lands in a session when the tool
  first appears there; a session that never enables it bills the same bytes as before. The
  definition is part of the registry digest in every session regardless.

- **Prefix changelog, 2026-11-09:** `SummonTeam` gained optional `mode` and `members`, so
  the main agent chooses a parallel, serial or auto run and can narrow the roster in the
  call. The deliberate schema change adds 478 characters; `973748ebc5cddf7a`/33989 became
  `a71d2947f1555c76`/34467 over the same 42 tools. It still only lands in sessions that
  activate a team behind the Subagent beta flag.

- **Prefix changelog, 2026-11-09:** `AskQuestion` gained an optional `questions`
  array (up to eight entries, each with optional options, multiSelect, freeText and
  header) so one tool call can collect a whole form; the legacy `question`/`options`
  pair still validates. The schema adds 849 characters, moving
  `a71d2947f1555c76`/34467 to `56d3989dd2fb855c`/35316 over the same 42 tools. It
  sits in every session's prefix, so the next request cold-starts the cache once.

- **Prefix changelog, 2026-11-09:** `AssignTeamModel` joined the built-in tools so the main
  agent can put a team member on a configured model at run time. One new definition adds
  608 characters to the digested surface; `e643e3597265f28b`/32838 over 40 tools became
  `f3ef5fdab202625c`/33446 over 41 tools. It is offered only behind the Subagent beta flag
  with an active team, so the cold start lands in a session when the tool first appears
  there; a session that never enables it bills the same bytes as before. The definition is
  part of the registry digest in every session regardless.

- **Prefix changelog, 2026-10-31:** the `Subagent` tool's `parameters.properties`
  gained the advisory `files` array (keyed parallelism, Task 2 of the team plan) and the
  `subagent_name` property description moved into the tool file. Digest
  `e691729a9be4f3a9`/32559 characters became `e643e3597265f28b` over 40 tools and 32838
  characters - 279 characters of schema, a one-time cold start per session.

- **Prefix changelog, 2026-11-17:** `AstSearch` joined the registry so a shape can be
  searched for instead of a string: local tree-sitter matching with `$NAME` / `$$$NAME`
  metavariables over the grammars the CLI already ships, plus a `kind` mode that lists
  node kinds. It sits in `BUILTIN_SEARCH_TOOLS` beside Search and Glob and needs the
  same ripgrep listing. One new definition adds 1640 characters, and `FindSymbol`'s
  description now names its local declaration index (the knowledge layer: layer first,
  language server on a miss) for another 140; the tool surface became
  `40dd3dbe369d1946`/37635 over 43 tools (37635 characters), a one-time cold start -
  the AstSearch half only lands in a run with ripgrep on the machine, whose absence
  bills the same bytes as before.

- **Team changelog, 2026-11-27:** `TaskCreate`, `TaskGet`, `TaskList` and
  `TaskUpdate` add a session-persisted shared task list with dependencies and
  exclusive in-process claims. `TaskCreated`, `TaskCompleted` and `TeammateIdle`
  hooks now fire from the task tools and member lifecycle. The four tool
  definitions add 1228 characters, moving the digest to
  `4fcdea23a86d6067`/40747 over 50 tools. TaskStop now records a cancellation
  result and emits both a terminal subagent event and a completion notice.

- **Prefix changelog, 2026-11-26:** `TaskOutput`, `TaskStop`, `SendMessage` and
  child-session resume arguments joined the delegation surface. Three new tool
  definitions plus schema changes add 1715 characters, moving the digest to
  `4fcdea23a86d6067`/40747 over 50 tools. Delegating sessions cold-start once;
  sessions that never delegate keep their previous prefix.

- **Prefix changelog, 2026-11-27:** `Subagent` gained `isolation: "worktree"`
  for temporary detached-worktree execution. The schema adds 169 characters,
  moving the digest to `4fcdea23a86d6067`/40747 over the same 50 tools.

- **Prefix changelog, 2026-12-19:** `Read` now says its character cap scales
  with the model's context window, matching the context-scaled output caps. The
  wording adds 65 characters, moving the digest from `4fcdea23a86d6067`/40747 to
  `0fd253bd231edcdd`/40812 over the same 50 tools.
- **Prefix changelog, 2026-12-19:** `Workflow` joined the delegation surface
  (dynamic workflow scripts over the core runtime; offered only to a run that
  may still delegate). The definition adds 3256 characters, moving the digest
  from `4fcdea23a86d6067`/40747 to `68a3396bc4c2b227`/44003 over 51 tools.
  Delegating sessions cold-start once; children at their depth limit never bill
  it. Re-measured 2026-12-19 after a later tool-definition change landed without
  updating the guard: the surface became `a20bfbd868f8f1e8`/44055 over the same
  51 tools.

- **Prefix changelog, 2026-12-19:** the base spine's Skills clause adds one
  sentence telling the model to expand a folded skill catalog group only when
  its summary or member names match the task, then read the chosen skill. The
  137 added characters move the static spine to `6d7bcd9a2eb61137`/15339 (TUI),
  `5326a62b70686692`/15755 (TUI JSON), `e595badc2988e31f`/15846 (headless),
  `87aabd2b793a926e`/16262 (headless JSON) - one cold start per session.

- **Prefix changelog, 2026-12-19:** `Read` now says its character cap scales
  with the model's context window, matching the context-scaled output caps. The
  wording adds 65 characters, moving the merged digest from
  `a20bfbd868f8f1e8`/44055 to `5f40b401ddad43fa`/44120 over the same 51 tools.
  It sits in every session's prefix, so the cold start is paid once on the next
  request.

- **Prefix changelog, 2026-12-19:** `Skills` (the static tool meta) gained an
  optional `group` argument and no longer requires `skill_name`, so a session
  can expand a folded skill catalog group and read a chosen skill through the
  same tool. The schema adds 191 characters on top of the merged `Read` and
  `Workflow` surface, moving the tool surface digest from
  `5f40b401ddad43fa`/44120 to `c64601a3d17dff5d`/44311 over the same 51 tools -
  one cold start per session.

- **Prefix changelog, 2026-12-19:** `SummonTeam` now generates a workflow
  script from the roster (`workflow/teamScript.ts`) and runs it on the core
  runtime through the existing CLI dispatch, instead of dispatching the lead
  to orchestrate members turn by turn. Mode is structural: auto has the lead
  plan assignments under a schema then dispatches in parallel, parallel
  dispatches every selected member, serial chains reports in order; the lead
  synthesizes the returned report. Member intercom/brief broadcasts are
  frozen on this path. The confirmation gate matches `Workflow` (default
  policy ask with the plan preview, plan mode excludes it), concurrency and
  budget go through the workflow limits (`TNT_TEAM_CONCURRENCY`,
  `TNT_TEAM_BUDGET_USD`, `TNT_TEAM_BUDGET_TOKENS`), and
  `TNT_TEAM_LEGACY=1` restores the legacy lead-driven dispatch. The reworded
  definition adds 712 characters, moving the digest to
  `22ff2e4c36f3fdd4`/44715 over the same 51 tools. Delegating sessions
  cold-start once. On the workflow-gui branch this combined surface measured
  `93f32a977089dede`/45023 over the same 51 tools.

- **Prefix changelog, 2026-12-20:** Code Mode's opt-in `Code` tool joined the
  registry (read-only script composition over the workflow sandbox). Its
  definition adds 1527 characters (name, description and parameters) over the
  same tool list; together with `Read`'s 65 characters, the workflow fixes,
  and main's `Skills` schema (+191 characters), the merged static digests move
  to `f8806d94f7b18873`/46550 over 52 tools. `Code` is only advertised behind
  `codeMode` / `TNT_CODE_MODE`, but it is part of the static registry digest
  like every built-in. Delegating sessions cold-start once.

- **Prefix changelog, 2026-12-20:** `Peer` joined the delegation surface:
  same-model replicas explore in parallel, synchronize conclusions through a
  capped board, and a lead replica synthesizes. One new definition adds 2016
  characters, moving the combined digest from `c64601a3d17dff5d`/44311 to
  `b90e057097188dee`/46327 over 52 tools. Delegating sessions cold-start once.
  Combined with Code Mode's `Code` tool on top of the 46550/52-tool surface,
  the merged surface moves to `371a346976ae69dc`/48566 over 53 tools.

- **Prefix changelog, 2026-12-20:** the IDE tool-expansion batch changed the
  descriptions and parameter schemas of `ApplyPatch`, `AskQuestion`,
  `CheckBackgroundJob`, `Edit`, `Glob`, `MultiEdit`, `Read`, `Search`, `Bash`
  and `Todo` (workspace roots, spill and inline caps, validation, and
  background-job semantics). Merged with the main surface above, the wording
  and schema move the digest from `f5f588f8800abe77`/47039 to
  `80de54d365859ecd`/48659 over the same 52 tools.

- **Prefix changelog, 2026-12-22:** `Bash` gained an optional `fresh` flag so
  a command can run in a one-shot shell instead of the conversation's
  persistent shell. The schema adds 244 characters, moving the digest from
  `217ffef74912d810`/50186 to `f096b8a526b0f634`/50430 over the same 53
  tools. The persistent shell keeps cwd and exported variables between
  commands.

- **Prefix changelog, 2026-12-23:** `Advisor` joined the registry: the agent
  can ask a reviewer model to read the conversation and answer with findings.
  One new definition adds 681 characters (474 of description, 197 of schema,
  the name and separators), moving the digest from `f096b8a526b0f634`/50430 to
  `f11357b18fde9016`/51111 over 54 tools. It sits in every session's prefix,
  so the cold start is paid once on the next request.

- **Prefix changelog, 2026-12-23:** `Advisor` gained an optional `model`
  argument so the main agent can name the reviewer itself when the advisor
  settings allow it. The schema adds 265 characters (197 to 462), moving the
  digest to `ced27ea3d85df86b`/51376 over the same 54 tools. It sits in every
  session's prefix, so the cold start is paid once on the next request.

- **Prefix changelog, 2026-12-23:** the `Advisor` model argument description
  says an unknown name falls back and the result lists the configured models,
  so the main agent knows where to learn the names. The schema adds 2
  characters (462 to 464), moving the digest to `d34351025cd2a165`/51378 over
  the same 54 tools. It sits in every session's prefix, so the cold start is
  paid once on the next request.

- **Prefix changelog, 2026-12-24:** `Debug` joined the registry: the agent can
  drive a DAP adapter for breakpoints, stepping, stack frames, variables and
  expression evaluation. One new definition adds 3431 characters (1307 of
  description, 2116 of schema, the name and separators), moving the digest from
  `d34351025cd2a165`/51378 to `81457892ea7cc7dd`/54809 over 55 tools. It sits
  in every session's prefix, so the cold start is paid once on the next request.

- **Prefix changelog, 2026-12-24:** `Bash` gained an `input` parameter and
  guidance for interactive commands: answers to y/n prompts can be pre-supplied,
  and password prompts are answered by the user in the composer instead of
  being typed by the model. The schema and description together add 1388
  characters, moving the digest to `0674aed768016e98`/56197 over the same 55
  tools. It sits in every session's prefix, so the cold start is paid once on
  the next request.

- **Prefix changelog, 2026-12-25:** `Read` gained a `pages` argument for PDF
  text (at most 20 pages per call), and `Archive` (zip/tar list and
  single-entry extract), `Sqlite` (read-only query) and opt-in `GenerateImage`
  joined the registry. Three new definitions and the Read schema add 2511
  characters on top of the Debug and interactive-Bash surface, moving the
  digest to `63234ea9c9926acb`/58708 over 58 tools. `GenerateImage` is only
  offered when its opt-in switch is set, so a default session does not bill it.

- **Prefix changelog, 2026-12-25:** `UpdatePlan` joined the registry, so plan
  mode can write the session's markdown plan file without reopening the write
  tools. The one definition adds 842 characters plus its separators, moving
  the digest to `0f16a3eec346e75f`/59563 over 59 tools. It sits in every
  session's prefix, so the cold start is paid once on the next request.

- **Prefix changelog, 2026-12-25:** `GenerateImage` now names the image
  extensions it saves and rejects a mismatched one, and `Skills` declares that
  a call must name a skill or a group. The wording and schema together add 119
  characters, moving the digest to `acd66d3ae497bb8b`/59682 over 59 tools.

- The built-in tool list is billed inside that prefix too, and its current shape is
  `acd66d3ae497bb8b` over 59 tools and 59682 characters (name + description + parameter schema, in
  `tools/stableOrder.ts` order). That shape is a property of the source only: the Bash
  description used to interpolate `process.cwd()`, so every machine billed a different
  prefix - a runner disagreed with a laptop by the length of its path, and moving the
  project into another directory cold-started the cache for every session. The working
  directory is still stated, once, in the environment block.
  All 55 are in `ALL_BUILT_IN_TOOLS`: the four the request
  assembles from `core/tools/executeToolCall.tsx`'s own arrays (`CheckBackgroundJob`, `EnterPlanMode`,
  `ExitPlanMode`, `Glob`) joined the registry on 2026-10-20, so the digest and the
  default-deny name list now read the same set. `ToolSearch` joined on 2026-10-22 and is
  advertised only while something is deferred; since 2026-10-25 a fixed set of situational
  built-ins is deferred too, with a compact name/signature listing in its description.
  `Computer` joined on 2026-10-25 with the desktop driver, and `References` / `CallHierarchy` /
  `DocumentSymbol` and `Definition` joined the same day as the LSP-side reads of
  the call graph, and `ImportGraph` as the persisted module graph. `tools/toolPrefixFingerprint.test.ts`
  freezes it and reads this file for the same digest, so the text cannot move without a line here: a
  reworded description is not a copy edit, it cold-starts the first request of every new session. The
  same guard discovers every `Tool` this directory exports, so declaring a built-in tool that the
  digest does not reach is refused rather than forgotten. Changing the prefix on purpose means
  updating the digest, the two counts and this sentence together.

- When the prefix does move, `cache/cacheBreakReport.ts` writes the reasons, both hit ratios and the
  named section changes (`describeSystemMessageTextChange` in `agent/systemMessage.ts`) to
  `cache-breaks/<session>/` beside the session store.
- Counts reported in a chunk that carries no choices - the trailing metadata event of a provider like
  Bedrock - are still metered: `stream/processStreamingResponse.ts` reads `chunk.usage` ahead of the
  choice guard, and `e2e/headless-usage-only-chunk.test.ts` pins it through to the saved session.

## Tools and permissions

- Registration: `tools/registry.ts` composes what exists (capability gates and the stable order the
  request is billed in), `tools/mcp.ts` owns MCP naming and translation, and `core/tools/executeToolCall.tsx` is the
  public facade that parses, converts and executes a call. Names: `core/tools/builtInToolNames.ts`;
  instances for display and policy lookups: `tools/allBuiltIns.ts`.
- Selection: `tools/selection/` owns what one request advertises. `deferral.ts` decides whether MCP
  schemas are replaced by `ToolSearch` (a tenth of the model's window, or an explicit
  `TNT_DEFER_MCP_TOOLS`), `requestTools.ts` applies the policy table and asks for the
  window, and `search.ts` is the catalog tool itself. The stream engine only asks for the answer.
- Policy: `permissions/defaultPolicies.ts` holds the agent, plan and auto lists. Plan mode scopes
  writes to documentation (`permissions/documentPath.ts`) rather than refusing them.
- Two independent guards make an omission impossible: `permissions/toolPolicyCoverage.test.ts`
  fails on a tool with no policy in either mode list and on a policy naming a tool nobody is
  offered (unless declared conditional), and `tools/toolGuidance.test.ts` pins the working rules
  that ship inside tool descriptions.
- Writes are bounded twice: `core/permissions/workspacePath.ts` is consulted by the policy layer
  (`workspaceOnly`, judging every path a patch names) and by the tools themselves;
  `core/tools/fileState.ts` still guards whole-file writes, while exact edits and hunks are
  replayed against current contents so unrelated external changes are preserved.
- Approval keys are per tool and per resolved path (`permissions/sessionApprovals.ts`), so an
  approved edit never becomes an approved overwrite. `ApplyPatch` is the multi-file case: one call,
  one approval, and every file planned before anything is written.
- Concurrency is declared as data in `tools/specs/concurrency.ts`; a keyed call that cannot name a
  resource takes the global slot.

## Hooks and plugins

- Hook config precedence (lowest first): `~/.claude/settings.json`, `~/.tnt/settings.json`,
  `.claude/settings.json`, `.tnt/settings.json`, then the `.local.json` variants.
- Exit codes: 0 proceeds, 2 blocks with stderr as feedback, anything else is a non-blocking error.
  JSON handlers may return `hookSpecificOutput`. A hook that crashes must not cancel the decision a
  healthy hook made in the same event (`hooks/hookRunner.ts`).
- Lifecycle events fire on every surface, including `tnt serve` and the non-TUI compaction path
  (`SessionStart`, `PreToolUse`, `PostToolUse`, `PreCompact`, `Notification`).
- Installed is not enabled: `plugins/pluginEnablement.ts` filters through `enabledPlugins` in the
  settings cascade, and a cross-marketplace dependency is never auto-installed.

## i18n

`core/i18n/index.ts` types the table as `Record<TranslationKey, string>`, so a missing translation is a
compile error rather than an English leak. `ui/commands/handlers/localeCoverage.test.ts` switches
locale and asserts rendered Chinese; `commands/outputCopy.test.ts` scans `src/commands/**` and fails
on a `console.*` literal with words that never went through `t()`, or on a `throw new …Error("…")`
whose message is still raw; `i18n/untranslatedOutput.test.ts` covers the rest of `src`, including
the `safeStdout`/`safeStderr` writers in `startup/init.ts` that neither of the other two can see.

## How to verify

From `extensions/cli`:

    npx tsc --noEmit
    npm run lint
    ../../node_modules/.bin/prettier --check "src/**/*.{ts,tsx}" "test-utils/**/*.{ts,tsx}"
    npx vitest run
    npm run build
    npx vitest run --config vitest.e2e.config.ts
    npx vitest run --config vitest.e2e.config.ts e2e/acp.test.ts

The ACP case needs the built `dist/tnt.js` and covers a prompt, two concurrent
sessions, load/resume/delete, a permission request and an ACP session cancel notification against
a mock model server.

Two packages own their own gates, because the CLI neither runs their tests nor reads their sources:

    cd ../../core && npm run build && npx vitest run
    cd ../packages/openai-adapters && npm run build && npx vitest run

`core` runs one runner over the whole suite: `vitest.config.ts` includes `**/*.vitest.ts` and
`npm test` is the same `vitest run`, so there is no second half left to miss. In an environment with
no provider credentials it needs `IGNORE_API_KEY_TESTS=true`, the switch `llm/llm.live.vitest.ts`
documents, because that suite calls the live APIs; without the switch or the keys it skips itself
rather than dying on 401. The counts are read from the runner, not from this note:
`npx vitest run` prints them.

The ratchet itself:

    npx vitest run src/architecture.test.ts
    npx vitest run src/tools/documentedSurface.test.ts

Cross-cutting suites, each naming the claim it enforces rather than the module it
lives beside:

- `src/moduleDocsAccuracy.test.ts` - every path the remaining module documents (`spec/`,
  `BUILD.md`, the READMEs) names exists, every `npm run` script it names is one the package
  declares, every markdown link target resolves, every file in `spec/` is linked
  from `spec/index.md`, and no document carries a U+FFFD - a character that was already
  lost when the file was read, and a build output is excused only while a
  document still mentions it.
- `src/docsAccuracy.test.ts` - every path, place and `npm run` command the two
  architecture notes name resolves, except the named external locations, build
  outputs and removals.
- `src/agentsDocAccuracy.test.ts` - the commands, scripts and paths `AGENTS.md` tells
  an agent to use are ones this package really has, and it counts its suite with a
  command rather than a saved number.
- `src/tools/builtInToolNames.test.ts` - the permission layer's name list equals
  `ALL_BUILT_IN_TOOLS`, in both directions.
- `src/hooks/hookEventCoverage.test.ts` - every Claude-Code hook event the types declare is
  fired by production code. The four it used to excuse are gone: `WorktreeCreate` and
  `WorktreeRemove` fire from review's worktree lifecycle (2026-10-20), and
  `TeammateIdle`/`TaskCompleted` fire again from the team member and shared-task
  lifecycles, alongside `TaskCreated`; the "configured but never fires" warning has
  no remaining exceptions.
- `src/permissions/policyNameCoverage.test.ts` - no tool has a policy that the
  default-deny sweep cannot see. The four names it used to allow were added to the
  sweep on 2026-10-20, so the allowance is empty and a fifth is still refused.
- `src/permissions/dynamicPolicyReachability.test.ts` - a tool that evaluates its
  own permission is reachable through the copy the check reads.
- `src/tools/toolDisplayNames.test.ts` - the label a tool declares is the label the
  UI resolves for it.
- `src/tools/toolPrefixFingerprint.test.ts` - the billed tool prefix is the digest
  named in this file, over the number of tools it names, and no built-in tool this
  package exports sits outside that digest.
- `core/i18n/index.vitest.ts` - every dictionary key has a Chinese value that differs
  from its English one.
- `src/i18n/unusedKeys.test.ts` - and no key is carried that no caller asks for,
  with the one dynamic key prefix it must skip named and re-checked.

It counts production sources under `src/` (tests, `test-utils` and `__mocks__` excluded), freezes the
mutually importing group pairs in `KNOWN_MUTUAL_COUPLING` (the file's own list is the count), fails on
a new pair, allows `utils ->` only for the four exemptions it names, and fails if the scan finds fewer
than 250 files so an empty scan cannot pass.

## Open by decision, not by oversight

- The three prompt-canon choices are closed: citations are a bare `path:line` (readable, greppable,
  no fence), `Read` keeps its line-number prefix because a citation has to be checkable, and mode
  selection is the immediate, unannounced behaviour described above. The prefix cost of the
  numbering is measured and recorded at `core/tools/readFile.ts` (`+9.57%` on a 2,000-line file). The
  ruling is that the caps are judged on what is actually sent: the refusal stays a judgement on the
  raw bytes on disk, so no readable file becomes refused, while the numbered body is trimmed to the
  same character cap from the tail and the bounds sentence says how much came back. A saturated read
  therefore gives roughly 9.6% less body than it used to.
- The four-group context-usage line (`ctx 18.2k/200k (9%) · cache r/w 92% · out 1.4k · cost $0.31`)
  is the owner's chosen format and is now shipped. The formatter is `ui/utils/contextUsageLine.ts`
  and its test reproduces that string character for character; `ui/components/BottomStatusBar.tsx`
  gives it the second row of the bar, alone, and feeds it the token count the composer already
  computes, the model's context limit through `getModelContextLimit`, the session cache ratio, the
  session output count and the cost group from `costLineText`. Two halves stay his: the shipped
  labels are the localized `status.context` / `status.cache` / `status.output` / `status.cost`
  rather than his compact `ctx` / `cache r/w` / `out`, and whether the row fits his terminal is a
  read-back, not a test.
- The `continue-cli` literal in `services/GitAiIntegrationService.ts` is a label handed to git-ai and
  is an external contract.
- Both architecture notes claim that every path they name exists. `src/docsAccuracy.test.ts` runs
  that claim: it collects every backticked path with a source extension from `ARCHITECTURE-tnt.md`
  and `docs/ARCHITECTURE-tnt.md`, resolves it against the package, the repository, `core` and
  `packages`, and refuses anything it cannot find unless it is one of the four named external
  locations (settings paths and the files a plugin ships) or one of the named build outputs the
  notes describe (`dist/index.js`, `dist/tnt.js`). Measured on the shipped tree, no documented
  path is unaccounted for, and dropping an entry from either list reddens the guard. It holds extension-less mentions - a place - to the same bar, with one
  inversion: a path the notes name in order to say it is gone (`src/test-utils`) must stay gone. And every
  `npm run <script>` the notes print has to be a script the package that line changes into actually
  declares. What it checks is reproducible rather than quoted: `npx vitest run src/docsAccuracy.test.ts` counts the
  mentions and refuses any that resolve to neither the tree nor a named exception.
- Core keeps autocomplete capabilities that nothing calls: four hand-tuned FIM templates
  (`codestralFimTemplate`, `qwenCoderFimTemplate`, `starcoder2FimTemplate`,
  `gptAutocompleteTemplate`), `shouldLanguageSpecificPrefilter`, `getDiffSnippets` and
  `isMidlineCompletion`. They stay declared and unwired rather than wired or deleted, because core is
  shared with the IDE extensions and no real model is reachable here to tell a fix from a regression.
  `core/unreadDeclarations.vitest.ts` makes that choice countable: it asks `tsc --noUnusedLocals` for
  every unread name, asserts the seven are among them, and refuses any change to the frozen 56-name
  list that is not a deliberate edit. The guard is compiler-driven because a text scan counts a name
  mentioned in prose as a read - written that way, it missed all seven.
- Vendor cache behaviour (whether the provider bills what the prefix model predicts) needs a real key
  and two measured rounds; nothing here claims it.

### Which prettier the format gate uses

The format gate above runs the **repository root's** prettier on purpose. `.husky/pre-commit`
executes `npx lint-staged` from the root, and the root's config formats with prettier 3.5.3,
while `extensions/cli` declares `^3.6.2` and resolves 3.9.10. The two disagree about 28 files in
this package, and content written by the newer binary is rewritten back by the hook before the
commit lands - the hook then refuses the commit as empty. A gate that asserted the newer
format would be asserting something the repository cannot produce, so the command names the
binary that actually decides the shipped bytes.

Revisit when the root dependencies are next upgraded with authorization: once root prettier and
this package's declared range resolve to the same version, go back to `npx prettier --check`
and the 28-file reformat becomes an ordinary one-line commit.
