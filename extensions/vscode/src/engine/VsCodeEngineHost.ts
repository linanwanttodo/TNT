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
import type { EngineServices, QuizPort } from "../../../cli/src/engine/context";
import { runWithEngineServices } from "../../../cli/src/engine/context";
import type { AgentEvent } from "../../../cli/src/protocol/events";
import {
  ACCEPT_EDITS_MODE_POLICIES,
  BYPASS_PERMISSIONS_POLICIES,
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
import {
  QuizService,
  type QuestionRequestedEvent,
  type QuizAnswer,
  type QuizItemAnswer,
  type QuizQuestion,
} from "../../../cli/src/services/QuizService";
import { applyPatchTool } from "../../../cli/src/tools/applyPatch";
import { askQuestionTool } from "../../../cli/src/tools/askQuestion";
import { checkBackgroundJobTool } from "../../../cli/src/tools/checkBackgroundJob";
import { deleteFileTool } from "../../../cli/src/tools/deleteFile";
import { editTool } from "../../../cli/src/tools/edit";
import { fetchTool } from "../../../cli/src/tools/fetch";
import { globFilesTool } from "../../../cli/src/tools/globFiles";
import { listFilesTool } from "../../../cli/src/tools/listFiles";
import { multiEditTool } from "../../../cli/src/tools/multiEdit";
import { readFileTool } from "../../../cli/src/tools/readFile";
import { runTerminalCommandTool } from "../../../cli/src/tools/runTerminalCommand";
import { searchCodeTool } from "../../../cli/src/tools/searchCode";
import { todoTool } from "../../../cli/src/tools/todo";
import type { Tool as CliTool } from "../../../cli/src/tools/types";
import { runInWorkspaceScope } from "../../../cli/src/utils/workspaceScope";
import { writeFileTool } from "../../../cli/src/tools/writeFile";

/**
 * The CLI tools that work without the CLI's process-wide service container.
 * Todo replays from the injected history port and AskQuestion asks through
 * the injected quiz port, so neither touches a CLI singleton here. Tools
 * still excluded - Skills, Subagent, MCP and friends - are singleton-backed;
 * the ports they need are listed on `EngineServices` in the CLI's
 * `engine/context.ts`. Hooks likewise stay inactive in this host until a
 * hooks port exists: the engine's hook calls check the CLI singleton's
 * readiness, which is never initialized here, so they no-op.
 */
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
  // Bash can start background jobs in this host (run_in_background), so
  // the model must be able to check them here too; without this the job
  // id Bash returned was a dead end in the IDE. The tool reads the same
  // background-job service instance Bash writes to.
  checkBackgroundJobTool,
  todoTool,
  askQuestionTool,
];

export type EngineAgentMode = "agent" | "plan" | "chat";

export interface VsCodeEngineHostOptions {
  session: Session;
  model: ModelDescription;
  mode: PermissionMode;
  agentMode: EngineAgentMode;
  /**
   * The turn's event sink. AskQuestion asks arrive here too, as
   * `question.requested` events (settled by `question.answered`); the GUI
   * answers through `turn.quiz.answer/cancel`.
   */
  emit: (event: AgentEvent) => void;
  /** Unanswered AskQuestion timeout; defaults to DEFAULT_QUIZ_TIMEOUT_MS. */
  quizTimeoutMs?: number;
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

/** An AskQuestion ask the GUI has to answer, identified for the reply. */
export interface HostQuizRequest {
  requestId: string;
  toolCallId?: string;
  questions: QuizQuestion[];
}

/** How long an unanswered AskQuestion waits before the tool call errors. */
export const DEFAULT_QUIZ_TIMEOUT_MS = 15 * 60 * 1000;

/**
 * The quiz port for one hosted turn: a per-turn `QuizService` instance (not
 * the CLI singleton) whose asks leave through `onRequest` and settle through
 * `answer`/`cancel`. `QuizService` itself never rejects, so this wrapper
 * owns settlement: an answer resolves, a cancel or the timeout rejects, and
 * a late answer after either is refused instead of resolving a dead ask.
 * Asks are serialized - the GUI shows one card at a time, and the service's
 * timestamp request ids would collide on parallel asks.
 */
export class HostQuiz implements QuizPort {
  private readonly service = new QuizService();
  private readonly pending = new Map<
    string,
    { reject: (error: Error) => void; timer?: ReturnType<typeof setTimeout> }
  >();
  private queue: Promise<unknown> = Promise.resolve();
  /**
   * Set by cancelAll. This port belongs to one turn, so once the turn
   * is interrupted or over, no ask may raise a card again: asks still
   * queued behind the pending one (invisible to `pending`, which only
   * holds the raised ask) check this before raising, and later asks
   * reject immediately instead of waiting out the timeout.
   */
  private cancelledReason: string | undefined;

  constructor(
    private readonly onRequest?: (request: HostQuizRequest) => void,
    private readonly timeoutMs: number = DEFAULT_QUIZ_TIMEOUT_MS,
    /** Fires once per ask however it settled, so the GUI can clear its card. */
    private readonly onSettled?: (requestId: string) => void,
  ) {}

  askQuestions(
    questions: QuizQuestion[],
    context?: { toolCallId?: string },
  ): Promise<QuizAnswer> {
    if (this.cancelledReason !== undefined) {
      return Promise.reject(new Error(this.cancelledReason));
    }
    const ask = () => {
      if (this.cancelledReason !== undefined) {
        return Promise.reject(new Error(this.cancelledReason));
      }
      return this.askOnce(questions, context?.toolCallId);
    };
    const result = this.queue.then(ask, ask);
    this.queue = result.catch(() => undefined);
    return result;
  }

  /** Settle an ask with the GUI's answer; false if it already settled. */
  answer(
    requestId: string,
    answer: string,
    isCustomAnswer = false,
    answers?: QuizItemAnswer[],
  ): boolean {
    if (!this.pending.has(requestId)) {
      return false;
    }
    return this.service.answerQuestion(
      requestId,
      answer,
      isCustomAnswer,
      answers,
    );
  }

  /** Settle an ask as an error; false if it already settled. */
  cancel(requestId: string, reason?: string): boolean {
    const pending = this.pending.get(requestId);
    if (!pending) {
      return false;
    }
    this.pending.delete(requestId);
    if (pending.timer) {
      clearTimeout(pending.timer);
    }
    pending.reject(
      new Error(reason ?? "AskQuestion was cancelled before it was answered."),
    );
    this.onSettled?.(requestId);
    return true;
  }

  /**
   * Settle every outstanding ask, e.g. when the turn is interrupted:
   * the raised ask through `pending`, and queued asks through the
   * cancelled flag they check before raising.
   */
  cancelAll(reason?: string): void {
    this.cancelledReason ??=
      reason ?? "AskQuestion was cancelled before it was answered.";
    for (const requestId of [...this.pending.keys()]) {
      this.cancel(requestId, this.cancelledReason);
    }
  }

  private askOnce(
    questions: QuizQuestion[],
    toolCallId?: string,
  ): Promise<QuizAnswer> {
    return new Promise<QuizAnswer>((resolve, reject) => {
      // The service emits synchronously inside askQuestions, so the request
      // id is known before the GUI is told - a reply can never race ahead
      // of the pending entry it settles.
      let requestId = "";
      const capture = (event: QuestionRequestedEvent) => {
        requestId = event.requestId;
      };
      this.service.once("questionRequested", capture);
      const answered = this.service.askQuestions(questions);
      if (!requestId) {
        reject(new Error("AskQuestion could not be raised."));
        return;
      }

      const timer =
        this.timeoutMs > 0 && Number.isFinite(this.timeoutMs)
          ? setTimeout(() => {
              this.cancel(
                requestId,
                "AskQuestion timed out waiting for an answer. " +
                  "Proceed without it, or ask again if the answer matters.",
              );
            }, this.timeoutMs)
          : undefined;
      timer?.unref?.();
      this.pending.set(requestId, { reject, timer });

      answered.then(
        (answer) => {
          if (this.pending.delete(requestId)) {
            if (timer) {
              clearTimeout(timer);
            }
            resolve(answer);
            this.onSettled?.(requestId);
          }
        },
        (error: unknown) => {
          if (this.pending.delete(requestId)) {
            if (timer) {
              clearTimeout(timer);
            }
            reject(error instanceof Error ? error : new Error(String(error)));
            this.onSettled?.(requestId);
          }
        },
      );

      this.onRequest?.({ requestId, toolCallId, questions });
    });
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
  /** Settle AskQuestion asks raised through `onQuizRequest`. */
  quiz: HostQuiz;
}

/**
 * Runs one turn on the shared engine against this host's session, model and
 * permission state. Events leave through `options.emit`; approvals arrive
 * through `permissionManager.approveRequest/rejectRequest`; AskQuestion
 * asks leave as `question.requested` events on the same sink and settle
 * through `quiz.answer/cancel`, mirroring the permission round-trip.
 */
export function startVsCodeEngineTurn(
  options: VsCodeEngineHostOptions,
): VsCodeEngineTurn {
  const chatHistory = new HostChatHistory(options.session.history);
  const permissionManager = new ToolPermissionManager();

  // The host stamps every event the surface sees, engine- and quiz-raised
  // alike, so seq stays a total order for the turn even though the quiz
  // port raises its events outside the engine's own sequence.
  let seq = 0;
  let turnId = "";
  const emit = (event: AgentEvent): void => {
    seq += 1;
    options.emit({ ...event, seq });
  };
  const emitQuizEvent = (
    event:
      | {
          type: "question.requested";
          requestId: string;
          toolCallId?: string;
          question: string;
          options?: readonly string[];
          defaultAnswer?: string;
          questions: QuizQuestion[];
        }
      | { type: "question.answered"; requestId: string },
  ): void => {
    seq += 1;
    options.emit({
      ...event,
      sessionId: options.session.sessionId,
      turnId,
      seq,
      timestamp: Date.now(),
    } as AgentEvent);
  };
  const quiz = new HostQuiz(
    (request) => {
      const first = request.questions[0];
      emitQuizEvent({
        type: "question.requested",
        requestId: request.requestId,
        toolCallId: request.toolCallId,
        question: first?.question ?? "",
        options: first?.options,
        defaultAnswer: first?.defaultAnswer,
        questions: request.questions,
      });
    },
    options.quizTimeoutMs,
    (requestId) => emitQuizEvent({ type: "question.answered", requestId }),
  );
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
    emit,
    permissionManager,
    quiz,
    todoHistory: chatHistory,
    tools: (options.tools ?? VSCODE_ENGINE_TOOLS) as unknown as {
      name: string;
    }[],
    session: {
      sessionId: options.session.sessionId,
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
        onEvent: emit,
      }),
    ),
  );
  turnId = controller.turnId;

  const persist = options.persist;
  void controller.done
    .catch(() => undefined)
    .finally(() => {
      // No ask outlives its turn: settle any straggler instead of leaving
      // its timer (and the GUI card it raised) behind.
      quiz.cancelAll("AskQuestion was cancelled because the turn ended.");
      if (persist) {
        options.session.history = chatHistory.getHistory();
        persist(options.session);
      }
    });

  return { controller, permissionManager, chatHistory, quiz };
}
