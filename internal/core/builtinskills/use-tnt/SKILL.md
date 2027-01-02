---
name: use-tnt
description: >-
  How to use and configure the TNT CLI: modes, the three tool tiers, Full mode,
  slash commands, settings, permissions, skills and sessions. Read when the user
  asks how to use, configure or switch something in TNT.
---

# Use TNT

This skill teaches TNT itself: how to run it, how its three tool tiers work, how to switch modes, and where settings live. Keep commands exact; run `tnt --help` or `/help` when unsure what an installed version supports.

## Running TNT

- `tnt` starts an interactive session in the current workspace.
- `tnt -p "<task>"` runs one unattended turn and prints the final answer.
- `tnt --resume` reopens the latest session; `--session-id <id>` picks one; `tnt ls` lists sessions.
- `tnt --help` lists every subcommand and flag (`review`, `doctor`, `auth`, `skills`, `mcp`, `plugin`, `serve`, `usage`, `goals`, ...).

## Three tool tiers

TNT sends only what a task needs. The first two tiers are the same mode and the same compact prompt; they differ only in which tools are attached.

| Tier | Prompt | Tools attached | How it is used |
|---|---|---|---|
| 1. Core (default) | compact | Read, Write, Edit, Bash, Search, Glob, Todo, ToolSearch | Every request starts here. Withheld tools stay hidden until loaded. |
| 2. Engineering tools | compact (no mode switch) | Tier 1 plus planning (EnterPlanMode, ExitPlanMode, UpdatePlan), subagents (Subagent, TaskCreate/TaskList/TaskUpdate/TaskOutput/TaskStop, SendMessage), background jobs (CheckBackgroundJob), codebase search, diff, checklist, web search, fetch, skills and similar | For complex tasks and big projects. Requests that are clearly large (refactor, migration, multi-file, rewrite, long description) upgrade automatically. Otherwise the model asks the user whether to upgrade to tier 2 before loading the engineering tools with ToolSearch. |
| 3. Full mode | full | All built-in tools (including GUI, LSP, notebook, computer) | Explicit opt-in for whole-repo work. Footer shows a red `Full-` prefix on the mode label. |

`ToolSearch` is always attached: call it with a capability or `select:Name1,Name2` to get a withheld tool's schema, then call that tool by name. Tier 2 is not a separate mode; it only means the engineering tools are attached or loaded on demand.

## Full mode (tier 3)

- `/full` toggles Full mode for this session; `/full on` and `/full off` set it explicitly.
- `tnt --full` starts a session with Full mode on.
- To make new sessions default to Full mode, set `"fullMode": true` in `~/.tnt/settings.json` or run `/config set fullMode true` (`/config unset fullMode` turns it off).
- The switch takes effect from the next request: the system prompt and tool list are replaced, the conversation history is kept, and the prompt cache misses once. `/status` shows `Tools: full (all tools)` or `Tools: core (8 + ToolSearch)`.
- Suggest Full mode when the work is a whole-repo refactor, an architecture migration, or a long multi-step job that needs planning, subagents and verification. Tell the user how to switch and that it costs more tokens per step.

## Slash commands

- `/help` lists commands; `/status` shows model, session, permissions, tool tier, MCP and config path.
- `/model` switches the model; `/effort off|low|medium|high|xhigh|max` sets reasoning effort; `/theme` and `/language` change appearance and locale.
- `/config list|get <key>|set <key> <value>|unset <key>` reads and writes settings; `/permissions mode default|plan|auto|bypassPermissions` changes the permission mode, and `/permissions add|remove <allow|ask|exclude|deny> <rule>` edits rules.
- `/compact` compresses the conversation; `/context` reports context usage; `/cost` and `/usage` show spend.
- `/resume`, `/fork`, `/checkpoint list|restore` manage sessions and workspace rollback.
- `/skills list` and `/skills <name>` list and run skills; `/mcp` and `/plugins` manage integrations; `/jobs`, `/tasks`, `/goal` manage background work.

## Configuration files

- `~/.tnt/config.yaml` holds `models:` (name, provider, model, apiBase, apiKey, contextLength, maxTokens) and `defaultModel`. The first interactive run opens the provider setup wizard; `/model` switches models later. Prefer env vars or the wizard for keys; never print an API key.
- `~/.tnt/settings.json` is user scope; `.tnt/settings.json` is project scope; `.tnt/settings.local.json` is local scope. Later layers win. Known keys: `language`, `outputStyle`, `defaultMode`, `reasoningEffort`, `userBrief`, `fullMode`, `team.autoConvoke`, `disableAllHooks`, `enabledPlugins`, `disabledHooks`, `notify`.
- Permission modes: `default` (asks before sensitive actions), `plan` (read-only investigation and planning), `auto`, and `bypassPermissions` (YOLO, every tool runs without asking). The footer shows the current mode; `--readonly` is plan mode and `--auto` is bypassPermissions.

## Skills, agents and checkpoints

- Skills are `SKILL.md` files under `~/.tnt/skills/<name>/` (global), `.tnt/skills/<name>/` (project), or `.claude/skills/`; plugins can add more. List them with `/skills list`, run one with `/skills <name>` or `/<name>`, or let the model read one through the Skills tool.
- This `use-tnt` skill is installed automatically into `~/.tnt/skills/use-tnt/SKILL.md`. To customize it, copy it under a new name; edits to this file are replaced when a new TNT version ships.
- `tnt review` runs local review agents over a diff; `tnt doctor` checks the state directory; `tnt skills preview` prints the CLI cheat sheet.

## How to answer usage questions

1. Check the current state first (`/status`, `/config list`, `/help`, `tnt --help`) instead of guessing.
2. Tell the user the exact command or setting, where it lives, and whether it applies to this session or every new session.
3. When suggesting a higher tier, say what it changes and what it costs: tier 2 keeps the same prompt and only attaches engineering tools; tier 3 swaps to the full prompt and all tools and may break the prompt cache once.

<!-- builtin:use-tnt v1 -->
