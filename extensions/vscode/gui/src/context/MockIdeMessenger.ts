import { ChatHistoryItem, ChatMessage, IDE, PromptLog, Session } from "core";
import { BUILTIN_COMMAND_DESCRIPTORS } from "core/commands/registry/builtins";
import type {
  CommandDescriptor,
  CommandResult,
} from "core/commands/registry/types";
import type {
  InstalledPluginView,
  MarketplaceView,
  PluginCatalogEntryView,
  PluginErrorView,
} from "core/protocol/coreWebview";
import {
  FromWebviewProtocol,
  ToCoreProtocol,
  ToWebviewProtocol,
} from "core/protocol";
import { Message } from "core/protocol/messenger";
import { MessageIde } from "core/protocol/messenger/messageIde";
import {
  GeneratorReturnType,
  GeneratorYieldType,
  WebviewSingleProtocolMessage,
} from "core/protocol/util";
import type {
  AcpConfigOption,
  AcpKernelInfo,
} from "../components/modelSelection/acpTypes";
import { IIdeMessenger } from "./IdeMessenger";
import { getSettingsMirror } from "../util/settingsMirror";

type MockResponses = Partial<{
  [K in keyof FromWebviewProtocol]: FromWebviewProtocol[K][1];
}>;

export type MockResponseHandler<T extends keyof FromWebviewProtocol> = (
  input: FromWebviewProtocol[T][0],
) => Promise<FromWebviewProtocol[T][1]>;

type MockResponseHandlers = Partial<{
  [K in keyof FromWebviewProtocol]: MockResponseHandler<K>;
}>;

const DEFAULT_MOCK_CORE_RESPONSES: MockResponses = {
  "fim/getSettings": {
    enabled: true,
    modelTitle: "",
    debounceDelayMs: null,
    maxPromptTokens: null,
    prefixPercentage: null,
  },
  fileExists: true,
  getCurrentFile: {
    isUntitled: false,
    contents: "Current file contents",
    path: "file:///Users/user/workspace1/current_file.py",
  },
  getWorkspaceDirs: [
    "file:///Users/user/workspace1",
    "file:///Users/user/workspace2",
  ],
  "history/list": [],
  "docs/getIndexedPages": [],
  "history/save": undefined,
  "config/getSerializedProfileInfo": {
    profileId: "local",
    profiles: [],
    result: {
      config: {
        tools: [],
        slashCommands: [],
        contextProviders: [],
        mcpServerStatuses: [],
        modelsByRole: {
          chat: [],
          apply: [],
          edit: [],
          summarize: [],
          autocomplete: [],
          rerank: [],
          embed: [],
          subagent: [],
          search: [],
          advisor: [],
          commitMessage: [],
          title: [],
          classify: [],
        },
        selectedModelByRole: {
          chat: null,
          apply: null,
          edit: null,
          summarize: null,
          autocomplete: null,
          rerank: null,
          embed: null,
          subagent: null,
          search: null,
          advisor: null,
          commitMessage: null,
          title: null,
          classify: null,
        },
        rules: [],
      },
      errors: [],
      configLoadInterrupted: false,
    },
  },
  "chatDescriber/describe": "Session summary",
  applyToFile: undefined,
  acceptDiff: undefined,
  readFile: "File contents",
  "tools/call": {
    contextItems: [
      {
        content: "Tool call executed successfully",
        name: "Tool Result",
        description: "Mock tool result",
      },
    ],
  },
  "context/getSymbolsForFiles": {},
  "tools/preprocessArgs": {
    preprocessedArgs: undefined,
  },
  "llm/compileChat": {
    compiledChatMessages: [],
    didPrune: false,
    contextPercentage: 0.5,
  },
  "context/getContextItems": [
    {
      id: {
        providerTitle: "mock",
        itemId: "mock",
      },
      content: "Mock current file content",
      name: "Mock File",
      description: "Mock file for testing",
      uri: {
        type: "file",
        value: "file:///Users/test/mock-file.ts",
      },
    },
  ],
};

let previewBranch = "main";
const previewBranches = ["main", "feat/agent-panel"];

const DEFAULT_MOCK_CORE_RESPONSE_HANDLERS: MockResponseHandlers = {
  "settings/get": async () => {
    const mirror = getSettingsMirror();
    return {
      settings: mirror.settings,
      sources: mirror.sources,
      layers: mirror.layers,
      ...(mirror.errors.length > 0 ? { errors: mirror.errors } : {}),
    };
  },
  "settings/update": async () => {
    const mirror = getSettingsMirror();
    return {
      settings: mirror.settings,
      sources: mirror.sources,
      layers: mirror.layers,
      ...(mirror.errors.length > 0 ? { errors: mirror.errors } : {}),
    };
  },
  "settings/reportLocalStorage": async () => ({ applied: [], ignored: [] }),
  "settings/setSecret": async () => ({ stored: true as const }),
  "settings/saveModelSecret": async ({ modelName }) => {
    const mirror = getSettingsMirror();
    const models = (
      Array.isArray(mirror.settings.models) ? mirror.settings.models : []
    ).map((entry: any) =>
      entry?.name === modelName
        ? {
            ...entry,
            apiKey: { $secret: `model:${encodeURIComponent(modelName)}` },
          }
        : entry,
    );
    return {
      settings: { ...mirror.settings, models },
      sources: mirror.sources,
      layers: mirror.layers,
      secretName: `model:${encodeURIComponent(modelName)}`,
    };
  },
  "settings/addModel": async ({ model, apiKey }) => {
    const mirror = getSettingsMirror();
    const secretName = `model:${encodeURIComponent(model.name)}`;
    const models = [
      ...(Array.isArray(mirror.settings.models) ? mirror.settings.models : []),
      { ...model, ...(apiKey ? { apiKey: { $secret: secretName } } : {}) },
    ];
    return {
      settings: { ...mirror.settings, models },
      sources: mirror.sources,
      layers: mirror.layers,
      modelName: model.name,
      ...(apiKey ? { secretName } : {}),
    };
  },
  "settings/deleteModel": async ({ modelName }) => {
    const mirror = getSettingsMirror();
    const models = (
      Array.isArray(mirror.settings.models) ? mirror.settings.models : []
    ).filter((entry: any) => entry?.name !== modelName);
    return {
      settings: { ...mirror.settings, models },
      sources: mirror.sources,
      layers: mirror.layers,
      modelName,
    };
  },
  "agentPanel/context": async () => ({
    branch: previewBranch,
    isGit: true,
    machine: "local" as const,
    machines: [
      { id: "local", kind: "local" as const, current: true },
      {
        id: "remote",
        kind: "remote" as const,
        remoteName: "devbox",
        current: false,
      },
    ],
  }),
  "agentPanel/selectMachine": async () => ({ ok: true }),
  "agentPanel/branches": async () => ({
    current: previewBranch,
    branches: [...previewBranches],
  }),
  "agentPanel/checkoutBranch": async ({ name }: { name: string }) => {
    if (previewBranches.includes(name)) {
      previewBranch = name;
    }
    return { current: previewBranch, branches: [...previewBranches] };
  },
  "agentPanel/createBranch": async ({ name }: { name: string }) => {
    if (!previewBranches.includes(name)) {
      previewBranches.push(name);
    }
    previewBranch = name;
    return { current: previewBranch, branches: [...previewBranches] };
  },
  "settings/openEditor": async () => undefined,
  "scheduled/openEditor": async () => undefined,
  "fim/updateSettings": async (patch) => ({
    enabled: true,
    modelTitle: "",
    debounceDelayMs: null,
    maxPromptTokens: null,
    prefixPercentage: null,
    ...patch,
  }),
  "permissions/setMode": async () => undefined,
  // Attachment host protocol (loose channel until core/protocol adds these
  // message types; keys are cast because they are not in FromWebviewProtocol
  // yet).
  ...({
    "attachments/referencePath": async ({ path }: { path: string }) => ({
      attachment: {
        kind: /\.(png|jpe?g|gif|webp|svg)$/i.test(path) ? "image" : "file",
        path,
        mime: "application/octet-stream",
        size: 0,
        name: path.split(/[\\/]/).pop(),
      },
    }),
    "attachments/read": async () => ({
      // 1x1 transparent PNG placeholder for preview/tests.
      dataUrl:
        "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8Xw8AAwMCAO+ip1sAAAAASUVORK5CYII=",
    }),
  } as unknown as MockResponseHandlers),
  "agent/runTurn": async ({ history }) => ({
    turnId: "mock-turn",
    history,
  }),
  "agent/interruptTurn": async () => undefined,
  "agent/permissionResponse": async () => undefined,
  "agent/questionResponse": async () => undefined,
  "tools/evaluatePolicy": async (data) => {
    return {
      policy: data.basePolicy,
      displayValue: undefined,
    };
  },
  "composer/transcribe": async () => ({
    error: "Voice transcription is not available in preview.",
  }),
  "composer/polishVoice": async ({ text }) =>
    (async function* () {
      yield text;
    })(),
  "composer/optimizePrompt": async ({ text }) =>
    (async function* () {
      yield `Please help with the following task, step by step:\n\n${text}`;
    })(),
  "composer/suggestNext": async () => ({
    suggestion: "Run the tests and fix any failures",
  }),
};

// ACP shell mock: native TNT plus one external example kernel, so the
// three-level selector and kernel management work in preview/tests.
export const MOCK_ACP_KERNELS: AcpKernelInfo[] = [
  {
    id: "tnt",
    name: "TNT",
    kind: "native",
    enabled: true,
    installed: true,
    builtin: true,
  },
  {
    id: "claude-code",
    name: "Claude Code",
    kind: "external",
    command: "claude-agent-acp",
    enabled: true,
    installed: true,
    builtin: true,
  },
  {
    id: "codex",
    name: "Codex",
    kind: "external",
    command: "codex-acp",
    enabled: true,
    installed: false,
    installHint: "Install the Codex ACP adapter to enable this kernel.",
    builtin: true,
  },
];

export function mockAcpConfigOptions(): AcpConfigOption[] {
  return [
    {
      type: "select",
      id: "model",
      name: "Model",
      category: "model",
      currentValue: "sonnet",
      options: [
        {
          group: "claude",
          name: "Claude",
          options: [
            { value: "opus", name: "Opus", description: "Most capable" },
            { value: "sonnet", name: "Sonnet" },
          ],
        },
        { value: "haiku", name: "Haiku", description: "Fastest" },
      ],
    },
    {
      type: "select",
      id: "mode",
      name: "Mode",
      category: "mode",
      currentValue: "default",
      options: [
        { value: "default", name: "Default" },
        { value: "plan", name: "Plan" },
        { value: "acceptEdits", name: "Accept edits" },
      ],
    },
    {
      type: "select",
      id: "context",
      name: "Context",
      category: "model_config",
      currentValue: "200K",
      options: [
        { value: "200K", name: "200K" },
        { value: "1M", name: "1M" },
      ],
    },
    {
      type: "select",
      id: "effort",
      name: "Effort",
      category: "thought_level",
      currentValue: "high",
      options: [
        { value: "low", name: "Low" },
        { value: "high", name: "High" },
        { value: "max", name: "Max" },
      ],
    },
    {
      type: "boolean",
      id: "fast",
      name: "Fast",
      category: "speed",
      currentValue: false,
    },
  ];
}

/**
 * The system commands, mirroring what the VS Code host returns
 * from `commands/list`, so tests and the preview exercise the same
 * dropdown and send-path behaviour as the real pane.
 */
export const MOCK_SYSTEM_COMMANDS: CommandDescriptor[] = [
  {
    name: "help",
    descriptionKey: "cmd.help",
    kind: "system",
    source: "builtin",
    argsHint: "[command]",
  },
  {
    name: "clear",
    descriptionKey: "cmd.clear",
    kind: "system",
    source: "builtin",
    immediate: true,
  },
  {
    name: "info",
    descriptionKey: "cmd.info",
    kind: "system",
    source: "builtin",
  },
  {
    name: "init",
    descriptionKey: "cmd.init",
    kind: "prompt",
    source: "builtin",
  },
  {
    name: "title",
    descriptionKey: "cmd.title",
    kind: "system",
    source: "builtin",
    aliases: ["rename"],
    argsHint: "[new title]",
  },
  {
    name: "goal",
    descriptionKey: "cmd.goal",
    kind: "system",
    source: "builtin",
    argsHint: "[new goal | clear]",
  },
  {
    name: "cost",
    descriptionKey: "cmd.cost",
    kind: "system",
    source: "builtin",
  },
  {
    name: "todos",
    descriptionKey: "cmd.todos",
    kind: "system",
    source: "builtin",
  },
  {
    name: "language",
    descriptionKey: "language.title",
    kind: "system",
    source: "builtin",
    argsHint: "[en | zh-CN]",
    subcommands: [{ name: "en" }, { name: "zh-CN" }],
  },
  // Phase 2 host-action commands.
  {
    name: "model",
    descriptionKey: "cmd.model",
    kind: "system",
    source: "builtin",
    argsHint: "[model name]",
  },
  {
    name: "resume",
    descriptionKey: "cmd.resume",
    kind: "system",
    source: "builtin",
    argsHint: "[session title or id]",
  },
  {
    name: "sessions",
    descriptionKey: "cmd.sessions",
    kind: "system",
    source: "builtin",
  },
  {
    name: "compact",
    descriptionKey: "cmd.compact",
    kind: "system",
    source: "builtin",
    argsHint: "[instructions]",
  },
  {
    name: "plugins",
    descriptionKey: "cmd.plugins",
    kind: "system",
    source: "builtin",
    argsHint:
      "[list | search <query> | install <id> [confirm] | uninstall <id> | enable <id> | disable <id>]",
  },
  {
    name: "mcp",
    descriptionKey: "cmd.mcp",
    kind: "system",
    source: "builtin",
    argsHint:
      "[list | search <query> | install <name> [confirm] | remove <name> | enable <name> | disable <name>]",
  },
  {
    name: "subagents",
    descriptionKey: "cmd.subagents",
    kind: "system",
    source: "builtin",
    argsHint: "[session id]",
  },
  {
    name: "jobs",
    descriptionKey: "cmd.jobs",
    kind: "system",
    source: "builtin",
  },
  {
    name: "export",
    descriptionKey: "cmd.export",
    kind: "system",
    source: "builtin",
    argsHint: "[json | markdown]",
  },
  // Phase 4 management commands.
  ...[
    ["context", "Show context window usage", undefined],
    [
      "permissions",
      "Show or change permission rules and mode",
      "[allow|ask|deny <rule> | remove <list> <rule> | mode <mode>]",
    ],
    [
      "config",
      "Show or change settings values",
      "[get <key> | set <key> <value>]",
    ],
    [
      "memory",
      "Show or open memory files",
      "[open [global|project] | on | off]",
    ],
    ["hooks", "List configured hooks", "[list | on | off]"],
    ["skills", "List available skills", "[list]"],
    [
      "agents",
      "List agents and enable/disable them",
      "[list | enable <name> | disable <name>]",
    ],
  ].map(([name, description, argsHint]) => ({
    name: name as string,
    description: description as string,
    kind: "system" as const,
    source: "builtin" as const,
    argsHint: argsHint as string | undefined,
  })),
];

export interface MockCommandState {
  title: string;
  goal?: string;
}

export function executeMockSystemCommand(
  input: { name: string; args: string[]; sessionId?: string },
  state: MockCommandState,
  options: { sessionSaved?: boolean } = {},
): CommandResult {
  const name = input.name.replace(/^\//, "").toLowerCase();
  const args = input.args ?? [];
  const joined = args.join(" ").trim();
  const message = (text: string): CommandResult => ({
    type: "message",
    text,
    localOnly: true,
  });

  // Mirror the host: a title/goal mutation on a never-saved session is
  // a local error, not a reason to materialise an empty session.
  if (
    options.sessionSaved === false &&
    (name === "title" || name === "rename" || name === "goal") &&
    joined !== ""
  ) {
    return {
      type: "error",
      message: `This session has not been saved yet, so /${name} has nothing to change. Send a message first, then run /${name} again.`,
    };
  }

  switch (name) {
    case "help":
      return message(
        [
          "**System commands**",
          "",
          ...MOCK_SYSTEM_COMMANDS.map(
            (cmd) =>
              `- \`/${cmd.name}${cmd.argsHint ? ` ${cmd.argsHint}` : ""}\``,
          ),
        ].join("\n"),
      );
    case "clear":
      return { type: "sessionOp", op: "clear" };
    case "init":
      return {
        type: "prompt",
        text: "Please analyze this repository and create a comprehensive AGENTS.md file.",
      };
    case "title":
    case "rename":
      if (!joined) {
        return message(`Session title: **${state.title}**`);
      }
      state.title = joined;
      return message(`Session title set to **${joined}**.`);
    case "goal":
      if (!joined) {
        return message(
          state.goal
            ? `Session goal: **${state.goal}**`
            : "No goal set for this session. Set one with `/goal <goal>`.",
        );
      }
      if (joined.toLowerCase() === "clear" || joined.toLowerCase() === "none") {
        state.goal = undefined;
        return message("Session goal cleared.");
      }
      state.goal = joined;
      return message(`Session goal set to **${joined}**.`);
    case "language": {
      const requested = args[0]?.trim().toLowerCase();
      if (!requested) {
        return message(
          "The agent pane display language can be switched with `/language en` or `/language zh-CN`, or in Settings → Agents → Language.",
        );
      }
      if (requested === "en" || requested === "english") {
        return message("Display language set to English (en).");
      }
      if (requested.startsWith("zh") || requested === "中文") {
        return message("Display language set to 简体中文 (zh-CN).");
      }
      return {
        type: "error",
        message: `Unknown language "${args[0]}". Choose one of: en, zh-CN.`,
      };
    }
    case "cost":
      return message("No usage recorded for this session yet.");
    case "info":
      return message(
        [
          "**Session info**",
          "",
          `- Title: ${state.title}`,
          ...(input.sessionId ? [`- Session: \`${input.sessionId}\``] : []),
          ...(state.goal ? [`- Goal: ${state.goal}`] : []),
        ].join("\n"),
      );
    case "todos":
      return message("No todos in this session yet.");
    case "model":
      return joined
        ? {
            type: "stateChange",
            change: { kind: "model", modelTitle: joined },
          }
        : {
            type: "hostAction",
            action: { kind: "openPicker", picker: "model" },
          };
    case "resume":
      return joined
        ? { type: "sessionOp", op: "load", sessionId: joined }
        : {
            type: "hostAction",
            action: { kind: "openPicker", picker: "session" },
          };
    case "sessions":
      return message("**Sessions**\n\n- **Mock session** `mock-session`");
    case "compact":
      return {
        type: "stateChange",
        change: {
          kind: "compacted",
          sessionId: input.sessionId,
          historyLength: 1,
          message: "Conversation compacted (mock).",
        },
      };
    case "plugins":
      if (!args[0]) {
        return {
          type: "hostAction",
          action: { kind: "openConfig", tab: "plugins" },
        };
      }
      if (args[0] === "list") return message("No plugins installed (mock).");
      if (args[0] === "install" && args[2] !== "confirm") {
        return message(
          `Nothing downloaded yet. Run \`/plugins install ${args[1] ?? "<id>"} confirm\` to install (mock).`,
        );
      }
      return message(`Plugins ${args[0]} done (mock).`);
    case "mcp":
      if (!args[0]) {
        return {
          type: "hostAction",
          action: { kind: "openConfig", tab: "mcp" },
        };
      }
      if (args[0] === "list")
        return message("No MCP servers configured (mock).");
      if (args[0] === "install" && args[2] !== "confirm") {
        return message(
          `Nothing written yet. Run \`/mcp install ${args[1] ?? "<name>"} confirm\` to install (mock).`,
        );
      }
      return message(`MCP ${args[0]} done (mock).`);
    case "subagents":
      return message("This session has no subagent sessions yet.");
    case "jobs":
      return message("No background work is running in this pane.");
    case "export":
      return message("Session exported to `/tmp/mock-session.json` (json).");
    case "context":
      return { type: "hostAction", action: { kind: "openContextPanel" } };
    case "permissions":
      if (args[0] === "mode" && args[1]) {
        return {
          type: "stateChange",
          change: { kind: "permissionMode", mode: args[1] },
        };
      }
      return message("**Permission rules** (mock)\n\n- Allow: (none)");
    case "config":
      return message("**Settings** (mock)\n\n- `locale` = (unset)");
    case "memory":
      if (args[0] === "open") {
        return {
          type: "hostAction",
          action: { kind: "openFile", path: "/mock/.tnt/TNT.md" },
        };
      }
      return message("**Memory** (mock, enabled)");
    case "hooks":
      return message("No hooks configured (mock).");
    case "skills":
      return message("**Skills** (mock)\n\n- **mock-skill**");
    case "agents":
      return message("**Agents** (mock)\n\n- **Explore** (builtin) — enabled");
    default: {
      // Known builtins the pane does not offer error locally, exactly
      // like the real host; only unknown names are ordinary text.
      const known = BUILTIN_COMMAND_DESCRIPTORS.find(
        (cmd) =>
          cmd.name === name ||
          (cmd.aliases ?? []).some((alias) => alias.toLowerCase() === name),
      );
      if (known) {
        return {
          type: "error",
          message:
            known.surfaces && !known.surfaces.includes("vscode")
              ? `/${known.name} is only available in the CLI, not in the VS Code pane. Run /help for the commands that are.`
              : `/${known.name} is not available in the VS Code pane yet. Run /help for the commands that are.`,
        };
      }
      return { type: "none" };
    }
  }
}

const DEFAULT_CHAT_RESPONSE: ChatMessage[] = [
  {
    role: "assistant",
    content: "This is a test",
  },
];
export class MockIdeMessenger implements IIdeMessenger {
  ide: IDE;

  private sessions = new Map<string, Session>();
  private messageSeq = 0;
  private acpKernels: AcpKernelInfo[] = structuredClone(MOCK_ACP_KERNELS);
  private acpConfigOptions: AcpConfigOption[] = mockAcpConfigOptions();
  private acpModes = {
    currentModeId: "default",
    availableModes: [
      { id: "default", name: "Default" },
      { id: "plan", name: "Plan" },
    ],
  };
  mockCommandState: MockCommandState = { title: "Mock session" };

  constructor() {
    this.ide = new MessageIde(
      async (messageType, data) => {
        const response = await this.request.bind(this)(messageType, data);
        if (response.status === "error") {
          throw new Error(response.error);
        } else {
          return response.content;
        }
      },
      (messageType, callback) => {
        return;
      },
    );
  }

  private toHistoryItem(message: ChatMessage): ChatHistoryItem {
    const messageWithId = {
      ...message,
      id:
        (message as { id?: string }).id ?? `mock-message-${++this.messageSeq}`,
    } as unknown as ChatMessage;
    const item: ChatHistoryItem = {
      message: messageWithId,
      contextItems: [],
    };
    const toolCalls = "toolCalls" in message ? message.toolCalls : undefined;
    if (toolCalls?.length) {
      item.toolCallStates = toolCalls.map((toolCall) => {
        const toolCallId = toolCall.id ?? `mock-tool-${++this.messageSeq}`;
        let parsedArgs: unknown = {};
        try {
          parsedArgs = JSON.parse(toolCall.function?.arguments || "{}");
        } catch {
          parsedArgs = {};
        }
        return {
          toolCallId,
          toolCall: {
            id: toolCallId,
            type: "function" as const,
            function: {
              name: toolCall.function?.name ?? "",
              arguments: toolCall.function?.arguments ?? "",
            },
          },
          status: "generated" as const,
          parsedArgs,
        };
      });
    }
    return item;
  }

  /**
   * Mirrors the host contract: the engine owns the turn, persists the session,
   * and the webview reads it back after the turn settles.
   */
  private completeMockTurn(
    sessionId: string,
    history: ChatHistoryItem[],
  ): { turnId: string; history: ChatHistoryItem[] } {
    const turnHistory = [
      ...history,
      ...this.chatResponse.map((message) => this.toHistoryItem(message)),
    ];
    this.sessions.set(sessionId, {
      sessionId,
      title: "Mock session",
      workspaceDirectory: "",
      history: turnHistory,
    });
    return { turnId: "mock-turn", history: turnHistory };
  }

  private loadMockSession(id: string): Session {
    return (
      this.sessions.get(id) ?? {
        sessionId: id,
        title: "Mock session",
        workspaceDirectory: "",
        history: [],
      }
    );
  }

  /** Stateful plugin/MCP fixtures so management UI flows work in preview. */
  mockPlugins: InstalledPluginView[] = [
    {
      id: "feature-dev@claude-plugins-official",
      name: "feature-dev",
      version: "1.0.0",
      description: "Feature development workflow",
      marketplace: "claude-plugins-official",
      author: "Anthropic",
      enabled: true,
      contributions: {
        skills: 2,
        commands: 1,
        agents: 1,
        mcpServers: 0,
        hooks: 1,
      },
      componentNames: {
        skills: ["feature-plan", "feature-ship"],
        commands: ["feature"],
        agents: ["code-architect"],
        mcpServers: [],
        hooks: ["PreToolUse"],
      },
      tokenEstimate: { tokens: 1234, chars: 4936 },
    },
    {
      id: "legacy-lint@community",
      name: "legacy-lint",
      version: "0.3.1",
      description: "Lint helpers",
      marketplace: "community",
      enabled: false,
      contributions: {
        skills: 0,
        commands: 2,
        agents: 0,
        mcpServers: 1,
        hooks: 0,
      },
      componentNames: {
        skills: [],
        commands: ["lint", "lint-fix"],
        agents: [],
        mcpServers: ["lint-server"],
        hooks: [],
      },
    },
  ];
  mockPluginCatalog: Omit<
    PluginCatalogEntryView,
    "installed" | "enabled" | "installs"
  >[] = [
    {
      id: "feature-dev@claude-plugins-official",
      name: "feature-dev",
      marketplace: "claude-plugins-official",
      version: "1.0.0",
      description: "Feature development workflow",
      author: "Anthropic",
      source: "github: anthropics/claude-plugins-official",
      category: "development",
      tags: ["workflow"],
      componentTypes: ["skills", "commands", "agents"],
      dependencies: [] as string[],
    },
    {
      id: "pr-review@claude-plugins-official",
      name: "pr-review",
      marketplace: "claude-plugins-official",
      version: "2.1.0",
      description: "Pull request review agents and hooks",
      author: "Anthropic",
      source: "github: anthropics/claude-plugins-official",
      category: "development",
      tags: ["review"],
      componentTypes: ["agents", "hooks"],
      dependencies: ["feature-dev@claude-plugins-official"],
    },
  ];
  mockMarketplaces: MarketplaceView[] = [
    {
      name: "claude-plugins-official",
      source: "github anthropics/claude-plugins-official",
      available: 2,
      installed: 1,
      lastUpdated: new Date(Date.now() - 20 * 60000).toISOString(),
    },
    {
      name: "community",
      source: "github example/community-plugins",
      available: 1,
      installed: 1,
      lastUpdated: new Date(Date.now() - 2 * 3600000).toISOString(),
    },
    {
      name: "broken-market",
      source: "directory /mock/broken",
      installed: 0,
      error: "manifest is not valid JSON (mock)",
    },
  ];
  mockPluginErrors: PluginErrorView[] = [
    {
      id: "catalog:broken-market",
      title: "broken-market",
      detail:
        "Marketplace catalogue could not be read: manifest is not valid JSON (mock)",
      marketplace: "broken-market",
    },
  ];
  mockMcpServers = [
    {
      name: "filesystem",
      target: "npx -y @modelcontextprotocol/server-filesystem /mock",
      enabled: true,
    },
    {
      name: "memory",
      target: "npx -y @modelcontextprotocol/server-memory",
      enabled: false,
    },
  ];
  mockMcpCatalog = [
    {
      name: "filesystem",
      title: "Filesystem",
      description: "Read and write files inside allowed directories",
      origin: "curated" as const,
      target: "npx -y @modelcontextprotocol/server-filesystem <cwd>",
    },
    {
      name: "github",
      title: "GitHub",
      description: "Repositories, issues and pull requests",
      origin: "curated" as const,
      target: "npx -y @modelcontextprotocol/server-github",
      envKeys: ["GITHUB_PERSONAL_ACCESS_TOKEN"],
    },
  ];

  private mockPluginsManage(
    request: FromWebviewProtocol["plugins/manage"][0],
  ): FromWebviewProtocol["plugins/manage"][1] {
    const installedIds = new Set(this.mockPlugins.map((p) => p.id));
    switch (request.action) {
      case "search": {
        const query = request.query.trim().toLowerCase();
        return {
          status: "ok",
          results: this.mockPluginCatalog
            .filter(
              (entry) =>
                !query ||
                `${entry.name} ${entry.description}`
                  .toLowerCase()
                  .includes(query),
            )
            .map((entry) => ({
              ...entry,
              installed: installedIds.has(entry.id),
              enabled: this.mockPlugins.find((p) => p.id === entry.id)?.enabled,
            })),
        };
      }
      case "previewInstall": {
        const entry = this.mockPluginCatalog.find((e) => e.id === request.id);
        if (!entry) {
          return {
            status: "error",
            error: `No plugin named "${request.id}" (mock).`,
          };
        }
        return {
          status: "ok",
          preview: {
            ...entry,
            dependencies: entry.dependencies ?? [],
            dependencySources: (entry.dependencies ?? []).map(
              (dep) =>
                `${dep} from marketplace claude-plugins-official; source: github: anthropics/claude-plugins-official`,
            ),
            alreadyInstalled: installedIds.has(entry.id),
          },
        };
      }
      case "install": {
        if (!request.confirmed) {
          return { status: "error", error: "Install not confirmed (mock)." };
        }
        const entry = this.mockPluginCatalog.find((e) => e.id === request.id);
        if (entry && !installedIds.has(entry.id)) {
          this.mockPlugins.push({
            id: entry.id,
            name: entry.name,
            version: entry.version,
            description: entry.description,
            marketplace: entry.marketplace,
            author: entry.author,
            enabled: true,
            componentNames: {
              skills: [],
              commands: [],
              agents: [],
              mcpServers: [],
              hooks: [],
            },
            contributions: {
              skills: 0,
              commands: 0,
              agents: 0,
              mcpServers: 0,
              hooks: 0,
            },
          });
        }
        return {
          status: "ok",
          message: `Installed ${request.id} (mock).`,
          plugins: this.mockPlugins.map((p) => ({ ...p })),
        };
      }
      case "uninstall": {
        const before = this.mockPlugins.length;
        this.mockPlugins = this.mockPlugins.filter((p) => p.id !== request.id);
        return this.mockPlugins.length === before
          ? {
              status: "error",
              error: `Plugin "${request.id}" is not installed (mock).`,
              plugins: [...this.mockPlugins],
            }
          : {
              status: "ok",
              message: `Uninstalled ${request.id} (mock).`,
              plugins: [...this.mockPlugins],
            };
      }
      case "setEnabled": {
        const plugin = this.mockPlugins.find((p) => p.id === request.id);
        if (!plugin) {
          return {
            status: "error",
            error: `Plugin "${request.id}" is not installed (mock).`,
          };
        }
        plugin.enabled = request.enabled;
        return {
          status: "ok",
          message: `${request.enabled ? "Enabled" : "Disabled"} ${request.id} (mock).`,
          plugins: this.mockPlugins.map((p) => ({ ...p })),
        };
      }
      case "detail": {
        const entry = this.mockPluginCatalog.find((e) => e.id === request.id);
        const installed = this.mockPlugins.find((p) => p.id === request.id);
        if (!entry && !installed) {
          return {
            status: "error",
            error: `No plugin named "${request.id}" (mock).`,
          };
        }
        return {
          status: "ok",
          detail: {
            id: request.id,
            name: entry?.name ?? installed?.name ?? request.id,
            marketplace: entry?.marketplace ?? installed?.marketplace,
            version: installed?.version ?? entry?.version,
            description: installed?.description ?? entry?.description,
            author: entry?.author ?? installed?.author,
            category: entry?.category,
            tags: entry?.tags,
            source: entry?.source,
            componentTypes: entry?.componentTypes,
            dependencies: entry?.dependencies ?? [],
            dependencySources: (entry?.dependencies ?? []).map(
              (dep) =>
                `${dep} from marketplace claude-plugins-official; source: github: anthropics/claude-plugins-official`,
            ),
            installed: !!installed,
            enabled: installed?.enabled,
            componentNames: installed?.componentNames,
            tokenEstimate: installed?.tokenEstimate,
          },
        };
      }
      case "overview":
        return {
          status: "ok",
          marketplaces: this.mockMarketplaces.map((m) => ({ ...m })),
          errors: this.mockPluginErrors.map((e) => ({ ...e })),
        };
      case "addMarketplace": {
        const name =
          request.name?.trim() ||
          request.source.trim().split("/").pop() ||
          "marketplace";
        this.mockMarketplaces.push({
          name,
          source: request.source.trim(),
          available: 0,
          installed: 0,
          lastUpdated: new Date().toISOString(),
        });
        return {
          status: "ok",
          message: `Added marketplace ${name} (0 plugins) (mock).`,
          marketplaces: this.mockMarketplaces.map((m) => ({ ...m })),
          errors: this.mockPluginErrors.map((e) => ({ ...e })),
        };
      }
      case "removeMarketplace": {
        const before = this.mockMarketplaces.length;
        this.mockMarketplaces = this.mockMarketplaces.filter(
          (m) => m.name !== request.name,
        );
        return this.mockMarketplaces.length === before
          ? {
              status: "error",
              error: `Marketplace "${request.name}" is not registered here (mock).`,
              marketplaces: this.mockMarketplaces.map((m) => ({ ...m })),
              errors: this.mockPluginErrors.map((e) => ({ ...e })),
            }
          : {
              status: "ok",
              message: `Removed marketplace ${request.name} (mock).`,
              marketplaces: this.mockMarketplaces.map((m) => ({ ...m })),
              errors: this.mockPluginErrors.map((e) => ({ ...e })),
            };
      }
      case "refreshMarketplace": {
        const market = this.mockMarketplaces.find(
          (m) => m.name === request.name,
        );
        if (market) {
          market.lastUpdated = new Date().toISOString();
        }
        return {
          status: "ok",
          message: `Refreshed marketplace ${request.name} (mock).`,
          marketplaces: this.mockMarketplaces.map((m) => ({ ...m })),
          errors: this.mockPluginErrors.map((e) => ({ ...e })),
        };
      }
    }
  }

  private mockMcpManage(
    request: FromWebviewProtocol["mcp/manage"][0],
  ): FromWebviewProtocol["mcp/manage"][1] {
    const installed = new Set(this.mockMcpServers.map((s) => s.name));
    switch (request.action) {
      case "list":
        return {
          status: "ok",
          servers: this.mockMcpServers.map((s) => ({ ...s })),
        };
      case "search": {
        const query = request.query.trim().toLowerCase();
        return {
          status: "ok",
          servers: this.mockMcpServers.map((s) => ({ ...s })),
          results: this.mockMcpCatalog
            .filter(
              (entry) =>
                !query ||
                `${entry.name} ${entry.description}`
                  .toLowerCase()
                  .includes(query),
            )
            .map((entry) => ({
              ...entry,
              installed: installed.has(entry.name),
            })),
        };
      }
      case "previewInstall": {
        const entry = this.mockMcpCatalog.find((e) => e.name === request.name);
        if (!entry) {
          return {
            status: "error",
            error: `No MCP server named "${request.name}" (mock).`,
          };
        }
        return {
          status: "ok",
          preview: { ...entry, alreadyInstalled: installed.has(entry.name) },
        };
      }
      case "install": {
        if (!request.confirmed) {
          return { status: "error", error: "Install not confirmed (mock)." };
        }
        const entry = this.mockMcpCatalog.find((e) => e.name === request.name);
        if (entry && !installed.has(entry.name)) {
          this.mockMcpServers.push({
            name: entry.name,
            target: entry.target,
            enabled: true,
          });
        }
        return {
          status: "ok",
          message: `Installed MCP server ${request.name} (mock).`,
          servers: this.mockMcpServers.map((s) => ({ ...s })),
        };
      }
      case "remove": {
        const before = this.mockMcpServers.length;
        this.mockMcpServers = this.mockMcpServers.filter(
          (s) => s.name !== request.name,
        );
        return this.mockMcpServers.length === before
          ? {
              status: "error",
              error: `MCP server "${request.name}" is not configured (mock).`,
              servers: [...this.mockMcpServers],
            }
          : {
              status: "ok",
              message: `Removed MCP server ${request.name} (mock).`,
              servers: [...this.mockMcpServers],
            };
      }
      case "setEnabled": {
        const server = this.mockMcpServers.find((s) => s.name === request.name);
        if (!server) {
          return {
            status: "error",
            error: `MCP server "${request.name}" is not configured (mock).`,
          };
        }
        server.enabled = request.enabled;
        return {
          status: "ok",
          message: `${request.enabled ? "Enabled" : "Disabled"} MCP server ${request.name} (mock).`,
          servers: this.mockMcpServers.map((s) => ({ ...s })),
        };
      }
    }
  }

  private engineHandlers(): MockResponseHandlers {
    return {
      ...DEFAULT_MOCK_CORE_RESPONSE_HANDLERS,
      "agent/runTurn": async ({ sessionId, history }) =>
        this.completeMockTurn(sessionId, history),
      "history/load": async ({ id }) => this.loadMockSession(id),
      // ACP shell handlers.
      "acp/listKernels": async () => ({
        kernels: structuredClone(this.acpKernels),
      }),
      "acp/openSession": async ({ kernelId }: { kernelId: string }) => {
        const kernel = this.acpKernels.find((k) => k.id === kernelId);
        if (!kernel) {
          throw new Error(`Unknown kernel: ${kernelId}`);
        }
        if (!kernel.installed) {
          throw new Error(
            kernel.installHint ?? `${kernel.name} is not installed`,
          );
        }
        if (!kernel.enabled) {
          throw new Error(`${kernel.name} is disabled`);
        }
        this.acpConfigOptions = mockAcpConfigOptions();
        return {
          kernelId,
          configOptions: structuredClone(this.acpConfigOptions),
          modes: structuredClone(this.acpModes),
          agentName: kernel.name,
        };
      },
      "acp/setConfigOption": async ({
        configId,
        value,
      }: {
        configId: string;
        value: string | boolean;
      }) => {
        this.acpConfigOptions = this.acpConfigOptions.map((option) =>
          option.id === configId
            ? ({ ...option, currentValue: value } as AcpConfigOption)
            : option,
        );
        return { configOptions: structuredClone(this.acpConfigOptions) };
      },
      "acp/setMode": async ({ modeId }: { modeId: string }) => {
        this.acpModes = { ...this.acpModes, currentModeId: modeId };
        return { modes: structuredClone(this.acpModes) };
      },
      "acp/closeSession": async () => undefined,
      "acp/manageKernel": async (input: {
        action: "add" | "remove" | "setEnabled";
        kernel?: { id: string; name: string; command: string; args?: string[] };
        kernelId?: string;
        enabled?: boolean;
      }) => {
        if (input.action === "add" && input.kernel) {
          const id =
            input.kernel.id ??
            input.kernel.name.toLowerCase().replace(/[^a-z0-9]+/g, "-");
          this.acpKernels = [
            ...this.acpKernels.filter((k) => k.id !== id),
            {
              id,
              name: input.kernel.name,
              kind: "external",
              command: input.kernel.command,
              args: input.kernel.args,
              enabled: true,
              installed: true,
              builtin: false,
            },
          ];
        } else if (input.action === "remove") {
          this.acpKernels = this.acpKernels.filter(
            (k) => k.id !== input.kernelId || k.builtin,
          );
        } else if (input.action === "setEnabled") {
          this.acpKernels = this.acpKernels.map((k) =>
            k.id === input.kernelId ? { ...k, enabled: !!input.enabled } : k,
          );
        }
        return { kernels: structuredClone(this.acpKernels) };
      },
      "commands/list": async () => ({ commands: MOCK_SYSTEM_COMMANDS }),
      "plugins/list": async () => ({
        plugins: this.mockPlugins.map((plugin) => ({ ...plugin })),
      }),
      "plugins/manage": async (request) => this.mockPluginsManage(request),
      "mcp/manage": async (request) => this.mockMcpManage(request),
      "commands/execute": async (input) =>
        executeMockSystemCommand(input, this.mockCommandState, {
          sessionSaved: input.sessionId
            ? this.sessions.has(input.sessionId)
            : false,
        }),
    };
  }

  /**
   * Simulates a message being sent from the IDE to the webview
   * @param messageType The type of message to send
   * @param data The data to send with the message
   */
  mockMessageToWebview<T extends keyof ToWebviewProtocol>(
    messageType: T,
    data: ToWebviewProtocol[T][0],
  ): void {
    // Create a message object that matches what the useWebviewListener hook expects
    const messageData: Message<ToWebviewProtocol[T][0]> = {
      messageType,
      data,
      messageId: `mock-${Date.now()}-${Math.random().toString(36).substring(2)}`,
    };

    // Dispatch a custom message event that the window event listener will pick up
    window.dispatchEvent(
      new MessageEvent("message", {
        data: messageData,
        origin: window.location.origin,
      }),
    );
  }

  responses: MockResponses = { ...DEFAULT_MOCK_CORE_RESPONSES };
  responseHandlers: MockResponseHandlers = this.engineHandlers();
  chatResponse: ChatMessage[] = DEFAULT_CHAT_RESPONSE;
  chatStreamDelay: number = 0;
  setChatResponseText(text: string): void {
    this.chatResponse = [
      {
        role: "assistant",
        content: text,
      },
    ];
  }

  async *llmStreamChat(
    msg: ToCoreProtocol["llm/streamChat"][0],
    cancelToken: AbortSignal,
  ): AsyncGenerator<ChatMessage[], PromptLog | undefined> {
    for (const response of this.chatResponse) {
      if (cancelToken.aborted) {
        console.log("MockIdeMessenger: Stream aborted");
        return undefined;
      }
      console.log(
        "MockIdeMessenger: Yielding chunk",
        JSON.stringify(response, null, 2),
      );
      yield [response];
      if (this.chatStreamDelay > 0) {
        await new Promise((resolve) =>
          setTimeout(resolve, this.chatStreamDelay),
        );
      }
    }
    return undefined;
  }

  post<T extends keyof FromWebviewProtocol>(
    messageType: T,
    data: FromWebviewProtocol[T][0],
    messageId?: string,
    attempt?: number,
  ): void {}

  async request<T extends keyof FromWebviewProtocol>(
    messageType: T,
    data: FromWebviewProtocol[T][0],
  ): Promise<WebviewSingleProtocolMessage<T>> {
    if (this.responseHandlers[messageType]) {
      const content = await this.responseHandlers[messageType](data);
      return {
        status: "success",
        content,
        done: true,
      };
    }
    if (messageType in this.responses) {
      const content = this.responses[messageType];
      return {
        status: "success",
        content,
        done: true,
      };
    }
    console.error(messageType);
    throw new Error(
      "MockIdeMessenger: No response handler or response defined for " +
        messageType,
    );
  }

  respond<T extends keyof ToWebviewProtocol>(
    messageType: T,
    data: ToWebviewProtocol[T][1],
    messageId: string,
  ): void {}

  async *streamRequest<T extends keyof FromWebviewProtocol>(
    messageType: T,
    data: FromWebviewProtocol[T][0],
    cancelToken?: AbortSignal,
  ): AsyncGenerator<
    GeneratorYieldType<FromWebviewProtocol[T][1]>[],
    GeneratorReturnType<FromWebviewProtocol[T][1]> | undefined
  > {
    const handler = this.responseHandlers[messageType];
    if (handler) {
      const result = await handler(data);
      if (
        result &&
        typeof (result as AsyncGenerator<unknown>)[Symbol.asyncIterator] ===
          "function"
      ) {
        for await (const chunk of result as AsyncGenerator<unknown>) {
          if (cancelToken?.aborted) {
            return undefined;
          }
          yield [chunk] as GeneratorYieldType<FromWebviewProtocol[T][1]>[];
        }
      }
    }
    return undefined;
  }

  resetMocks(): void {
    this.responses = { ...DEFAULT_MOCK_CORE_RESPONSES };
    this.responseHandlers = this.engineHandlers();
    this.chatResponse = DEFAULT_CHAT_RESPONSE;
    this.chatStreamDelay = 0;
    this.sessions.clear();
    this.mockCommandState = { title: "Mock session" };
  }
}
