import { AsyncLocalStorage } from "node:async_hooks";

import type { AssistantUnrolled, ModelConfig } from "@tnt/config-yaml";
import type { BaseLlmApi } from "@tnt/openai-adapters";

import type { AdvisorSettings } from "../advisor/advisorSelection.js";
import type { HookEventResult, HookInput } from "../hooks/types.js";
import type { ChatHistoryItem, MessageContent, ToolStatus } from "../index.js";
import type { PermissionEngine } from "../permissions/engine.js";
import type { ToolPermissionManager } from "../permissions/permissionManager.js";
import type { PermissionMode, ToolPermissions } from "../permissions/types.js";
import type { SystemMessageSection } from "../prompt/systemMessage.js";
import type { AgentEvent, AgentEventInput } from "../protocol/agentEvents.js";
import type { CommandInputPort } from "../services/CommandInputService.js";
import type { QuizAnswer, QuizQuestion } from "../services/QuizService.js";
import {
  currentHostedSession,
  runWithHostedSession,
} from "../session/sessionScope.js";

/**
 * Where AskQuestion sends its questions. The CLI fallback is the process-wide
 * `quizService` (the TUI answers it); another host supplies its own port -
 * the VS Code host backs it with a per-turn `QuizService` instance plus a
 * webview round-trip - so a question never lands on a surface that cannot
 * answer it.
 */
export interface QuizPort {
  askQuestions(
    questions: QuizQuestion[],
    context?: { toolCallId?: string; signal?: AbortSignal },
  ): Promise<QuizAnswer>;
}

/**
 * The history Todo replays its state from. Unset, Todo reads the
 * `chatHistory` port, which is the same history in every current host; the
 * separate port exists for a host whose todo state should replay from a
 * different branch than the one the engine is appending to.
 */
export interface TodoHistoryPort {
  getHistory(): ChatHistoryItem[];
}

/**
 * Where hook events go. The CLI fallback is the process-wide HookService;
 * another host supplies its own instance initialized with the host's
 * workspace root, so project hook config (behind the same settings-trust
 * gate the CLI uses) fires in that host too instead of silently no-oping.
 */
export interface HooksPort {
  isReady(): boolean;
  fireEvent(input: HookInput, signal?: AbortSignal): Promise<HookEventResult>;
  /**
   * The session-level fields every hook input carries, as this host knows
   * them. Unset, the CLI's current session supplies them.
   */
  commonFields?: () => {
    session_id: string;
    transcript_path: string;
    cwd: string;
    permission_mode?: string;
  };
}

/**
 * Where MCP tool calls go. The default provider is the CLI's process-wide
 * MCPService; another host supplies its own instance so the tools it
 * advertised are the ones that answer.
 */
export interface McpPort {
  runTool(
    name: string,
    args: Record<string, any>,
    serverName?: string,
    signal?: AbortSignal,
  ): Promise<unknown>;
  /** The connected servers, when the host assembles a tool catalog from them. */
  getState?(): { connections: any[] };
}

/**
 * The optional git-aware prompt integration. It only observes file-edit
 * tools to keep the host's AI integration settings in step; a host that
 * has no such integration leaves this unset.
 */
export interface GitAiIntegrationPort {
  trackToolUse(
    toolCall: { name: string; arguments?: any },
    hookEventName: "PreToolUse" | "PostToolUse",
  ): Promise<void>;
}

/**
 * The slice of the service registry the turn engine reads. A host other than
 * the CLI supplies its own object through `runWithEngineServices`, so the
 * engine never has to read process-wide singletons it did not receive.
 *
 * Boundary: this is the whole adapter surface. A capability with no port
 * here is still a process-wide singleton when the engine reaches it, which
 * is why a host offers only the tools whose dependencies are covered:
 * history, permissions, system message, model, hooks, MCP, quiz and todo
 * history are ports; the team run state behind SummonTeam and the Task*
 * tools is not, so those stay CLI-only until the team mechanism itself is
 * reworked.
 */
export interface ChatHistoryPort {
  isReady(): boolean;
  getHistory(): ChatHistoryItem[];
  getHistoryForLLM(compactionIndex?: number | null): ChatHistoryItem[];
  addUserMessage(
    content: MessageContent,
    contextItems?: any[],
  ): ChatHistoryItem;
  addAssistantMessage(
    content: string,
    toolCalls?: any[],
    usage?: any,
    reasoning?: string,
  ): ChatHistoryItem;
  addToolResult(toolCallId: string, result: string, status?: ToolStatus): void;
  addHistoryItem(item: ChatHistoryItem): ChatHistoryItem;
  setHistory(history: ChatHistoryItem[]): void;
  updateToolStatus(toolCallId: string, status: ToolStatus): void;
  /** The process-wide session id the history belongs to, when it has one. */
  getSessionId?(): string;
}

export interface ToolPermissionsPort {
  isHeadless(): boolean;
  getState(): {
    permissions: ToolPermissions;
    currentMode: PermissionMode;
    isHeadless: boolean;
  };
  getCurrentMode(): PermissionMode;
  /**
   * Mirror the engine's current policy table into host state after
   * an "always" grant re-resolves it. Hosts that read the engine
   * state directly (VS Code) need no mirror and omit this.
   */
  refreshFromEngine?: () => void;
  /**
   * Move the host's permission mode (EnterPlanMode/ExitPlanMode). A host
   * that leaves this unset keeps its mode fixed for the turn; the plan
   * tools then report the switch they could not make.
   */
  switchMode?: (mode: PermissionMode) => void;
}

export interface SystemMessagePort {
  getSystemMessage(currentMode: PermissionMode): Promise<string>;
  getSystemMessageSections(
    currentMode: PermissionMode,
  ): Promise<SystemMessageSection[]>;
}

export interface ModelPort {
  getState(): {
    llmApi: BaseLlmApi | null;
    model: ModelConfig | null;
    assistant: AssistantUnrolled | null;
  };
}

export interface EngineServices {
  chatHistory: ChatHistoryPort;
  toolPermissions: ToolPermissionsPort;
  systemMessage: SystemMessagePort;
  model: ModelPort;
  /** A host sink for the turn's events. Unset keeps the process-wide bus. */
  emit?: (event: AgentEvent) => void;
  /** A host prompter for approvals. Unset keeps the CLI's interactive one. */
  permissionManager?: ToolPermissionManager;
  /** Where AskQuestion asks. Unset keeps the CLI's `quizService` singleton. */
  quiz?: QuizPort;
  /**
   * Where a command waiting for stdin asks its question. Unset keeps the
   * CLI's `commandInputService` singleton, which the TUI listens to; a host
   * with no answer surface lets the request fail as unavailable.
   */
  commandInput?: CommandInputPort;
  /** The history Todo replays from. Unset reads the `chatHistory` port. */
  todoHistory?: TodoHistoryPort;
  /**
   * The session's permission engine (mode, rules, approvals, denial
   * tracker, prompt manager as one instance). Hosts with per-session
   * state supply it; unset keeps the CLI service's engine.
   */
  permissionEngine?: PermissionEngine;
  /** Where hook events fire. Unset keeps the CLI's HookService singleton. */
  hooks?: HooksPort;
  /** Where MCP tool calls run. Unset keeps the CLI's MCPService singleton. */
  mcp?: McpPort;
  /** The host's git AI integration, when it has one. */
  gitAiIntegration?: GitAiIntegrationPort;
  /**
   * Delivers a message to the running surface's queue and wakes it. The CLI
   * provider backs this with its message queue and turn runner; a host with
   * no queue leaves it unset.
   */
  queueMessage?: (message: string) => Promise<boolean> | boolean;
  /**
   * Stamps and publishes an event on the running turn's stream. The
   * controller installs it for the duration of a turn so a composite tool
   * can report the calls it makes (and ask approval for them) on the same
   * ordered stream the surface already renders.
   */
  publishEvent?: (event: AgentEventInput) => void;
  /**
   * The surface renders permission prompts for calls a composite tool makes
   * mid-run and answers them through `permissionManager`. Unset (the CLI)
   * keeps the fail-closed behaviour: an "ask" inside a script is denied
   * rather than opening a prompt nobody is watching for.
   */
  interactivePermissions?: boolean;
  /** The tools this host offers. Unset keeps the CLI's registry. */
  tools?: { name: string }[];
  /**
   * The advisor section of unified settings. Unset reads the CLI's settings
   * file, so a host that keeps its own settings supplies them here.
   */
  advisorSettings?: () => AdvisorSettings | undefined;
  /**
   * The current conversation id for a host that keeps its sessions in a
   * process-wide singleton rather than supplying a session port.
   */
  sessionId?: () => string;
  /** The conversation the turn belongs to. Unset keeps the CLI's session. */
  session?: {
    /**
     * The conversation's id, so ownership checks (background jobs, delegated
     * runs, artifacts) can tell sessions sharing one host process apart
     * instead of falling back to the CLI's process-wide current session.
     */
    sessionId?: string;
    /**
     * The conversation a delegated run acts for: its approvals and audit
     * entries belong to the conversation that spawned it. Unset means the
     * run is its own conversation.
     */
    conversationId?: string;
    promptCacheKey(): string;
    current(): { history: ChatHistoryItem[] };
    historyGeneration(): number;
    replaceHistoryIfGeneration(
      generation: number,
      history: ChatHistoryItem[],
    ): boolean;
    trackUsage?(
      cost: number,
      usage: unknown,
      requestKind: unknown,
      unpriced: boolean,
      meta: unknown,
    ): void;
  };
}

const storage = new AsyncLocalStorage<EngineServices>();

let defaultEngineServices: (() => EngineServices) | undefined;

/**
 * Hosts that serve one session per process (the CLI and the ACP worker)
 * register the process-wide services here once at startup. A host that runs
 * many sessions in one process (the VS Code extension) supplies a set per
 * turn through `runWithEngineServices` and registers nothing.
 */
export function registerDefaultEngineServices(
  provider: () => EngineServices,
): void {
  defaultEngineServices = provider;
}

/**
 * Run one turn against an explicit service set.
 *
 * A service set that names its session also names the conversation the
 * running work belongs to, so the stores keyed by session id - the task
 * board, the permission trail, the approvals - stay apart when one process
 * serves several conversations.
 */
export function runWithEngineServices<T>(
  engineServices: EngineServices,
  run: () => T,
): T {
  const sessionId = engineServices.session?.sessionId;
  if (!sessionId) {
    return storage.run(engineServices, run);
  }
  return runWithHostedSession(
    {
      sessionId,
      conversationId: engineServices.session?.conversationId,
      promptCacheKey: engineServices.session?.promptCacheKey?.(),
    },
    () => storage.run(engineServices, run),
  );
}

/**
 * The service set the running work belongs to: the scope of the enclosing
 * `runWithEngineServices`, else the default provider the host registered.
 * Outside both this throws instead of falling back to a process-wide
 * singleton the host might never have initialized.
 */
export function engineServices(): EngineServices {
  const scoped = storage.getStore();
  if (scoped) {
    return scoped;
  }
  if (defaultEngineServices) {
    return defaultEngineServices();
  }
  throw new Error(
    "engineServices() was called outside runWithEngineServices and no default provider is registered",
  );
}

/** Whether this run was given an explicit host service set. */
export function hasEngineServices(): boolean {
  return storage.getStore() !== undefined;
}

/**
 * The conversation a delegated run acts for: its own id, unless the host
 * names the conversation that spawned it. Approvals and audit entries are
 * keyed by this id so they reach the whole delegated subtree, and stay apart
 * from another conversation in the same process.
 */
export function currentEngineConversationId(): string {
  const hosted = currentHostedSession();
  if (hosted) {
    return hosted.conversationId ?? hosted.sessionId;
  }
  const services = engineServices();
  return services.session?.conversationId ?? currentEngineSessionId();
}

/**
 * The session the current turn belongs to: the host's session port when one
 * is supplied (the IDE runs many sessions in one extension host, so the
 * process-wide current session would name the wrong conversation),
 * otherwise whatever the registered service set names.
 */
export function currentEngineSessionId(): string {
  const hosted = currentHostedSession()?.sessionId;
  if (hosted) {
    return hosted;
  }
  const services = engineServices();
  return (
    services.session?.sessionId ??
    services.sessionId?.() ??
    services.chatHistory.getSessionId?.() ??
    ""
  );
}
