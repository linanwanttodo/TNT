/* eslint-disable max-lines, max-statements -- the dispatch lifecycle keeps start, failure and cancellation in one ordered flow */
import type { ChatHistoryItem, Session, ToolStatus } from "core";
import {
  type AgentEvent,
  type AgentEventInput,
} from "core/protocol/agentEvents.js";
import type { SubagentRestriction } from "core/team/restrictions.js";
import { createHistoryItem } from "core/util/messageConversion.js";
import {
  runInWorkspaceScope,
  workspaceRoot as currentWorkspaceRoot,
} from "core/util/workspaceScope.js";

import {
  engineServices,
  hasEngineServices,
  runWithEngineServices,
  type EngineServices,
} from "../engine/context.js";
import {
  fireSubagentStart,
  fireSubagentStop,
  fireTeammateIdle,
} from "../hooks/fireHook.js";
import { t } from "../i18n/index.js";
import { PLAN_MODE_POLICIES } from "../permissions/defaultPolicies.js";
import type { PermissionMode } from "../permissions/types.js";
import { publishAgentEvent } from "../protocol/eventBus.js";
import { ROOT_REALM, realmTree, type RealmId } from "../realm/realmTree.js";
import { services } from "../services/index.js";
import { ModelServiceState } from "../services/types.js";
import { runAgentTurn } from "../session/controller.js";
import {
  currentSessionId,
  finishTeamMemberRun,
  getCurrentSession,
  getCurrentTeamRunMember,
  getSessionActiveTeam,
  saveSubagentSession,
  startTeamMemberRun,
  updateSubagentSession,
} from "../session/index.js";
import { loadTeams, type TeamDefinition } from "../team/loader.js";
import { escapeEvents } from "../utils/cli.js";
import { loadMarkdownSkills } from "../utils/loadMarkdownSkills.js";
import { logger } from "../utils/logger.js";

import {
  recordSessionSubagentUsage,
  type SubagentUsageReport,
} from "./budget.js";
import {
  canDelegate,
  DEFAULT_MAX_SUBAGENT_DEPTH,
  delegationDepthOf,
  resolveChildDepth,
} from "./depth.js";
import {
  acquireGlobalSlotForDispatch,
  applyPowerPolicyBeforeDispatch,
  currentDispatchScope,
  runInDispatchScope,
} from "./dispatchScope.js";
import { resolveDispatchableAgent } from "./get-agents.js";
import {
  noteSubagentRunFinished,
  noteSubagentRunSession,
  noteSubagentRunStarted,
} from "./liveRuns.js";
import {
  acquireTeamMemberSlot,
  releaseSubagentSlot,
  releaseTeamMemberSlot,
} from "./memberLimiter.js";
import { createChildContext, type AgentRunContext } from "./runContext.js";
import type { SubagentRun } from "./runtime/spawner.js";
import { type SubAgentVerdict, parseVerdict } from "./verdict.js";
import { cleanupSubagentWorktree, createSubagentWorktree } from "./worktree.js";

/**
 * A team member gets a wall-clock budget because a lead may dispatch several
 * in parallel and a hung member would otherwise hold the lead open forever.
 * Fifteen minutes is long enough for a real implement-and-test cycle and short
 * enough that a stuck provider surfaces in the same conversation.
 */
export const DEFAULT_TEAM_MEMBER_TIMEOUT_MS = 15 * 60 * 1000;

/**
 * The chat-history port for a hosted child run: the same array the executor
 * persists as the child transcript, so engine appends land in the child
 * history and never in the parent host's. Mirrors the observable behaviour
 * of the CLI service (tool-call states ride on the assistant item) without
 * its transcript staging.
 */
class ChildChatHistory {
  constructor(private history: ChatHistoryItem[]) {}

  isReady(): boolean {
    return true;
  }

  getHistory(): ChatHistoryItem[] {
    return [...this.history];
  }

  getHistoryForLLM(): ChatHistoryItem[] {
    return this.getHistory();
  }

  addUserMessage(
    content: ChatHistoryItem["message"]["content"],
    contextItems: ChatHistoryItem["contextItems"] = [],
  ): ChatHistoryItem {
    const item = createHistoryItem({ role: "user", content }, contextItems);
    this.history.push(item);
    return item;
  }

  addAssistantMessage(
    content: string,
    toolCalls?: any[],
    usage?: any,
    reasoning?: string,
  ): ChatHistoryItem {
    const message: Record<string, unknown> = { role: "assistant", content };
    if (toolCalls && toolCalls.length > 0) {
      message.toolCalls = toolCalls;
    }
    if (usage) {
      message.usage = usage;
    }
    const toolCallStates = toolCalls?.map((tc) => {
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
        parsedArgs = tc.arguments;
      } else {
        try {
          parsedArgs = JSON.parse(rawArgStr);
        } catch {
          parsedArgs = {};
        }
      }
      return {
        toolCallId: tc.id,
        toolCall: {
          id: tc.id,
          type: "function" as const,
          function: {
            name: tc.function?.name ?? tc.name ?? "",
            arguments: rawArgStr,
          },
        },
        status: "generated" as ToolStatus,
        parsedArgs,
      };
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
    this.history.splice(0, this.history.length, ...history);
  }

  addToolResult(
    toolCallId: string,
    result: string,
    status: ToolStatus = "done",
  ): void {
    const state = this.findToolCallState(toolCallId);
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
    const state = this.findToolCallState(toolCallId);
    if (state) {
      state.status = status;
    }
  }

  private findToolCallState(toolCallId: string) {
    for (let i = this.history.length - 1; i >= 0; i--) {
      const state = this.history[i].toolCallStates?.find(
        (candidate) => candidate.toolCallId === toolCallId,
      );
      if (state) return state;
    }
    return undefined;
  }
}

/**
 * The service set a hosted child run executes against. Everything the child
 * shares with the parent (tools, hooks, MCP, the approval prompter) is the
 * parent's; everything that names a conversation (history, model, system
 * message, session, permission mode) is the child's own, so a dispatch
 * cannot append to the parent's transcript or move its mode. Child turn
 * events stay in the child except the ones the host must answer
 * (permission and question requests); lifecycle reaches the host through
 * the subagent.* events the executor publishes itself.
 */
function parentConversationId(parent: EngineServices): string | undefined {
  const hosted = parent.session?.conversationId ?? parent.session?.sessionId;
  if (hosted) return hosted;
  try {
    return currentSessionId();
  } catch {
    return undefined;
  }
}

function childEngineServices(options: {
  parent: EngineServices;
  agent: ModelServiceState;
  chatHistory: ChatHistoryItem[];
  systemMessage: string;
  childSessionId: string;
  permissions: AgentRunContext["permissions"];
  mode: PermissionMode;
}): EngineServices {
  const { parent } = options;
  let mode = options.mode;
  let generation = 0;
  const childHistory = new ChildChatHistory(options.chatHistory);
  return {
    ...parent,
    chatHistory: childHistory,
    toolPermissions: {
      isHeadless: () => true,
      getCurrentMode: () => mode,
      getState: () =>
        ({
          permissions:
            mode === "plan"
              ? { policies: PLAN_MODE_POLICIES }
              : options.permissions,
          currentMode: mode,
          isHeadless: true,
          modePolicyCount: 0,
        }) as ReturnType<EngineServices["toolPermissions"]["getState"]>,
      switchMode: (next) => {
        mode = next;
      },
    },
    systemMessage: {
      getSystemMessage: async () => options.systemMessage,
      getSystemMessageSections: async () => [
        { name: "system", text: options.systemMessage, volatile: false },
      ],
    },
    model: { getState: () => options.agent },
    emit: parent.emit
      ? (event) => {
          if (
            event.type === "permission.requested" ||
            event.type === "question.requested" ||
            event.type === "question.answered"
          ) {
            parent.emit!(event);
          }
        }
      : undefined,
    session: {
      sessionId: options.childSessionId,
      // A delegated run answers for the conversation that spawned it: the
      // human's session approvals and the audit trail stay with that
      // conversation, not with the child's own transcript file.
      conversationId: parentConversationId(options.parent),
      promptCacheKey: () => options.childSessionId,
      current: () => ({ history: childHistory.getHistory() }),
      historyGeneration: () => generation,
      replaceHistoryIfGeneration: (expected, next) => {
        if (expected !== generation) return false;
        generation += 1;
        childHistory.setHistory(next);
        return true;
      },
    },
  };
}

const MAX_TEAMMATE_IDLE_BLOCKS = 3;
let dispatchSequence = 0;

export function teamMemberTimeoutMs(): number {
  const raw = process.env.TNT_TEAM_MEMBER_TIMEOUT_MS;
  const parsed = raw === undefined || raw.trim() === "" ? NaN : Number(raw);
  return Number.isFinite(parsed) && parsed > 0
    ? parsed
    : DEFAULT_TEAM_MEMBER_TIMEOUT_MS;
}

/**
 * Options for executing a subagent
 */
export interface SubAgentExecutionOptions {
  agent: ModelServiceState;
  prompt: string;
  parentSessionId: string;
  abortController: AbortController;
  onOutputUpdate?: (output: string) => void;
  /**
   * Run context for the parent. When omitted, the enclosing delegated run's
   * context is used if there is one, so a dispatched member inherits the
   * lead's depth instead of looking like a fresh top-level dispatch.
   */
  parentContext?: AgentRunContext;
  maxDelegationDepth?: number;
  /** Test seam for the per-member wall-clock budget. */
  memberTimeoutMs?: number;
  /** Existing child session to resume instead of creating a new transcript. */
  childSessionId?: string;
  /** Full child history for a resumed or asynchronously steered run. */
  initialHistory?: ChatHistoryItem[];
  /** Live run handle used by parent/child messaging and cancellation. */
  runtime?: SubagentRun;
  /** Realm already allocated by the asynchronous runtime, when present. */
  realmId?: RealmId;
  /** Persist a running transcript without rewriting it on every token. */
  onHistoryUpdate?: (history: ChatHistoryItem[]) => void;
  /** Maximum model/tool rounds for this delegated run. */
  maxTurns?: number;
  /** Agent-definition tool allowlist. */
  allowedTools?: readonly string[];
  /** Agent-definition permission mode override. */
  permissionMode?: PermissionMode;
  /**
   * Caller-imposed restriction, for dispatches whose agent name resolves to
   * no definition (peer replicas run under generated names). Combined with
   * the definition's own restriction by taking the narrower of the two, so
   * a caller can only ever tighten what the definition already allows.
   */
  restriction?: SubagentRestriction;
  /** Caller-imposed denied tools, merged with the definition's own list. */
  deniedTools?: readonly string[];
  /** Skills whose full content is preloaded into the child context. */
  skills?: readonly string[];
  /** Create an isolated git worktree for this run. */
  isolation?: "worktree";
  /** Existing isolated root, when the caller owns its lifecycle. */
  workspaceRoot?: string;
}

/**
 * Result from executing a subagent
 */
export type { SubagentUsageReport };

export interface SubAgentResult {
  success: boolean;
  response: string;
  error?: string;
  /**
   * What the child session has spent in total (recorded ledger cost where
   * available, estimated otherwise), for the host's budget accounting.
   * Cumulative for the child session, so a resumed child's report includes
   * its earlier rounds; `createBudgetTracker` accounts the difference.
   * Absent when the dispatch never produced a child session.
   */
  usage?: SubagentUsageReport;
  /**
   * Set when the agent's report ends in a verdict line, which is how a
   * delegated check reports its finding without the caller re-reading prose.
   */
  verdict?: SubAgentVerdict;
  /**
   * The child session this dispatch ran in, where its full process lives.
   * Hosts that file a report against a member (the meeting room) need the
   * handle; the usage ledger's per-agent rows are keyed by it too.
   */
  childSessionId?: string;
}

/**
 * Build system message for the agent
 */
async function buildAgentSystemMessage(
  agent: ModelServiceState,
  mode: string,
  dispatchablePrompt?: string,
  skills?: readonly string[],
): Promise<string> {
  const baseMessage = hasEngineServices()
    ? await engineServices().systemMessage.getSystemMessage(mode as any)
    : services.systemMessage
      ? await services.systemMessage.getSystemMessage(mode as any)
      : "";

  // A configured model agent carries its prompt on the entry itself; a team
  // member or a plugin agent has none there - the dispatch chain resolved
  // their persona instead.
  const agentPrompt =
    agent.model?.chatOptions?.baseSystemMessage || dispatchablePrompt || "";

  const parts = [baseMessage, agentPrompt].filter(Boolean);
  if (skills?.length) {
    const { skills: available } = await loadMarkdownSkills();
    const preloaded = skills.flatMap((name) => {
      const skill = available.find(
        (candidate) => candidate.name === name && candidate.enabled !== false,
      );
      return skill
        ? [
            `<skill_name>${skill.name}</skill_name>\n<skill_content>${skill.content}</skill_content>`,
          ]
        : [];
    });
    if (preloaded.length > 0) {
      parts.push(
        `<preloaded_skills>\n${preloaded.join("\n\n")}\n</preloaded_skills>`,
      );
    }
  }
  return parts.join("\n\n");
}

/** The model id the dispatch actually runs on, for the run ledger. */
function resolvedModelLabel(agent: ModelServiceState): string | undefined {
  return agent.model?.model ?? agent.model?.name;
}

function resolveParentAndDepth(
  options: SubAgentExecutionOptions,
  ambient: ReturnType<typeof currentDispatchScope>,
  abortController: AbortController,
): { resolvedParent: AgentRunContext; maxDelegationDepth: number } {
  const maxDelegationDepth =
    options.maxDelegationDepth ??
    ambient?.maxDelegationDepth ??
    DEFAULT_MAX_SUBAGENT_DEPTH;

  const hosted = hasEngineServices() ? engineServices() : undefined;
  const parentPermissions = hosted
    ? hosted.toolPermissions
    : services.toolPermissions;
  const resolvedParent =
    options.parentContext ??
    ambient?.context ??
    ({
      id: options.parentSessionId,
      parentContext: undefined,
      // A hosted parent is a top-level session unless a dispatch scope
      // above already supplied its context; the CLI's current session
      // would name a different conversation.
      delegationDepth: hosted ? 0 : delegationDepthOf(getCurrentSession()),
      systemMessage: "",
      permissions: parentPermissions.getState().permissions,
      mode: parentPermissions.getState().currentMode,
      abortSignal: abortController.signal,
      advertise: {
        permissions: parentPermissions.getState().permissions,
        isHeadless: parentPermissions.isHeadless(),
        mode: parentPermissions.getState().currentMode,
      },
    } satisfies AgentRunContext);

  return { resolvedParent, maxDelegationDepth };
}

/**
 * A member gets its own abort handle so its timeout or an escape stops that
 * member without cancelling the lead. Any other dispatch shares the caller's
 * controller, as before.
 */
function createRunAbortController(
  base: AbortController,
  isolated: boolean,
): { controller: AbortController; detach: () => void } {
  if (!isolated) {
    return { controller: base, detach: () => undefined };
  }

  const controller = new AbortController();
  const onAbort = () => controller.abort();
  if (base.signal.aborted) {
    controller.abort();
  } else {
    base.signal.addEventListener("abort", onAbort, { once: true });
  }
  return {
    controller,
    detach: () => base.signal.removeEventListener("abort", onAbort),
  };
}

/**
 * Bound one member turn by wall-clock time. The race settles even if the
 * provider never does; the abort asks the engine to stop, and a rejection that
 * arrives after the race is already handled by it.
 */
async function runTurnWithTimeout(
  runTurn: () => Promise<unknown>,
  controller: AbortController,
  agentType: string,
  timeoutMs: number,
): Promise<void> {
  let timer: ReturnType<typeof setTimeout> | undefined;
  const timedOut = new Promise<never>((_, reject) => {
    timer = setTimeout(() => {
      controller.abort();
      reject(
        new Error(
          t("subagent.teamMemberTimeout", {
            name: agentType,
            minutes: Math.max(1, Math.round(timeoutMs / 60_000)),
          }),
        ),
      );
    }, timeoutMs);
    timer.unref?.();
  });

  try {
    await Promise.race([runTurn(), timedOut]);
  } finally {
    if (timer) clearTimeout(timer);
  }
}

interface MemberBookkeeping {
  memberFinished: boolean;
}

/** The host notice a stop leaves in the child transcript. */
const CANCELLED_NOTICE = "Subagent execution was cancelled by the user.";

/**
 * Throw the abort shape the catch path recognizes as a cancellation. A run
 * that returns after the parent aborted must not be recorded as a success.
 */
function throwIfCancelled(signal: AbortSignal): void {
  if (!signal.aborted) {
    return;
  }
  const abort = new Error(CANCELLED_NOTICE);
  abort.name = "AbortError";
  throw abort;
}

function beginSubagentDispatch(options: {
  parentSessionId: string;
  agentType: string;
  prompt: string;
  chatHistory: ChatHistoryItem[];
  childDepth: number;
  childSessionId?: string;
  emit: (event: AgentEventInput) => void;
}): string {
  const child = options.childSessionId
    ? { sessionId: options.childSessionId }
    : saveSubagentSession({
        parentSessionId: options.parentSessionId,
        subagentType: options.agentType,
        history: options.chatHistory,
        delegationDepth: options.childDepth,
      });
  options.emit({
    type: "subagent.started",
    agentName: options.agentType,
    prompt: options.prompt,
    ...(child.sessionId ? { childSessionId: child.sessionId } : {}),
  });
  return child.sessionId;
}

/** The usage report a settled child session carries, when it has one. */
function usageReportOf(
  child: Session | null | undefined,
): SubagentUsageReport | undefined {
  if (!child?.usage) {
    return undefined;
  }
  return {
    promptTokens: child.usage.promptTokens,
    completionTokens: child.usage.completionTokens,
    costUsd: child.usage.totalCost,
    sessionId: child.sessionId,
  };
}

/** Saves the child session, settles the ledger and publishes the success events. */
async function completeChildRun(options: {
  chatHistory: ChatHistoryItem[];
  modelName: string;
  /** Model id for pricing rounds the usage ledger did not record. */
  pricingModelName?: string;
  agentId: string;
  agentType: string;
  parentSessionId: string;
  childDepth: number;
  /** The session created at dispatch start; updated, never recreated. */
  childSessionId?: string;
  teamMember: { runId: string } | undefined;
  bookkeeping: MemberBookkeeping;
  emit: (event: AgentEventInput) => void;
}): Promise<{ response: string; usage?: SubagentUsageReport }> {
  // The last message (mostly) contains the important output to be submitted
  // back to the main agent.
  const lastMessage = options.chatHistory.at(-1);
  const response =
    typeof lastMessage?.message?.content === "string"
      ? lastMessage.message.content
      : "";

  logger.debug("Subagent execution completed", {
    agent: options.modelName,
    responseLength: response.length,
  });

  let child = options.childSessionId
    ? updateSubagentSession({
        sessionId: options.childSessionId,
        history: options.chatHistory,
        modelName: options.pricingModelName,
      })
    : null;
  if (!child) {
    // A missing child means the start save never landed; create it rather than
    // leaving the dispatch without a transcript, then price its usage the
    // same way an update would have.
    const created = saveSubagentSession({
      parentSessionId: options.parentSessionId,
      subagentType: options.agentType,
      history: options.chatHistory,
      delegationDepth: options.childDepth,
    });
    child =
      updateSubagentSession({
        sessionId: created.sessionId,
        history: options.chatHistory,
        modelName: options.pricingModelName,
      }) ?? created;
  }
  const childSessionId = child.sessionId;

  if (options.teamMember) {
    finishTeamMemberRun(options.teamMember.runId, options.agentType, {
      success: true,
      subagentSessionId: childSessionId,
      report: response,
    });
    options.bookkeeping.memberFinished = true;
  }

  await fireSubagentStop(options.agentId, options.agentType, response).catch(
    () => {},
  );

  options.emit({
    type: "subagent.reported",
    agentName: options.agentType,
    childSessionId,
    content: response,
  });
  const verdict = parseVerdict(response);
  options.emit({
    type: "subagent.finished",
    agentName: options.agentType,
    childSessionId,
    content: response,
    success: true,
    ...(verdict ? { verdict: verdict as string } : {}),
  });

  return { response, usage: usageReportOf(child) };
}

/**
 * Logs the failure and closes the member ledger and lifecycle it left open.
 * Returns the child's usage when one was persisted: a failed dispatch still
 * spent its tokens, and the budget ledger must see them.
 */
function recordChildFailure(options: {
  error: unknown;
  agentName: string;
  /** Model id for pricing rounds the usage ledger did not record. */
  pricingModelName?: string;
  nextSeq: number;
  /** True when the parent's controller was aborted, i.e. a user stop. */
  cancelled: boolean;
  childSessionId?: string;
  chatHistory?: ChatHistoryItem[];
  teamMember: { runId: string } | undefined;
  bookkeeping: MemberBookkeeping;
  emit: (event: AgentEventInput) => void;
}): SubagentUsageReport | undefined {
  const message = options.cancelled
    ? CANCELLED_NOTICE
    : options.error instanceof Error
      ? options.error.message
      : String(options.error);

  logger.error("Subagent execution failed", {
    agent: options.agentName,
    cancelled: options.cancelled,
    error: message,
  });

  // Persist the transcript the run actually produced, including the terminal
  // notice, so a failed dispatch still has a real child session behind it.
  let usage: SubagentUsageReport | undefined;
  if (options.childSessionId && options.chatHistory) {
    usage = usageReportOf(
      updateSubagentSession({
        sessionId: options.childSessionId,
        history: options.chatHistory,
        modelName: options.pricingModelName,
        notice: options.cancelled
          ? CANCELLED_NOTICE
          : `Subagent execution failed: ${message}`,
      }),
    );
  }

  if (options.teamMember && !options.bookkeeping.memberFinished) {
    finishTeamMemberRun(options.teamMember.runId, options.agentName, {
      success: false,
      cancelled: options.cancelled,
      subagentSessionId: options.childSessionId,
      error: message,
    });
    options.bookkeeping.memberFinished = true;
    void fireTeammateIdle(options.agentName, message).catch(() => undefined);
  }

  // The catch may fire before the started event existed (model resolution
  // failed); only a begun lifecycle gets a finished event.
  if (options.nextSeq > 0) {
    options.emit({
      type: "subagent.finished",
      agentName: options.agentName,
      ...(options.childSessionId
        ? { childSessionId: options.childSessionId }
        : {}),
      content: message,
      success: false,
      ...(options.cancelled ? { cancelled: true } : {}),
    });
  }
  return usage;
}

/**
 * The narrower of a definition's restriction and a caller's: readonly cuts
 * shell as well as writes, so it wins over no-writes, and either wins over
 * no restriction at all.
 */
function narrowerRestriction(
  definition: SubagentRestriction | undefined,
  caller: SubagentRestriction | undefined,
): SubagentRestriction | undefined {
  if (definition === "readonly" || caller === "readonly") {
    return "readonly";
  }
  return definition ?? caller;
}

/** Union of a definition's denied tools and a caller's, without duplicates. */
function mergeDeniedTools(
  definition: readonly string[] | undefined,
  caller: readonly string[] | undefined,
): string[] {
  return [...new Set([...(definition ?? []), ...(caller ?? [])])];
}

function resolveRealmId(
  options: SubAgentExecutionOptions,
  runtime: SubagentRun | undefined,
  parent: AgentRunContext,
): RealmId {
  return (
    options.realmId ??
    runtime?.realmId ??
    realmTree.fork(parent.realmId ?? ROOT_REALM)
  );
}

async function resolveExecutionWorkspace(
  options: SubAgentExecutionOptions,
  parent: AgentRunContext,
): Promise<{ workspaceRoot?: string; createdWorktree?: string }> {
  const createdWorktree =
    options.isolation === "worktree" && !options.workspaceRoot
      ? await createSubagentWorktree()
      : undefined;
  return {
    workspaceRoot:
      options.workspaceRoot ?? parent.workspaceRoot ?? createdWorktree,
    createdWorktree,
  };
}

function buildScopedSystemMessage(
  agent: ModelServiceState,
  options: SubAgentExecutionOptions,
  parent: AgentRunContext,
  dispatchablePrompt?: string,
  workspaceRoot?: string,
): Promise<string> {
  const build = () =>
    buildAgentSystemMessage(
      agent,
      options.permissionMode ?? parent.mode,
      dispatchablePrompt,
      options.skills,
    );
  return workspaceRoot ? runInWorkspaceScope(workspaceRoot, build) : build();
}

function initialChatHistory(
  prompt: string,
  initialHistory: ChatHistoryItem[] | undefined,
): ChatHistoryItem[] {
  if (initialHistory) {
    return initialHistory.map((item) => ({
      ...item,
      message: { ...item.message },
      contextItems: [...(item.contextItems ?? [])],
    }));
  }
  return [
    {
      message: {
        role: "user",
        content: prompt,
      },
      contextItems: [],
    },
  ] as ChatHistoryItem[];
}

function resolveActiveTeam(
  activeTeamName: string | undefined,
): TeamDefinition | undefined {
  if (!activeTeamName) {
    return undefined;
  }
  return loadTeams(currentWorkspaceRoot()).find(
    (team) => team.name === activeTeamName,
  );
}

function isCancelledFailure(signal: AbortSignal, error: unknown): boolean {
  return (
    signal.aborted ||
    /cancelled by the user/i.test(
      error instanceof Error ? error.message : String(error),
    )
  );
}

function failureMessage(cancelled: boolean, error: unknown): string {
  if (cancelled) {
    return CANCELLED_NOTICE;
  }
  return error instanceof Error ? error.message : String(error);
}

/**
 * Execute a subagent in a child session
 */

export async function executeSubAgent(
  options: SubAgentExecutionOptions,
): Promise<SubAgentResult> {
  const {
    agent: subAgent,
    prompt,
    abortController,
    onOutputUpdate,
    parentContext,
    childSessionId: existingChildSessionId,
    initialHistory,
    runtime,
    onHistoryUpdate,
  } = options;

  // Delegation lives on the agent event bus too, so a surface that is not the
  // caller (SSE) can follow the subagent's lifecycle. Events carry the parent
  // session id; the child turn's own controller events stay separate.
  let nextSeq = 0;
  const agentType = subAgent.model?.name ?? "agent";
  dispatchSequence += 1;
  const eventTurnId =
    options.runtime?.runId ??
    `${options.parentSessionId}:${agentType}:${dispatchSequence}`;
  const parentEngine = hasEngineServices() ? engineServices() : undefined;
  const emit = (event: AgentEventInput): void => {
    nextSeq += 1;
    const full = {
      ...event,
      sessionId: options.parentSessionId,
      turnId: eventTurnId,
      seq: nextSeq,
      timestamp: Date.now(),
    } as AgentEvent;
    publishAgentEvent(full);
    parentEngine?.emit?.(full);
  };

  // A nested dispatch inherits the run that produced it. The explicit
  // parentContext wins, so the existing callers and tests keep their behavior.
  const ambient = parentContext ? undefined : currentDispatchScope();
  const teamMember = getCurrentTeamRunMember(agentType);
  let memberSlotHeld = false;
  let globalSlotHeld = false;
  const bookkeeping: MemberBookkeeping = { memberFinished: false };
  let detachAbort: (() => void) | undefined;
  let escapeHandler: (() => void) | undefined;
  // The initial transcript exists from dispatch start so a running child is
  // inspectable, and so a failure has a real transcript to persist. A resumed
  // child is known from the outset, so a failure before the run starts (a
  // cancelled queue wait) still settles against its real transcript.
  let chatHistory: ChatHistoryItem[] = [];
  let childSessionId: string | undefined = existingChildSessionId;
  let createdWorktree: string | undefined;
  const liveRunId = noteSubagentRunStarted(agentType);
  if (childSessionId) {
    noteSubagentRunSession(liveRunId, childSessionId);
  }
  // Every settled dispatch books what it spent against the spawning
  // session's ledger, success or failure alike.
  const bookUsage = (usage: SubagentUsageReport | undefined): void => {
    if (usage) {
      recordSessionSubagentUsage(options.parentSessionId, usage);
    }
  };

  try {
    logger.debug("Starting subagent execution", {
      agent: subAgent.model?.name,
    });

    const { model, llmApi } = subAgent;
    if (!model || !llmApi) {
      throw new Error(t("subagent.modelUnavailable"));
    }

    chatHistory = initialChatHistory(prompt, initialHistory);

    const { resolvedParent, maxDelegationDepth } = resolveParentAndDepth(
      options,
      ambient,
      abortController,
    );
    const realmId = resolveRealmId(options, runtime, resolvedParent);

    const childDepth = resolveChildDepth({
      delegationDepth: resolvedParent.delegationDepth,
      maxDelegationDepth,
    });

    // Registered before any queue wait, so an escape cancels a dispatch
    // still parked for a concurrency slot instead of only one already
    // running. The notice joins the transcript the failure path persists.
    escapeHandler = () => {
      abortController.abort();
      const alreadyNoted = chatHistory.some(
        (item) =>
          item.message.role === "user" &&
          item.message.content === CANCELLED_NOTICE,
      );
      if (!alreadyNoted) {
        chatHistory.push({
          message: {
            role: "user",
            content: CANCELLED_NOTICE,
          },
          contextItems: [],
        });
      }
    };
    escapeEvents.on("user-escape", escapeHandler);

    // Sample battery state once per cache window for outermost dispatches
    // and apply its concurrency caps to both limiters before queueing.
    // Nested dispatches inherit the caps already applied.
    await applyPowerPolicyBeforeDispatch(parentContext);

    // The global ceiling bounds outermost dispatches process-wide — ordinary
    // subagents and each parallel workflow `agent()` alike. A nested
    // dispatch takes no global slot: the lead already holds one for the
    // whole run, and members queueing for global slots behind a full
    // ceiling would deadlock against the leads waiting on them. Members
    // stay bounded by the member limiter below. Acquired before the
    // worktree and system-message setup so a queued dispatch holds no
    // resources while it waits, and the caller's signal cancels the wait.
    globalSlotHeld = await acquireGlobalSlotForDispatch(
      parentContext,
      abortController.signal,
    );

    const activeTeamName = parentEngine ? undefined : getSessionActiveTeam();
    const activeTeam = resolveActiveTeam(activeTeamName);
    const dispatchable = resolveDispatchableAgent(
      agentType,
      subAgent,
      activeTeam,
    );

    const workspace = await resolveExecutionWorkspace(options, resolvedParent);
    createdWorktree = workspace.createdWorktree;
    const workspaceRoot = workspace.workspaceRoot;
    const systemMessage = await buildScopedSystemMessage(
      subAgent,
      options,
      resolvedParent,
      dispatchable?.systemMessage,
      workspaceRoot,
    );

    const runAbort = createRunAbortController(
      abortController,
      Boolean(teamMember),
    );
    detachAbort = runAbort.detach;

    const childContext = createChildContext(resolvedParent, {
      id: `${resolvedParent.id}:${childDepth}:${agentType}`,
      delegationDepth: childDepth,
      systemMessage,
      abortSignal: runAbort.controller.signal,
      // A built-in role or a team member declares what it may not do; a plain
      // configured agent keeps whatever the session allowed, as it did before
      // this existed. A caller-imposed restriction (peer replicas, whose
      // generated names resolve to no definition) combines by taking the
      // narrower of the two, and denied tools merge, so neither side can
      // widen the other.
      restriction: narrowerRestriction(
        dispatchable?.restriction,
        options.restriction,
      ),
      deniedTools: mergeDeniedTools(
        dispatchable?.deniedTools,
        options.deniedTools,
      ),
      allowedTools: options.allowedTools,
      permissionMode: options.permissionMode,
      realmId,
      workspaceRoot,
    });

    const agentId = childContext.id;

    // Queue behind the member concurrency cap before the run starts, so a
    // large roster cannot unpack into unbounded parallel work. The lead's own
    // signal cancels the wait: a queued member whose run handle is isolated
    // would otherwise wake only after another member releases, with an
    // already-aborted controller.
    if (teamMember) {
      await acquireTeamMemberSlot(abortController.signal);
      memberSlotHeld = true;
      startTeamMemberRun(
        teamMember.runId,
        agentType,
        resolvedModelLabel(subAgent),
      );
    }

    // The child session is created at dispatch start, before the run: a
    // running dispatch then has a real transcript and id to drill into, and
    // the finish path updates this same session instead of creating another.
    childSessionId = beginSubagentDispatch({
      parentSessionId: options.parentSessionId,
      agentType,
      prompt,
      chatHistory,
      childDepth,
      childSessionId: existingChildSessionId,
      emit,
    });
    noteSubagentRunSession(liveRunId, childSessionId);

    await fireSubagentStart(agentId, agentType, abortController.signal).catch(
      () => {},
    );

    try {
      let accumulatedOutput = "";

      const runTurn = () => {
        const turn = () =>
          runAgentTurn({
            chatHistory,
            model,
            llmApi,
            abortController: runAbort.controller,
            turnBudgetLimits:
              options.maxTurns &&
              Number.isInteger(options.maxTurns) &&
              options.maxTurns > 0
                ? { maxSteps: options.maxTurns }
                : undefined,
            callbacks: {
              onContent: (content: string) => {
                accumulatedOutput += content;
                if (onOutputUpdate) {
                  onOutputUpdate(accumulatedOutput);
                }
                onHistoryUpdate?.(chatHistory);
              },
              onToolResult: (result: string) => {
                // todo: skip tool outputs - show tool names and params
                accumulatedOutput += `\n\n${result}`;
                if (onOutputUpdate) {
                  onOutputUpdate(accumulatedOutput);
                }
                onHistoryUpdate?.(chatHistory);
              },
            },
            runOverrides: {
              systemMessage: childContext.systemMessage,
              isHeadless: true,
              permissions: childContext.permissions,
              // Advertise the family's tool list so the request bytes share the
              // cached prefix with the run that spawned this one; the narrowed
              // `permissions` above still decide what a call may do.
              advertise: childContext.advertise,
              prefixScope: childContext.id,
              // The usage ledger rows are keyed by agent, so parallel dispatches
              // account their tokens apart from the parent's and each other's.
              agentType,
              sessionId: childSessionId,
              canDelegate: canDelegate({
                delegationDepth: childDepth,
                maxDelegationDepth,
              }),
            },
          });
        return parentEngine && childSessionId
          ? runWithEngineServices(
              childEngineServices({
                parent: parentEngine,
                agent: subAgent,
                chatHistory,
                systemMessage: childContext.systemMessage,
                childSessionId,
                permissions: childContext.permissions,
                mode: childContext.mode,
              }),
              turn,
            )
          : turn();
      };

      await runInDispatchScope(
        { context: childContext, maxDelegationDepth, runtime },
        async () => {
          if (!teamMember) {
            await runTurn();
            return;
          }

          let idleBlocks = 0;
          while (true) {
            await runTurnWithTimeout(
              runTurn,
              runAbort.controller,
              agentType,
              options.memberTimeoutMs ?? teamMemberTimeoutMs(),
            );
            const lastAssistant = [...chatHistory]
              .reverse()
              .find((item) => item.message.role === "assistant");
            const content = lastAssistant?.message.content;
            const lastMessage =
              typeof content === "string"
                ? content
                : content
                    ?.filter((part) => part.type === "text")
                    .map((part) => part.text)
                    .join("\n");
            const idle = await fireTeammateIdle(
              agentType,
              lastMessage,
              abortController.signal,
            ).catch(() => undefined);
            if (!idle?.blocked) return;
            idleBlocks += 1;
            if (idleBlocks > MAX_TEAMMATE_IDLE_BLOCKS) {
              throw new Error(t("subagent.teammateIdleBlocked"));
            }
            chatHistory.push({
              message: {
                role: "user",
                content: [
                  "TeammateIdle blocked completion. Resume the assigned work and address the feedback.",
                  idle.blockReason,
                  idle.additionalContext,
                ]
                  .filter(Boolean)
                  .join("\n\n"),
              },
              contextItems: [],
            });
          }
        },
      );

      // A run that returns after the parent was aborted still counts as a
      // cancellation: the user stopped it, even if the provider resolved.
      throwIfCancelled(abortController.signal);

      const { response, usage } = await completeChildRun({
        chatHistory,
        modelName: model.name,
        pricingModelName: resolvedModelLabel(subAgent),
        agentId,
        agentType,
        parentSessionId: options.parentSessionId,
        childDepth,
        childSessionId,
        teamMember,
        bookkeeping,
        emit,
      });
      bookUsage(usage);

      return {
        success: true,
        response,
        verdict: parseVerdict(response),
        childSessionId,
        ...(usage ? { usage } : {}),
      };
    } finally {
      if (createdWorktree) {
        await cleanupSubagentWorktree(createdWorktree).catch((error) => {
          logger.debug("Subagent worktree cleanup failed", { error });
        });
      }
    }
  } catch (error: any) {
    if (runtime?.status === "waiting_input") {
      const usage = usageReportOf(
        updateSubagentSession({
          sessionId:
            existingChildSessionId ?? childSessionId ?? runtime.sessionId,
          history: chatHistory,
          modelName: resolvedModelLabel(subAgent),
        }),
      );
      bookUsage(usage);
      return {
        success: false,
        response: "",
        error: "Subagent is waiting for parent input.",
        ...(usage ? { usage } : {}),
      };
    }
    const cancelled = isCancelledFailure(abortController.signal, error);
    const usage = recordChildFailure({
      error,
      agentName: agentType,
      pricingModelName: resolvedModelLabel(subAgent),
      nextSeq,
      cancelled,
      childSessionId,
      chatHistory,
      teamMember,
      bookkeeping,
      emit,
    });
    bookUsage(usage);

    return {
      success: false,
      response: "",
      childSessionId,
      error: failureMessage(cancelled, error),
      ...(usage ? { usage } : {}),
    };
  } finally {
    noteSubagentRunFinished(liveRunId);
    if (escapeHandler) {
      escapeEvents.removeListener("user-escape", escapeHandler);
    }
    if (memberSlotHeld) {
      releaseTeamMemberSlot();
    }
    if (globalSlotHeld) {
      releaseSubagentSlot();
    }
    detachAbort?.();
  }
}
