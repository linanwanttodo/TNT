---
name: use-tnt
description: >-
  Complete user manual for the TNT CLI: what TNT can do, how to run it, the three
  tool levels (core, engineering, Full), permission modes, every slash command and
  CLI subcommand, models and settings, sessions and checkpoints, skills, MCP,
  plugins, hooks, agents, automation and troubleshooting. Read whenever the user
  asks what TNT can do, how to use a feature or command, how to switch modes or
  models, or how to configure a project.
---

# Use TNT

This is the user manual for TNT itself. Use it when the user asks what TNT can do, how to run a command, how to switch a mode or model, or how to configure a project. Always prefer checking the live state (`/status`, `/help`, `tnt --help`, `tnt config list`, `tnt models`) over guessing, and give exact commands with their scope and cost.

## Running TNT

| Goal | Command |
|---|---|
| Start interactive TUI in the current project | `tnt` |
| One unattended task, print final answer | `tnt -p "<task>"` |
| One task with a specific config file | `tnt --config <path> -p "<task>"` |
| Continue the latest session | `tnt --resume` |
| Start with a clean read-only investigation | `tnt --readonly` |
| Start in auto (no permission prompts) | `tnt --auto` |
| Start with Full mode on | `tnt --full` |
| Add an extra rule for this run | `tnt --rule "<text>"` or `--rule <file>` |
| See every flag and subcommand | `tnt --help` |

Interactive basics:

- Type a task and press Enter. `@` opens file/context references; `!` runs a shell command; `/` opens slash commands.
- `Esc` interrupts a running turn; `Ctrl+C` exits when idle. `/help` lists slash commands; `/status` shows the current model, permissions, tool level, session, MCP and config path.
- In headless mode (`-p`), use `--format human|json|quiet` (or `--json`/`-q` on subcommands) for scripts. `--print`/`-p` means non-interactive; the prompt is positional or via `--prompt`.
- Project directory must be trusted before project config, hooks or local programs run. Use `tnt trust` or answer the startup prompt; `tnt trust list` shows trusted directories.

## Tool levels and cost

TNT sends only the tools a task needs. There are three levels; the first two share the compact prompt and differ only in the attached tool surface.

| Level | Prompt | Attached tools | How it switches |
|---|---|---|---|
| 1. Core (default) | compact | Read, Write, Edit, Bash, ToolSearch, Manual | Every request starts here. |
| 2. Engineering | compact | Core plus Search, Glob, Todo, planning (EnterPlanMode, ExitPlanMode, UpdatePlan), subagents/tasks, background checks, codebase search, diff, checklist, web search, fetch, skills and similar | Automatic: the user's own message is ≥300 characters or contains a large-task keyword (refactor, migrate, architecture, multiple files, across the codebase, end-to-end, rewrite, project-wide, whole repo, 重构, 迁移, 架构, 多文件, 跨文件, 全仓库, 端到端, 重写). Once one user message qualifies, later short follow-ups stay in Engineering for that session. |
| 3. Full | full | All built-in tools, including GUI, LSP, notebook and computer tools | Explicit: `/full`, `/full on`, `tnt --full`, or `"fullMode": true` in settings. |

- **ToolSearch** is always attached in Core and Engineering. Call it with a capability query (for example `search the web` or `plan a refactor`) or `select:Name1,Name2` to get a withheld tool's schema; after that the tool can be called by name even though it was not advertised. `ToolSearch` only returns schemas — it does not change the next request's advertised tool list.
- **Manual** is always attached in Core, Engineering and Full. Call it before answering toolchain, OS, engineering-practice or error questions; it searches `.tnt/manual` (project first) and `~/.tnt/manual` through `index.json` and returns compact matching page paths plus excerpts, so only the chosen page needs `Read`. The manual is not loaded into context automatically and ships in the release `.tnt` payload. Humans can use `/manual` (root index), `/manual <topic>` (ask the model to consult the manual), `tnt manual [keywords] [--domain <name>]`, or read `~/.tnt/manual/INDEX.md` / `<domain>/INDEX.md`. Content stays Markdown; `index.json` and `<domain>/INDEX.json` hold compact metadata for search.
- **Full mode** is session-scoped and persisted in the session record. `/full` toggles; `/full on` and `/full off` set it explicitly. The footer shows a red `Full-` prefix on the mode label; `/status` shows `Tools: full (all tools)` or `Tools: core (5 + ToolSearch)`. The switch applies from the next request, keeps history, and rewrites the system prompt (the prompt cache misses once). `/full off` returns to Core.
- To make new sessions default to Full, set `"fullMode": true` in `~/.tnt/settings.json` (or `/config set fullMode true`; `/config unset fullMode` turns it off).
- Cost: Core is cheapest; Engineering adds tool schemas only when the task is large; Full sends the full prompt and every tool schema on every request. Suggest Full for whole-repo refactors, architecture migrations or long workflows that need planning, subagents and verification — and tell the user it costs more tokens per step.
- When a task is complex but does not trigger automatic Engineering, the model asks the user whether to load the engineering tools with `ToolSearch` before doing a large job.

## Permission modes and safety

| Mode | Behavior |
|---|---|
| `default` | Asks before sensitive actions (edits outside workspace, shell commands that need approval, etc.). |
| `plan` | Read-only investigation and planning; no edits or mutating commands. `--readonly` starts here. |
| `auto` | Runs approved-by-policy actions without asking; still denies blocked rules. |
| `bypassPermissions` | Runs every tool without asking (YOLO). `--auto` starts here. |

- Slash: `/permissions list`, `/permissions add|remove <allow|ask|exclude|deny> <rule>`, `/permissions mode <mode>`.
- CLI: `tnt audit` reads the permission decision audit log; `tnt trust programs` reviews programs a project declares.
- Destructive actions, writes outside the workspace, sending local data out, and production changes still require the user's decision even in auto mode. Never echo secrets or put API keys in rules, code, commits, logs or reports.

## Slash commands

Commands with `[on|off]` or subcommands accept them; bare forms open a selector or show status where noted. `/help` lists commands installed in the current build.

### Help, status and cost

- `/help` — list slash commands.
- `/status` — model, session, directory, permission mode, tool level, MCP count, config path, version.
- `/info` — session/model summary; `/doctor` — state-directory health report.
- `/context [128k|200k|250k|500k|800k|1M]` — show context usage or set the context window estimate.
- `/compact` — summarize the conversation to free context.
- `/cost` — current session cost; `/usage` — local token usage, cost and daily heatmap.
- `/debug` — debug information; `/update` — open the update selector.

### Models, reasoning and appearance

- `/model` — list/switch/add models (provider setup wizard appears on first interactive run).
- `/effort off|low|medium|high|xhigh|max|default` — set reasoning effort.
- `/theme` — pick a theme; `/language en|zh-CN` — switch UI language.
- `/vim on|off|status` — Vim input mode; `/brief on|off|status` — brief replies.
- `/output-style` and `/profile` — choose output style and prompt profile.
- `/config list|get <key>|set <key> <value>|unset <key>` — read/write settings (use `--layer user|project|local` with the CLI `tnt config`).

### Modes, planning and Full mode

- `/full [on|off]` — toggle or set Full mode for this session.
- `/plan` — enter plan mode; `/plan edit` — edit the plan.
- `/permissions ...` — permission rules and mode (see above).
- `/goal` and `/goals` — set/show/clear session goals and autonomous goals.

### Sessions, history and rollback

- `/resume` — reopen a session; `/fork` — fork current history into a new session; `/tree` — inspect branches/lineage.
- `/sessions` — list sessions; `/rename <name>` and `/title <text>` — rename the current session.
- `/export` and `/import` — export/import a session (CLI adds `--sanitize` for redaction and `--output <file>`).
- `/checkpoint list` and `/checkpoint restore <id>` — list/restore workspace checkpoints.
- `/back` and `/parent` — navigate back to a parent session.
- `/clear` — clear the visible chat history; `/exit` — leave TNT.

### Project context, memory and instructions

- `/init` — ask the model to analyze the repo and generate `AGENTS.md`, a custom slash command and memory guidance.
- `/memory list|show|enable|disable|consolidate|auto|remove|undo` — manage persistent memory entries.
- `/index` — refresh the codebase index; `/diagnostics` — show language diagnostics.
- `/ide` — IDE integration status; `/lsp` — language-server status; `/ssh status|disconnect` — SSH session state.

### Skills, agents, hooks and integrations

- `/skills` — open the skills browser; `/skills list` — list all skills and diagnostics; `/skills <name>` or `/skills:<name>` — run a skill; `/skills enable|disable <name>` — toggle a skill.
- `/manual` — print the engineering manual root index; `/manual <topic or error>` — ask the model to consult the manual through the Manual tool.
- `/import-skill` — generate instructions for importing a skill.
- `/agents list` — list available agents; `/hooks list|enable|disable` — manage hooks.
- `/mcp list|market|search|install|remove|enable|disable` — manage MCP servers.
- `/plugins` — open the plugin browser (install/update/enable/disable/marketplaces).
- `/skills` sources: `~/.tnt/skills/<name>/SKILL.md`, `.tnt/skills/<name>/SKILL.md`, `.claude/skills/`, `.agents/skills/`, and plugins.

### Execution, teams and automation

- `/worktree` — create/list/remove git worktrees for isolated work.
- `/jobs` — background jobs; `/tasks` — task board; `/todos` — todo list; `/subagents` — subagent runs.
- `/workflow` and `/workflows` — run/inspect workflows; `/loop` — repeat a prompt; `/peer` — ask a peer; `/meeting status|say|review|summary|stop|merge|permissions` — multi-member meeting rooms.
- Remote-only commands: `/diff` and `/apply` when attached to a `tnt serve`/remote session.

## CLI subcommands

`tnt --help` lists all flags; `tnt <subcommand> --help` shows subcommand options. `tnt skills preview` prints the generated full CLI cheat sheet (and `tnt skills add [--global]` installs it as the `tnt-cli` skill).

| Command | Purpose and examples |
|---|---|
| `tnt ls [--json] [-q]` | List recent sessions; `tnt ls -q \| head -5`. |
| `tnt session <list\|export\|import\|delete\|search>` | Manage sessions; `tnt session export <id> --sanitize --output session.json`, `tnt session search "migration" --limit 20 --json`. |
| `tnt models [--json] [-q]` | List configured models, default selection and key readiness. |
| `tnt config <list\|get\|set\|unset> [key] [value] [--layer user\|project\|local]` | Read/write settings and show which layer wins. |
| `tnt trust [list\|trust\|untrust\|programs] [path]` | Manage trusted project directories and approved programs. |
| `tnt auth <list\|switch\|export\|import>` | Inspect stored credentials, switch accounts, export/import credential metadata. |
| `tnt login [--server <url>] [--no-browser]` | Browser device login. |
| `tnt mcp <list\|get\|add\|remove\|enable\|disable\|status>` | Manage `mcp.json` servers (applies to next session). |
| `tnt plugin <install\|uninstall\|update\|list\|search\|enable\|disable\|marketplace>` | Manage plugins and marketplaces. |
| `tnt skills <preview\|add\|update> [--global]` | Generate/install the CLI cheat-sheet skill. |
| `tnt manual [query] [--domain <name>]` | Search the built-in engineering manual; no query prints the root index. Example: `tnt manual git lost commit`. |
| `tnt review [--base <ref>\|--uncommitted\|--pr <n>\|--range ...] [--fix] [--format text\|json]` | Run local AI review over a diff or PR. |
| `tnt checks [action] [--pr <url>]` | Inspect or trigger repository checks. |
| `tnt audit [--session [id]] [--since t] [--until t] [--json]` | Read permission-decision audit log. |
| `tnt subagent <list\|read\|cancel> [ref] [--parent ...] [--status ...]` | Inspect/read/cancel subagent runs. |
| `tnt schedule <list\|add\|remove\|enable\|disable\|run\|history\|daemon>` | Cron/interval/event tasks; `tnt schedule add --name nightly --task-prompt "run tests" --every 1h`. |
| `tnt goals <list\|show\|add\|pause\|resume\|approve\|drop\|stop-all>` | Autonomous goals with run/token/cost budgets; `tnt goals add --title "ship docs" --workspace . --max-runs 5`. |
| `tnt usage [--days <n>] [--json]` / `tnt stats` | Local token usage, cost and daily heatmap. |
| `tnt doctor [--clean] [--yes] [--json]` | State-directory health and retention cleanup. |
| `tnt storage [--clean <target>] [--yes] [--json]` | Inspect/clean state-directory usage. |
| `tnt debug <paths\|config\|agents> [--json]` | Read-only diagnostics: paths, config layers, agents. |
| `tnt graph [root] [--json] [--store <path>] [--no-cochange]` | Build/query symbol and co-change graph; `--html` writes an interactive page. |
| `tnt voice <list\|download\|select\|remove> [model]` | Manage local voice models. |
| `tnt ssh <host> [--cwd <dir>] [-L/-R <port>]` | Run a session on a remote host over SSH. |
| `tnt serve [--port <n>] [--token <token>]` | Start local server for remote sessions/automation. |
| `tnt remote <url> [prompt] [--token <token>]` / `--pair` | Connect TUI to a server, or pair a device by QR. |
| `tnt acp [--agent <command>] [--socket <path>]` | Run the ACP control endpoint without the TUI. |
| `tnt uninstall [--purge] [--all] [--yes]` | Uninstall TNT global data. |

## Settings, files and project `.tnt`

- `~/.tnt/config.yaml` — model definitions (`models:` with `name`, `provider`, `model`, `apiBase`, `apiKey`, `contextLength`, `maxTokens`, optional `defaultModel`). Use `/model` or the setup wizard; prefer env vars for keys and never print an API key.
- Settings layers (later wins): `~/.tnt/settings.json` (user), `.tnt/settings.json` (project), `.tnt/settings.local.json` (local). Known keys include `language`, `outputStyle`, `defaultMode`, `reasoningEffort`, `userBrief`, `fullMode`, `team.autoConvoke`, `disableAllHooks`, `enabledPlugins`, `disabledHooks`, `notify`. CLI: `tnt config get <key>` / `tnt config set <key> <value> --layer project`.
- Project `.tnt` directory:
  - `.tnt/skills/<name>/SKILL.md` — project skills (override global skills; project search order is `.tnt/skills`, `.claude/skills`, `.agents/skills`, then global).
  - `.tnt/settings.json`, `.tnt/settings.local.json` — project settings.
  - `.tnt/mcp.json` — project MCP servers (also `tnt mcp`).
  - `.tnt/agents/`, `.tnt/assistants/`, `.tnt/configs/` — local agent/profile YAML.
  - `.tnt/rules/`, `.tnt/prompts/`, `.tnt/context/`, `.tnt/workflows/` — project rules, prompts, context and saved workflows.
  - `.tnt/manual/` — project engineering manual pages; project pages override global `~/.tnt/manual/` pages with the same path. Each domain has `INDEX.md` plus `INDEX.json`, and the root has `INDEX.md` plus `index.json` for fast metadata search.
- Built-in `use-tnt` skill: this repository ships a copy at `.tnt/skills/use-tnt/SKILL.md`, and every TNT startup also installs/refreshes it at `~/.tnt/skills/use-tnt/SKILL.md` so any workspace gets it. A copy with the `<!-- builtin:use-tnt` marker is refreshed by new versions; a user-rewritten copy without the marker is preserved. Duplicate copies with identical content are loaded once without a duplicate warning.
- Built-in `tnt-cli` cheat sheet: `tnt skills preview`; install with `tnt skills add [--global]` (writes `.agents/skills/tnt-cli/SKILL.md` or `~/.agents/skills/tnt-cli/SKILL.md`).

## How to answer user feature questions

When the user asks "what can TNT do", "how do I ...", "what command ...", or "how do I switch ...":

1. Inspect live state first: `/status` for model/mode/tool level/config path; `/help` or `tnt --help` for the installed command set; `tnt config list` for settings; `tnt models` for model setup. Do not guess commands that may not exist in this version.
2. Answer in this shape: what the feature does → exact command(s) or setting → whether it applies to this session, this project or every new session → cost/safety effect (tool level, Full prompt cache, permission mode, extra tokens).
3. Give a concrete example the user can paste, for example: `/full on` for this session; `tnt --full` for one headless run; `tnt config set fullMode true --layer project` for a project default; `tnt -p "summarize the diff" --format json` for scripts.
4. Teach the next step: if a task is complex, explain the Engineering auto-upgrade and how to load hidden tools with `ToolSearch`; if it is whole-repo work, recommend Full mode and say it costs more tokens per step; if the user wants a reusable workflow, point to `.tnt/skills/<name>/SKILL.md` or `tnt skills add`.
5. If the installed version lacks a command or a setting, say so plainly and point to `/help`, `tnt --help`, `tnt doctor` or the config path instead of inventing behavior.

## Troubleshooting

- No model configured: run `tnt` interactively for the setup wizard, check `~/.tnt/config.yaml` with `/model` or `tnt models`; never echo API keys.
- Model errors/401/429: check provider/model/apiBase in `/status` and `tnt debug config`; verify the key is set via env or config without printing it.
- Permission denied or unexpected prompt: check `/permissions list` and `/status` mode; use `--readonly` for investigation; `tnt audit` shows decisions.
- Project config ignored: check `tnt trust list`, trust the directory with `tnt trust`, then restart the session; project settings load from `.tnt/settings.json`.
- Context limit or long sessions: `/context` shows usage; `/compact` frees context; `/fork` or `/clear` starts fresh; `/checkpoint restore` rolls back workspace changes.
- Skill not showing: `/skills list` shows paths and diagnostics; project `.tnt/skills/<name>/SKILL.md` overrides global `~/.tnt/skills/<name>/SKILL.md`; frontmatter requires `name` and `description`.
- MCP/plugin issues: `/mcp list`, `tnt mcp status`, `/plugins`, `tnt debug agents`; changes apply to the next session.
- Health and cleanup: `tnt doctor`, `tnt storage`, `tnt debug paths`; logs live under `~/.tnt/logs/`.

<!-- builtin:use-tnt v3 -->
