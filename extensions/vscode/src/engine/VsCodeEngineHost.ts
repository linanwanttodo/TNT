import type { ModelConfig } from "@tnt/config-yaml";
import { constructLlmApi, type BaseLlmApi } from "@tnt/openai-adapters";
import type {
  ChatHistoryItem,
  ContextItemWithId,
  ModelDescription,
  Session,
  ToolCallState,
  ToolStatus,
} from "core";
import { DEFAULT_CHAT_SYSTEM_MESSAGE } from "core/llm/defaultSystemMessages";
import { createHistoryItem } from "core/util/messageConversion";

import { buildSystemMessageSections } from "../../../cli/src/agent/systemMessage";
import type { SystemMessageSection } from "../../../cli/src/agent/systemMessage";
import { joinSystemMessageSections } from "../../../cli/src/agent/systemMessageSections";
import type { EngineServices } from "../../../cli/src/engine/context";
import { runWithEngineServices } from "../../../cli/src/engine/context";
import type { AgentEvent } from "../../../cli/src/protocol/events";
import {
  ACCEPT_EDITS_MODE_POLICIES,
  BYPASS_PERMISSIONS_POLICIES,
  DONT_ASK_MODE_POLICIES,
  PLAN_MODE_POLICIES,
  getDefaultToolPolicies,
} from "../../../cli/src/permissions/defaultPolicies";
import { ToolPermissionManager } from "../../../cli/src/permissions/permissionManager";
import type {
  PermissionMode,
  ToolPermissionPolicy,
} from "../../../cli/src/permissions/types";
import {
  startAgentTurn,
  type AgentTurnController,
} from "../../../cli/src/session/controller";
import { applyPatchTool } from "../../../cli/src/tools/applyPatch";
import { deleteFileTool } from "../../../cli/src/tools/deleteFile";
import { editTool } from "../../../cli/src/tools/edit";
import { fetchTool } from "../../../cli/src/tools/fetch";
import { globFilesTool } from "../../../cli/src/tools/globFiles";
import { listFilesTool } from "../../../cli/src/tools/listFiles";
import { multiEditTool } from "../../../cli/src/tools/multiEdit";
import { readFileTool } from "../../../cli/src/tools/readFile";
import { runTerminalCommandTool } from "../../../cli/src/tools/runTerminalCommand";
import { searchCodeTool } from "../../../cli/src/tools/searchCode";
import type { Tool as CliTool } from "../../../cli/src/tools/types";
import { runInWorkspaceScope } from "../../../cli/src/utils/workspaceScope";
import { writeFileTool } from "../../../cli/src/tools/writeFile";

/** The CLI tools that work without the CLI's process-wide service container. */
export const VSCODE_ENGINE_TOOLS: readonly CliTool[] = [
  readFileTool,
  writeFileTool,
  editTool,
  multiEditTool,
  applyPatchTool,
  globFilesTool,
  searchCodeTool,
  listFilesTool,
  deleteFileTool,
  fetchTool,
  runTerminalCommandTool,
];

export type EngineAgentMode = "agent" | "plan" | "chat";

export interface VsCodeEngineHostOptions {
  session: Session;
  model: ModelDescription;
  mode: PermissionMode;
  agentMode: EngineAgentMode;
  emit: (event: AgentEvent) => void;
  persist?: (session: Session) => void;
  tools?: readonly CliTool[];
  toolPolicies?: Record<string, string>;
  toolGroups?: Record<string, string>;
  llmApi?: BaseLlmApi;
  systemMessage?: string;
  workspaceRoot?: string;
}

/**
 * Chat history for one hosted turn. The engine mutates this copy through the
 * port; the host persists it when the turn settles. It mirrors the CLI
 * service's observable behaviour without its transcript/undo machinery.
 */
export class HostChatHistory {
  private history: ChatHistoryItem[];

  constructor(initial: ChatHistoryItem[]) {
    this.history = [...initial];
  }

  isReady(): boolean {
    return true;
  }

  getHistory(): ChatHistoryItem[] {
    return [...this.history];
  }

  getHistoryForLLM(): ChatHistoryItem[] {
    const full = this.history;
    let compactionIndex: number | null = null;
    for (let i = full.length - 1; i >= 0; i--) {
      if (full[i].conversationSummary) {
        compactionIndex = i;
        break;
      }
    }
    if (compactionIndex === null || compactionIndex >= full.length) {
      return this.getHistory();
    }
    const systemMessage = full[0]?.message?.role === "system" ? full[0] : null;
    const tail = full.slice(compactionIndex);
    return systemMessage && compactionIndex > 0
      ? [systemMessage, ...tail]
      : tail;
  }

  addUserMessage(
    content: ChatHistoryItem["message"]["content"],
    contextItems: ContextItemWithId[] = [],
  ): ChatHistoryItem {
    const item = createHistoryItem({ role: "user", content }, contextItems);
    this.history.push(item);
    return item;
  }

  addAssistantMessage(
    content: string,
    toolCalls?: unknown[],
    usage?: unknown,
    reasoning?: string,
  ): ChatHistoryItem {
    const message: Record<string, unknown> = { role: "assistant", content };
    if (toolCalls && toolCalls.length > 0) {
      message.toolCalls = toolCalls;
    }
    if (usage) {
      message.usage = usage;
    }

    const toolCallStates = toolCalls?.map((raw) => {
      const tc = raw as {
        id: string;
        arguments?: unknown;
        function?: { name?: string; arguments?: unknown };
        name?: string;
      };
      const id = tc.id;
      const name = tc.function?.name ?? tc.name ?? "";
      const rawArgStr =
        typeof tc.arguments === "string"
          ? tc.arguments
          : typeof tc.function?.arguments === "string"
            ? tc.function.arguments
            : tc.arguments === undefined
              ? tc.function?.arguments === undefined
                ? "{}"
                : String(tc.function.arguments)
              : JSON.stringify(tc.arguments);
      let parsedArgs: Record<string, unknown> = {};
      if (tc.arguments && typeof tc.arguments === "object") {
        parsedArgs = tc.arguments as Record<string, unknown>;
      } else {
        try {
          parsedArgs = JSON.parse(rawArgStr) as Record<string, unknown>;
        } catch {
          parsedArgs = {};
        }
      }
      return {
        toolCallId: id,
        toolCall: {
          id,
          type: "function" as const,
          function: { name, arguments: rawArgStr },
        },
        status: "generated" as ToolStatus,
        parsedArgs,
      } satisfies ToolCallState;
    });

    const item = createHistoryItem(
      message as unknown as ChatHistoryItem["message"],
      [],
      toolCallStates,
    );
    if (reasoning?.trim()) {
      item.reasoning = {
        active: false,
        text: reasoning,
        startAt: Date.now(),
        endAt: Date.now(),
      };
    }
    this.history.push(item);
    return item;
  }

  addHistoryItem(item: ChatHistoryItem): ChatHistoryItem {
    this.history.push(item);
    return item;
  }

  setHistory(history: ChatHistoryItem[]): void {
    this.history = [...history];
  }

  addToolResult(
    toolCallId: string,
    result: string,
    status: ToolStatus = "done",
  ): void {
    const item = this.findToolCallItem(toolCallId);
    if (!item) return;
    const state = item.toolCallStates?.find(
      (candidate) => candidate.toolCallId === toolCallId,
    );
    if (!state) return;
    state.status = status;
    state.output = [
      {
        name: "Tool Result",
        description: "Tool execution result",
        content: result,
      },
    ];
  }

  updateToolStatus(toolCallId: string, status: ToolStatus): void {
    const item = this.findToolCallItem(toolCallId);
    const state = item?.toolCallStates?.find(
      (candidate) => candidate.toolCallId === toolCallId,
    );
    if (state) {
      state.status = status;
    }
  }

  private findToolCallItem(toolCallId: string): ChatHistoryItem | undefined {
    for (let i = this.history.length - 1; i >= 0; i--) {
      const item = this.history[i];
      if (
        item.message.role === "assistant" &&
        item.toolCallStates?.some(
          (candidate) => candidate.toolCallId === toolCallId,
        )
      ) {
        return item;
      }
    }
    return undefined;
  }
}

export function policiesForMode(
  mode: PermissionMode,
  toolPolicies?: Record<string, string>,
  toolGroups?: Record<string, string>,
): ToolPermissionPolicy[] {
  let base: ToolPermissionPolicy[];
  switch (mode) {
    case "acceptEdits":
      base = [...ACCEPT_EDITS_MODE_POLICIES];
      break;
    case "plan":
      base = [...PLAN_MODE_POLICIES];
      break;
    case "bypassPermissions":
      base = [...BYPASS_PERMISSIONS_POLICIES];
      break;
    case "dontAsk":
      // Same table as the CLI: every would-ask tool is excluded, so the
      // turn never prompts. Falling through to the default table here
      // silently turned dontAsk into Manual in the editor.
      base = [...DONT_ASK_MODE_POLICIES];
      break;
    default:
      base = getDefaultToolPolicies();
  }

  const builtInOff = toolGroups?.["Built-In"] === "exclude";
  const overrides = new Map<string, ToolPermissionPolicy["permission"]>();
  for (const [tool, setting] of Object.entries(toolPolicies ?? {})) {
    if (builtInOff) {
      continue;
    }
    overrides.set(
      tool,
      setting === "disabled"
        ? "exclude"
        : setting === "allowedWithoutPermission"
          ? "allow"
          : // dontAsk never prompts: an explicit per-tool "ask" setting
            // tightens to exclude instead of reintroducing a prompt the
            // mode promises not to show. An explicit allow still wins,
            // like an --allow opt-in.
            mode === "dontAsk"
            ? "exclude"
            : "ask",
    );
  }
  if (builtInOff) {
    for (const tool of VSCODE_ENGINE_TOOLS) {
      overrides.set(tool.name, "exclude");
    }
  }
  if (overrides.size === 0) {
    return base;
  }

  const merged = base.map((policy) => {
    const override = overrides.get(policy.tool);
    if (override === undefined) {
      return policy;
    }
    const next: ToolPermissionPolicy = { ...policy, permission: override };
    delete (next as { readOnlyOnly?: boolean }).readOnlyOnly;
    return next;
  });
  const known = new Set(merged.map((policy) => policy.tool));
  for (const [tool, permission] of overrides) {
    if (!known.has(tool)) {
      merged.push({ tool, permission } as ToolPermissionPolicy);
    }
  }
  return merged;
}

/**
 * The one prompt both surfaces send: the CLI's own section builder, read in
 * the workspace scope so AGENTS.md and .tntrules land in it. An explicit
 * system message or a model's base prompt replaces it whole, because those
 * are the user's own words about how this model should behave.
 */
export async function systemMessageSectionsFor(
  options: Pick<
    VsCodeEngineHostOptions,
    "model" | "mode" | "agentMode" | "workspaceRoot" | "systemMessage"
  >,
): Promise<SystemMessageSection[]> {
  if (options.systemMessage) {
    return [{ name: "system", text: options.systemMessage, volatile: false }];
  }

  const customBase =
    options.agentMode === "plan"
      ? options.model.basePlanSystemMessage
      : options.agentMode === "chat"
        ? options.model.baseChatSystemMessage
        : options.model.baseAgentSystemMessage;
  if (customBase) {
    return [{ name: "system", text: customBase, volatile: false }];
  }

  const root = options.workspaceRoot ?? process.cwd();
  const sections = await runInWorkspaceScope(root, () =>
    buildSystemMessageSections(
      options.mode,
      undefined,
      undefined,
      false,
      options.agentMode === "plan" ? "plan" : undefined,
    ),
  );

  if (options.agentMode !== "chat") {
    return sections;
  }
  return sections.map((section) =>
    section.name === "base"
      ? { ...section, text: DEFAULT_CHAT_SYSTEM_MESSAGE }
      : section,
  );
}

export function modelConfigFor(model: ModelDescription): ModelConfig {
  return {
    name: model.title,
    provider: model.provider,
    model: model.model,
    apiKey: model.apiKey,
    apiBase: model.apiBase,
    contextLength: model.contextLength,
    roles: ["chat"],
    defaultCompletionOptions: {
      maxTokens: model.completionOptions?.maxTokens,
      contextLength: model.contextLength,
    },
    requestOptions: model.requestOptions,
  } as ModelConfig;
}

export function llmApiFor(model: ModelDescription): BaseLlmApi {
  const api = constructLlmApi({
    provider: model.provider,
    apiKey: model.apiKey ?? "",
    apiBase: model.apiBase,
    requestOptions: model.requestOptions,
  } as never);
  if (!api) {
    throw new Error(
      `No LLM adapter is available for provider "${model.provider}".`,
    );
  }
  return api;
}

export interface VsCodeEngineTurn {
  controller: AgentTurnController;
  permissionManager: ToolPermissionManager;
  chatHistory: HostChatHistory;
}

/**
 * Runs one turn on the shared engine against this host's session, model and
 * permission state. Events leave through `options.emit`; approvals arrive
 * through `permissionManager.approveRequest/rejectRequest`.
 */
export function startVsCodeEngineTurn(
  options: VsCodeEngineHostOptions,
): VsCodeEngineTurn {
  const chatHistory = new HostChatHistory(options.session.history);
  const permissionManager = new ToolPermissionManager();
  const modelConfig = modelConfigFor(options.model);
  const llmApi = options.llmApi ?? llmApiFor(options.model);
  const policies = policiesForMode(
    options.mode,
    options.toolPolicies,
    options.toolGroups,
  );
  const workspaceRoot = options.workspaceRoot ?? process.cwd();

  let sectionsPromise: Promise<SystemMessageSection[]> | undefined;
  const loadSystemMessageSections = () =>
    (sectionsPromise ??= systemMessageSectionsFor(options));

  let generation = 0;

  const services: EngineServices = {
    chatHistory,
    toolPermissions: {
      isHeadless: () => false,
      getState: () => ({
        permissions: { policies },
        currentMode: options.mode,
        isHeadless: false,
        modePolicyCount: 0,
      }),
      getCurrentMode: () => options.mode,
    },
    systemMessage: {
      getSystemMessage: async () =>
        joinSystemMessageSections(await loadSystemMessageSections()),
      getSystemMessageSections: async () => await loadSystemMessageSections(),
    },
    model: {
      getState: () => ({ llmApi, model: modelConfig, assistant: null }),
    },
    emit: options.emit,
    permissionManager,
    tools: (options.tools ?? VSCODE_ENGINE_TOOLS) as unknown as {
      name: string;
    }[],
    session: {
      promptCacheKey: () => options.session.sessionId,
      current: () => ({ history: chatHistory.getHistory() }),
      historyGeneration: () => generation,
      replaceHistoryIfGeneration: (expected, next) => {
        if (expected !== generation) return false;
        generation += 1;
        chatHistory.setHistory(next);
        return true;
      },
    },
  };

  const controller = runInWorkspaceScope(workspaceRoot, () =>
    runWithEngineServices(services, () =>
      startAgentTurn({
        sessionId: options.session.sessionId,
        chatHistory: chatHistory.getHistoryForLLM(),
        model: modelConfig,
        llmApi,
        runOverrides: { isHeadless: false, mode: options.mode },
        onEvent: options.emit,
      }),
    ),
  );

  const persist = options.persist;
  if (persist) {
    void controller.done
      .catch(() => undefined)
      .finally(() => {
        options.session.history = chatHistory.getHistory();
        persist(options.session);
      });
  }

  return { controller, permissionManager, chatHistory };
}
