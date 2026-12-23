import type { ModelConfig, ModelRole } from "@tnt/config-yaml";
import { constructLlmApi, type BaseLlmApi } from "@tnt/openai-adapters";
import type {
  ChatHistoryItem,
  ContextItemWithId,
  ILLM,
  ModelDescription,
  Session,
  SessionUsage,
  ToolCallState,
  ToolStatus,
} from "core";
import { DEFAULT_CHAT_SYSTEM_MESSAGE } from "core/llm/defaultSystemMessages";
import fs from "fs";
import { createHistoryItem } from "core/util/messageConversion";

import { collectSharedRuleSources } from "core/prompt/ruleSources";
import {
  basePromptText,
  buildSystemMessageSections,
  defaultEnvironmentSection,
  joinSystemMessageSections,
  type SystemMessageSection,
} from "core/prompt/systemMessage";
import type { EngineServices, QuizPort } from "../../../cli/src/engine/context";
import { runWithEngineServices } from "../../../cli/src/engine/context";
import {
  fireSessionStart,
  fireStop,
  fireUserPromptSubmit,
  takeSessionStartContext,
} from "../../../cli/src/hooks/fireHook";
import { HookService } from "../../../cli/src/hooks/HookService";
import type { AgentEvent } from "../../../cli/src/protocol/events";
import { classifyAutoAction } from "core/permissions/autoMode";
import {
  ACCEPT_EDITS_MODE_POLICIES,
  BYPASS_PERMISSIONS_POLICIES,
  DONT_ASK_MODE_POLICIES,
  PLAN_MODE_POLICIES,
  getDefaultToolPolicies,
} from "core/permissions/defaultPolicies";
import { PermissionEngine } from "core/permissions/engine";
import type { ToolPermissionManager } from "core/permissions/permissionManager";
import { SettingsRuleRepository } from "core/permissions/settingsRules";
import type { AdvisorSettings } from "core/advisor/advisorSelection";
import {
  isAbsolutePolicyMode,
  type PermissionMode,
  type ToolPermissionPolicy,
} from "core/permissions/types";
import { WorkspaceBoundary } from "core/permissions/workspacePath";
import { SettingsService } from "core/settings/service";
import { getTntGlobalPath } from "core/util/paths";
import {
  QuizService,
  type QuestionRequestedEvent,
  type QuizAnswer,
  type QuizItemAnswer,
  type QuizQuestion,
} from "../../../cli/src/services/QuizService";
import {
  requestHistory,
  startAgentTurn,
  type AgentTurnController,
} from "../../../cli/src/session/controller";
import { mcpJsonPaths } from "../../../cli/src/config/mcpConfig";
import { MCPService } from "../../../cli/src/services/MCPService";
import { advisorTool } from "../../../cli/src/tools/advisor";
import {
  applyPatchTool,
  parseApplyPatch,
} from "../../../cli/src/tools/applyPatch";
import { askQuestionTool } from "../../../cli/src/tools/askQuestion";
import { astSearchTool } from "../../../cli/src/tools/astSearch";
import { browserTool } from "../../../cli/src/tools/browser";
import { callHierarchyTool } from "../../../cli/src/tools/callHierarchy";
import { checkBackgroundJobTool } from "../../../cli/src/tools/checkBackgroundJob";
import { codebaseSearchTool } from "../../../cli/src/tools/codebaseSearch";
import { codeTool, isCodeModeEnabled } from "../../../cli/src/tools/codeMode";
import { completionTool } from "../../../cli/src/tools/completion";
import { computerTool } from "../../../cli/src/tools/computer";
import { definitionTool } from "../../../cli/src/tools/definition";
import { deleteFileTool } from "../../../cli/src/tools/deleteFile";
import { diagnosticsTool } from "../../../cli/src/tools/diagnostics";
import { documentSymbolTool } from "../../../cli/src/tools/documentSymbol";
import { editTool } from "../../../cli/src/tools/edit";
import { fetchTool } from "../../../cli/src/tools/fetch";
import { findSymbolTool } from "../../../cli/src/tools/findSymbol";
import { globFilesTool } from "../../../cli/src/tools/globFiles";
import { hoverTool } from "../../../cli/src/tools/hover";
import { importGraphTool } from "../../../cli/src/tools/importGraph";
import { listFilesTool } from "../../../cli/src/tools/listFiles";
import { mcpToolsFromConnections } from "../../../cli/src/tools/mcp";
import { multiEditTool } from "../../../cli/src/tools/multiEdit";
import { notebookEditTool } from "../../../cli/src/tools/notebookEdit";
import {
  enterPlanModeTool,
  exitPlanModeTool,
} from "../../../cli/src/tools/planMode";
import { readFileTool } from "../../../cli/src/tools/readFile";
import { referencesTool } from "../../../cli/src/tools/references";
import { runTerminalCommandTool } from "../../../cli/src/tools/runTerminalCommand";
import { searchCodeTool } from "../../../cli/src/tools/searchCode";
import { toolSearchTool } from "../../../cli/src/tools/selection/search";
import { todoTool } from "../../../cli/src/tools/todo";
import { skillsTool } from "../../../cli/src/tools/skills";
import { sortToolsByName } from "../../../cli/src/tools/stableOrder";
import {
  listSubagentsTool,
  subagentTool,
} from "../../../cli/src/tools/subagent";
import {
  sendMessageTool,
  taskOutputTool,
  taskStopTool,
} from "../../../cli/src/tools/subagentControls";
import { isBetaUploadArtifactToolEnabled } from "../../../cli/src/tools/toolsConfig";
import type { Tool as CliTool } from "../../../cli/src/tools/types";
import { uploadArtifactTool } from "../../../cli/src/tools/uploadArtifact";
import { runInWorkspaceScope } from "../../../cli/src/utils/workspaceScope";
import { viewDiffTool } from "../../../cli/src/tools/viewDiff";
import { webSearchTool } from "../../../cli/src/tools/webSearch";
import { writeChecklistTool } from "../../../cli/src/tools/writeChecklist";
import { writeFileTool } from "../../../cli/src/tools/writeFile";

/**
 * The built-in tools this host offers without resolving anything first:
 * the same surface the CLI registry composes, minus the team cluster
 * whose run state is process-global (SummonTeam, AssignTeamModel,
 * TaskCreate/Get/List/Update), and the platform-only tools (Exit and the
 * --id agent reports). The async factories (Skills, Subagent,
 * ListSubagents), the beta-gated UploadArtifact and the dynamic MCP tools
 * join in `resolveVsCodeEngineTools`.
 */
export const VSCODE_ENGINE_TOOLS: readonly CliTool[] = [
  advisorTool,
  readFileTool,
  writeFileTool,
  editTool,
  multiEditTool,
  applyPatchTool,
  globFilesTool,
  searchCodeTool,
  astSearchTool,
  listFilesTool,
  deleteFileTool,
  fetchTool,
  webSearchTool,
  runTerminalCommandTool,
  notebookEditTool,
  writeChecklistTool,
  viewDiffTool,
  browserTool,
  computerTool,
  enterPlanModeTool,
  exitPlanModeTool,
  codebaseSearchTool,
  checkBackgroundJobTool,
  definitionTool,
  diagnosticsTool,
  documentSymbolTool,
  findSymbolTool,
  hoverTool,
  completionTool,
  referencesTool,
  callHierarchyTool,
  importGraphTool,
  toolSearchTool,
  todoTool,
  askQuestionTool,
  taskOutputTool,
  taskStopTool,
  sendMessageTool,
];

/**
 * Code Mode (read-only pilot) joins the IDE tool table only on opt-in: the
 * IDE settings toggle, or the same switch the CLI honours
 * (`codeMode: true` in settings.json / TNT_CODE_MODE=1). Off by default;
 * when off the tool is not advertised at all. The script's inner read-only
 * set is the CLI's, unchanged.
 */
export function toolsForHost(
  codeModeOptIn?: boolean,
  base: readonly CliTool[] = VSCODE_ENGINE_TOOLS,
): readonly CliTool[] {
  return codeModeOptIn || isCodeModeEnabled() ? [...base, codeTool] : base;
}

export type EngineAgentMode = "agent" | "plan" | "chat";

export interface VsCodeEngineHostOptions {
  session: Session;
  model: ModelDescription;
  mode: PermissionMode;
  agentMode: EngineAgentMode;
  permissionEngine?: PermissionEngine;
  emit: (event: AgentEvent) => void;
  /** Unanswered AskQuestion timeout; defaults to DEFAULT_QUIZ_TIMEOUT_MS. */
  quizTimeoutMs?: number;
  persist?: (session: Session) => void;
  tools?: readonly CliTool[];
  /** Code Mode opt-in from IDE settings (default off). */
  codeMode?: boolean;
  toolPolicies?: Record<string, string>;
  toolGroups?: Record<string, string>;
  llmApi?: BaseLlmApi;
  /**
   * Every configured model with its declared roles, the way config.yaml
   * feeds the CLI. Role-scoped tools (the Advisor reviewer) pick their model
   * from this list; without it they fall back to the session model.
   */
  configuredModels?: readonly ModelDescription[];
  /**
   * The advisor section of unified settings. Unset reads the settings files
   * through core's settings service for each turn.
   */
  advisorSettings?: () => AdvisorSettings | undefined;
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

  /**
   * Records a composite tool's inner call on its parent state so the
   * persisted session keeps the expandable detail after the turn settles.
   * Display-only: child states never reach the model.
   */
  recordChildToolEvent(event: AgentEvent): void {
    if (
      event.type !== "tool.started" &&
      event.type !== "tool.finished" &&
      event.type !== "permission.requested" &&
      event.type !== "permission.resolved"
    ) {
      return;
    }
    if (event.type === "permission.resolved") {
      // A child prompt settled (approved, denied, timed out or aborted):
      // clear the pending marker on whichever child owns this request.
      for (let i = this.history.length - 1; i >= 0; i--) {
        for (const state of this.history[i].toolCallStates ?? []) {
          const child = state.childToolCallStates?.find(
            (candidate) => candidate.permissionRequestId === event.requestId,
          );
          if (child) {
            child.permissionRequestId = undefined;
            if (!event.approved && child.status === "generated") {
              child.status = "canceled";
            }
            return;
          }
        }
      }
      return;
    }
    const parentId = event.parentToolCallId;
    if (!parentId || !event.toolCallId) {
      return;
    }
    const item = this.findToolCallItem(parentId);
    const parent = item?.toolCallStates?.find(
      (candidate) => candidate.toolCallId === parentId,
    );
    if (!parent) {
      return;
    }
    const children = parent.childToolCallStates ?? [];
    let child = children.find(
      (candidate) => candidate.toolCallId === event.toolCallId,
    );
    if (!child) {
      const args =
        event.type === "permission.requested" ? event.toolArgs : event.args;
      child = {
        toolCallId: event.toolCallId,
        toolCall: {
          id: event.toolCallId,
          type: "function" as const,
          function: {
            name: event.toolName,
            arguments: JSON.stringify(args ?? {}),
          },
        },
        status: "generated" as ToolStatus,
        parsedArgs: args ?? {},
      } satisfies ToolCallState;
      children.push(child);
    }
    if (event.type === "tool.started") {
      child.status = "calling";
    } else if (event.type === "permission.requested") {
      child.status = "generated";
      child.policy = "allowedWithPermission";
      child.permissionRequestId = event.requestId;
      if (event.toolArgs && typeof event.toolArgs === "object") {
        child.parsedArgs = event.toolArgs;
      }
    } else {
      child.status = event.status;
      child.permissionRequestId = undefined;
      if (event.result !== undefined) {
        child.output = [
          {
            name: "Tool Result",
            description: "Tool execution result",
            content: event.result,
          },
        ];
      }
    }
    parent.childToolCallStates = children;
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

function finiteNumber(value: unknown): number {
  return typeof value === "number" && Number.isFinite(value) ? value : 0;
}

/**
 * Adds one model request to the session's cumulative usage, in the same
 * shape the CLI session manager maintains, so /cost reads real numbers on
 * this surface. The engine reports every request through the session
 * service's trackUsage; without a host implementation it falls back to the
 * CLI's process-wide session, which is not this conversation.
 */
export function accumulateSessionUsage(
  session: Session,
  cost: number,
  usage: unknown,
  kind: unknown,
  unpriced: boolean,
  meta: unknown,
): void {
  const raw = (usage ?? {}) as {
    promptTokens?: unknown;
    completionTokens?: unknown;
    promptTokensDetails?: {
      cachedTokens?: unknown;
      cacheWriteTokens?: unknown;
    };
  };
  const promptTokens = finiteNumber(raw.promptTokens);
  const completionTokens = finiteNumber(raw.completionTokens);
  const cachedTokens = finiteNumber(raw.promptTokensDetails?.cachedTokens);
  const cacheWriteTokens = finiteNumber(
    raw.promptTokensDetails?.cacheWriteTokens,
  );
  const metaRecord = (meta ?? {}) as {
    agentType?: unknown;
    sessionId?: unknown;
    systemPromptRewritten?: unknown;
  };

  const previous: SessionUsage = session.usage ?? {
    totalCost: 0,
    promptTokens: 0,
    completionTokens: 0,
    promptTokensDetails: { cachedTokens: 0, cacheWriteTokens: 0 },
  };
  const next: SessionUsage = {
    ...previous,
    totalCost: previous.totalCost + finiteNumber(cost),
    promptTokens: previous.promptTokens + promptTokens,
    completionTokens: previous.completionTokens + completionTokens,
    promptTokensDetails: {
      ...previous.promptTokensDetails,
      cachedTokens:
        (previous.promptTokensDetails?.cachedTokens ?? 0) + cachedTokens,
      cacheWriteTokens:
        (previous.promptTokensDetails?.cacheWriteTokens ?? 0) +
        cacheWriteTokens,
    },
  };
  if (unpriced) {
    next.unpricedRequests = (previous.unpricedRequests ?? 0) + 1;
  }
  if (promptTokens <= 0) {
    next.unreportedUsageRequests = (previous.unreportedUsageRequests ?? 0) + 1;
  } else {
    next.reportedUsageRequests = (previous.reportedUsageRequests ?? 0) + 1;
  }
  if (kind === "compaction") {
    const compaction = previous.compaction;
    next.compaction = {
      ...compaction,
      requests: (compaction?.requests ?? 0) + 1,
      inputTokens: (compaction?.inputTokens ?? 0) + promptTokens,
      outputTokens: (compaction?.outputTokens ?? 0) + completionTokens,
      cachedTokens: (compaction?.cachedTokens ?? 0) + cachedTokens,
      cacheWriteTokens: (compaction?.cacheWriteTokens ?? 0) + cacheWriteTokens,
      cost: (compaction?.cost ?? 0) + finiteNumber(cost),
    };
  } else if (!previous.coldStart) {
    next.coldStart = {
      inputTokens: promptTokens,
      cachedTokens,
      cacheWriteTokens,
    };
  }
  if (metaRecord.systemPromptRewritten) {
    next.systemPromptRewrites = (previous.systemPromptRewrites ?? 0) + 1;
  }
  const agentType =
    typeof metaRecord.agentType === "string" ? metaRecord.agentType : undefined;
  const agentSessionId =
    typeof metaRecord.sessionId === "string" ? metaRecord.sessionId : undefined;
  if (agentType !== undefined || agentSessionId !== undefined) {
    const rows = [...(previous.agentRows ?? [])];
    const index = rows.findIndex(
      (row) => row.agentType === agentType && row.sessionId === agentSessionId,
    );
    const row = index >= 0 ? rows[index] : undefined;
    const updated = {
      ...(agentType === undefined ? {} : { agentType }),
      ...(agentSessionId === undefined ? {} : { sessionId: agentSessionId }),
      cost: (row?.cost ?? 0) + finiteNumber(cost),
      promptTokens: (row?.promptTokens ?? 0) + promptTokens,
      completionTokens: (row?.completionTokens ?? 0) + completionTokens,
      rounds: (row?.rounds ?? 0) + 1,
    };
    if (index >= 0) {
      rows[index] = updated;
    } else {
      rows.push(updated);
    }
    next.agentRows = rows;
  }
  session.usage = next;
}

export function overlayPoliciesFor(
  toolPolicies?: Record<string, string>,
  toolGroups?: Record<string, string>,
  toolNames: readonly string[] = VSCODE_ENGINE_TOOLS.map((tool) => tool.name),
): ToolPermissionPolicy[] {
  const builtInOff = toolGroups?.["Built-In"] === "exclude";
  const overlay: ToolPermissionPolicy[] = [];
  for (const [tool, setting] of Object.entries(toolPolicies ?? {})) {
    if (builtInOff) continue;
    overlay.push({
      tool,
      permission:
        setting === "disabled"
          ? "exclude"
          : setting === "allowedWithoutPermission"
            ? "allow"
            : "ask",
    });
  }
  if (builtInOff) {
    for (const name of toolNames) {
      overlay.push({ tool: name, permission: "exclude" });
    }
  }
  return overlay;
}

export function policiesForMode(
  mode: PermissionMode,
  toolPolicies?: Record<string, string>,
  toolGroups?: Record<string, string>,
  toolNames: readonly string[] = VSCODE_ENGINE_TOOLS.map((tool) => tool.name),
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
    for (const name of new Set([...toolNames, codeTool.name])) {
      overrides.set(name, "exclude");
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
  const extra: ToolPermissionPolicy[] = [];
  for (const [tool, permission] of overrides) {
    if (!known.has(tool)) {
      extra.push({ tool, permission } as ToolPermissionPolicy);
    }
  }
  // First match wins, so a specific override must precede a wildcard row
  // (bypass mode is only a wildcard) or it would never be reached.
  const wildcard = merged.findIndex((policy) => policy.tool === "*");
  if (wildcard === -1) {
    return [...merged, ...extra];
  }
  return [...merged.slice(0, wildcard), ...extra, ...merged.slice(wildcard)];
}

/**
 * Create the per-session permission engine: settings rules through the
 * shared repository (so GUI approvals and CLI rules are one list), the
 * GUI tool catalog for dynamic evaluation, and a workspace boundary
 * rooted at this session's folder.
 */
export function createVsCodePermissionEngine(options: {
  sessionId: string;
  mode: PermissionMode;
  workspaceRoot?: string;
  toolPolicies?: Record<string, string>;
  toolGroups?: Record<string, string>;
  tools?: readonly CliTool[];
}): PermissionEngine {
  const workspaceRoot = options.workspaceRoot ?? process.cwd();
  const boundary = new WorkspaceBoundary(workspaceRoot);
  const tools = options.tools ?? VSCODE_ENGINE_TOOLS;
  const globalDir = getTntGlobalPath();
  return new PermissionEngine({
    mode: options.mode,
    sessionId: options.sessionId,
    boundary,
    ruleRepository: new SettingsRuleRepository({
      service: new SettingsService({ globalDir, cwd: workspaceRoot }),
      globalDir,
    }),
    overlayPolicies: overlayPoliciesFor(
      options.toolPolicies,
      options.toolGroups,
      tools.map((tool) => tool.name),
    ),
    checkContext: {
      boundary,
      // ApplyPatch rules and workspace bounds judge the files inside
      // the patch text; without an extractor they were dead rules on
      // this surface.
      patchPaths: (patch) => {
        try {
          return parseApplyPatch(patch).map((file) => file.path);
        } catch {
          return [];
        }
      },
      catalog: (toolName) => {
        const tool = tools.find((t) => t.name === toolName);
        if (!tool) return undefined;
        return {
          readonly: tool.readonly,
          evaluateToolCallPolicy: tool.evaluateToolCallPolicy
            ? (basePolicy, args) =>
                tool.evaluateToolCallPolicy!(basePolicy as any, args) as any
            : undefined,
        };
      },
    },
  });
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
  const sections = await runInWorkspaceScope(root, async () =>
    buildSystemMessageSections({
      mode: options.mode,
      profile: options.agentMode === "plan" ? "plan" : undefined,
      baseText: basePromptText(false),
      environmentText: defaultEnvironmentSection(root),
      ruleSources: await collectSharedRuleSources({ cwd: root }),
    }),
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
    roles: model.roles ?? ["chat"],
    defaultCompletionOptions: {
      maxTokens: model.completionOptions?.maxTokens,
      contextLength: model.contextLength,
    },
    requestOptions: model.requestOptions,
  } as ModelConfig;
}

/**
 * The configured models the host engine carries, each once and with its
 * declared roles, so shared role lookup sees the same table the CLI reads
 * from config.yaml. The same LLM instance sits in every role bucket it
 * belongs to, so object identity is the dedupe key.
 */
export function configuredModelDescriptions(
  modelsByRole: Readonly<Partial<Record<ModelRole, readonly ILLM[]>>>,
): ModelDescription[] {
  const seen = new Set<ILLM>();
  const descriptions: ModelDescription[] = [];
  for (const roleModels of Object.values(modelsByRole)) {
    for (const llm of roleModels ?? []) {
      if (seen.has(llm)) continue;
      seen.add(llm);
      descriptions.push({
        title: llm.title ?? llm.model,
        provider: llm.providerName,
        underlyingProviderName: llm.underlyingProviderName,
        model: llm.model,
        apiKey: llm.apiKey,
        apiBase: llm.apiBase,
        roles: llm.roles,
        contextLength: llm.knownContextLength,
        completionOptions: llm.completionOptions,
        requestOptions: llm.requestOptions,
        baseAgentSystemMessage: llm.baseAgentSystemMessage,
        basePlanSystemMessage: llm.basePlanSystemMessage,
        baseChatSystemMessage: llm.baseChatSystemMessage,
      });
    }
  }
  return descriptions;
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
  permissionEngine: PermissionEngine;
  chatHistory: HostChatHistory;
  /** Settle AskQuestion asks raised through the quiz port. */
  quiz: HostQuiz;
  /** The permission mode as it stands now; plan tools can move it mid-turn. */
  currentMode(): PermissionMode;
}

/**
 * Per-workspace host services. Hooks and MCP servers are workspace-scoped
 * and expensive to start, so one instance serves every session in the
 * workspace for the life of the extension host, the way one CLI process
 * serves its session. Keyed by root so two folders never share config.
 */
const hookServicesByWorkspace = new Map<string, Promise<HookService>>();
const mcpServicesByWorkspace = new Map<
  string,
  { fingerprint: string; pending: Promise<MCPService> }
>();
const sessionsStarted = new Set<string>();

function hookServiceFor(workspaceRoot: string): Promise<HookService> {
  let pending = hookServicesByWorkspace.get(workspaceRoot);
  if (!pending) {
    pending = (async () => {
      const service = new HookService();
      await runInWorkspaceScope(workspaceRoot, () =>
        service.initialize(workspaceRoot),
      );
      return service;
    })();
    hookServicesByWorkspace.set(workspaceRoot, pending);
  }
  return pending;
}

/** The mcp.json files' identity, so an edit reconnects on the next turn. */
function mcpConfigFingerprint(workspaceRoot: string): string {
  return mcpJsonPaths(workspaceRoot)
    .map((file) => {
      try {
        const stat = fs.statSync(file);
        return `${file}:${stat.mtimeMs}:${stat.size}`;
      } catch {
        return `${file}:absent`;
      }
    })
    .join("|");
}

function mcpServiceFor(workspaceRoot: string): Promise<MCPService> {
  const fingerprint = mcpConfigFingerprint(workspaceRoot);
  const cached = mcpServicesByWorkspace.get(workspaceRoot);
  if (cached && cached.fingerprint === fingerprint) {
    return cached.pending;
  }
  const pending = (async () => {
    const service = new MCPService();
    // hasAgentFile=true is the "wait for connections" switch without the
    // headless failure throw: a turn's tool list must be settled before
    // the request is built, and a server that failed to connect simply
    // contributes no tools, as in the interactive CLI.
    await runInWorkspaceScope(workspaceRoot, () =>
      service.initialize({} as never, true, false),
    );
    return service;
  })();
  mcpServicesByWorkspace.set(workspaceRoot, { fingerprint, pending });
  return pending;
}

/**
 * The full tool table for one turn: the static built-ins plus the async
 * factories (Skills lists what is installed, the delegation tools list the
 * agents), the beta-gated artifact tool under the same switch the CLI
 * uses, and whatever MCP servers are connected in this workspace. Sorted
 * by name, as the CLI registry sorts, so the request prefix is stable.
 */
type HostModelState = {
  llmApi: BaseLlmApi;
  model: ModelConfig;
  assistant: { models?: (ModelConfig | null | undefined)[] } | null;
};

export async function resolveVsCodeEngineTools(options: {
  workspaceRoot: string;
  modelState: HostModelState;
  mcpService?: MCPService;
}): Promise<CliTool[]> {
  const tools: CliTool[] = [...VSCODE_ENGINE_TOOLS];
  const [skills, subagent, listSubagents] = await runInWorkspaceScope(
    options.workspaceRoot,
    () =>
      Promise.all([
        skillsTool(),
        subagentTool(options.modelState as never),
        listSubagentsTool(options.modelState as never),
      ]),
  );
  tools.push(skills, subagent, listSubagents);
  if (isBetaUploadArtifactToolEnabled()) {
    tools.push(uploadArtifactTool);
  }
  if (options.mcpService) {
    tools.push(
      ...mcpToolsFromConnections(
        options.mcpService.getState().connections as never,
      ),
    );
  }
  return sortToolsByName(tools);
}

function lastUserText(history: ChatHistoryItem[]): string {
  for (let i = history.length - 1; i >= 0; i--) {
    const message = history[i]?.message;
    if (message?.role !== "user") {
      continue;
    }
    if (typeof message.content === "string") {
      return message.content;
    }
    return message.content
      .filter((part) => part.type === "text")
      .map((part) => part.text)
      .join("\n");
  }
  return "";
}

/**
 * The history the model is served: hook notes lead the last user message,
 * while the transcript keeps what the user typed.
 */
function servedHistory(
  chatHistory: HostChatHistory,
  hookNotes: string[],
): ChatHistoryItem[] {
  const history = chatHistory.getHistoryForLLM();
  if (hookNotes.length === 0) {
    return history;
  }
  for (let i = history.length - 1; i >= 0; i--) {
    const item = history[i];
    if (
      item?.message.role === "user" &&
      typeof item.message.content === "string"
    ) {
      history[i] = {
        ...item,
        message: {
          ...item.message,
          content: `${hookNotes.join("\n\n")}\n\n${item.message.content}`,
        },
      };
      break;
    }
  }
  return history;
}

interface HostEngine {
  services: EngineServices;
  chatHistory: HostChatHistory;
  permissionManager: ToolPermissionManager;
  permissionEngine: PermissionEngine;
  quiz: HostQuiz;
  modelConfig: ModelConfig;
  llmApi: BaseLlmApi;
  workspaceRoot: string;
  hookService?: HookService;
  currentMode(): PermissionMode;
}

/** The advisor section of the unified settings for this workspace. */
function loadAdvisorSettings(
  workspaceRoot: string,
): AdvisorSettings | undefined {
  try {
    return new SettingsService({
      globalDir: getTntGlobalPath(),
      cwd: workspaceRoot,
    }).load().settings.advisor;
  } catch {
    return undefined;
  }
}

/**
 * The service set one hosted operation runs against. A turn and a manual
 * compaction build the same set, so both read the same session, model,
 * permission and prompt state the shared engine expects. Async because the
 * tool table, hooks and MCP connections resolve before the request is built,
 * as they do at CLI startup.
 */
async function createHostEngine(
  options: VsCodeEngineHostOptions,
): Promise<HostEngine> {
  const chatHistory = new HostChatHistory(options.session.history);
  const modelConfig = modelConfigFor(options.model);
  const llmApi = options.llmApi ?? llmApiFor(options.model);
  const workspaceRoot = options.workspaceRoot ?? process.cwd();
  const configuredModels = options.configuredModels ?? [];
  const modelState: HostModelState = {
    llmApi,
    model: modelConfig,
    assistant:
      configuredModels.length > 0
        ? { models: configuredModels.map(modelConfigFor) }
        : null,
  };

  // The host stamps every event the surface sees, engine- and quiz-raised
  // alike, so seq stays a total order for the turn even though the quiz
  // port raises its events outside the engine's own sequence.
  let seq = 0;
  let turnId = "turn-pending";
  const emit = (event: AgentEvent): void => {
    if (event.turnId) turnId = event.turnId;
    seq += 1;
    chatHistory.recordChildToolEvent(event);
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
    emit({
      ...event,
      sessionId: options.session.sessionId,
      turnId,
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
  const [hookService, mcpService] = await Promise.all([
    hookServiceFor(workspaceRoot).catch(() => undefined),
    mcpServiceFor(workspaceRoot).catch(() => undefined),
  ]);
  const resolvedTools =
    options.tools ??
    (await resolveVsCodeEngineTools({
      workspaceRoot,
      modelState,
      mcpService,
    }));
  const tools =
    options.tools !== undefined
      ? resolvedTools
      : toolsForHost(options.codeMode, resolvedTools);
  const toolNames = tools.map((tool) => tool.name);

  const permissionEngine =
    options.permissionEngine ??
    createVsCodePermissionEngine({
      sessionId: options.session.sessionId,
      mode: options.mode,
      workspaceRoot,
      toolPolicies: options.toolPolicies,
      toolGroups: options.toolGroups,
      tools,
    });
  // Turn-start overlay sync; a mid-turn setMode switchMode()s the same
  // engine, so later tool calls are judged under the new mode. The engine's
  // mode is authoritative for an existing session: tool-driven switches
  // (EnterPlanMode/ExitPlanMode) must not be undone by a stale webview mode
  // on the next turn. The caller reports the current mode back to the GUI.
  permissionEngine.setOverlayPolicies(
    overlayPoliciesFor(options.toolPolicies, options.toolGroups, toolNames),
  );
  permissionEngine.reload();
  permissionEngine.setClassifier((context) =>
    classifyAutoAction({
      ...context,
      llmApi: llmApi as any,
      model: modelConfig as any,
    }),
  );
  const permissionManager = permissionEngine.manager;

  let sectionsPromise: Promise<SystemMessageSection[]> | undefined;
  const loadSystemMessageSections = () =>
    (sectionsPromise ??= systemMessageSectionsFor({
      ...options,
      mode: permissionEngine.currentMode,
    }));

  let generation = 0;

  const services: EngineServices = {
    chatHistory,
    toolPermissions: {
      isHeadless: () => false,
      getState: () => permissionEngine.state,
      getCurrentMode: () => permissionEngine.currentMode,
      switchMode: (next) => {
        permissionEngine.switchMode(next);
        sectionsPromise = undefined;
      },
    },
    systemMessage: {
      getSystemMessage: async () =>
        joinSystemMessageSections(await loadSystemMessageSections()),
      getSystemMessageSections: async () => await loadSystemMessageSections(),
    },
    model: {
      getState: () => modelState as never,
    },
    advisorSettings:
      options.advisorSettings ?? (() => loadAdvisorSettings(workspaceRoot)),
    emit,
    permissionManager,
    quiz,
    todoHistory: chatHistory,
    permissionEngine,
    // The webview renders mid-run permission prompts (including a Code
    // script's inner calls) and answers through permissionManager.
    interactivePermissions: true,
    hooks: hookService
      ? {
          isReady: () => hookService.isReady(),
          fireEvent: (input, signal) => hookService.fireEvent(input, signal),
          commonFields: () => ({
            session_id: options.session.sessionId,
            // The host session has no transcript file; hooks that audit a
            // transcript read the CLI store for delegated runs instead.
            transcript_path: "",
            cwd: workspaceRoot,
            permission_mode: permissionEngine.currentMode,
          }),
        }
      : undefined,
    mcp: mcpService
      ? {
          runTool: (name, args, serverName, signal) =>
            mcpService.runTool(name, args, serverName, signal),
        }
      : undefined,
    tools: tools as unknown as { name: string }[],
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
      trackUsage: (cost, usage, requestKind, unpriced, meta) => {
        accumulateSessionUsage(
          options.session,
          cost,
          usage,
          requestKind,
          unpriced,
          meta,
        );
      },
    },
  };

  return {
    services,
    chatHistory,
    permissionManager,
    permissionEngine,
    quiz,
    modelConfig,
    llmApi,
    workspaceRoot,
    hookService,
    currentMode: () => permissionEngine.currentMode,
  };
}

/**
 * Runs one turn on the shared engine against this host's session, model and
 * permission state. Events leave through `options.emit`; approvals arrive
 * through `permissionManager.approveRequest/rejectRequest`. Async because
 * the tool table, hooks and MCP connections resolve before the request is
 * built, as they do at CLI startup.
 */
export async function startVsCodeEngineTurn(
  options: VsCodeEngineHostOptions,
): Promise<VsCodeEngineTurn> {
  const host = await createHostEngine(options);
  const {
    chatHistory,
    permissionManager,
    permissionEngine,
    quiz,
    modelConfig,
    llmApi,
    workspaceRoot,
    hookService,
    services,
  } = host;

  let hookNotes: string[] = [];
  const runHookLifecycle = async (): Promise<string | undefined> => {
    if (!hookService?.isReady()) {
      return undefined;
    }
    // Pick up settings edits between turns, as the CLI's watcher does.
    await hookService.reloadConfig().catch(() => undefined);
    const notes: string[] = [];
    if (!sessionsStarted.has(options.session.sessionId)) {
      sessionsStarted.add(options.session.sessionId);
      const source = options.session.history.length > 1 ? "resume" : "startup";
      const started = await fireSessionStart(source, modelConfig.model).catch(
        () => undefined,
      );
      // Taken immediately so the module-level pending note cannot leak
      // into another session's first prompt.
      takeSessionStartContext();
      if (started?.additionalContext) {
        notes.push(started.additionalContext);
      }
    }
    const prompt = lastUserText(chatHistory.getHistory());
    const promptHook = await fireUserPromptSubmit(prompt).catch(
      () => undefined,
    );
    if (promptHook?.blocked) {
      return promptHook.blockReason ?? "Prompt blocked by a hook.";
    }
    if (promptHook?.additionalContext) {
      notes.push(promptHook.additionalContext);
    }
    hookNotes = notes;
    return undefined;
  };

  const blockedReason = await runInWorkspaceScope(workspaceRoot, () =>
    runWithEngineServices(services, runHookLifecycle),
  );

  const finishTurn = (text: string) => {
    if (hookService?.isReady()) {
      void runInWorkspaceScope(workspaceRoot, () =>
        runWithEngineServices(services, () => fireStop(text)),
      ).catch(() => undefined);
    }
    const persist = options.persist;
    if (persist) {
      options.session.history = chatHistory.getHistory();
      persist(options.session);
    }
  };

  if (blockedReason !== undefined) {
    chatHistory.addAssistantMessage(blockedReason);
    services.emit?.({
      type: "notice",
      message: blockedReason,
      sessionId: options.session.sessionId,
      turnId: "hook-blocked",
      seq: 0,
      timestamp: Date.now(),
    } as AgentEvent);
    const controller: AgentTurnController = {
      sessionId: options.session.sessionId,
      turnId: "hook-blocked",
      abortController: new AbortController(),
      done: Promise.resolve(blockedReason),
      interrupt: () => undefined,
    };
    finishTurn(blockedReason);
    return {
      controller,
      permissionManager,
      permissionEngine,
      chatHistory,
      quiz,
      currentMode: () => permissionEngine.currentMode,
    };
  }

  const controller = runInWorkspaceScope(workspaceRoot, () =>
    runWithEngineServices(services, () =>
      startAgentTurn({
        sessionId: options.session.sessionId,
        chatHistory: requestHistory(servedHistory(chatHistory, hookNotes)),
        model: modelConfig,
        llmApi,
        runOverrides: {
          isHeadless: false,
          mode: permissionEngine.currentMode,
        },
        // No onEvent: the services emit port already carries every event,
        // and passing both would deliver each one twice.
      }),
    ),
  );
  void controller.done
    .then((text) => finishTurn(text))
    .catch(() => finishTurn(""))
    .finally(() => {
      // No ask outlives its turn: settle any straggler instead of leaving
      // its timer (and the GUI card it raised) behind.
      quiz.cancelAll("AskQuestion was cancelled because the turn ended.");
    });

  return {
    controller,
    permissionManager,
    permissionEngine,
    chatHistory,
    quiz,
    currentMode: () => permissionEngine.currentMode,
  };
}

export interface VsCodeManualCompactionResult {
  /** The history to persist: compacted prefix plus everything after it. */
  history: ChatHistoryItem[];
  compactionIndex: number;
  /** The summary did not shrink the history, so the original was kept. */
  abandoned?: boolean;
}

/**
 * Manual compaction on the shared engine: the same summarizer, retain
 * budget and summary checkpoint the engine's automatic compaction uses, run
 * against this host's session and model. `index` bounds the compacted
 * prefix; messages after it are kept verbatim. `instructions` are appended to
 * the summarizer prompt (`/compact <instructions>`). The caller persists
 * `result.history`; an aborted signal rejects and nothing is written.
 */
export async function compactVsCodeEngineHistory(
  options: VsCodeEngineHostOptions & {
    index?: number;
    instructions?: string;
    abortController?: AbortController;
  },
): Promise<VsCodeManualCompactionResult> {
  const host = await createHostEngine(options);
  const fullHistory = options.session.history;
  const end =
    options.index === undefined
      ? fullHistory.length
      : Math.min(Math.max(options.index + 1, 0), fullHistory.length);
  const prefix = fullHistory.slice(0, end);
  const suffix = fullHistory.slice(end);

  const { compactChatHistory } =
    await import("../../../cli/src/compaction/index");
  const { summarizeWithEngine } =
    await import("../../../cli/src/stream/summarizeWithEngine");

  const result = await runInWorkspaceScope(host.workspaceRoot, () =>
    runWithEngineServices(host.services, () =>
      compactChatHistory(prefix, host.modelConfig, host.llmApi, {
        abortController: options.abortController,
        instructions: options.instructions,
        summarize: summarizeWithEngine,
      }),
    ),
  );

  return {
    history: [...result.compactedHistory, ...suffix],
    compactionIndex: result.compactionIndex,
    ...(result.abandoned ? { abandoned: true } : {}),
  };
}
