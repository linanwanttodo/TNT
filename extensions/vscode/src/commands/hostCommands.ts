import type { Session } from "core";
import { BUILTIN_COMMAND_DESCRIPTORS } from "core/commands/registry";
import type {
  CommandDescriptor,
  CommandResult,
} from "core/commands/registry/types";
import { createRelativeRuleFilePath } from "core/config/markdown/utils";

/**
 * System slash commands for the VS Code surface.
 *
 * The descriptors come from the core command registry (the same table the
 * CLI declares from); this module is the VS Code host's executor. Phase 1
 * shipped the read-only subset, Phase 2 adds the host-action commands
 * (`hostAction`/`stateChange` results the GUI renders). Everything else the
 * registry knows about — unshipped here or CLI-only — is reported as a
 * local error rather than silently treated as model text, and names the
 * registry does not know at all return `none` so the GUI sends them as
 * ordinary input (`/usr/bin` must never be intercepted).
 */
export const HOST_COMMAND_NAMES = [
  "help",
  "cost",
  "info",
  "todos",
  "title",
  "goal",
  "language",
  "clear",
  "init",
  // Phase 2 host-action commands.
  "model",
  "resume",
  "sessions",
  "compact",
  "plugins",
  "mcp",
  "subagents",
  "jobs",
  "export",
] as const;

/** @deprecated Phase 1 name; use {@link HOST_COMMAND_NAMES}. */
export const PHASE1_COMMAND_NAMES = HOST_COMMAND_NAMES;

/** Names that resolve to a Phase 1 command but are not listed themselves. */
const COMMAND_ALIASES: Record<string, string> = {
  rename: "title",
};

/**
 * English fallbacks for `/help` output. Descriptors carry i18n keys, which
 * the GUI translates for its dropdown; the host has no locale table of its
 * own yet, so help text uses these until host-side i18n exists.
 */
const FALLBACK_DESCRIPTIONS: Record<string, string> = {
  help: "Show available slash commands",
  cost: "Show token usage and cost for this session",
  info: "Show session, model and workspace information",
  todos: "Show the current todo list",
  title: "Show or set the session title",
  goal: "Show or set the session goal",
  language: "Show or switch the display language",
  clear: "Start a new session",
  init: "Analyze this repository and create an AGENTS.md",
  model: "Show or switch the chat model",
  resume: "Resume a previous session",
  sessions: "List previous sessions",
  compact: "Compact the conversation history",
  plugins: "Open the plugins settings",
  mcp: "Open the MCP settings",
  subagents: "List subagent sessions of this session",
  jobs: "Show running background work",
  export: "Export this session to a file",
};

const ARGS_HINTS: Record<string, string> = {
  title: "[new title]",
  goal: "[new goal | clear]",
  language: "[en | zh-CN]",
  help: "[command]",
  model: "[model name]",
  resume: "[session title or id]",
  compact: "[instructions]",
  plugins: "[list]",
  mcp: "[list]",
  subagents: "[session id]",
  export: "[json | markdown]",
};

export interface HostModelSummary {
  title: string;
  model?: string;
  provider?: string;
}

export interface HostConfigSummary {
  modelTitle?: string;
  model?: string;
  provider?: string;
  contextLength?: number;
  slashCommandNames?: string[];
  /** Chat models the user can switch between (`/model <name>` matching). */
  models?: HostModelSummary[];
  /** Configured MCP servers with their connection status (`/mcp list`). */
  mcpServers?: { name: string; status?: string }[];
}

export interface HostSessionSummary {
  sessionId: string;
  title: string;
  dateCreated?: string;
  parentSessionId?: string;
  subagentType?: string;
}

export interface HostJobSummary {
  id: string;
  label: string;
  status: string;
}

/**
 * Everything the executor needs from the host, injected so the command
 * logic stays testable without the VS Code API. `VsCodeMessenger` wires
 * the real session store and config handler in.
 */
export interface HostCommandDeps {
  loadSession: (sessionId: string) => Session;
  saveSession: (session: Session) => void;
  /**
   * Whether the session is actually persisted. `loadSession` fabricates
   * an empty session for a missing id, so without this check /title or
   * /goal on a brand-new, never-saved session would persist that empty
   * shell as a real session.
   */
  sessionExists: (sessionId: string) => boolean;
  getConfigSummary: () => Promise<HostConfigSummary | undefined>;
  workspaceRoot?: string;
  /** VS Code's UI language, e.g. "en" or "zh-cn". */
  uiLanguage?: string;
  /** VS Code version string, shown by /info when present. */
  hostVersion?: string;
  /** All sessions the host knows, newest first (`/resume`, `/subagents`). */
  listSessions?: () => HostSessionSummary[];
  /** Installed plugins, same source as the `plugins/list` message. */
  listPlugins?: () => {
    plugins: { id: string; name: string; version?: string; enabled: boolean }[];
    error?: string;
  };
  /** Background work currently running in this host (`/jobs`). */
  listJobs?: () => HostJobSummary[];
  /** Whether an engine turn is running for the session (`/compact` mutex). */
  isTurnRunning?: (sessionId: string) => boolean;
  /**
   * Whether a compaction is already in flight for the session. The host
   * also refuses to start a turn while this holds, so compact and turn
   * can never rewrite the same history concurrently.
   */
  isCompacting?: (sessionId: string) => boolean;
  /**
   * Compact the session's history through the engine summarizer and
   * persist the result. The host owns model/LLM wiring; this module owns
   * the command semantics around it.
   */
  compactSession?: (
    session: Session,
    instructions?: string,
  ) => Promise<{ historyLength: number; abandoned?: boolean }>;
  /**
   * Write the session export to a file the user picks. Resolves with the
   * written path, or `cancelled` when the user dismissed the picker.
   */
  exportSession?: (
    session: Session,
    format: "json" | "markdown",
  ) => Promise<{ path: string } | { cancelled: true }>;
  /**
   * Tool names this surface actually offers the model. /todos reads Todo
   * tool results from history; when the Todo tool is not offered here, an
   * empty list must say so instead of implying the model kept no todos.
   */
  toolNames?: string[];
}

function isOfferedInVsCode(descriptor: CommandDescriptor): boolean {
  return (
    descriptor.surfaces === undefined || descriptor.surfaces.includes("vscode")
  );
}

/**
 * The descriptors the GUI may offer: the implemented subset, minus anything
 * the registry restricts to other surfaces (theme/ide/exit are CLI-only)
 * and minus hidden commands, which stay executable but out of completion.
 */
export function listHostCommands(): CommandDescriptor[] {
  const phase1 = new Set<string>(HOST_COMMAND_NAMES);
  return BUILTIN_COMMAND_DESCRIPTORS.filter(
    (descriptor) =>
      phase1.has(descriptor.name) &&
      isOfferedInVsCode(descriptor) &&
      !descriptor.hidden,
  ).map((descriptor) => ({
    ...descriptor,
    // /rename is the alias users type for /title; advertising it lets
    // the GUI recognise hand-typed /rename instead of sending it to
    // the model. The executor maps it back via COMMAND_ALIASES.
    aliases:
      descriptor.name === "title"
        ? [...(descriptor.aliases ?? []), "rename"]
        : descriptor.aliases,
    argsHint: descriptor.argsHint ?? ARGS_HINTS[descriptor.name],
  }));
}

function describe(descriptor: CommandDescriptor): string {
  return (
    descriptor.description ??
    FALLBACK_DESCRIPTIONS[descriptor.name] ??
    descriptor.descriptionKey ??
    ""
  );
}

function message(text: string): CommandResult {
  return { type: "message", text, localOnly: true };
}

/** Escape user-supplied text before embedding it in markdown output. */
function esc(text: string): string {
  return text.replace(/([\\`*_{}[\]()#+\-.!|<>])/g, "\\$1");
}

function formatCount(value: number): string {
  return Math.round(value).toLocaleString("en-US");
}

function helpText(
  args: string[],
  config: HostConfigSummary | undefined,
): CommandResult {
  const commands = listHostCommands();
  const topic = args[0]?.replace(/^\//, "").toLowerCase();
  if (topic) {
    const canonical = COMMAND_ALIASES[topic] ?? topic;
    const descriptor = commands.find((cmd) => cmd.name === canonical);
    if (!descriptor) {
      return {
        type: "error",
        message: `No system command named /${topic} on this surface. Run /help for the list.`,
      };
    }
    const hint = descriptor.argsHint ? ` ${descriptor.argsHint}` : "";
    return message(`**/${descriptor.name}${hint}** — ${describe(descriptor)}`);
  }

  const lines = [
    "**System commands**",
    "",
    ...commands.map((descriptor) => {
      const hint = descriptor.argsHint ? ` ${descriptor.argsHint}` : "";
      return `- \`/${descriptor.name}${hint}\` — ${describe(descriptor)}`;
    }),
  ];
  const promptCommands = (config?.slashCommandNames ?? []).filter(
    (name) => !commands.some((cmd) => cmd.name === name.toLowerCase()),
  );
  if (promptCommands.length > 0) {
    lines.push(
      "",
      "**Prompt commands** (from your configuration)",
      "",
      ...promptCommands.map((name) => `- \`/${name}\``),
    );
  }
  lines.push(
    "",
    "Type `/` in the composer to browse commands. Anything that is not a command is sent to the model as ordinary text.",
  );
  return message(lines.join("\n"));
}

function costText(
  session: Session,
  config: HostConfigSummary | undefined,
): CommandResult {
  const usage = session.usage;
  if (!usage) {
    return message(
      "No usage recorded for this session yet. Usage appears after the first model turn.",
    );
  }
  const lines = ["**Session usage**", ""];
  if (config?.modelTitle || session.chatModelTitle) {
    lines.push(
      `- Model: ${esc(config?.modelTitle ?? session.chatModelTitle!)}`,
    );
  }
  if (usage.promptTokens > 0) {
    const context =
      config?.contextLength && config.contextLength > 0
        ? ` (context length ${formatCount(config.contextLength)})`
        : "";
    lines.push(`- Input tokens: ${formatCount(usage.promptTokens)}${context}`);
  }
  const cached = usage.promptTokensDetails?.cachedTokens ?? 0;
  if (cached > 0 && usage.promptTokens > 0) {
    const ratio = ((cached / usage.promptTokens) * 100).toFixed(1);
    lines.push(`- Cached input: ${formatCount(cached)} (${ratio}%)`);
  }
  if (usage.completionTokens > 0) {
    lines.push(`- Output tokens: ${formatCount(usage.completionTokens)}`);
  }
  if (usage.totalCost > 0) {
    const unpriced = usage.unpricedRequests
      ? ` (+${usage.unpricedRequests} unpriced request${usage.unpricedRequests === 1 ? "" : "s"})`
      : "";
    lines.push(`- Cost: $${usage.totalCost.toFixed(4)}${unpriced}`);
  } else if (usage.unpricedRequests) {
    lines.push(
      `- Cost: not priced for ${usage.unpricedRequests} request${usage.unpricedRequests === 1 ? "" : "s"} (model has no price in the table)`,
    );
  }
  if (lines.length === 2) {
    lines.push("No usage recorded for this session yet.");
  }
  return message(lines.join("\n"));
}

function infoText(
  session: Session,
  config: HostConfigSummary | undefined,
  deps: HostCommandDeps,
): CommandResult {
  const lines = ["**Session info**", ""];
  if (session.title) {
    lines.push(`- Title: ${esc(session.title)}`);
  }
  lines.push(`- Session: \`${session.sessionId}\``);
  if (session.goal) {
    lines.push(`- Goal: ${esc(session.goal)}`);
  }
  if (session.mode) {
    lines.push(`- Mode: ${session.mode}`);
  }
  const modelTitle = config?.modelTitle ?? session.chatModelTitle;
  if (modelTitle) {
    const detail = [config?.provider, config?.model]
      .filter(Boolean)
      .join(" / ");
    lines.push(
      `- Model: ${esc(modelTitle)}${detail ? ` (${esc(detail)})` : ""}`,
    );
  }
  if (config?.contextLength) {
    lines.push(`- Context length: ${formatCount(config.contextLength)} tokens`);
  }
  const messageCount = session.history.filter(
    (item) => item.message.role === "user" || item.message.role === "assistant",
  ).length;
  lines.push(`- Messages: ${messageCount}`);
  const workspace = deps.workspaceRoot ?? session.workspaceDirectory;
  if (workspace) {
    lines.push(`- Workspace: \`${workspace}\``);
  }
  if (deps.hostVersion) {
    lines.push(`- VS Code: ${deps.hostVersion}`);
  }
  return message(lines.join("\n"));
}

interface TodoItem {
  id: number;
  text: string;
  done: boolean;
}

/**
 * Todo state is not stored on the session; it lives in the payload each
 * Todo tool result carries (`tnt-todo:{...}`), so replaying the history
 * and keeping the latest payload reconstructs the list. This mirrors the
 * CLI's `readTodoState` without importing its service singletons into the
 * extension host.
 */
export function readTodosFromHistory(session: Session): TodoItem[] {
  let todos: TodoItem[] = [];
  const applyPayload = (content: unknown) => {
    if (typeof content !== "string") {
      return;
    }
    const marker = content.indexOf("tnt-todo:");
    if (marker === -1) {
      return;
    }
    try {
      const details = JSON.parse(content.slice(marker + "tnt-todo:".length));
      if (Array.isArray(details?.todos)) {
        todos = details.todos.filter(
          (todo: any) =>
            todo &&
            typeof todo.text === "string" &&
            typeof todo.id === "number",
        );
      }
    } catch {
      // A malformed payload should not break the replay.
    }
  };

  for (const item of session.history) {
    for (const contextItem of item.contextItems ?? []) {
      applyPayload(contextItem.content);
    }
    for (const toolCallState of item.toolCallStates ?? []) {
      if (toolCallState.toolCall?.function?.name !== "Todo") {
        continue;
      }
      for (const output of toolCallState.output ?? []) {
        applyPayload(output.content);
      }
    }
  }
  return todos;
}

function todosText(session: Session, deps: HostCommandDeps): CommandResult {
  const todos = readTodosFromHistory(session);
  if (todos.length === 0) {
    if (deps.toolNames && !deps.toolNames.includes("Todo")) {
      return message(
        "No todos in this session. The Todo tool is not offered in the VS Code pane yet, so the model cannot keep a todo list here; /todos only shows lists already recorded in this session's history (for example from the CLI).",
      );
    }
    return message("No todos in this session yet.");
  }
  const done = todos.filter((todo) => todo.done).length;
  const lines = [
    `**Todos** (${done}/${todos.length} done)`,
    "",
    ...todos.map(
      (todo) => `- [${todo.done ? "x" : " "}] #${todo.id} ${esc(todo.text)}`,
    ),
  ];
  return message(lines.join("\n"));
}

function titleCommand(
  session: Session,
  args: string[],
  deps: HostCommandDeps,
): CommandResult {
  const title = args.join(" ").trim();
  if (!title) {
    return message(
      session.title
        ? `Session title: **${esc(session.title)}**\n\nSet it with \`/title <new title>\`.`
        : "This session has no title yet. Set one with `/title <new title>`.",
    );
  }
  session.title = title;
  deps.saveSession(session);
  return message(`Session title set to **${esc(title)}**.`);
}

function goalCommand(
  session: Session,
  args: string[],
  deps: HostCommandDeps,
): CommandResult {
  const goal = args.join(" ").trim();
  if (!goal) {
    return message(
      session.goal
        ? `Session goal: **${esc(session.goal)}**\n\nChange it with \`/goal <new goal>\`, or clear it with \`/goal clear\`.`
        : "No goal set for this session. Set one with `/goal <goal>`.",
    );
  }
  if (goal.toLowerCase() === "clear" || goal.toLowerCase() === "none") {
    session.goal = undefined;
    deps.saveSession(session);
    return message("Session goal cleared.");
  }
  session.goal = goal;
  deps.saveSession(session);
  return message(`Session goal set to **${esc(goal)}**.`);
}

/**
 * The GUI owns its display language (zh/en, stored webview-side), so the
 * host only validates the request and reports it; the GUI applies the
 * switch when it sees this command succeed. With no argument we report
 * VS Code's UI language and how to switch, without pretending the GUI
 * language is something the host can read.
 */
function languageCommand(args: string[], deps: HostCommandDeps): CommandResult {
  const requested = args[0]?.trim().toLowerCase();
  if (!requested) {
    const ui = deps.uiLanguage
      ? `VS Code's UI language is \`${deps.uiLanguage}\`. `
      : "";
    return message(
      `${ui}The agent pane display language can be switched with \`/language en\` or \`/language zh-CN\`, or in Settings → Agents → Language.`,
    );
  }
  if (requested === "en" || requested === "english") {
    return message("Display language set to English (en).");
  }
  if (
    requested === "zh" ||
    requested === "zh-cn" ||
    requested === "zh_cn" ||
    requested === "中文"
  ) {
    return message("Display language set to 简体中文 (zh-CN).");
  }
  return {
    type: "error",
    message: `Unknown language "${args[0]}". Choose one of: en, zh-CN.`,
  };
}

/**
 * The /init prompt expansion, mirroring the CLI's handleInit text so both
 * surfaces ask the model for the same files. It is a prompt command: the
 * GUI sends the returned text as a normal turn.
 */
function initPrompt(args: string[]): CommandResult {
  const relativeRuleFilepath = createRelativeRuleFilePath("review");
  const prompt = `Please analyze this repository and create a comprehensive AGENTS.md file, along with a custom slash command. Use your available tools to understand the project structure, read important files like README.md, package.json, requirements.txt, and other configuration files to understand the technology stack and setup.

Create an AGENTS.md file with the following structure:

# Repository Overview

## Project Description
- What this project does
- Main purpose and goals
- Key technologies used

## Architecture Overview
- High-level architecture
- Main components and their relationships
- Data flow and system interactions

## Directory Structure
- Important directories and their purposes
- Key files and configuration
- Entry points and main modules

## Development Workflow
- How to build/run the project
- Testing approach
- Development environment setup
- Lint and format commands

Additionally, create a slash command file at ${relativeRuleFilepath} with the following structure:

\`\`\`md
---
invokable: true
---

Review this code for potential issues, including:

<insert custom things to look for based on the repository details you find>

Provide specific, actionable feedback for improvements.
\`\`\`

This slash command will be invokable using /review and will provide instructions for code review tasks common to this repository.

Finally, create the memory file .tnt/TNT.md with exactly this content:

\`\`\`md
# TNT Memory

Notes TNT accumulates across sessions: build or test commands that fail in
non-obvious ways, user preferences, conventions the code does not make obvious.
One short line per note.
\`\`\`

Create the .tnt directory if it does not exist. The .tnt/ directory is kept out
of version control through .gitignore; the repository already carries that
ignore rule, so only create the directory and the file.

Please create all three files using the Write tool after analyzing the repository. Focus on providing actionable information that would help both AI agents and human developers understand and work effectively with this codebase. Keep the files concise but informational.`;
  const extra = args.join(" ").trim();
  return {
    type: "prompt",
    text: extra ? `${prompt}\n\nAdditional instructions: ${extra}` : prompt,
  };
}

/**
 * Fuzzy-match `query` against labelled candidates: exact (case-insensitive)
 * first, then prefix, then substring. Returns every candidate in the best
 * non-empty tier so callers can switch on a unique hit and list candidates
 * on an ambiguous one instead of guessing.
 */
export function fuzzyMatch<T>(
  query: string,
  candidates: T[],
  labels: (candidate: T) => (string | undefined)[],
): T[] {
  const needle = query.trim().toLowerCase();
  if (!needle) {
    return [];
  }
  const tiers: T[][] = [[], [], []];
  for (const candidate of candidates) {
    const names = labels(candidate)
      .filter((label): label is string => !!label)
      .map((label) => label.toLowerCase());
    if (names.some((name) => name === needle)) {
      tiers[0].push(candidate);
    } else if (names.some((name) => name.startsWith(needle))) {
      tiers[1].push(candidate);
    } else if (names.some((name) => name.includes(needle))) {
      tiers[2].push(candidate);
    }
  }
  return tiers.find((tier) => tier.length > 0) ?? [];
}

function errorResult(message: string): CommandResult {
  return { type: "error", message };
}

/**
 * `/model` with no argument opens the GUI's model picker; with an argument
 * it switches directly (fuzzy match over title/model/provider) and reports
 * a `stateChange` so the GUI re-syncs its selected model. The switch itself
 * is applied GUI-side through the same thunk the picker uses, so both paths
 * persist identically.
 */
function modelCommand(
  args: string[],
  config: HostConfigSummary | undefined,
): CommandResult {
  const query = args.join(" ").trim();
  if (!query) {
    return {
      type: "hostAction",
      action: { kind: "openPicker", picker: "model" },
    };
  }
  const models = config?.models ?? [];
  if (models.length === 0) {
    return errorResult(
      "No chat models are configured. Add one in Settings → Models first.",
    );
  }
  const matches = fuzzyMatch(query, models, (model) => [
    model.title,
    model.model,
    model.provider ? `${model.provider} ${model.model ?? ""}` : undefined,
  ]);
  if (matches.length === 0) {
    return errorResult(
      `No model matches "${query}". Available models: ${models
        .map((model) => model.title)
        .join(", ")}.`,
    );
  }
  if (matches.length > 1) {
    return errorResult(
      `"${query}" matches more than one model: ${matches
        .map((model) => model.title)
        .join(", ")}. Be more specific.`,
    );
  }
  return {
    type: "stateChange",
    change: { kind: "model", modelTitle: matches[0].title },
  };
}

/**
 * `/resume` with no argument opens the GUI history popover; with an
 * argument it resolves a session by id (exact/prefix) or title (fuzzy)
 * and asks the GUI to load it. `/sessions` lists instead of opening.
 */
function resumeCommand(
  args: string[],
  deps: HostCommandDeps,
  listOnly: boolean,
): CommandResult {
  const sessions = (deps.listSessions?.() ?? []).filter(
    (session) => !session.parentSessionId,
  );
  const query = args.join(" ").trim();
  if (!query) {
    if (listOnly) {
      if (sessions.length === 0) {
        return message("No previous sessions yet.");
      }
      return message(
        [
          "**Sessions**",
          "",
          ...sessions
            .slice(0, 20)
            .map(
              (session) =>
                `- **${esc(session.title || "Untitled")}** \`${session.sessionId}\``,
            ),
          "",
          "Resume one with `/resume <title or id>`.",
        ].join("\n"),
      );
    }
    return {
      type: "hostAction",
      action: { kind: "openPicker", picker: "session" },
    };
  }
  const matches = fuzzyMatch(query, sessions, (session) => [
    session.sessionId,
    session.title,
  ]);
  if (matches.length === 0) {
    return errorResult(
      `No session matches "${query}". Run /sessions to see what's available.`,
    );
  }
  if (matches.length > 1) {
    return errorResult(
      `"${query}" matches more than one session: ${matches
        .map((session) => `${session.title} (${session.sessionId})`)
        .join(", ")}. Be more specific.`,
    );
  }
  return { type: "sessionOp", op: "load", sessionId: matches[0].sessionId };
}

/**
 * `/compact` runs the engine summarizer over the stored history. It is
 * refused while a turn is running for the session: compacting under a live
 * turn would race the turn's own history write. The GUI mirrors this guard
 * with its streaming state so the refusal is instant; this host check is
 * the authoritative one.
 */
async function compactCommand(
  session: Session,
  args: string[],
  deps: HostCommandDeps,
): Promise<CommandResult> {
  if (deps.isTurnRunning?.(session.sessionId)) {
    return errorResult(
      "Cannot compact while a turn is running. Wait for it to finish (or stop it), then run /compact again.",
    );
  }
  if (deps.isCompacting?.(session.sessionId)) {
    return errorResult(
      "A compaction is already in progress for this session. Wait for it to finish, then run /compact again if you still need it.",
    );
  }
  if (!deps.compactSession) {
    return errorResult("Compaction is not available on this surface yet.");
  }
  const before = session.history.length;
  if (before === 0) {
    return message("Nothing to compact yet — this session is empty.");
  }
  const instructions = args.join(" ").trim() || undefined;
  const result = await deps.compactSession(session, instructions);
  if (result.abandoned) {
    return message(
      "Compaction did not shrink the history, so the original was kept.",
    );
  }
  return {
    type: "stateChange",
    change: {
      kind: "compacted",
      sessionId: session.sessionId,
      historyLength: result.historyLength,
      message:
        `Conversation compacted: ${before} history items → ` +
        `${result.historyLength}. The summary replaces the earlier ` +
        `history in the stored session, so the original items are no ` +
        `longer in this session's file.`,
    },
  };
}

/** `/plugins` opens the real plugins settings section; `list` prints. */
function pluginsCommand(args: string[], deps: HostCommandDeps): CommandResult {
  const sub = args[0]?.toLowerCase();
  if (!sub) {
    return {
      type: "hostAction",
      action: { kind: "openConfig", tab: "plugins" },
    };
  }
  if (sub === "list") {
    const { plugins, error } = deps.listPlugins?.() ?? { plugins: [] };
    if (error) {
      return errorResult(`Could not list plugins: ${error}`);
    }
    if (plugins.length === 0) {
      return message(
        "No plugins installed. Open `/plugins` to browse settings.",
      );
    }
    return message(
      [
        "**Installed plugins**",
        "",
        ...plugins.map(
          (plugin) =>
            `- **${esc(plugin.name)}**${plugin.version ? ` ${esc(plugin.version)}` : ""} — ${plugin.enabled ? "enabled" : "disabled"}`,
        ),
      ].join("\n"),
    );
  }
  return errorResult(
    `Unknown /plugins subcommand "${args[0]}". Use /plugins to open plugin settings or /plugins list. Installing and removing plugins from the pane is not available yet.`,
  );
}

/** `/mcp` opens the real MCP settings section; `list` prints servers. */
function mcpCommand(
  args: string[],
  config: HostConfigSummary | undefined,
): CommandResult {
  const sub = args[0]?.toLowerCase();
  if (!sub) {
    return { type: "hostAction", action: { kind: "openConfig", tab: "mcp" } };
  }
  if (sub === "list") {
    const servers = config?.mcpServers ?? [];
    if (servers.length === 0) {
      return message("No MCP servers configured. Open `/mcp` to add one.");
    }
    return message(
      [
        "**MCP servers**",
        "",
        ...servers.map(
          (server) =>
            `- **${esc(server.name)}**${server.status ? ` — ${esc(server.status)}` : ""}`,
        ),
      ].join("\n"),
    );
  }
  return errorResult(
    `Unknown /mcp subcommand "${args[0]}". Use /mcp to open MCP settings or /mcp list. Installing MCP servers from the pane is not available yet.`,
  );
}

/** `/subagents` lists this session's delegated children; arg loads one. */
function subagentsCommand(
  session: Session,
  args: string[],
  deps: HostCommandDeps,
): CommandResult {
  const children = (deps.listSessions?.() ?? []).filter(
    (candidate) => candidate.parentSessionId === session.sessionId,
  );
  const query = args.join(" ").trim();
  if (query) {
    const matches = fuzzyMatch(query, children, (child) => [
      child.sessionId,
      child.title,
      child.subagentType,
    ]);
    if (matches.length === 1) {
      return { type: "sessionOp", op: "load", sessionId: matches[0].sessionId };
    }
    return errorResult(
      matches.length === 0
        ? `No subagent session matches "${query}". Run /subagents to list them.`
        : `"${query}" matches more than one subagent session. Be more specific.`,
    );
  }
  if (children.length === 0) {
    return message("This session has no subagent sessions yet.");
  }
  return message(
    [
      `**Subagents** (${children.length})`,
      "",
      ...children.map(
        (child) =>
          `- **${esc(child.subagentType ?? "subagent")}** ${esc(child.title || "Untitled")} \`${child.sessionId}\``,
      ),
      "",
      "Open one with `/subagents <id>`.",
    ].join("\n"),
  );
}

/** `/jobs` prints the host's real running work; there is no fake panel. */
function jobsCommand(deps: HostCommandDeps): CommandResult {
  const jobs = deps.listJobs?.() ?? [];
  if (jobs.length === 0) {
    return message("No background work is running in this pane.");
  }
  return message(
    [
      `**Running work** (${jobs.length})`,
      "",
      ...jobs.map(
        (job) => `- **${esc(job.label)}** — ${esc(job.status)} \`${job.id}\``,
      ),
    ].join("\n"),
  );
}

/** `/export [json|markdown]` writes the session through the host picker. */
async function exportCommand(
  session: Session,
  args: string[],
  deps: HostCommandDeps,
): Promise<CommandResult> {
  const requested = (args[0] ?? "json").toLowerCase();
  const format =
    requested === "json"
      ? "json"
      : requested === "markdown" || requested === "md"
        ? "markdown"
        : undefined;
  if (!format) {
    return errorResult(
      `Unknown export format "${args[0]}". Use /export json or /export markdown.`,
    );
  }
  if (!deps.exportSession) {
    return errorResult("Export is not available on this surface yet.");
  }
  const result = await deps.exportSession(session, format);
  if ("cancelled" in result) {
    return message("Export cancelled.");
  }
  return message(
    `Session exported to \`${result.path}\` (${format}). ` +
      (format === "json"
        ? "It can be brought back with the CLI's /import."
        : ""),
  );
}

/**
 * Pick the model a session-scoped operation (compaction) should run
 * with: the session's own recorded model when it is still configured,
 * otherwise the currently selected one. Compacting with whatever model
 * happens to be selected now would silently change cost/quality for a
 * session that ran on a different model.
 */
export function selectSessionModel<T extends { title?: string }>(
  models: T[],
  chatModelTitle: string | null | undefined,
  fallback: T | undefined,
): T | undefined {
  if (chatModelTitle) {
    const own = models.find((model) => model.title === chatModelTitle);
    if (own) {
      return own;
    }
  }
  return fallback;
}

/**
 * Render a session transcript as markdown for `/export markdown`.
 * Tool/system entries and non-text parts are not rendered, but they are
 * counted and the omission is stated in the output — an export must
 * never silently pretend to be the whole transcript. The count is a
 * lower bound (a message with several non-text parts counts once, a
 * tool entry's nested payload is not itemised), and the note says
 * "at least" rather than stating it as exact. (The JSON export is the
 * lossless one.)
 */
export function sessionToMarkdown(session: Session): string {
  const lines = [`# ${session.title || "TNT session"}`, ""];
  let omitted = 0;
  for (const item of session.history) {
    // Attached context (files, selections, ...) is not rendered either.
    if ((item as any).contextItems?.length) {
      omitted += (item as any).contextItems.length;
    }
    const role = item.message.role;
    if (role !== "user" && role !== "assistant") {
      omitted += 1;
      continue;
    }
    const content = item.message.content;
    let text: string;
    if (typeof content === "string") {
      text = content;
    } else if (Array.isArray(content)) {
      text = content
        .map((part: any) => (part?.type === "text" ? (part.text ?? "") : ""))
        .join("");
      if (content.some((part: any) => part?.type !== "text")) {
        omitted += 1;
      }
    } else {
      text = "";
    }
    if ((item as any).toolCallStates?.length) {
      omitted += (item as any).toolCallStates.length;
    }
    if (!text.trim()) {
      if (typeof content === "string" && content.trim()) {
        omitted += 1;
      }
      continue;
    }
    lines.push(`## ${role === "user" ? "User" : "Assistant"}`, "", text, "");
  }
  if (omitted > 0) {
    lines.push(
      "---",
      "",
      `> Note: at least ${omitted} tool/system/non-text entr${omitted === 1 ? "y was" : "ies were"} omitted from this markdown export. Use \`/export json\` for the complete transcript.`,
      "",
    );
  }
  return lines.join("\n");
}

export async function executeHostCommand(
  input: { name: string; args: string[]; sessionId?: string },
  deps: HostCommandDeps,
): Promise<CommandResult> {
  const typed = input.name.replace(/^\//, "").toLowerCase();
  const name = COMMAND_ALIASES[typed] ?? typed;
  const args = input.args ?? [];

  if (!(HOST_COMMAND_NAMES as readonly string[]).includes(name)) {
    const known = BUILTIN_COMMAND_DESCRIPTORS.find(
      (descriptor) =>
        descriptor.name === name ||
        (descriptor.aliases ?? []).some(
          (alias) => alias.toLowerCase() === name,
        ),
    );
    if (known) {
      // A known builtin is never ordinary model text, even when this
      // surface cannot run it: say so locally instead of silently
      // sending e.g. /theme or an unshipped /compact to the model.
      return {
        type: "error",
        message: isOfferedInVsCode(known)
          ? `/${known.name} is not available in the VS Code pane yet. Run /help for the commands that are.`
          : `/${known.name} is only available in the CLI, not in the VS Code pane. Run /help for the commands that are.`,
      };
    }
    // Unknown name: not a command at all, ordinary model text.
    return { type: "none" };
  }

  // Commands that do not need a loaded session.
  switch (name) {
    case "clear":
      return { type: "sessionOp", op: "clear" };
    case "init":
      return initPrompt(args);
    case "language":
      return languageCommand(args, deps);
    case "help":
      return helpText(
        args,
        await deps.getConfigSummary().catch(() => undefined),
      );
    case "model":
      return modelCommand(
        args,
        await deps.getConfigSummary().catch(() => undefined),
      );
    case "resume":
      return resumeCommand(args, deps, false);
    case "sessions":
      return resumeCommand(args, deps, true);
    case "plugins":
      return pluginsCommand(args, deps);
    case "mcp":
      return mcpCommand(
        args,
        await deps.getConfigSummary().catch(() => undefined),
      );
    case "jobs":
      return jobsCommand(deps);
    default:
      break;
  }

  if (!input.sessionId) {
    return {
      type: "error",
      message: `/${name} needs an active session.`,
    };
  }
  if (!deps.sessionExists(input.sessionId)) {
    // Never materialise an empty session just to hold a title/goal.
    // Mutations are a local error; read-only commands explain locally.
    // Either way nothing is saved and nothing reaches the model.
    const mutating =
      (name === "title" || name === "goal") && args.join(" ").trim() !== "";
    const text = `This session has not been saved yet, so /${name} has nothing to ${mutating ? "change" : "show"}. Send a message first, then run /${name} again.`;
    return mutating ? { type: "error", message: text } : message(text);
  }
  const session = deps.loadSession(input.sessionId);

  switch (name) {
    case "cost":
      return costText(
        session,
        await deps.getConfigSummary().catch(() => undefined),
      );
    case "info":
      return infoText(
        session,
        await deps.getConfigSummary().catch(() => undefined),
        deps,
      );
    case "todos":
      return todosText(session, deps);
    case "title":
      return titleCommand(session, args, deps);
    case "goal":
      return goalCommand(session, args, deps);
    case "compact":
      return compactCommand(session, args, deps);
    case "subagents":
      return subagentsCommand(session, args, deps);
    case "export":
      return exportCommand(session, args, deps);
    default:
      return { type: "none" };
  }
}
