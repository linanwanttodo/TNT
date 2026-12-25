import fs from "fs";
import { AsyncLocalStorage } from "node:async_hooks";

import type {
  AgentUsageRow,
  BaseSessionMetadata,
  ChatHistoryItem,
  CompactionReductionBucket,
  Session,
  SessionGoalState,
  SessionUsage,
  TeamBrief,
  TeamMemberRunStatus,
  TeamRunMemberRecord,
  TeamRunMode,
  TeamRunRecord,
  TeamRunStatus,
  TeamTask,
  TeamTaskView,
  Usage,
} from "../index.js";
import { currentHostedSession } from "./sessionScope.js";
import { calculateRequestCost } from "../util/calculateRequestCost.js";
import { logger } from "../util/log.js";
import { v4 as uuidv4 } from "uuid";

import { cacheSplitFromUsage } from "../cache/cacheUsage.js";
import { clearDeliveredNotes } from "../advisor/advisorStore.js";
import { DEFAULT_SESSION_TITLE } from "../config/constants.js";
import { DEFAULT_TURN_BUDGET_LIMITS } from "../loop/turnBudget.js";
import {
  calculateFallbackCost,
  detectProvider,
} from "../stream/providerCost.js";
import { delegationDepthOf } from "../subagent/depth.js";
import { activeSubagentSessionIds } from "../subagent/liveRuns.js";
import { MAX_CONCURRENT_TEAM_MEMBERS } from "../subagent/memberLimiter.js";
import { listSubagentRuns } from "../subagent/runtime/spawner.js";

import { historyAdapter } from "./historyAdapter.js";
import {
  assertSessionId,
  ensureSessionScopedDir,
  getLegacySessionPath,
  getTranscriptPath,
} from "./paths.js";
import { repairDanglingToolCalls } from "./repairDanglingToolCalls.js";
import {
  clearLastSessionSaveFailure,
  recordSessionSaveFailure,
  type SaveSessionResult,
} from "./saveStatus.js";
import {
  SessionLeaseError,
  sessionStore,
  type SessionSource,
  type SubagentRetentionOptions,
  type SubagentRetentionResult,
} from "./store.js";
import {
  forgetTeamWorkflowGraph,
  rememberTeamWorkflowGraph,
} from "./teamWorkflow.js";
import type { ToolCallCreateWorkflowCausalityGraph } from "./workflowGraph.js";

// Re-export BaseSessionMetadata for external consumers
export type { BaseSessionMetadata };

// Extended type for sessions that can be local or remote
export interface ExtendedSessionMetadata extends BaseSessionMetadata {
  firstUserMessage?: string;
  isRemote?: boolean;
  remoteId?: string; // For remote sessions, this is the agent ID
  parentSessionId?: string;
  subagentType?: string;
  updatedAt?: string;
  source?: SessionSource;
}

/**
 * The session this process currently owns. Keeping it beside the session
 * manager means a resume in another terminal cannot silently write the same
 * transcript.
 */
let activeLeaseId: string | null = null;

function releaseActiveLease(): void {
  if (activeLeaseId === null) return;
  sessionStore.releaseLease(activeLeaseId);
  activeLeaseId = null;
}

function acquireActiveLease(sessionId: string): void {
  if (activeLeaseId === sessionId) return;
  sessionStore.acquireLease(sessionId);
  if (activeLeaseId !== null) sessionStore.releaseLease(activeLeaseId);
  activeLeaseId = sessionId;
}

// Note: We now use UUID-based session IDs instead of terminal-based IDs.
// Each new chat session gets a unique UUID.
// The --resume flag loads the most recent session.

/**
 * Get the session file path for the current session.
 *
 * The v2 transcript is the live file; a legacy flat JSON session that has not
 * been migrated yet is still the file hooks should see.
 */
export function getSessionFilePath(): string {
  const sessionId = getCurrentSessionId();
  const transcript = getTranscriptPath(sessionId);
  if (fs.existsSync(transcript)) return transcript;
  const legacy = getLegacySessionPath(sessionId);
  if (fs.existsSync(legacy)) return legacy;
  return transcript;
}

/**
 * Where a tool result too large to hand the model whole is kept: inside the
 * session's own directory, so deleting the session removes its sidecars too.
 */
export function getToolResultsDir(sessionId: string): string {
  return ensureSessionScopedDir("tool-results", sessionId);
}

/**
 * Where the prefix that moved between two rounds is written, beside the
 * transcript: a cache break that only exists as a log line with a field name
 * cannot be read.
 */
export function getCacheBreaksDir(sessionId: string): string {
  return ensureSessionScopedDir("cache-breaks", sessionId);
}

/**
 * Where the lines of a transcript block that the terminal could not show are
 * kept, so the notice printed in its place names a file that exists.
 */
export function getBlockOverflowDir(sessionId: string): string {
  return ensureSessionScopedDir("block-overflow", sessionId);
}

// Singleton for current session management
class SessionManager {
  private static instance: SessionManager;
  private currentSession: Session | null = null;
  private historyGeneration = 0;
  /**
   * True once the first request whose prefix belongs to this session has been
   * counted. Compaction and title generation do not set it, because their
   * requests carry prefixes of their own.
   */
  private hasRecordedTurnUsage = false;
  private sessionUsage: SessionUsage = {
    totalCost: 0,
    promptTokens: 0,
    completionTokens: 0,
    promptTokensDetails: {
      cachedTokens: 0,
      cacheWriteTokens: 0,
    },
  };

  private constructor() {}

  static getInstance(): SessionManager {
    if (!SessionManager.instance) {
      SessionManager.instance = new SessionManager();
    }
    return SessionManager.instance;
  }

  getCurrentSession(): Session {
    if (!this.currentSession) {
      // Use test session ID for testing consistency
      const sessionId = process.env.TNT_TEST_SESSION_ID
        ? process.env.TNT_TEST_SESSION_ID
        : uuidv4();

      this.currentSession = {
        sessionId,
        title: DEFAULT_SESSION_TITLE,
        workspaceDirectory: process.cwd(),
        history: [],
        usage: { ...this.sessionUsage },
      };
    }
    return this.currentSession;
  }

  setSession(session: Session): void {
    this.currentSession = session;
    this.historyGeneration++;
    this.syncUsageFromSession();
  }

  updateHistory(history: ChatHistoryItem[]): void {
    const session = this.getCurrentSession();
    session.history = history;
    this.historyGeneration++;
    saveSession();
  }

  getHistoryGeneration(): number {
    return this.historyGeneration;
  }

  replaceHistoryIfGeneration(
    expectedGeneration: number,
    history: ChatHistoryItem[],
  ): boolean {
    if (this.historyGeneration !== expectedGeneration) {
      return false;
    }
    this.updateHistory(history);
    return true;
  }

  updateTitle(title: string): void {
    const session = this.getCurrentSession();
    session.title = title;
    saveSession();
  }

  clear(): void {
    this.currentSession = null;
    this.historyGeneration++;
    this.hasRecordedTurnUsage = false;
    this.sessionUsage = {
      totalCost: 0,
      promptTokens: 0,
      completionTokens: 0,
      promptTokensDetails: {
        cachedTokens: 0,
        cacheWriteTokens: 0,
      },
    };
  }

  hasSession(): boolean {
    return this.currentSession !== null;
  }

  getSessionId(): string {
    return this.getCurrentSession().sessionId;
  }

  trackUsage(
    cost: number,
    usage: Usage,
    kind: "turn" | "compaction" = "turn",
    /**
     * True when the model has no price in the table. The request contributes
     * nothing to the total, and the counter says why the total is short.
     */
    unpriced: boolean = false,
    /** Row dimensions for a round that belongs to one agent or rewrote the prompt. */
    meta?: SessionUsageMeta,
  ): void {
    // Accumulate cost
    this.sessionUsage.totalCost += cost;
    if (unpriced) {
      this.sessionUsage.unpricedRequests =
        (this.sessionUsage.unpricedRequests ?? 0) + 1;
    }
    // A round that reported no prompt tokens contributed nothing to the sums
    // below, so the ratio made from them is not a full account of the session.
    // Both sides are counted because the reader needs the fraction, not just
    // the shortfall.
    if (usage.promptTokens <= 0) {
      this.sessionUsage.unreportedUsageRequests =
        (this.sessionUsage.unreportedUsageRequests ?? 0) + 1;
    } else {
      this.sessionUsage.reportedUsageRequests =
        (this.sessionUsage.reportedUsageRequests ?? 0) + 1;
    }

    // Accumulate token counts
    this.sessionUsage.promptTokens += usage.promptTokens;
    this.sessionUsage.completionTokens += usage.completionTokens;

    // Accumulate cache tokens if present
    if (usage.promptTokensDetails?.cachedTokens) {
      this.sessionUsage.promptTokensDetails =
        this.sessionUsage.promptTokensDetails || {};
      this.sessionUsage.promptTokensDetails.cachedTokens =
        (this.sessionUsage.promptTokensDetails.cachedTokens || 0) +
        usage.promptTokensDetails.cachedTokens;
    }

    if (usage.promptTokensDetails?.cacheWriteTokens) {
      this.sessionUsage.promptTokensDetails =
        this.sessionUsage.promptTokensDetails || {};
      this.sessionUsage.promptTokensDetails.cacheWriteTokens =
        (this.sessionUsage.promptTokensDetails.cacheWriteTokens || 0) +
        usage.promptTokensDetails.cacheWriteTokens;
    }

    if (meta?.agentType !== undefined || meta?.sessionId !== undefined) {
      this.recordAgentUsageRow(cost, usage, meta);
    }
    if (meta?.systemPromptRewritten) {
      this.sessionUsage.systemPromptRewrites =
        (this.sessionUsage.systemPromptRewrites ?? 0) + 1;
    }

    if (kind === "compaction") {
      this.recordCompactionUsage(cost, usage);
    }

    if (kind === "turn" && !this.hasRecordedTurnUsage) {
      this.hasRecordedTurnUsage = true;
      this.sessionUsage.coldStart = {
        inputTokens: usage.promptTokens,
        cachedTokens: usage.promptTokensDetails?.cachedTokens ?? 0,
        cacheWriteTokens: usage.promptTokensDetails?.cacheWriteTokens ?? 0,
      };
      // Logged at info because this is the number a user can act on. The
      // session totals below only ever grow and cannot explain a slow start.
      logger.info("Session cache cold start", {
        ...this.sessionUsage.coldStart,
        cost,
      });
    }

    // Update session and persist
    const session = this.getCurrentSession();
    session.usage = { ...this.sessionUsage };
    saveSession(); // Persist immediately
  }

  /**
   * Records a request whose usage never arrived. The round ended before the
   * provider's final chunk, so there are no tokens to add - but the request
   * happened and was billed, and a session total that silently omits it is the
   * difference between this line and the provider's own report.
   */
  noteUnreportedUsage(): void {
    this.sessionUsage.unreportedUsageRequests =
      (this.sessionUsage.unreportedUsageRequests ?? 0) + 1;

    const session = this.getCurrentSession();
    session.usage = { ...this.sessionUsage };
    saveSession();
  }

  /**
   * Compaction carries a prefix of its own, so its tokens are reported apart
   * from the session totals and together with the cache read they produced.
   * Only those two numbers side by side say whether the shrinking paid for
   * itself.
   */
  private recordCompactionUsage(cost: number, usage: Usage): void {
    const cachedTokens = usage.promptTokensDetails?.cachedTokens ?? 0;
    const cacheWriteTokens = usage.promptTokensDetails?.cacheWriteTokens ?? 0;
    const previous = this.sessionUsage.compaction ?? {
      requests: 0,
      inputTokens: 0,
      outputTokens: 0,
      cachedTokens: 0,
      cacheWriteTokens: 0,
      cost: 0,
    };
    const compaction: NonNullable<SessionUsage["compaction"]> = {
      requests: previous.requests + 1,
      inputTokens: previous.inputTokens + usage.promptTokens,
      outputTokens: previous.outputTokens + usage.completionTokens,
      cachedTokens: previous.cachedTokens + cachedTokens,
      cacheWriteTokens: previous.cacheWriteTokens + cacheWriteTokens,
      cost: previous.cost + cost,
    };

    this.sessionUsage.compaction = compaction;

    // Logged at info so the trade-off is visible without a debug level set.
    logger.info("Compaction usage", {
      inputTokens: usage.promptTokens,
      outputTokens: usage.completionTokens,
      cacheReadTokens: cachedTokens,
      cacheWriteTokens,
      cacheHitRatio: Number(
        (cacheSplitFromUsage(usage)?.hitRate ?? 0).toFixed(4),
      ),
      cost,
      requests: compaction.requests,
      costSoFar: compaction.cost,
      inputTokensSoFar: compaction.inputTokens,
    });
  }

  /**
   * One round joins its agent's row, merged per agent so two rows never exist
   * for the same dispatch. The session totals above are untouched: a reader
   * who wants the process-wide number still sums to it.
   */
  private recordAgentUsageRow(
    cost: number,
    usage: Usage,
    meta: SessionUsageMeta,
  ): void {
    const rows = this.sessionUsage.agentRows ?? [];
    const index = rows.findIndex(
      (row) =>
        row.agentType === meta.agentType && row.sessionId === meta.sessionId,
    );
    const previous: AgentUsageRow =
      index >= 0
        ? rows[index]
        : {
            ...(meta.agentType === undefined
              ? {}
              : { agentType: meta.agentType }),
            ...(meta.sessionId === undefined
              ? {}
              : { sessionId: meta.sessionId }),
            cost: 0,
            promptTokens: 0,
            completionTokens: 0,
            rounds: 0,
          };
    const updated: AgentUsageRow = {
      ...previous,
      cost: previous.cost + cost,
      promptTokens: previous.promptTokens + usage.promptTokens,
      completionTokens: previous.completionTokens + usage.completionTokens,
      rounds: previous.rounds + 1,
    };
    if (index >= 0) {
      rows[index] = updated;
    } else {
      rows.push(updated);
    }
    this.sessionUsage.agentRows = rows;
  }

  /**
   * Counts one completed compaction by how much of the history it removed, so
   * the session says what compaction buys in distribution rather than only in
   * total spend.
   */
  trackCompactionReduction(reductionRatio: number): void {
    const bucket = compactionReductionBucket(reductionRatio);
    const compaction = this.sessionUsage.compaction ?? {
      requests: 0,
      inputTokens: 0,
      outputTokens: 0,
      cachedTokens: 0,
      cacheWriteTokens: 0,
      cost: 0,
    };
    const buckets = { ...compaction.reductionBuckets };
    buckets[bucket] = (buckets[bucket] ?? 0) + 1;
    this.sessionUsage.compaction = { ...compaction, reductionBuckets: buckets };
    saveSession();
  }

  getTotalCost(): number {
    return this.sessionUsage.totalCost;
  }

  getUsage(): SessionUsage {
    return { ...this.sessionUsage };
  }

  private syncUsageFromSession(): void {
    const session = this.currentSession;
    if (session?.usage) {
      this.sessionUsage = { ...session.usage };
      // A session that already recorded a cold start keeps that number. One
      // loaded from an older format has none, and the first request after a
      // resume is exactly the slow start worth attributing.
      this.hasRecordedTurnUsage = Boolean(session.usage.coldStart);
    } else {
      // Migrate old sessions that only had totalCost
      this.sessionUsage = {
        totalCost: 0,
        promptTokens: 0,
        completionTokens: 0,
        promptTokensDetails: {
          cachedTokens: 0,
          cacheWriteTokens: 0,
        },
      };
    }
  }
}

export function getCurrentSessionId(): string {
  return SessionManager.getInstance().getSessionId();
}

/**
 * The session a command running outside a conversation should name: the one
 * this process already holds, otherwise the newest saved session.
 *
 * Unlike getCurrentSessionId this never creates a session. A command such as
 * `tnt audit --session` starts with no conversation, and asking for "the
 * current session" there produced a fresh UUID that matched no recorded
 * decision - the filter silently answered nothing.
 */
export function currentOrLatestSessionId(): string | undefined {
  const manager = SessionManager.getInstance();
  if (manager.hasSession()) {
    return manager.getSessionId();
  }
  try {
    return sessionStore.list({ limit: 1 })[0]?.sessionId;
  } catch (error) {
    logger.error("Error resolving the latest session id:", error);
    return undefined;
  }
}

/**
 * The conversation the running work belongs to: the one a host named for
 * this turn (the IDE serves several conversations in one process), otherwise
 * the CLI's current session. A delegated run answers for the conversation
 * that spawned it, so the approvals the human gave there still cover it.
 */
export function currentSessionId(): string {
  const hosted = currentHostedSession();
  if (!hosted) return getCurrentSessionId();
  return hosted.conversationId ?? hosted.sessionId;
}

/**
 * The session id of the work currently running, without creating a session.
 * Hosts that name a conversation win; the CLI singleton answers only when it
 * already holds one, so a command outside a conversation gets undefined
 * instead of a fresh id attached to nothing.
 */
export function activeSessionId(): string | undefined {
  const hosted = currentHostedSession();
  if (hosted) return hosted.conversationId ?? hosted.sessionId;
  const manager = SessionManager.getInstance();
  return manager.hasSession() ? manager.getSessionId() : undefined;
}

function modifySessionBeforeSave(session: Session): Session {
  const filteredHistory = session.history.filter((item) => {
    return item.message.role !== "system";
  });

  // Deliberately no `editorState: item.message.content` copy here. That
  // duplicated every user message in the persisted session — for image
  // messages it stored the base64 payload twice — and nothing on the
  // CLI side reads editorState back. A genuine editorState attached by
  // the caller (the GUI's TipTap document) is preserved as-is.
  // Moving images to attachment files referenced by path is the
  // follow-up; this removes the duplicate copy now.
  return {
    ...session,
    history: filteredHistory,
  };
}

export function getSessionPersistenceSnapshot(session: Session): Session {
  return modifySessionBeforeSave(session);
}

/**
 * Get the complete state snapshot that matches the /state endpoint format
 */
export interface StateSnapshot {
  session: Session;
  isProcessing: boolean;
  messageQueueLength: number;
  pendingPermission: any;
}

export function getCompleteStateSnapshot(
  session: Session,
  isProcessing: boolean = false,
  messageQueueLength: number = 0,
  pendingPermission: any = null,
): StateSnapshot {
  return {
    session: getSessionPersistenceSnapshot(session),
    isProcessing,
    messageQueueLength,
    pendingPermission,
  };
}

/**
 * Check if a session has meaningful content for saving
 */
function hasSessionContent(session: Session): boolean {
  if (!session.history || session.history.length === 0) {
    return false;
  }

  const nonSystemMessages = session.history.filter(
    (item) => !item.hidden && item.message.role !== "system",
  );

  return nonSystemMessages.length > 0;
}

/**
 * Save the current session to file.
 *
 * The result says what happened so the caller can surface a failed write; the
 * failure is also recorded for the surfaces that subscribe to it or check it
 * at exit.
 */
const RETRYABLE_SAVE_CODES = new Set(["EBUSY", "EAGAIN", "ETXTBSY", "EINTR"]);

const SAVE_ATTEMPTS = 3;

function isRetryableSaveError(error: Error): boolean {
  const code = (error as NodeJS.ErrnoException).code;
  return typeof code === "string" && RETRYABLE_SAVE_CODES.has(code);
}

export function saveSession(): SaveSessionResult {
  let lastError: Error | undefined;
  let attempts = 0;
  for (let attempt = 1; attempt <= SAVE_ATTEMPTS; attempt += 1) {
    attempts = attempt;
    try {
      const manager = SessionManager.getInstance();
      if (!manager.hasSession()) {
        return { ok: true, skipped: "no-session" };
      }

      const session = manager.getCurrentSession();
      if (!hasSessionContent(session)) {
        return { ok: true, skipped: "empty" };
      }

      const sessionToSave = getSessionPersistenceSnapshot(session);
      // The live session owns its transcript while this process is writing it;
      // a detached save (import, subagent) only checks the lease in the store.
      acquireActiveLease(session.sessionId);
      historyAdapter.save(sessionToSave);
      clearLastSessionSaveFailure();
      return { ok: true, skipped: null };
    } catch (error) {
      lastError = error instanceof Error ? error : new Error(String(error));
      if (!isRetryableSaveError(lastError) || attempt === SAVE_ATTEMPTS) break;
      logger.warn("Retrying a session save after a transient write error", {
        attempt,
        code: (lastError as NodeJS.ErrnoException).code,
      });
    }
  }

  const normalized = lastError ?? new Error("Session save failed");
  logger.error("Error saving session:", normalized);
  recordSessionSaveFailure(normalized);
  return { ok: false, error: normalized, attempts };
}

export {
  clearLastSessionSaveFailure,
  getLastSessionSaveFailure,
  subscribeSessionSaveStatus,
  type SaveSessionResult,
  type SessionSaveFailure,
} from "./saveStatus.js";

/**
 * Load session from current terminal's session file
 */
export function loadSession(): Session | null {
  try {
    // A delegated run is reachable from its parent, so resume must land on a
    // root conversation even when the child transcript was written last, and
    // a resume without an explicit id stays inside the current workspace.
    // A session another window is writing is skipped rather than leased and
    // failed: two terminals in one project is ordinary, and the second one
    // should resume its own previous conversation, not the first one's.
    const candidates = sessionStore.list({
      cwd: process.cwd(),
      limit: 5,
      excludeLeased: true,
    });
    const newest = candidates[0];
    if (!newest) return null;

    const session = loadSessionById(newest.sessionId);
    if (!session) return null;

    // A crash can leave a declared tool call without its result on disk, and
    // a provider refuses that history; close the gaps before anything reads it.
    session.history = repairDanglingToolCalls(session.history);

    acquireActiveLease(session.sessionId);
    SessionManager.getInstance().setSession(session);
    return session;
  } catch (error) {
    logger.error("Error loading session:", error);
    return null;
  }
}

export interface CreateSessionOptions {
  source?: SessionSource;
  /** Write the header immediately, before the first message. ACP needs this. */
  persistEmpty?: boolean;
  /** Hold the file lease for this session. */
  lease?: boolean;
}

/**
 * Create a new session
 */
export function createSession(
  history: ChatHistoryItem[] = [],
  sessionId?: string,
  options: CreateSessionOptions = {},
): Session {
  const session: Session = {
    sessionId: sessionId ?? uuidv4(),
    title: DEFAULT_SESSION_TITLE,
    workspaceDirectory: process.cwd(),
    history,
    usage: {
      totalCost: 0,
      promptTokens: 0,
      completionTokens: 0,
      promptTokensDetails: {
        cachedTokens: 0,
        cacheWriteTokens: 0,
      },
    },
  };
  // Switching the live session is a persistence boundary: the previous
  // session's coalesced state writes land before it stops being current.
  const manager = SessionManager.getInstance();
  if (manager.hasSession() && manager.getSessionId() !== session.sessionId) {
    sessionStore.flushPending(manager.getSessionId());
  }
  // The lease comes first when one is requested: creating the transcript
  // and only then discovering another process owns the id would leave a
  // live session object pointing at a transcript this process may not write.
  if (options.lease) acquireActiveLease(session.sessionId);
  try {
    sessionStore.ensureSession(session, {
      source: options.source,
      persistEmpty: options.persistEmpty,
    });
  } catch (error) {
    if (options.lease) releaseActiveLease();
    throw error;
  }
  manager.setSession(session);
  return session;
}

/**
 * Flush coalesced session state and throttled metadata to disk now. The
 * store already flushes on read-back, lease release and process exit;
 * this is for shutdown paths that want the boundary explicitly.
 */
export function flushSessionPersistence(): void {
  sessionStore.flushPending();
}

/**
 * Clear the current session
 */
export function clearSession(): void {
  try {
    const manager = SessionManager.getInstance();
    if (manager.hasSession()) {
      const sessionId = manager.getSessionId();
      releaseActiveLease();
      // The store removes the transcript, sidecars and any legacy row; the
      // old unlink left sidecar directories behind.
      historyAdapter.delete(sessionId);
      manager.clear();
    }
  } catch (error) {
    logger.error("Error clearing session:", error);
  }
}

/**
 * Check if a session exists for the current terminal
 */
export function hasSession(): boolean {
  const manager = SessionManager.getInstance();
  if (!manager.hasSession()) {
    return false;
  }
  const sessionId = manager.getSessionId();
  return (
    fs.existsSync(getTranscriptPath(sessionId)) ||
    fs.existsSync(getLegacySessionPath(sessionId))
  );
}

/**
 * Remote sessions are no longer available (Hub integration removed).
 */
export async function getRemoteSessions(): Promise<ExtendedSessionMetadata[]> {
  return [];
}

/**
 * List all available sessions with metadata (both local and remote)
 */
export async function listSessions(
  limit: number = 100,
): Promise<ExtendedSessionMetadata[]> {
  try {
    // The store's meta cache already carries the title, preview and timestamp,
    // so listing no longer opens every transcript.
    const localSessions = historyAdapter.list({
      limit,
    }) as ExtendedSessionMetadata[];

    const remoteSessions = await getRemoteSessions();

    return [
      ...localSessions.map((session) => ({ ...session, isRemote: false })),
      ...remoteSessions,
    ]
      .sort(
        (a, b) =>
          new Date(b.updatedAt ?? b.dateCreated).getTime() -
          new Date(a.updatedAt ?? a.dateCreated).getTime(),
      )
      .slice(0, limit);
  } catch (error) {
    logger.error("Error listing sessions:", error);
    return [];
  }
}

/**
 * Load session by ID
 */
export function loadSessionById(sessionId: string): Session | null {
  try {
    assertSessionId(sessionId);
    // A draft session lives in memory until its first turn writes a
    // transcript, and the live copy is the truth before that write.
    const live = getLiveSession(sessionId);
    if (live) {
      return live;
    }
    const session = historyAdapter.load(sessionId);
    // A run still marked active on disk was written by a process that no
    // longer exists; settle it before anything reads the ledger.
    const scope = teamRunScope.getStore();
    const activeRunId =
      scope?.sessionId === sessionId ? scope.runId : undefined;
    if (session.teamRuns?.length) {
      session.teamRuns = settleStaleTeamRuns(session.teamRuns, activeRunId);
    }
    return session;
  } catch (error) {
    // A missing session and a corrupt transcript are both "cannot open"; the
    // old loader turned the corrupt case into an empty session and the next
    // save overwrote the file.
    logger.error("Error loading session by ID:", error);
    return null;
  }
}

export interface SessionLeaseConflict {
  sessionId: string;
  pid?: number;
}

let lastLeaseConflict: SessionLeaseConflict | null = null;

/**
 * The lease conflict that made the last open fail, consumed once. A surface
 * reads it after a null result so the reader is told which window owns the
 * conversation instead of seeing "could not load".
 */
export function takeSessionLeaseConflict(): SessionLeaseConflict | null {
  const conflict = lastLeaseConflict;
  lastLeaseConflict = null;
  return conflict;
}

/**
 * Load a specific session and make it the one later saves append to.
 */
export function selectSession(sessionId: string): Session | null {
  const session = loadSessionById(sessionId);
  if (!session) {
    return null;
  }
  // Same repair as loadSession: a resumed transcript must not carry a tool
  // call the provider never saw answered.
  session.history = repairDanglingToolCalls(session.history);
  try {
    acquireActiveLease(sessionId);
  } catch (error) {
    if (error instanceof SessionLeaseError) {
      lastLeaseConflict = {
        sessionId,
        pid: error.holder?.pid,
      };
      logger.warn("Session is open in another TNT process", {
        sessionId,
        pid: error.holder?.pid,
      });
    } else {
      logger.error("Could not lease session:", error);
    }
    return null;
  }
  SessionManager.getInstance().setSession(session);
  return session;
}

/**
 * The session a resume should land on: the explicitly requested one when it
 * still exists, otherwise the newest root conversation.
 */
export function resumeSession(sessionId?: string): Session | null {
  return sessionId ? selectSession(sessionId) : loadSession();
}

/**
 * Load an existing session by ID or create a new one with that ID.
 * Useful for long-lived processes (e.g., tnt serve) that need to
 * preserve chat history across restarts for the same storage/agent id.
 */
export function loadOrCreateSessionById(
  sessionId: string,
  history: ChatHistoryItem[] = [],
  options: CreateSessionOptions = {},
): Session {
  const existing = loadSessionById(sessionId);
  if (existing) {
    acquireActiveLease(sessionId);
    SessionManager.getInstance().setSession(existing);
    return existing;
  }

  return createSession(history, sessionId, {
    source: options.source ?? "serve",
    persistEmpty: options.persistEmpty ?? true,
    lease: options.lease ?? true,
  });
}

/**
 * Update the current session's history
 */
export function updateSessionHistory(history: ChatHistoryItem[]): void {
  SessionManager.getInstance().updateHistory(history);
}

export function getSessionHistoryGeneration(): number {
  return SessionManager.getInstance().getHistoryGeneration();
}

export function replaceSessionHistoryIfGeneration(
  expectedGeneration: number,
  history: ChatHistoryItem[],
): boolean {
  return SessionManager.getInstance().replaceHistoryIfGeneration(
    expectedGeneration,
    history,
  );
}

/**
 * Update the current session's title
 */
export function updateSessionTitle(title: string): void {
  SessionManager.getInstance().updateTitle(title);
}

/**
 * Session-wide goal shown above the composer. It rides along with the session
 * so a resumed conversation keeps working toward the same objective.
 */
export function getSessionGoal(): string | undefined {
  const goal = SessionManager.getInstance().getCurrentSession().goal;
  return goal?.trim() || undefined;
}

/**
 * Output style chosen for this session. The choice rides along with the session
 * so a resumed conversation keeps the tone the user picked, and it outranks a
 * style a plugin forces on.
 */
export function getSessionOutputStyle(): string | undefined {
  const chosen = SessionManager.getInstance().getCurrentSession().outputStyle;
  return chosen?.trim() || undefined;
}

export function setSessionOutputStyle(name: string | undefined): void {
  const manager = SessionManager.getInstance();
  const session = manager.getCurrentSession();
  const normalized = name?.trim();
  if (normalized) {
    session.outputStyle = normalized;
  } else {
    delete session.outputStyle;
  }
  manager.updateHistory(session.history);
}

export function getSessionPromptProfile(): string | undefined {
  const chosen = SessionManager.getInstance().getCurrentSession().promptProfile;
  return chosen?.trim() || undefined;
}

/**
 * The /team roster activated for this session, by name. The dispatch chain
 * reads it to widen the list of agents a model may delegate to, and the
 * system message reads it to inject the roster's lead prompt. In-memory
 * session state (v1): it survives a resume through the session store but
 * nothing outside the session sets it.
 */
export function getSessionActiveTeam(): string | undefined {
  const chosen = SessionManager.getInstance().getCurrentSession().activeTeam;
  return chosen?.trim() || undefined;
}

export function setSessionActiveTeam(name: string | undefined): void {
  const manager = SessionManager.getInstance();
  const session = manager.getCurrentSession();
  const normalized = name?.trim();
  if (normalized) {
    session.activeTeam = normalized;
  } else {
    delete session.activeTeam;
  }
  manager.updateHistory(session.history);
}

/**
 * Record the chat model a session now runs on.
 *
 * This is the same `chatModelTitle` field the app-server's `session/setModel`
 * writes and the snapshot projection reads, so callers that switch a model do
 * not need a second per-session store. The title is persisted with the session
 * immediately, before the next turn, so a snapshot taken while the turn is
 * starting already reports the new model.
 */
export function setSessionChatModel(session: Session, title: string): void {
  session.chatModelTitle = title;
  sessionStore.sync(session);
}

/**
 * Run-time model assignments for the active team, keyed by member name. Kept
 * beside activeTeam and persisted with the session, so a resumed conversation
 * dispatches each member on the model the main agent chose. A getter returns a
 * copy: the session store diffs the scalar it owns, so a caller that mutated
 * the returned object would change it without a save.
 */
export function getSessionTeamModelOverrides():
  Record<string, string> | undefined {
  const overrides =
    SessionManager.getInstance().getCurrentSession().teamModelOverrides;
  return overrides && Object.keys(overrides).length > 0
    ? { ...overrides }
    : undefined;
}

export function getSessionTeamModelOverride(
  memberName: string,
): string | undefined {
  const normalized = memberName?.trim();
  if (!normalized) return undefined;
  const value =
    SessionManager.getInstance().getCurrentSession().teamModelOverrides?.[
      normalized
    ];
  return value?.trim() || undefined;
}

/**
 * Record that a member runs on `modelName` for subsequent dispatches.
 *
 * Storage only: the caller validates the member against the active roster and
 * the model against the configuration before it gets here. Keeping that
 * validation in the tools layer is what lets the session module stay free of
 * service and roster imports, so `session` never reaches up into `services`.
 * The model resolves the way dispatch resolves it (configured entry name or
 * model id), and the roster's persona is untouched.
 */
export function setSessionTeamModelOverride(
  memberName: string,
  modelName: string,
): void {
  const member = typeof memberName === "string" ? memberName.trim() : "";
  const model = typeof modelName === "string" ? modelName.trim() : "";

  const manager = SessionManager.getInstance();
  const session = manager.getCurrentSession();
  session.teamModelOverrides = {
    ...(session.teamModelOverrides ?? {}),
    [member]: model,
  };
  manager.updateHistory(session.history);
}

/**
 * Remove one member's assignment, or every assignment when called with no
 * member name. The empty object is kept rather than deleted: a session-info
 * record only carries the scalar when it changed, so a deleted property would
 * look like "unchanged" on the next load and the clear would be lost.
 */
export function clearSessionTeamModelOverride(memberName?: string): void {
  const manager = SessionManager.getInstance();
  const session = manager.getCurrentSession();
  if (!session.teamModelOverrides) return;

  if (memberName === undefined) {
    session.teamModelOverrides = {};
  } else {
    const next = { ...session.teamModelOverrides };
    delete next[memberName.trim()];
    session.teamModelOverrides = next;
  }
  manager.updateHistory(session.history);
}

/**
 * Bound on the run history a session keeps. A ledger is a record of what ran,
 * not an archive of the conversation; twenty runs is enough to show the current
 * work and the recent past while keeping the persisted scalar small.
 */
export const MAX_TEAM_RUNS = 20;

/**
 * Bound on the members one summon may dispatch. A roster larger than this is a
 * mistake (or an attempt to fan out without a plan) and is refused rather than
 * truncated, so the caller learns why nothing ran.
 */
export const MAX_TEAM_RUN_MEMBERS = 16;

/**
 * The run a member dispatch belongs to. SummonTeam sets it before dispatching
 * the lead and clears it when the lead finishes, so the executor can attribute
 * every Subagent call the lead makes without either tool passing a context
 * through the model's tool arguments.
 *
 * The pointer is per session: the runs themselves live in the owning
 * session's ledger, and one session's current run must not answer for another
 * session's.
 */
const currentTeamRunIds = new Map<string, string>();
const teamRunSessions = new Map<string, string>();
const teamRunScope = new AsyncLocalStorage<{
  runId: string;
  sessionId: string;
}>();

export function runInTeamRunScope<T>(
  runId: string,
  task: () => Promise<T>,
): Promise<T> {
  const sessionId = SessionManager.getInstance().getCurrentSession().sessionId;
  return teamRunScope.run({ runId, sessionId }, task);
}

export interface BeginTeamRunOptions {
  team: string;
  goal: string;
  mode: TeamRunMode;
  /** Member names, already validated against the roster by the caller. */
  members: string[];
  /**
   * The static graph built from the roster before dispatch. Remembered only in
   * process memory so the app-server can paint the exact labels; the ledger
   * itself stays a session scalar.
   */
  workflowGraph?: ToolCallCreateWorkflowCausalityGraph;
}

/**
 * Listeners observe the ledger after every mutation (run opened, a member
 * started or settled, the run settled). The app-server uses this instead of
 * polling the session while members run.
 */
export type TeamRunChangeListener = (
  sessionId: string,
  runs: TeamRunRecord[],
) => void;

const teamRunChangeListeners = new Set<TeamRunChangeListener>();

export function subscribeTeamRunChanges(
  listener: TeamRunChangeListener,
): () => void {
  teamRunChangeListeners.add(listener);
  return () => {
    teamRunChangeListeners.delete(listener);
  };
}

function cloneTeamRuns(runs: readonly TeamRunRecord[]): TeamRunRecord[] {
  return runs.map((run) => ({
    ...run,
    members: run.members.map((member) => ({ ...member })),
    ...(run.briefs
      ? { briefs: run.briefs.map((brief) => ({ ...brief })) }
      : {}),
    ...(run.tasks
      ? {
          tasks: run.tasks.map((task) => ({
            ...task,
            dependsOn: [...task.dependsOn],
          })),
        }
      : {}),
  }));
}

function notifyTeamRunsChanged(
  sessionId: string,
  teamRuns: readonly TeamRunRecord[],
): void {
  if (teamRunChangeListeners.size === 0) return;
  const runs = cloneTeamRuns(teamRuns);
  for (const listener of [...teamRunChangeListeners]) {
    try {
      listener(sessionId, runs);
    } catch (error) {
      logger.error("Team-run listener failed:", error);
    }
  }
}

function saveSessionScalars(): void {
  // The ledger is a session scalar, so the store's scalar diff is the save
  // path. saveSession() is used rather than updateHistory() because bumping
  // the history generation would invalidate an in-flight auto-compaction.
  saveSession();
}

function mutateTeamRuns(
  mutate: (runs: TeamRunRecord[]) => TeamRunRecord[],
  targetSessionId?: string,
): void {
  const scopedSessionId = targetSessionId ?? teamRunScope.getStore()?.sessionId;
  const session = scopedSessionId
    ? loadSessionById(scopedSessionId)
    : SessionManager.getInstance().getCurrentSession();
  if (!session) return;
  session.teamRuns = mutate(session.teamRuns ?? []).slice(-MAX_TEAM_RUNS);
  if (scopedSessionId) {
    sessionStore.sync(getSessionPersistenceSnapshot(session));
  } else {
    saveSessionScalars();
  }
  notifyTeamRunsChanged(session.sessionId, session.teamRuns);
}

export function getTeamRunSessionId(runId: string): string | undefined {
  return teamRunSessions.get(runId) ?? teamRunScope.getStore()?.sessionId;
}

export function getTeamBriefs(runId: string): TeamBrief[] {
  const scope = teamRunScope.getStore();
  const session = scope
    ? loadSessionById(scope.sessionId)
    : SessionManager.getInstance().getCurrentSession();
  return (
    session?.teamRuns?.find((run) => run.runId === runId)?.briefs ?? []
  ).map((brief) => ({ ...brief }));
}

export function appendTeamBrief(
  runId: string,
  input: Omit<TeamBrief, "briefId" | "createdAt">,
): TeamBrief | undefined {
  const content = input.content.trim().slice(0, 2000);
  if (!content) return undefined;
  const brief: TeamBrief = {
    briefId: `brief-${uuidv4().slice(0, 8)}`,
    from: input.from.trim(),
    to: input.to.trim(),
    type: input.type,
    content,
    createdAt: new Date().toISOString(),
  };
  let appended = false;
  mutateTeamRuns(
    (runs) =>
      runs.map((run) => {
        if (run.runId !== runId || run.status !== "running") return run;
        appended = true;
        return { ...run, briefs: [...(run.briefs ?? []), brief].slice(-100) };
      }),
    teamRunSessions.get(runId),
  );
  return appended ? brief : undefined;
}

const MAX_TEAM_TASKS = 200;

function taskIsBlocked(task: TeamTask, tasks: readonly TeamTask[]): boolean {
  if (task.status === "completed") return false;
  return task.dependsOn.some(
    (dependencyId) =>
      tasks.find((candidate) => candidate.taskId === dependencyId)?.status !==
      "completed",
  );
}

function taskView(task: TeamTask, tasks: readonly TeamTask[]): TeamTaskView {
  return {
    ...task,
    dependsOn: [...task.dependsOn],
    blocked: taskIsBlocked(task, tasks),
  };
}

/**
 * The tasks of one team run, as the session that owns the run sees them.
 * `sessionId` names the session to answer for; without it the run of the
 * session the caller is working in applies.
 */
export function listTeamTasks(
  runId: string,
  sessionId?: string,
): TeamTaskView[] {
  const run = currentRun(sessionId);
  if (!run || run.runId !== runId || run.status !== "running") return [];
  const tasks = run.tasks ?? [];
  return tasks.map((task) => taskView(task, tasks));
}

export function getTeamTask(
  runId: string,
  taskId: string,
): TeamTaskView | undefined {
  return listTeamTasks(runId).find((task) => task.taskId === taskId);
}

export function createTeamTask(
  runId: string,
  input: {
    taskId?: string;
    subject: string;
    description?: string;
    dependsOn?: string[];
  },
): TeamTaskView | undefined {
  const subject = input.subject.trim().slice(0, 500);
  if (!subject) return undefined;
  const dependsOn = [...new Set(input.dependsOn ?? [])].slice(0, 50);
  let created: TeamTaskView | undefined;
  mutateTeamRuns(
    (runs) =>
      runs.map((run) => {
        if (
          run.runId !== runId ||
          run.status !== "running" ||
          (run.tasks?.length ?? 0) >= MAX_TEAM_TASKS
        ) {
          return run;
        }
        const tasks = run.tasks ?? [];
        const taskIds = new Set(tasks.map((task) => task.taskId));
        if (
          (input.taskId && taskIds.has(input.taskId)) ||
          dependsOn.some((dependencyId) => !taskIds.has(dependencyId))
        ) {
          return run;
        }
        const now = new Date().toISOString();
        const task: TeamTask = {
          taskId: input.taskId ?? `task-${uuidv4().slice(0, 8)}`,
          subject,
          ...(input.description?.trim()
            ? { description: input.description.trim().slice(0, 4_000) }
            : {}),
          status: "pending",
          dependsOn,
          createdAt: now,
          updatedAt: now,
        };
        const nextTasks = [...tasks, task];
        created = taskView(task, nextTasks);
        return { ...run, tasks: nextTasks };
      }),
    teamRunSessions.get(runId),
  );
  return created;
}

export function claimTeamTask(
  runId: string,
  taskId: string,
  memberName: string,
): TeamTaskView | undefined {
  const member = memberName.trim();
  if (!member) return undefined;
  let claimed: TeamTaskView | undefined;
  mutateTeamRuns(
    (runs) =>
      runs.map((run) => {
        if (
          run.runId !== runId ||
          run.status !== "running" ||
          !run.members.some((candidate) => candidate.name === member)
        ) {
          return run;
        }
        const tasks = run.tasks ?? [];
        const task = tasks.find((candidate) => candidate.taskId === taskId);
        if (
          !task ||
          task.status === "completed" ||
          (task.status === "in_progress" && task.owner !== member) ||
          taskIsBlocked(task, tasks)
        ) {
          return run;
        }
        const updated: TeamTask = {
          ...task,
          status: "in_progress",
          owner: member,
          updatedAt: new Date().toISOString(),
        };
        claimed = taskView(updated, tasks);
        return {
          ...run,
          tasks: tasks.map((candidate) =>
            candidate.taskId === taskId ? updated : candidate,
          ),
        };
      }),
    teamRunSessions.get(runId),
  );
  return claimed;
}

export function completeTeamTask(
  runId: string,
  taskId: string,
  memberName?: string,
): TeamTaskView | undefined {
  const member = memberName?.trim();
  let completed: TeamTaskView | undefined;
  mutateTeamRuns(
    (runs) =>
      runs.map((run) => {
        if (run.runId !== runId || run.status !== "running") return run;
        const tasks = run.tasks ?? [];
        const task = tasks.find((candidate) => candidate.taskId === taskId);
        if (
          !task ||
          task.status === "completed" ||
          (member && task.owner !== member) ||
          taskIsBlocked(task, tasks)
        ) {
          return run;
        }
        const now = new Date().toISOString();
        const updated: TeamTask = {
          ...task,
          status: "completed",
          ...(member ? { owner: member } : {}),
          completedAt: now,
          updatedAt: now,
        };
        completed = taskView(updated, tasks);
        return {
          ...run,
          tasks: tasks.map((candidate) =>
            candidate.taskId === taskId ? updated : candidate,
          ),
        };
      }),
    teamRunSessions.get(runId),
  );
  return completed;
}

/**
 * The concurrency the scheduler runs a new run with. `serial` runs one member
 * at a time; `parallel` fans out the whole roster, capped by the process-wide
 * member limiter. `auto` leaves ordering to the lead, so the ledger records no
 * claim rather than a number the scheduler did not use.
 */
function teamRunConcurrency(
  mode: TeamRunMode,
  memberCount: number,
): number | undefined {
  if (memberCount <= 0) return undefined;
  if (mode === "serial") return 1;
  if (mode === "parallel") {
    return Math.min(memberCount, MAX_CONCURRENT_TEAM_MEMBERS);
  }
  return undefined;
}

/**
 * Open a team run and make it the current one. Returns the record so the
 * caller can finish it by id even if the session is replaced meanwhile.
 */
export function beginTeamRun(options: BeginTeamRunOptions): TeamRunRecord {
  const members = options.members
    .map((name) => name.trim())
    .filter(Boolean)
    .slice(0, MAX_TEAM_RUN_MEMBERS)
    .map((name) => ({ name, status: "pending" as TeamMemberRunStatus }));
  const concurrency = teamRunConcurrency(options.mode, members.length);
  const run: TeamRunRecord = {
    runId: `team-${uuidv4().slice(0, 8)}`,
    team: options.team.trim(),
    goal: options.goal.trim(),
    mode: options.mode,
    startedAt: new Date().toISOString(),
    status: "running",
    ...(concurrency === undefined ? {} : { concurrency }),
    members,
  };

  if (options.workflowGraph) {
    // Register before the ledger mutation: the change listener paints the
    // graph in the same tick the run is opened.
    rememberTeamWorkflowGraph(run.runId, options.workflowGraph);
  }

  const sessionId =
    teamRunScope.getStore()?.sessionId ??
    SessionManager.getInstance().getCurrentSession().sessionId;
  mutateTeamRuns((runs) => [...runs, run], sessionId);
  teamRunSessions.set(run.runId, sessionId);
  currentTeamRunIds.set(sessionId, run.runId);
  return run;
}

/** A copy: callers read the ledger, the setter owns the persisted object. */
export function getSessionTeamRuns(): TeamRunRecord[] {
  const runs = SessionManager.getInstance().getCurrentSession().teamRuns ?? [];
  return runs.map((run) => ({
    ...run,
    members: run.members.map((member) => ({ ...member })),
    ...(run.briefs
      ? { briefs: run.briefs.map((brief) => ({ ...brief })) }
      : {}),
    ...(run.tasks
      ? {
          tasks: run.tasks.map((task) => ({
            ...task,
            dependsOn: [...task.dependsOn],
          })),
        }
      : {}),
  }));
}

/**
 * The run this session has open. `sessionId` names the session to answer
 * for; without it the run of the session the caller is working in applies.
 */
export function getCurrentTeamRunId(sessionId?: string): string | undefined {
  const scope = teamRunScope.getStore();
  if (scope && sessionId === undefined) {
    return scope.runId;
  }
  const target =
    sessionId ??
    scope?.sessionId ??
    SessionManager.getInstance().getSessionId();
  return currentTeamRunIds.get(target);
}

function currentRun(sessionId?: string): TeamRunRecord | undefined {
  const runId = getCurrentTeamRunId(sessionId);
  if (!runId) return undefined;
  const scope = teamRunScope.getStore();
  const target =
    sessionId ??
    scope?.sessionId ??
    SessionManager.getInstance().getSessionId();
  const session =
    loadSessionById(target) ?? SessionManager.getInstance().getCurrentSession();
  return session?.teamRuns?.find((run) => run.runId === runId);
}

/**
 * The current run when `memberName` is one of its members. The lead is not a
 * member, so the lead's own dispatch is not attributed as member work.
 */
export function getCurrentTeamRunMember(
  memberName: string,
): { runId: string } | undefined {
  const run = currentRun();
  if (!run) return undefined;
  const name = memberName?.trim();
  return run.members.some((member) => member.name === name)
    ? { runId: run.runId }
    : undefined;
}

export function startTeamMemberRun(
  runId: string,
  memberName: string,
  model?: string,
): void {
  mutateTeamRuns(
    (runs) =>
      runs.map((run) => {
        if (run.runId !== runId || run.status !== "running") return run;
        return {
          ...run,
          members: run.members.map((member) => {
            if (member.name !== memberName) return member;
            return {
              name: member.name,
              ...(model ? { model } : {}),
              status: "running" as TeamMemberRunStatus,
              startedAt: new Date().toISOString(),
            };
          }),
        };
      }),
    teamRunSessions.get(runId),
  );
}

export function finishTeamMemberRun(
  runId: string,
  memberName: string,
  outcome: {
    success: boolean;
    subagentSessionId?: string;
    error?: string;
    /**
     * A user stop (or an aborted run) is its own terminal state: the member did
     * not fail on its own work, and the ledger must say so.
     */
    cancelled?: boolean;
    /**
     * The member's final response text. The executor passes it only for a
     * successful finish, so a failed member's ledger entry carries no report.
     */
    report?: string;
  },
): void {
  mutateTeamRuns(
    (runs) =>
      runs.map((run) => {
        if (run.runId !== runId || run.status !== "running") return run;
        return {
          ...run,
          members: run.members.map((member) => {
            if (member.name !== memberName) return member;
            const finished: TeamRunMemberRecord = {
              ...member,
              status: (outcome.cancelled
                ? "cancelled"
                : outcome.success
                  ? "completed"
                  : "failed") as TeamMemberRunStatus,
              finishedAt: new Date().toISOString(),
            };
            if (outcome.subagentSessionId) {
              finished.subagentSessionId = outcome.subagentSessionId;
            }
            if (outcome.success && outcome.report !== undefined) {
              finished.report = outcome.report;
            } else {
              delete finished.report;
            }
            if (!outcome.success && outcome.error) {
              finished.error = outcome.error;
            } else {
              delete finished.error;
            }
            return finished;
          }),
        };
      }),
    teamRunSessions.get(runId),
  );
}

/**
 * Settle a run. Called on every exit from SummonTeam, so a failed lead does not
 * leave the ledger claiming the run is still active.
 */
export function finishTeamRun(runId: string, status: TeamRunStatus): void {
  mutateTeamRuns(
    (runs) =>
      runs.map((run) => (run.runId === runId ? { ...run, status } : run)),
    teamRunSessions.get(runId),
  );
  teamRunSessions.delete(runId);
  for (const [sessionId, currentRunId] of currentTeamRunIds) {
    if (currentRunId === runId) {
      currentTeamRunIds.delete(sessionId);
    }
  }
}

/** Test and /clear seam: forget the ledger and any in-flight run id. */
export function clearSessionTeamRuns(): void {
  const sessionId = SessionManager.getInstance().getCurrentSession().sessionId;
  forgetSessionTeamState(sessionId);
  mutateTeamRuns(() => [], sessionId);
}

/**
 * A session that no longer exists owns no team state. Drop its run pointers,
 * its run-to-session ownership and its remembered workflow graphs so a closed
 * or deleted session leaks nothing into a live one. The persisted ledger of a
 * remaining session is untouched.
 */
export function forgetSessionTeamState(sessionId: string): void {
  clearDeliveredNotes(sessionId);
  currentTeamRunIds.delete(sessionId);
  for (const [runId, ownerSessionId] of teamRunSessions) {
    if (ownerSessionId !== sessionId) continue;
    teamRunSessions.delete(runId);
    forgetTeamWorkflowGraph(runId);
  }
}

/**
 * A kill cannot run SummonTeam's finally, so the transcript a dead process
 * saved can still show a run as active. Nothing owns that run now: settle it
 * and its unfinished members as failed, so a resumed session does not keep
 * reporting a team at work that no longer exists.
 */
function settleStaleTeamRuns(
  runs: TeamRunRecord[],
  activeRunId?: string,
): TeamRunRecord[] {
  let settled = false;
  const normalized = runs.map((run) => {
    if (run.status !== "running" || run.runId === activeRunId) return run;
    settled = true;
    const finishedAt = new Date().toISOString();
    return {
      ...run,
      status: "failed" as TeamRunStatus,
      members: run.members.map((member) => {
        if (
          member.status === "completed" ||
          member.status === "failed" ||
          member.status === "cancelled"
        ) {
          return member;
        }
        const interrupted: TeamRunMemberRecord = {
          ...member,
          status: "failed" as TeamMemberRunStatus,
          finishedAt,
          error: "Subagent execution was interrupted by a process restart.",
        };
        delete interrupted.report;
        return interrupted;
      }),
    };
  });
  return settled ? normalized : runs;
}

/**
 * Stored on the session like the output style, so a resumed conversation is
 * still in the mode of work it was in, and a new session starts at the default
 * rather than inheriting one nobody chose.
 */
export function setSessionPromptProfile(name: string | undefined): void {
  const manager = SessionManager.getInstance();
  const session = manager.getCurrentSession();
  const normalized = name?.trim();
  if (normalized) {
    session.promptProfile = normalized;
  } else {
    delete session.promptProfile;
  }
  manager.updateHistory(session.history);
}

export function setSessionGoal(goal: string | undefined): void {
  const manager = SessionManager.getInstance();
  const session = manager.getCurrentSession();
  const normalized = goal?.trim();
  const previous = session.goal?.trim();
  if (normalized) {
    session.goal = normalized;
  } else {
    delete session.goal;
  }
  // A lifecycle belongs to one objective. Clearing the goal drops it, and a
  // different objective must start at iteration 1 rather than inherit the old
  // iterations.
  if (normalized !== previous) {
    delete session.goalState;
  }
  manager.updateHistory(session.history);
}

/**
 * The live session this process is running, or null when `sessionId` is not the
 * current one. The app-server translator reads this first so the Todo plan it
 * records is the in-flight array, not the transcript as it was at turn start.
 */
export function getLiveSession(sessionId: string): Session | null {
  const manager = SessionManager.getInstance();
  return manager.hasSession() && manager.getSessionId() === sessionId
    ? manager.getCurrentSession()
    : null;
}

/**
 * Persist the observed goal lifecycle on the session that owns it.
 *
 * The live session is mutated in place so the app-server's own end-of-turn
 * `sessionStore.sync(session)` writes the same object this function does;
 * writing to a separately loaded copy would let that later save revert it.
 * A null writes the clear, not a partial object the v4 schema would reject.
 */
export function persistSessionGoalState(
  sessionId: string,
  goalState: SessionGoalState | null,
): void {
  const live = getLiveSession(sessionId);
  const session = live ?? loadSessionById(sessionId);
  if (!session) {
    return;
  }
  if (goalState) {
    session.goalState = goalState;
  } else {
    delete session.goalState;
  }
  try {
    sessionStore.sync(session);
  } catch (error) {
    logger.error("Error persisting goal state:", error);
  }
}

/**
 * Persist a delegated run as its own session so it can be inspected later.
 *
 * The child is linked back to the session that spawned it and marked
 * delegated, which keeps it out of the root session list while leaving it
 * reachable through the parent.
 */
export function saveSubagentSession(options: {
  parentSessionId: string;
  subagentType: string;
  history: ChatHistoryItem[];
  /**
   * The depth the dispatch actually ran at. A team member is dispatched from
   * inside the lead's run, so reading the live session's depth here would
   * record the lead's parent rather than the member's own level.
   */
  delegationDepth?: number;
}): Session {
  const { parentSessionId, subagentType, history } = options;
  const child: Session = {
    sessionId: `${parentSessionId}:${uuidv4().slice(0, 8)}`,
    title: `${subagentType} session`,
    workspaceDirectory: process.cwd(),
    history,
    parentSessionId,
    subagentType,
    delegationDepth:
      options.delegationDepth ??
      delegationDepthOf({
        delegationDepth: getCurrentSession().delegationDepth,
      }) + 1,
    pendingSubagentMessages: [],
    usage: {
      totalCost: 0,
      promptTokens: 0,
      completionTokens: 0,
      promptTokensDetails: {
        cachedTokens: 0,
        cacheWriteTokens: 0,
      },
    },
  };

  historyAdapter.save(getSessionPersistenceSnapshot(child));
  return child;
}

/**
 * Estimate the dollar cost of tokens no ledger row recorded, from the model
 * the child ran on: the shared price table first, the coarse fallback rate
 * for a model the table does not cover. This is an estimate by construction
 * and only ever fills the gap the recorded rows leave.
 */
function estimateChildCost(
  modelName: string,
  promptTokens: number,
  completionTokens: number,
  cachedTokens: number,
  cacheWriteTokens: number,
): number {
  const priced = calculateRequestCost(detectProvider(modelName), modelName, {
    promptTokens,
    completionTokens,
    promptTokensDetails: { cachedTokens, cacheWriteTokens },
  });
  return priced
    ? priced.cost
    : calculateFallbackCost(promptTokens, completionTokens);
}

/**
 * The child's cumulative usage: tokens summed from the transcript the same
 * way the parent's `SessionManager.trackUsage` sums its requests, and cost
 * measured rather than left at zero.
 *
 * Cost comes first from the session ledger's per-agent rows: the usage
 * telemetry already priced every round of this child under its session id,
 * so those rows are the real recorded spend. The transcript can hold rounds
 * the rows do not — a resume in a fresh process, a history carried into a
 * new child session — and that unrecorded remainder is estimated from the
 * child's model when the caller supplies it. Without a model name and
 * without rows there is nothing honest to price with, so cost stays 0
 * rather than becoming a guess. Only assistant messages that reported
 * usage contribute tokens; a run that reported nothing leaves zeros.
 */
function usageFromChildHistory(
  history: readonly ChatHistoryItem[],
  options: { sessionId?: string; modelName?: string } = {},
): SessionUsage {
  let promptTokens = 0;
  let completionTokens = 0;
  let cachedTokens = 0;
  let cacheWriteTokens = 0;
  for (const item of history) {
    const message = item.message;
    if (message.role !== "assistant" || !message.usage) {
      continue;
    }
    promptTokens += message.usage.promptTokens ?? 0;
    completionTokens += message.usage.completionTokens ?? 0;
    cachedTokens += message.usage.promptTokensDetails?.cachedTokens ?? 0;
    cacheWriteTokens +=
      message.usage.promptTokensDetails?.cacheWriteTokens ?? 0;
  }

  const recorded = (SessionManager.getInstance().getUsage().agentRows ?? [])
    .filter(
      (row) =>
        options.sessionId !== undefined && row.sessionId === options.sessionId,
    )
    .reduce(
      (sum, row) => ({
        cost: sum.cost + row.cost,
        promptTokens: sum.promptTokens + row.promptTokens,
        completionTokens: sum.completionTokens + row.completionTokens,
      }),
      { cost: 0, promptTokens: 0, completionTokens: 0 },
    );
  const recordedTokens = recorded.promptTokens + recorded.completionTokens;
  // Rows that recorded no tokens price nothing; they are not evidence the
  // spend was zero, so they do not block the estimate.
  const hasRecorded = recordedTokens > 0;

  let totalCost = hasRecorded ? recorded.cost : 0;
  if (options.modelName) {
    // Price only what the rows did not already price. Cache tokens cannot
    // be split between recorded and unrecorded rounds, so they join the
    // estimate only when nothing was recorded at all.
    const unrecordedPrompt = Math.max(
      0,
      promptTokens - (hasRecorded ? recorded.promptTokens : 0),
    );
    const unrecordedCompletion = Math.max(
      0,
      completionTokens - (hasRecorded ? recorded.completionTokens : 0),
    );
    if (unrecordedPrompt > 0 || unrecordedCompletion > 0) {
      totalCost += estimateChildCost(
        options.modelName,
        unrecordedPrompt,
        unrecordedCompletion,
        hasRecorded ? 0 : cachedTokens,
        hasRecorded ? 0 : cacheWriteTokens,
      );
    }
  }

  return {
    totalCost,
    // Compaction can drop reported rounds from the transcript while the
    // ledger rows keep them; the larger figure is the cumulative truth.
    promptTokens: Math.max(promptTokens, recorded.promptTokens),
    completionTokens: Math.max(completionTokens, recorded.completionTokens),
    promptTokensDetails: { cachedTokens, cacheWriteTokens },
  };
}

/**
 * Update the child session a dispatch created at start, so a running or failed
 * transcript is real and its pending/settled counters are measured from it.
 * A `notice` is a host message (cancellation or failure) and is appended once.
 */
export function updateSubagentSession(options: {
  sessionId: string;
  history: ChatHistoryItem[];
  /** Append a host notice when the transcript does not already end with it. */
  notice?: string;
  /** Use a measured usage; otherwise the transcript's reported usage is summed. */
  usage?: SessionUsage;
  /**
   * The model id the child ran on, used to estimate the cost of any rounds
   * the session ledger's per-agent rows did not record. Callers that know
   * the model (the executor does) pass it; without it only recorded cost
   * counts.
   */
  modelName?: string;
  /** Replace the durable parent-message inbox for this child. */
  pendingMessages?: string[];
}): Session | null {
  const child = loadSessionById(options.sessionId);
  if (!child) {
    return null;
  }
  const history = [...options.history];
  if (options.notice) {
    // The escape handler already records the same notice; a later item between
    // the two writes must not turn it into a second one.
    const alreadyNoted = history.some(
      (item) =>
        item.message?.role === "user" &&
        item.message.content === options.notice,
    );
    if (!alreadyNoted) {
      history.push({
        message: { role: "user", content: options.notice },
        contextItems: [],
      } as ChatHistoryItem);
    }
  }
  child.history = history;
  child.usage =
    options.usage ??
    usageFromChildHistory(history, {
      sessionId: options.sessionId,
      modelName: options.modelName,
    });
  if (options.pendingMessages !== undefined) {
    child.pendingSubagentMessages = [...options.pendingMessages];
  }
  try {
    sessionStore.sync(getSessionPersistenceSnapshot(child));
  } catch (error) {
    logger.error("Error updating subagent session:", error);
    return null;
  }
  return child;
}

/**
 * Sessions spawned by a delegated run, newest first. Used by the parent to
 * offer navigation into the subagent transcripts.
 */
export function listSubagentSessions(
  parentSessionId: string,
): ExtendedSessionMetadata[] {
  try {
    return sessionStore
      .list({
        parentSessionId,
        includeSubagents: true,
      })
      .map((metadata) => ({ ...metadata, isRemote: false }));
  } catch (error) {
    logger.error("Error listing subagent sessions:", error);
    return [];
  }
}

export type { SubagentRetentionOptions, SubagentRetentionResult };

/**
 * Prune finished child sessions past the retention bounds (90 days or
 * 2 GiB of child transcripts by default), leaving every running child
 * alone: synchronous dispatches are known through the live-run registry,
 * background ones through the runtime run records, and a child waiting for
 * parent input counts as running because a resume continues it. This is
 * the callable seam for a startup/maintenance hook; nothing schedules it
 * yet.
 */
export function pruneSubagentSessions(
  options: SubagentRetentionOptions = {},
): SubagentRetentionResult {
  const active = new Set<string>([
    ...activeSubagentSessionIds(),
    ...listSubagentRuns()
      .filter(
        (run) =>
          run.status === "pending" ||
          run.status === "running" ||
          run.status === "waiting_input",
      )
      .map((run) => run.sessionId),
    ...(options.activeSessionIds ?? []),
  ]);
  return sessionStore.pruneSubagentSessions({
    ...options,
    activeSessionIds: active,
  });
}

/**
 * Get the current session
 */
export function getCurrentSession(): Session {
  return SessionManager.getInstance().getCurrentSession();
}

/**
 * Start a new session with a new sessionId
 */
export function startNewSession(history: ChatHistoryItem[] = []): Session {
  const manager = SessionManager.getInstance();

  // The session being replaced is gone as a live session: drop its team
  // state before the switch so nothing outlives it.
  if (manager.hasSession()) {
    forgetSessionTeamState(manager.getSessionId());
  }

  // Clear the current session from memory (don't delete the file) and stop
  // owning its transcript before switching to the new one.
  releaseActiveLease();
  manager.clear();

  // Create a new session with a new sessionId
  const newSession: Session = {
    sessionId: uuidv4(),
    title: DEFAULT_SESSION_TITLE,
    workspaceDirectory: process.cwd(),
    history,
    usage: {
      totalCost: 0,
      promptTokens: 0,
      completionTokens: 0,
      promptTokensDetails: {
        cachedTokens: 0,
        cacheWriteTokens: 0,
      },
    },
  };

  sessionStore.ensureSession(newSession);
  manager.setSession(newSession);
  return newSession;
}

/**
 * Row dimensions a single request can carry into the session ledger: which
 * agent ran it, and whether that round rewrote the system prompt.
 */
export interface SessionUsageMeta {
  agentType?: string;
  sessionId?: string;
  systemPromptRewritten?: boolean;
}

/**
 * The bucket a compaction's reduction ratio falls into. Below the worthwhile
 * floor the summary bought almost nothing; above it the buckets show whether
 * compaction typically halves the history or barely trims it.
 */
export function compactionReductionBucket(
  reductionRatio: number,
): CompactionReductionBucket {
  if (reductionRatio < DEFAULT_TURN_BUDGET_LIMITS.compactionMinReductionRatio) {
    return "threshold_floor";
  }
  if (reductionRatio < 0.5) {
    return "lt_50";
  }
  if (reductionRatio < 0.8) {
    return "50_79";
  }
  if (reductionRatio < 1) {
    return "80_99";
  }
  return "gte_100";
}

/**
 * Track cost for the current session
 */
export function trackSessionUsage(
  cost: number,
  usage: Usage,
  kind: "turn" | "compaction" = "turn",
  unpriced: boolean = false,
  meta?: SessionUsageMeta,
): void {
  SessionManager.getInstance().trackUsage(cost, usage, kind, unpriced, meta);
}

/**
 * Book one completed compaction's reduction ratio into the session's buckets.
 */
export function trackCompactionReduction(reductionRatio: number): void {
  SessionManager.getInstance().trackCompactionReduction(reductionRatio);
}

/**
 * Count a request whose usage never arrived, so the session says how many of
 * its requests the numbers beside it actually cover.
 */
export function noteUnreportedRequest(): void {
  SessionManager.getInstance().noteUnreportedUsage();
}

/**
 * Get the total cost for the current session
 */
export function getTotalSessionCost(): number {
  return SessionManager.getInstance().getTotalCost();
}

/**
 * Get the full usage statistics for the current session
 */
export function getSessionUsage(): SessionUsage {
  return SessionManager.getInstance().getUsage();
}
