/* eslint-disable max-classes-per-file, max-lines */
import { randomUUID } from "crypto";
import fs from "fs";
import os from "os";
import path from "path";
import { isDeepStrictEqual } from "util";

import type {
  BaseSessionMetadata,
  ChatHistoryItem,
  Session,
  TeamRunRecord,
  ToolCallState,
} from "../index.js";
import { writeFileAtomically } from "../util/atomicWrite.js";
import { canonicalPath } from "../util/canonicalPath.js";
import { globalDirOverride } from "../util/globalDir.js";
import { logger } from "../util/log.js";

import { DEFAULT_SESSION_TITLE } from "../config/constants.js";
import { resolveWithin } from "../utils/pathGuard.js";

import {
  assertSessionId,
  ensureSessionRoot,
  fsSessionName,
  getLegacySessionPath,
  getLegacySessionScopedDir,
  getLegacySessionsListPath,
  getSessionDir,
  getSessionLeasePath,
  getSessionMetaPath,
  getSessionRoot,
  getSessionSnapshotPath,
  getSessionsTrashDir,
  getTranscriptPath,
} from "./paths.js";
import { installSignalFlush } from "./signalFlush.js";
import {
  SessionTreeTracker,
  type SessionTreeView,
  type TreeRecordLike,
} from "./tree.js";

/**
 * How many deleted sessions the trash keeps. A conversation the user asked to
 * delete stays recoverable here; older ones than this are past saving, which
 * keeps the trash from growing without bound.
 */
const TRASH_KEEP_COUNT = 50;

/**
 * A session that grows past this is compacted: the transcript is rewritten as
 * one snapshot of the visible history, dropping record bodies that compaction
 * and rewind had already replaced. Without a cap a transcript only ever grows;
 * a long-running session can reach hundreds of megabytes of superseded tool
 * output that no load will ever read again.
 */
const DEFAULT_MAX_TRANSCRIPT_BYTES = 32 * 1024 * 1024;

/**
 * How many appended records a session may accumulate before its projection is
 * written to `snapshot.json`. Loading then reads the projection plus at most
 * this many tail records instead of replaying the whole log.
 */
const DEFAULT_SNAPSHOT_EVERY_RECORDS = 500;

function maxTranscriptBytes(): number {
  const raw = Number(process.env.TNT_SESSION_MAX_BYTES);
  return Number.isFinite(raw) && raw > 0 ? raw : DEFAULT_MAX_TRANSCRIPT_BYTES;
}

function snapshotEveryRecords(): number {
  const raw = Number(process.env.TNT_SESSION_SNAPSHOT_EVERY);
  return Number.isFinite(raw) && raw > 0
    ? Math.floor(raw)
    : DEFAULT_SNAPSHOT_EVERY_RECORDS;
}

/**
 * Write-coalescing windows for the sync path. State-only changes (session
 * scalars, tool status flips without a result) merge for this long before
 * they append; a continuous burst still flushes by the max wait. Records
 * that carry content - a new message, a tool result, a compaction - never
 * wait. `meta.json` is a listing cache, so its atomic rewrite is throttled
 * to at most one per window; the transcript append itself is not delayed.
 */
export const STATE_SYNC_DEBOUNCE_MS = 200;
export const STATE_SYNC_MAX_WAIT_MS = 1_000;
export const META_WRITE_THROTTLE_MS = 1_000;

/**
 * How long a finished child (subagent) session is kept, and how much disk
 * all child sessions may hold between them. Delegation manufactures child
 * transcripts far faster than the user manufactures conversations — a
 * workflow fan-out multiplies that — so children get a retention bound the
 * root sessions deliberately do not: whichever bound is hit first, the
 * oldest finished children go (into the trash, like any other delete).
 */
export const DEFAULT_SUBAGENT_RETENTION_DAYS = 90;
export const DEFAULT_SUBAGENT_RETENTION_MAX_BYTES = 2 * 1024 * 1024 * 1024;

export interface SubagentRetentionOptions {
  /** Keep finished child sessions at most this many days. Default 90. */
  retentionDays?: number;
  /** Keep all child sessions within this many bytes. Default 2 GiB. */
  maxTotalBytes?: number;
  /**
   * Child sessions known to still be running (the caller owns that
   * knowledge; the store only sees files). Never pruned, whatever their
   * age or size. Sessions leased by another live process are likewise
   * skipped.
   */
  activeSessionIds?: Iterable<string>;
  /** Report what would be pruned without deleting anything. */
  dryRun?: boolean;
  /** Test seam for the clock the age bound is measured against. */
  now?: number;
}

export interface SubagentRetentionResult {
  /** Child sessions pruned (or, under `dryRun`, that would be pruned). */
  prunedSessionIds: string[];
  /** Child sessions examined. */
  scanned: number;
  /** Bytes the surviving child sessions hold after the prune. */
  remainingBytes: number;
}

/**
 * How long an unreadable lock file is treated as a claim still being
 * written rather than debris a crashed holder left behind.
 */
const LEASE_CLAIM_GRACE_MS = 30_000;

/**
 * The persisted form of one session.
 *
 * The transcript is append-only. `meta.json` is a derived cache for listing:
 * it can always be rebuilt from the log, and it is written atomically so a
 * concurrent reader never sees half a session.
 */
export type SessionSource =
  "cli" | "acp" | "serve" | "subagent" | "import" | "review";

export interface SessionMeta extends BaseSessionMetadata {
  dateCreated: string;
  updatedAt: string;
  firstUserMessage?: string;
  source: SessionSource;
  parentSessionId?: string;
  subagentType?: string;
  delegationDepth?: number;
  /** Stable workspace identity; falls back to the workspace path when absent. */
  workspaceIdentity?: string;
  /** Set by an app-server close; the session stays readable but is not listed. */
  archived?: boolean;
  schemaVersion: 2;
  entryCount: number;
  sizeBytes: number;
}

export interface SessionHeaderRecord {
  type: "session";
  version: 2;
  sessionId: string;
  createdAt: string;
  cwd: string;
  workspaceIdentity?: string;
  title: string;
  source: SessionSource;
  parentSessionId?: string;
  subagentType?: string;
  delegationDepth?: number;
  /** Fresh id written when the transcript is compacted; stale snapshots mismatch. */
  generation?: string;
}

export interface SessionMessageRecord {
  type: "message";
  messageId: string;
  parentId: string | null;
  timestamp: string;
  item: ChatHistoryItem;
}

/** One tool call state's changed fields, keyed by the call it belongs to. */
export interface ToolCallStatePatch {
  toolCallId: string;
  fields: Partial<ToolCallState>;
  removedFields?: string[];
}

/**
 * A field-level update to one history item. Only what changed is written:
 * top-level item fields in `fields`/`removedFields`, and per-call changes
 * split into added states (whole, they are new content), changed states
 * (field-level, so a status flip after a large output does not rewrite the
 * output), removals, and an explicit order when the surviving states were
 * rearranged. A parallel tool batch therefore appends each result once
 * instead of re-appending every earlier result with each new one.
 *
 * Records written before this shape carry the whole replacement in `item`;
 * replay still accepts those, so old transcripts resume unchanged.
 */
export interface SessionMessagePatchRecord {
  type: "message-patch";
  messageId: string;
  timestamp: string;
  /** Legacy whole-item patch; absent on field-level records. */
  item?: ChatHistoryItem;
  fields?: Partial<ChatHistoryItem>;
  removedFields?: string[];
  /** States whose toolCallId was not present before, written whole. */
  toolCallStates?: ToolCallState[];
  toolCallStatePatches?: ToolCallStatePatch[];
  removedToolCallIds?: string[];
  toolCallStateOrder?: string[];
}

export interface SessionCompactionRecord {
  type: "compaction";
  timestamp: string;
  firstKeptMessageId: string;
  /** The visible history after compaction; the log keeps the older bodies. */
  history: ChatHistoryItem[];
  summary?: string;
}

export interface SessionInfoRecord {
  type: "session-info";
  timestamp: string;
  title?: string;
  mode?: Session["mode"];
  chatModelTitle?: Session["chatModelTitle"];
  usage?: Session["usage"];
  goal?: string | null;
  outputStyle?: string;
  promptProfile?: string;
  activeTeam?: string;
  teamModelOverrides?: Record<string, string>;
  teamRuns?: TeamRunRecord[];
  /** null is an explicit clear; undefined means the record predates the field. */
  pendingSubagentMessages?: string[] | null;
  /** null is an explicit clear; undefined means the record predates the field. */
  goalState?: Session["goalState"] | null;
}

export interface SessionRewindRecord {
  type: "rewind";
  timestamp: string;
  messageId: string | null;
}

export interface SessionSnapshotRecord {
  type: "snapshot";
  timestamp: string;
  history: ChatHistoryItem[];
}

/**
 * The conversation moved to another entry of the tree.
 *
 * A rewind can only express "the visible history is a prefix of itself", which
 * is why a divergence used to duplicate bodies. A checkout names the entry the
 * conversation continues from, so the projection is rebuilt from the tree and a
 * sibling branch costs one record, not its transcript again.
 *
 * `branch` describes the summary written with the switch: which entry it
 * stands for (`messageId`) and how much of the tree it covers, so the picker
 * can label the node without re-reading the summary.
 */
export interface SessionCheckoutRecord {
  type: "checkout";
  timestamp: string;
  /** The entry the conversation continues from; null is an empty history. */
  leafId: string | null;
  branch?: {
    messageId: string;
    fromLeafId: string | null;
    entries: number;
  };
}

export type SessionRecord =
  | SessionHeaderRecord
  | SessionMessageRecord
  | SessionMessagePatchRecord
  | SessionCompactionRecord
  | SessionInfoRecord
  | SessionRewindRecord
  | SessionSnapshotRecord
  | SessionCheckoutRecord;

type SessionInfoFields = Omit<SessionInfoRecord, "type" | "timestamp">;

/**
 * The sidecar projection used to open a long session without replaying its
 * whole transcript. `transcriptBytes` is the log length the projection already
 * accounts for; a log shorter than that was rewritten and the file is stale.
 */
export interface SessionSnapshotFile {
  version: 1;
  timestamp: string;
  transcriptBytes: number;
  /** Generation of the transcript header this projection was made from. */
  generation?: string;
  header: SessionHeaderRecord;
  info: SessionInfoFields;
  history: ChatHistoryItem[];
}

export interface LoadedSession {
  session: Session;
  meta: SessionMeta;
  origin: "v2" | "legacy";
}

export interface SessionCheckoutOptions {
  /** The entry the conversation continues from; null is an empty history. */
  leafId: string | null;
  /** Appended after the path: the summary of the branch being left. */
  summaryItem?: ChatHistoryItem;
  /** What the summary covers, recorded beside it for the picker. */
  summaryOf?: { fromLeafId: string | null; entries: number };
}

export interface SessionCheckoutResult {
  /** The history the caller installs as the live session's. */
  history: ChatHistoryItem[];
  /** Where the conversation now continues from. */
  leafId: string | null;
}

export type SessionStoreErrorCode =
  "INVALID_ID" | "CORRUPT" | "LEASED" | "NOT_FOUND" | "CONFLICT" | "TOO_LARGE";

export class SessionStoreError extends Error {
  constructor(
    readonly code: SessionStoreErrorCode,
    message: string,
  ) {
    super(message);
    this.name = "SessionStoreError";
  }
}

export interface SessionLeaseHolder {
  pid: number;
  writerId: string;
  startedAt: string;
}

export class SessionLeaseError extends SessionStoreError {
  constructor(
    readonly sessionId: string,
    readonly holder?: SessionLeaseHolder,
  ) {
    super(
      "LEASED",
      `Session ${sessionId} is already open${
        holder ? ` by pid ${holder.pid}` : ""
      }`,
    );
    this.name = "SessionLeaseError";
  }
}

interface SessionScalars {
  title: string;
  mode?: Session["mode"];
  chatModelTitle?: Session["chatModelTitle"];
  usage?: Session["usage"];
  goal?: string;
  outputStyle?: string;
  promptProfile?: string;
  activeTeam?: string;
  teamModelOverrides?: Record<string, string>;
  teamRuns?: TeamRunRecord[];
  pendingSubagentMessages?: string[];
  goalState?: Session["goalState"];
}

interface BoundSession {
  history: ChatHistoryItem[];
  scalars: SessionScalars;
  meta: SessionMeta;
  origin: "v2" | "legacy";
  compactionIds: Set<string>;
  recordsSinceSnapshot: number;
}

export interface SessionStoreListOptions {
  cwd?: string;
  limit?: number;
  offset?: number;
  includeSubagents?: boolean;
  parentSessionId?: string;
  includeEmpty?: boolean;
  /** Archived sessions are hidden unless the caller explicitly asks for them. */
  includeArchived?: boolean;
  /**
   * Hide sessions another live process is writing. A resume that picks one
   * would fail on the lease, and every TNT window shares this list.
   */
  excludeLeased?: boolean;
}

type ItemWithId = ChatHistoryItem & { messageId?: string };
type ItemWithMessageTimestamp = ChatHistoryItem & { messageTimestamp?: string };

/**
 * The store stamps each history item with the ISO time of the record that
 * introduced it. The message projection uses that as `time.created`; it is not
 * part of the core `ChatHistoryItem` contract because only persistence knows
 * when a message entered the transcript.
 */
export function messageTimestampOf(item: ChatHistoryItem): string | undefined {
  const value = (item as ItemWithMessageTimestamp).messageTimestamp;
  return typeof value === "string" && value.length > 0 ? value : undefined;
}

export function setMessageTimestamp(item: ChatHistoryItem, iso: string): void {
  (item as ItemWithMessageTimestamp).messageTimestamp = iso;
}

function stampMissingTimestamps(
  items: readonly ChatHistoryItem[],
  iso: string,
): void {
  for (const item of items) {
    if (messageTimestampOf(item) === undefined) {
      setMessageTimestamp(item, iso);
    }
  }
}

/**
 * The form of an item that may reach disk. `calling` is a live-process fact:
 * it says a tool is executing right now, which is false the moment the
 * process stops, and flipping into it used to cost one patch per call in a
 * parallel batch. It is persisted as `generated` (ready, not finished), so
 * a crash mid-batch resumes with the call unanswered and
 * `repairDanglingToolCalls` closes it as interrupted - the same outcome as
 * before, without the status-flip writes. The live item is not mutated.
 */
function normalizeItemForPersist(item: ChatHistoryItem): ChatHistoryItem {
  const states = item.toolCallStates;
  if (!states?.some((state) => state.status === "calling")) return item;
  return {
    ...item,
    toolCallStates: states.map((state) =>
      state.status === "calling"
        ? { ...state, status: "generated" as const }
        : state,
    ),
  };
}

function normalizeHistoryForPersist(
  history: readonly ChatHistoryItem[],
): ChatHistoryItem[] {
  return history.map(normalizeItemForPersist);
}

interface FieldDiff<T> {
  fields: Partial<T>;
  removedFields: string[];
}

/**
 * Top-level field diff between two versions of one object. A key whose new
 * value is `undefined` counts as removed: JSON would drop it anyway, and
 * replay has to delete the old value rather than keep it.
 */
function diffFields<T extends object>(
  previous: T,
  next: T,
  excluded: ReadonlySet<string>,
): FieldDiff<T> {
  const fields: Record<string, unknown> = {};
  const removedFields: string[] = [];
  const prev = previous as Record<string, unknown>;
  const curr = next as Record<string, unknown>;
  for (const key of new Set([...Object.keys(prev), ...Object.keys(curr)])) {
    if (excluded.has(key)) continue;
    if (isDeepStrictEqual(prev[key], curr[key])) continue;
    if (curr[key] === undefined) removedFields.push(key);
    else fields[key] = curr[key];
  }
  return { fields: fields as Partial<T>, removedFields };
}

const ITEM_DIFF_EXCLUDED: ReadonlySet<string> = new Set([
  "messageId",
  "messageTimestamp",
  "toolCallStates",
]);
const STATE_DIFF_EXCLUDED: ReadonlySet<string> = new Set(["toolCallId"]);

/** States keyed by call id, or null when ids are missing or duplicated. */
function statesById(
  states: ToolCallState[],
): Map<string, ToolCallState> | null {
  const byId = new Map<string, ToolCallState>();
  for (const state of states) {
    if (!state?.toolCallId || byId.has(state.toolCallId)) return null;
    byId.set(state.toolCallId, state);
  }
  return byId;
}

/**
 * The field-level patch that turns `previous` into `next`, or null when
 * nothing persistable changed (identity and stamp churn only). Both sides
 * are already normalized, so a `calling` flip never reaches this diff.
 */
function buildMessagePatch(
  previous: ChatHistoryItem,
  next: ChatHistoryItem,
  messageId: string,
  timestamp: string,
): SessionMessagePatchRecord | null {
  const { fields, removedFields } = diffFields(
    previous,
    next,
    ITEM_DIFF_EXCLUDED,
  );
  const record: SessionMessagePatchRecord = {
    type: "message-patch",
    messageId,
    timestamp,
  };
  if (Object.keys(fields).length > 0) record.fields = fields;
  if (removedFields.length > 0) record.removedFields = removedFields;

  const prevStates = previous.toolCallStates;
  const nextStates = next.toolCallStates;
  if (!isDeepStrictEqual(prevStates, nextStates)) {
    const prevById = prevStates && nextStates ? statesById(prevStates) : null;
    const nextById = prevStates && nextStates ? statesById(nextStates) : null;
    if (!prevById || !nextById || !prevStates || !nextStates) {
      // Appearing/vanishing wholesale, or ids that cannot key a per-call
      // diff: the array itself is the changed field.
      if (nextStates === undefined) {
        record.removedFields = [
          ...(record.removedFields ?? []),
          "toolCallStates",
        ];
      } else {
        record.fields = { ...record.fields, toolCallStates: nextStates };
      }
    } else {
      const added = nextStates.filter(
        (state) => !prevById.has(state.toolCallId),
      );
      const removed = prevStates
        .filter((state) => !nextById.has(state.toolCallId))
        .map((state) => state.toolCallId);
      const patches: ToolCallStatePatch[] = [];
      for (const state of nextStates) {
        const before = prevById.get(state.toolCallId);
        if (!before || isDeepStrictEqual(before, state)) continue;
        const diff = diffFields(before, state, STATE_DIFF_EXCLUDED);
        if (
          Object.keys(diff.fields).length === 0 &&
          diff.removedFields.length === 0
        ) {
          continue;
        }
        patches.push({
          toolCallId: state.toolCallId,
          fields: diff.fields,
          ...(diff.removedFields.length > 0
            ? { removedFields: diff.removedFields }
            : {}),
        });
      }
      if (added.length > 0) record.toolCallStates = added;
      if (patches.length > 0) record.toolCallStatePatches = patches;
      if (removed.length > 0) record.removedToolCallIds = removed;
      // Replay keeps survivors in place and appends additions; only a
      // rearrangement beyond that needs the order spelled out.
      const replayOrder = [
        ...prevStates
          .map((state) => state.toolCallId)
          .filter((id) => nextById.has(id)),
        ...added.map((state) => state.toolCallId),
      ];
      const nextOrder = nextStates.map((state) => state.toolCallId);
      if (!isDeepStrictEqual(replayOrder, nextOrder)) {
        record.toolCallStateOrder = nextOrder;
      }
    }
  }

  const hasChange =
    record.fields !== undefined ||
    record.removedFields !== undefined ||
    record.toolCallStates !== undefined ||
    record.toolCallStatePatches !== undefined ||
    record.removedToolCallIds !== undefined ||
    record.toolCallStateOrder !== undefined;
  return hasChange ? record : null;
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

/**
 * Replay one patch onto the item it targets. Legacy records replace the
 * item whole; field-level records merge. Malformed pieces are skipped
 * rather than failing the whole resume: the rest of the transcript is
 * still the user's conversation.
 */
function applyFieldEdits(
  target: Record<string, unknown>,
  removedFields: unknown,
  fields: unknown,
): void {
  if (Array.isArray(removedFields)) {
    for (const key of removedFields) {
      if (typeof key === "string") delete target[key];
    }
  }
  if (isRecord(fields)) {
    for (const [key, value] of Object.entries(fields)) {
      target[key] = value;
    }
  }
}

function applyToolCallStatePatches(
  states: ToolCallState[],
  patches: unknown,
): void {
  if (!Array.isArray(patches)) return;
  for (const patch of patches) {
    if (!isRecord(patch) || typeof patch.toolCallId !== "string") {
      continue;
    }
    const index = states.findIndex(
      (state) => state.toolCallId === patch.toolCallId,
    );
    if (index < 0) continue;
    const merged: Record<string, unknown> = { ...states[index] };
    applyFieldEdits(merged, patch.removedFields, patch.fields);
    states[index] = merged as unknown as ToolCallState;
  }
}

function applyToolCallStates(states: ToolCallState[], incoming: unknown): void {
  if (!Array.isArray(incoming)) return;
  for (const state of incoming) {
    if (!isRecord(state) || typeof state.toolCallId !== "string") {
      continue;
    }
    const index = states.findIndex(
      (candidate) => candidate.toolCallId === state.toolCallId,
    );
    if (index >= 0) states[index] = state as unknown as ToolCallState;
    else states.push(state as unknown as ToolCallState);
  }
}

function applyToolCallStateOrder(
  states: ToolCallState[],
  order: unknown,
): ToolCallState[] {
  if (!Array.isArray(order)) return states;
  const byId = new Map(states.map((state) => [state.toolCallId, state]));
  const ordered: ToolCallState[] = [];
  for (const id of order) {
    const state = byId.get(id);
    if (state) {
      ordered.push(state);
      byId.delete(id);
    }
  }
  // Anything the order does not name keeps its relative place at the end.
  ordered.push(...byId.values());
  return ordered;
}

function applyMessagePatch(
  item: ChatHistoryItem,
  record: SessionMessagePatchRecord,
): ChatHistoryItem {
  if (record.item) return record.item;

  const next: Record<string, unknown> = { ...(item as object) };
  applyFieldEdits(next, record.removedFields, record.fields);

  const hasStatePatch =
    record.toolCallStates !== undefined ||
    record.toolCallStatePatches !== undefined ||
    record.removedToolCallIds !== undefined ||
    record.toolCallStateOrder !== undefined;
  if (!hasStatePatch) return next as unknown as ChatHistoryItem;

  let states: ToolCallState[] = Array.isArray(next.toolCallStates)
    ? [...(next.toolCallStates as ToolCallState[])]
    : [];
  if (Array.isArray(record.removedToolCallIds)) {
    const removed = new Set(record.removedToolCallIds);
    states = states.filter((state) => !removed.has(state.toolCallId));
  }
  applyToolCallStatePatches(states, record.toolCallStatePatches);
  applyToolCallStates(states, record.toolCallStates);
  states = applyToolCallStateOrder(states, record.toolCallStateOrder);
  next.toolCallStates = states;

  return next as unknown as ChatHistoryItem;
}

/**
 * Whether a record may wait out the debounce window. Only state flips
 * qualify: session scalars, and patches that touch neither message content
 * nor a tool result. A result (output change, or a terminal status) is the
 * record a crash must not lose, so it - like every new message, compaction
 * and rewind - appends immediately, carrying any deferred state with it.
 */
const DEFERRABLE_ITEM_FIELDS: ReadonlySet<string> = new Set([
  "reasoning",
  "isGatheringContext",
  "modifiers",
  "promptLogs",
  "appliedRules",
]);
const TERMINAL_TOOL_STATUSES: ReadonlySet<string> = new Set([
  "done",
  "errored",
  "canceled",
]);

function isDeferrableRecord(record: SessionRecord): boolean {
  if (record.type === "session-info") return true;
  if (record.type !== "message-patch" || record.item) return false;
  for (const key of Object.keys(record.fields ?? {})) {
    if (!DEFERRABLE_ITEM_FIELDS.has(key)) return false;
  }
  for (const key of record.removedFields ?? []) {
    if (!DEFERRABLE_ITEM_FIELDS.has(key)) return false;
  }
  for (const state of record.toolCallStates ?? []) {
    if (state.output?.length || TERMINAL_TOOL_STATUSES.has(state.status)) {
      return false;
    }
  }
  for (const patch of record.toolCallStatePatches ?? []) {
    if ("output" in patch.fields) return false;
    if (
      patch.fields.status !== undefined &&
      TERMINAL_TOOL_STATUSES.has(patch.fields.status)
    ) {
      return false;
    }
    if (patch.removedFields?.includes("output")) return false;
  }
  return true;
}

function workspaceIdentityOf(session: Session): string | undefined {
  const value = (session as Session & { workspaceIdentity?: string })
    .workspaceIdentity;
  return typeof value === "string" && value.trim().length > 0
    ? value.trim()
    : undefined;
}

function ensureMessageId(item: ChatHistoryItem): string {
  const current = (item as ItemWithId).messageId;
  if (typeof current === "string" && current.length > 0) return current;
  const id = `msg-${randomUUID()}`;
  (item as ItemWithId).messageId = id;
  return id;
}

function isCompactionItem(item: ChatHistoryItem): boolean {
  return (
    item.conversationSummary !== undefined ||
    item.compactionCheckpoint?.kind === "compact-checkpoint"
  );
}

function scalarOf(session: Session): SessionScalars {
  return {
    title: session.title,
    mode: session.mode,
    chatModelTitle: session.chatModelTitle,
    usage: session.usage,
    goal: session.goal,
    outputStyle: session.outputStyle,
    promptProfile: session.promptProfile,
    activeTeam: session.activeTeam,
    teamModelOverrides: session.teamModelOverrides,
    teamRuns: session.teamRuns,
    pendingSubagentMessages: session.pendingSubagentMessages,
    goalState: session.goalState,
  };
}

function sameScalars(a: SessionScalars, b: SessionScalars): boolean {
  return isDeepStrictEqual(a, b);
}

function contentText(content: unknown): string {
  if (typeof content === "string") return content;
  if (Array.isArray(content)) {
    return content
      .map((part) => {
        if (typeof part === "string") return part;
        if (part && typeof part === "object" && "text" in part) {
          return typeof (part as { text?: unknown }).text === "string"
            ? (part as { text: string }).text
            : "";
        }
        return "";
      })
      .join(" ");
  }
  return "";
}

function firstUserPreview(history: ChatHistoryItem[]): string | undefined {
  for (const item of history) {
    if (item.hidden || item.message.role !== "user") continue;
    const text = contentText(item.message.content).trim();
    if (text) return text.slice(0, 200);
  }
  return undefined;
}

function messageCount(history: ChatHistoryItem[]): number {
  return history.filter((item) => item.message.role === "assistant").length;
}

function nowIso(): string {
  return new Date().toISOString();
}

function chmodFile(file: string): void {
  try {
    fs.chmodSync(file, 0o600);
  } catch {
    // Windows and some sandboxes do not support the mode; the write succeeded.
  }
}

function readJsonLine(line: string): unknown {
  return JSON.parse(line) as unknown;
}

function isHeader(value: unknown): value is SessionHeaderRecord {
  return (
    typeof value === "object" &&
    value !== null &&
    (value as { type?: unknown }).type === "session" &&
    (value as { version?: unknown }).version === 2
  );
}

function applyInfo(scalars: SessionScalars, record: SessionInfoFields): void {
  if (record.title !== undefined) scalars.title = record.title;
  if (record.mode !== undefined) scalars.mode = record.mode;
  if (record.chatModelTitle !== undefined)
    scalars.chatModelTitle = record.chatModelTitle;
  if (record.usage !== undefined) scalars.usage = record.usage;
  if (record.goal !== undefined) scalars.goal = record.goal ?? undefined;
  if (record.outputStyle !== undefined)
    scalars.outputStyle = record.outputStyle;
  if (record.promptProfile !== undefined)
    scalars.promptProfile = record.promptProfile;
  if (record.activeTeam !== undefined) scalars.activeTeam = record.activeTeam;
  if (record.teamModelOverrides !== undefined)
    scalars.teamModelOverrides = record.teamModelOverrides;
  if (record.teamRuns !== undefined) scalars.teamRuns = record.teamRuns;
  if (record.pendingSubagentMessages !== undefined) {
    scalars.pendingSubagentMessages =
      record.pendingSubagentMessages ?? undefined;
  }
  if (record.goalState !== undefined) {
    scalars.goalState = record.goalState ?? undefined;
  }
}

// eslint-disable-next-line max-statements
function projectRecords(
  records: SessionRecord[],
  base?: SessionSnapshotFile,
): {
  header: SessionHeaderRecord;
  history: ChatHistoryItem[];
  scalars: SessionScalars;
  compactionIds: Set<string>;
  lastTimestamp: string;
} {
  let header: SessionHeaderRecord | undefined = base?.header;
  let history: ChatHistoryItem[] = base ? [...base.history] : [];
  let byId = new Map<string, number>();
  const compactionIds = new Set<string>();
  const timestamps = new Map<string, string>();
  let scalars: SessionScalars = { title: DEFAULT_SESSION_TITLE };
  if (base) {
    applyInfo(scalars, base.info);
    scalars.title = base.info.title ?? base.header.title;
  }
  let lastTimestamp = base?.timestamp ?? nowIso();

  const rebuildIndex = () => {
    byId = new Map();
    history.forEach((item, index) => {
      byId.set(ensureMessageId(item), index);
    });
  };
  const noteCompactions = (items: readonly ChatHistoryItem[]): void => {
    for (const item of items) {
      if (isCompactionItem(item)) compactionIds.add(ensureMessageId(item));
    }
  };
  // The tree keeps every entry the log introduced, including the ones a rewind
  // or a checkout left off the visible chain; a checkout replay rebuilds the
  // visible history from it.
  const tree = new SessionTreeTracker();
  if (base) {
    for (const item of base.history) {
      const id = ensureMessageId(item);
      timestamps.set(id, messageTimestampOf(item) ?? base.timestamp);
      if (isCompactionItem(item)) compactionIds.add(id);
    }
    tree.seed(base.history, base.timestamp);
  }
  rebuildIndex();

  for (const record of records) {
    if (record.type === "session") {
      header = record;
      scalars = { ...scalars, title: record.title };
      lastTimestamp = record.createdAt || lastTimestamp;
      continue;
    }

    lastTimestamp = record.timestamp || lastTimestamp;

    if (record.type === "message") {
      const item = record.item;
      (item as ItemWithId).messageId = record.messageId;
      timestamps.set(record.messageId, record.timestamp);
      setMessageTimestamp(item, record.timestamp);
      history.push(item);
      byId.set(record.messageId, history.length - 1);
      tree.message(record.messageId, record.parentId, item, record.timestamp);
      continue;
    }

    if (record.type === "message-patch") {
      const index = byId.get(record.messageId);
      if (index === undefined) continue;
      const patched = applyMessagePatch(history[index], record);
      (patched as ItemWithId).messageId = record.messageId;
      timestamps.set(record.messageId, record.timestamp);
      setMessageTimestamp(patched, record.timestamp);
      history[index] = patched;
      // The tracker already took the whole-item shape of a legacy patch; this
      // hands it the field-level result the projection just computed.
      tree.patch(record.messageId, patched);
      continue;
    }

    if (record.type === "compaction") {
      history = record.history.map((item) => {
        const messageId = ensureMessageId(item);
        setMessageTimestamp(
          item,
          timestamps.get(messageId) ?? record.timestamp,
        );
        return item;
      });
      compactionIds.add(record.firstKeptMessageId);
      tree.replace(history, record.timestamp);
      rebuildIndex();
      continue;
    }

    if (record.type === "rewind") {
      tree.rewind(record.messageId);
      if (record.messageId === null) {
        history = [];
        byId.clear();
      } else {
        const index = byId.get(record.messageId);
        if (index !== undefined) {
          history = history.slice(0, index + 1);
          rebuildIndex();
        }
      }
      continue;
    }

    if (record.type === "snapshot") {
      history = record.history.map((item) => {
        const messageId = ensureMessageId(item);
        setMessageTimestamp(
          item,
          timestamps.get(messageId) ?? record.timestamp,
        );
        return item;
      });
      noteCompactions(history);
      tree.replace(history, record.timestamp);
      rebuildIndex();
      continue;
    }

    if (record.type === "checkout") {
      tree.checkout(record.leafId);
      if (record.branch) tree.markBranchSummary(record.branch.messageId);
      const path = tree.historyAt();
      if (!path) continue;
      history = path;
      noteCompactions(history);
      rebuildIndex();
      continue;
    }

    if (record.type === "session-info") {
      applyInfo(scalars, record);
    }
  }

  if (!header) {
    throw new SessionStoreError(
      "CORRUPT",
      "Session transcript has no header record",
    );
  }

  // Transcripts written before `calling` stopped being persisted can still
  // carry it; no tool is executing in a session being read back, so it
  // projects as unfinished exactly like a fresh write would store it.
  history = normalizeHistoryForPersist(history);

  return { header, history, scalars, compactionIds, lastTimestamp };
}

/**
 * Feeds one record to a tree tracker on its own. The projection tracks the
 * same records while it also rebuilds the visible history; this path (the
 * picker's listing) has no visible history to rebuild and keeps no bodies.
 * A field-level patch is skipped here: it changes a tool result's state, not
 * the text a row shows.
 */
function applyTreeRecord(
  tree: SessionTreeTracker,
  record: TreeRecordLike,
): void {
  if (record.type === "message") {
    if (record.messageId && record.item) {
      tree.message(
        record.messageId,
        record.parentId,
        record.item,
        record.timestamp ?? "",
      );
    }
    return;
  }
  if (record.type === "message-patch") {
    if (record.messageId && record.item) {
      tree.patch(record.messageId, record.item);
    }
    return;
  }
  if (record.type === "compaction" || record.type === "snapshot") {
    if (Array.isArray(record.history)) {
      tree.replace(record.history, record.timestamp ?? "");
    }
    return;
  }
  if (record.type === "rewind") {
    tree.rewind(record.messageId ?? null);
    return;
  }
  if (record.type === "checkout") {
    tree.checkout(record.leafId ?? null);
    if (record.branch) tree.markBranchSummary(record.branch.messageId);
  }
}

/**
 * A legacy flat file as a tree. Those files carry no message ids, so the
 * position in the chain names the entry: the ids stay stable across reads,
 * which is what a picker selection has to survive until the session is
 * migrated on its first write.
 */
function legacyTree(
  history: readonly ChatHistoryItem[],
  timestamp: string,
): SessionTreeTracker {
  const tree = new SessionTreeTracker();
  const normalized = normalizeHistoryForPersist(history);
  normalized.forEach((item, index) => {
    (item as ItemWithId).messageId = `${LEGACY_ENTRY_PREFIX}${index}`;
    setMessageTimestamp(item, timestamp);
  });
  tree.seed(normalized, timestamp);
  return tree;
}

/** The prefix that names a legacy file's entries by position. */
const LEGACY_ENTRY_PREFIX = "msg-legacy-";

/** The entry a legacy-file selection names, once the session has been migrated. */
function migratedTarget(
  tree: SessionTreeTracker,
  leafId: string | null,
): string | null {
  if (leafId === null || !leafId.startsWith(LEGACY_ENTRY_PREFIX)) {
    return leafId;
  }
  const index = Number(leafId.slice(LEGACY_ENTRY_PREFIX.length));
  if (!Number.isInteger(index) || index < 0) return leafId;
  return tree.view().nodes[index]?.id ?? leafId;
}

function legacyMeta(
  sessionId: string,
  session: Session,
  file: string,
): SessionMeta {
  const stat = fs.statSync(file);
  const history = Array.isArray(session.history) ? session.history : [];
  return {
    sessionId,
    title: session.title || DEFAULT_SESSION_TITLE,
    dateCreated: stat.birthtime.toISOString(),
    workspaceDirectory: session.workspaceDirectory || "",
    updatedAt: stat.mtime.toISOString(),
    messageCount: messageCount(history),
    entryCount: history.length,
    firstUserMessage: firstUserPreview(history),
    source: "cli",
    parentSessionId: session.parentSessionId,
    subagentType: session.subagentType,
    delegationDepth: session.delegationDepth,
    schemaVersion: 2,
    sizeBytes: stat.size,
  };
}

/**
 * Records that turn the persisted history into `next` (already normalized
 * for disk). The bound history is the persisted projection, so a deferred
 * state sync simply diffs against it again later and merges for free.
 */
function buildHistoryRecords(
  next: ChatHistoryItem[],
  previous: BoundSession,
  timestamp: string,
): SessionRecord[] {
  const prev = previous.history;
  const prevIds = prev.map(ensureMessageId);
  const nextIds = next.map(ensureMessageId);
  const records: SessionRecord[] = [];
  const compactionIndex = next.findIndex(isCompactionItem);
  const compactionChanged =
    compactionIndex >= 0 &&
    (!previous.compactionIds.has(nextIds[compactionIndex]) ||
      nextIds[compactionIndex] !== prevIds[compactionIndex] ||
      next.length < prev.length);

  if (compactionChanged) {
    const summaryId = nextIds[compactionIndex];
    stampMissingTimestamps(next, timestamp);
    records.push({
      type: "compaction",
      timestamp,
      firstKeptMessageId: summaryId,
      history: next,
      summary: next[compactionIndex].conversationSummary,
    });
    previous.compactionIds.add(summaryId);
    return records;
  }

  let common = 0;
  while (
    common < prevIds.length &&
    common < nextIds.length &&
    prevIds[common] === nextIds[common]
  ) {
    common += 1;
  }

  const isPrefixExtension =
    common === prevIds.length && nextIds.length >= prevIds.length;
  const isSimpleRewind =
    common === nextIds.length &&
    nextIds.every((id, index) => id === prevIds[index]);

  const collectPatches = (upto: number): void => {
    for (let index = 0; index < upto; index += 1) {
      if (isDeepStrictEqual(prev[index], next[index])) continue;
      const itemTimestamp = messageTimestampOf(next[index]) ?? timestamp;
      setMessageTimestamp(next[index], itemTimestamp);
      const patch = buildMessagePatch(
        prev[index],
        next[index],
        nextIds[index],
        itemTimestamp,
      );
      if (patch) records.push(patch);
    }
  };

  if (isPrefixExtension) {
    collectPatches(common);
    for (let index = common; index < next.length; index += 1) {
      const itemTimestamp = messageTimestampOf(next[index]) ?? timestamp;
      setMessageTimestamp(next[index], itemTimestamp);
      records.push({
        type: "message",
        messageId: nextIds[index],
        parentId: index > 0 ? nextIds[index - 1] : null,
        timestamp: itemTimestamp,
        item: next[index],
      });
    }
  } else if (isSimpleRewind) {
    // Patches to surviving items land before the truncation that replays
    // after them; dropping them would resurrect the pre-patch state.
    collectPatches(common);
    records.push({
      type: "rewind",
      timestamp,
      messageId: nextIds.length > 0 ? nextIds[nextIds.length - 1] : null,
    });
  } else {
    // The histories diverge: rewind to the last message both share and append
    // the new branch instead of writing a whole-history snapshot that
    // duplicated every message on each divergence.
    collectPatches(common);
    records.push({
      type: "rewind",
      timestamp,
      messageId: common > 0 ? nextIds[common - 1] : null,
    });
    for (let index = common; index < next.length; index += 1) {
      const itemTimestamp = messageTimestampOf(next[index]) ?? timestamp;
      setMessageTimestamp(next[index], itemTimestamp);
      records.push({
        type: "message",
        messageId: nextIds[index],
        parentId: index > 0 ? nextIds[index - 1] : null,
        timestamp: itemTimestamp,
        item: next[index],
      });
    }
  }
  return records;
}

interface PendingStateSync {
  /** Latest snapshot handed to sync(); re-diffed against the bound state. */
  session: Session;
  firstDeferredAt: number;
  timer: ReturnType<typeof setTimeout> | null;
}

interface PendingMetaWrite {
  meta: SessionMeta;
  timer: ReturnType<typeof setTimeout> | null;
}

export class SessionStore {
  private readonly writerId = `${process.pid}-${randomUUID().slice(0, 8)}`;
  private readonly bound = new Map<string, BoundSession>();
  private readonly leases = new Map<string, SessionLeaseHolder>();
  private readonly pendingSyncs = new Map<string, PendingStateSync>();
  private readonly pendingMeta = new Map<string, PendingMetaWrite>();
  private readonly lastMetaWriteAt = new Map<string, number>();
  private exitHookInstalled = false;
  private legacyImportAttempted = false;

  /**
   * TNT kept early transcripts as one JSON snapshot per session. Installations
   * also carry a `tnt-state-backup-*` state backup. Both predate the append-only
   * store; import them once so the TUI picker and the browser show the same
   * history, without touching a conversation the new store already owns.
   */
  private importLegacySessions(): void {
    if (this.legacyImportAttempted) return;
    this.legacyImportAttempted = true;
    // Tests and embedders own an explicit global dir; scanning the real home
    // would import the operator's history into their fixture.
    if (globalDirOverride()) return;
    const home = os.homedir();
    const roots: string[] = [];
    try {
      for (const entry of fs.readdirSync(home)) {
        if (entry.startsWith("tnt-state-backup-")) {
          roots.push(path.join(home, entry, "sessions"));
        }
      }
    } catch {
      // An unreadable home is not a reason to abandon the known root.
    }
    for (const root of roots) {
      let files: string[];
      try {
        files = fs
          .readdirSync(root)
          .filter((name) => name.endsWith(".json") && name !== "sessions.json");
      } catch {
        continue;
      }
      for (const file of files) {
        try {
          const parsed = JSON.parse(
            fs.readFileSync(path.join(root, file), "utf8"),
          ) as Session;
          if (!parsed || !Array.isArray(parsed.history)) continue;
          const sessionId = parsed.sessionId || file.slice(0, -5);
          assertSessionId(sessionId);
          if (fs.existsSync(getTranscriptPath(sessionId))) continue;
          const loaded = this.readLegacy(sessionId, path.join(root, file));
          this.createFromSession(loaded, "import");
        } catch {
          // One damaged snapshot must not hide the rest of the history.
        }
      }
    }
  }

  /**
   * Bind a fresh session to the store. With `persistEmpty` the header is
   * written immediately; ACP uses that so `session/list` can see a session
   * before its first prompt.
   */
  ensureSession(
    session: Session,
    options: { source?: SessionSource; persistEmpty?: boolean } = {},
  ): void {
    assertSessionId(session.sessionId);
    const already = this.load(session.sessionId);
    if (already) return;

    if (options.persistEmpty || session.history.length > 0) {
      // Creating the transcript is a write like any other: a lease another
      // process holds on this id (its root exists before its first message)
      // must refuse the create instead of being written under.
      this.withWriteLease(session.sessionId, () => {
        if (fs.existsSync(getTranscriptPath(session.sessionId))) return;
        this.createFromSession(session, options.source ?? "cli");
      });
      return;
    }

    const meta = this.buildMeta(session, options.source ?? "cli");
    this.bound.set(session.sessionId, {
      history: normalizeHistoryForPersist(session.history),
      scalars: scalarOf(session),
      meta,
      origin: "v2",
      compactionIds: new Set(),
      recordsSinceSnapshot: 0,
    });
  }

  acquireLease(sessionId: string): void {
    assertSessionId(sessionId);
    this.installExitHook();
    if (this.leases.has(sessionId)) {
      this.verifyLeaseOwnership(sessionId);
      return;
    }

    const root = ensureSessionRoot(sessionId);
    const lockPath = getSessionLeasePath(sessionId);
    const holder: SessionLeaseHolder = {
      pid: process.pid,
      writerId: this.writerId,
      startedAt: nowIso(),
    };

    // Claim, or clear exactly one stale claim and claim again. The loop is
    // bounded: contention that survives three rounds is a live holder, and
    // the caller is told so instead of spinning on the lock file.
    for (let attempt = 0; attempt < 3; attempt += 1) {
      if (this.claimLeaseFile(lockPath, holder)) {
        fs.mkdirSync(root, { recursive: true, mode: 0o700 });
        this.leases.set(sessionId, holder);
        return;
      }

      const observed = this.readLease(lockPath);
      if (observed && this.isLiveHolder(observed)) {
        throw new SessionLeaseError(sessionId, observed);
      }
      if (!observed) {
        // An unreadable lock is either a holder mid-claim (an older build
        // created the file before writing it) or debris. Fresh debris is
        // not stolen: the writer may still be between create and write.
        let mtimeMs: number;
        try {
          mtimeMs = fs.statSync(lockPath).mtimeMs;
        } catch {
          continue; // Released under us; claim again.
        }
        if (Date.now() - mtimeMs < LEASE_CLAIM_GRACE_MS) {
          throw new SessionLeaseError(sessionId);
        }
      }
      this.stealStaleLease(sessionId, lockPath, observed);
    }
    throw new SessionLeaseError(
      sessionId,
      this.readLease(lockPath) ?? undefined,
    );
  }

  /**
   * Put a complete holder record at the lock path, atomically. The record
   * is written beside the lock and linked into place, so a contender never
   * reads a half-written claim and mistakes a live holder for debris.
   * Returns false when the lock is already taken.
   */
  private claimLeaseFile(
    lockPath: string,
    holder: SessionLeaseHolder,
  ): boolean {
    const staging = `${lockPath}.claim-${this.writerId}-${randomUUID().slice(0, 8)}`;
    try {
      fs.writeFileSync(staging, JSON.stringify(holder), { mode: 0o600 });
      try {
        fs.linkSync(staging, lockPath);
        return true;
      } catch (error) {
        const code = (error as NodeJS.ErrnoException).code;
        if (code === "EEXIST") return false;
        if (code !== "EPERM" && code !== "EXDEV" && code !== "ENOTSUP") {
          throw error;
        }
        // A filesystem without hard links: exclusive create is the fallback,
        // with the fresh-lock grace above covering the write window.
        try {
          const fd = fs.openSync(lockPath, "wx", 0o600);
          try {
            fs.writeFileSync(fd, JSON.stringify(holder));
          } finally {
            fs.closeSync(fd);
          }
          return true;
        } catch (fallbackError) {
          if ((fallbackError as NodeJS.ErrnoException).code === "EEXIST") {
            return false;
          }
          throw fallbackError;
        }
      }
    } finally {
      try {
        fs.rmSync(staging, { force: true });
      } catch {
        // A leftover staging file is inert; the lock path decides.
      }
    }
  }

  /**
   * Remove one stale claim, and only that claim. The lock is renamed aside
   * atomically - of two contenders clearing the same stale lock, one rename
   * wins - and the renamed record is checked against what was observed. If
   * the holder changed between the read and the rename, the displaced claim
   * is put back and the caller is refused: unlinking whatever sits at the
   * path is how two processes both end up believing they hold the lease.
   */
  private stealStaleLease(
    sessionId: string,
    lockPath: string,
    observed: SessionLeaseHolder | null,
  ): void {
    const displaced = `${lockPath}.stale-${this.writerId}-${randomUUID().slice(0, 8)}`;
    try {
      fs.renameSync(lockPath, displaced);
    } catch {
      return; // Another contender cleared it; the claim loop retries.
    }
    const actual = this.readLease(displaced);
    const sameClaim =
      actual === null
        ? observed === null
        : observed !== null &&
          actual.writerId === observed.writerId &&
          actual.startedAt === observed.startedAt;
    if (sameClaim || (actual !== null && !this.isLiveHolder(actual))) {
      try {
        fs.rmSync(displaced, { force: true });
      } catch {
        // Debris beside the lock decides nothing.
      }
      return;
    }
    // A live claim was displaced by the rename race. Restore it if the path
    // is still free; if a third contender claimed in the gap, the displaced
    // holder's next write fails its ownership check instead of interleaving.
    try {
      fs.linkSync(displaced, lockPath);
      fs.rmSync(displaced, { force: true });
    } catch {
      // Leave the displaced record where it lies for diagnosis.
    }
    throw new SessionLeaseError(sessionId, actual ?? undefined);
  }

  /**
   * A holder is live when it is not this store and its process answers, or
   * when it shares this pid under another writer id: a second store in the
   * same process (a worker beside its supervisor) is another writer, not a
   * stale claim to steal.
   */
  private isLiveHolder(holder: SessionLeaseHolder): boolean {
    if (holder.writerId === this.writerId) return false;
    return holder.pid === process.pid || this.isAlive(holder.pid);
  }

  /**
   * Confirm the lock on disk is still this store's claim. A lease can be
   * displaced by a stale-steal race or a forced delete; writing anyway is
   * the double-write the lease exists to prevent, so the write is refused
   * and the local claim dropped.
   */
  private verifyLeaseOwnership(sessionId: string): void {
    const held = this.leases.get(sessionId);
    if (!held) return;
    const current = this.readLease(getSessionLeasePath(sessionId));
    if (current?.writerId !== held.writerId) {
      this.leases.delete(sessionId);
      throw new SessionLeaseError(sessionId, current ?? undefined);
    }
  }

  /**
   * Run one write under the session lease. A session this store already
   * leases is verified and written; a detached write (a delegated run's
   * transcript, a scalar update) takes the lease for the write alone, so
   * two processes updating the same session cannot interleave appends just
   * because neither opened it as its live session.
   */
  private withWriteLease<T>(sessionId: string, write: () => T): T {
    if (this.leases.has(sessionId)) {
      this.verifyLeaseOwnership(sessionId);
      return write();
    }
    this.acquireLease(sessionId);
    try {
      return write();
    } finally {
      // A transient lease only serializes this write; it is not a session
      // switch, so it must not force deferred state or throttled meta out.
      this.releaseLeaseLock(sessionId);
    }
  }

  releaseLease(sessionId: string): void {
    // Releasing the lease is the session-switch boundary: deferred state
    // and a throttled meta land before another process may take over.
    this.flushPending(sessionId);
    this.releaseLeaseLock(sessionId);
  }

  private releaseLeaseLock(sessionId: string): void {
    const holder = this.leases.get(sessionId);
    if (!holder) return;
    this.leases.delete(sessionId);
    const lockPath = getSessionLeasePath(sessionId);
    const current = this.readLease(lockPath);
    if (current?.writerId === holder.writerId) {
      try {
        fs.rmSync(lockPath, { force: true });
      } catch {
        // Best effort: a deleted session takes the lock with it.
      }
    }
  }

  releaseAll(): void {
    this.flushPending();
    for (const sessionId of [...this.leases.keys()]) {
      this.releaseLease(sessionId);
    }
  }

  isLeasedByAnotherProcess(sessionId: string): boolean {
    const holder = this.readLease(getSessionLeasePath(sessionId));
    return holder !== null && this.isLiveHolder(holder);
  }

  load(sessionId: string): LoadedSession | null {
    assertSessionId(sessionId);
    // A read-back in this process must see its own deferred state, not the
    // transcript as of the last immediate record.
    this.flushPending(sessionId);

    const transcript = getTranscriptPath(sessionId);
    if (fs.existsSync(transcript)) {
      return this.loadTranscript(sessionId, transcript);
    }

    const legacyPath = getLegacySessionPath(sessionId);
    if (!fs.existsSync(legacyPath)) return null;

    const session = this.readLegacy(sessionId, legacyPath);
    const meta = legacyMeta(sessionId, session, legacyPath);
    this.bound.set(sessionId, {
      history: normalizeHistoryForPersist(session.history),
      scalars: scalarOf(session),
      meta,
      origin: "legacy",
      compactionIds: new Set(),
      recordsSinceSnapshot: 0,
    });
    return { session, meta, origin: "legacy" };
  }

  /**
   * The session as a tree: every entry the log introduced, plus the entry the
   * conversation continues from.
   *
   * Unlike `load` this reads the whole log rather than the tail past the last
   * snapshot: the snapshot carries only the visible chain, and a switch may
   * land on an entry that chain does not show. Rows are built from previews, so
   * listing a large session does not hold every body.
   */
  readTree(sessionId: string): SessionTreeView | null {
    assertSessionId(sessionId);
    this.flushPending(sessionId);

    const transcript = getTranscriptPath(sessionId);
    if (fs.existsSync(transcript)) {
      return this.replayTree(transcript, false).view();
    }

    const legacyPath = getLegacySessionPath(sessionId);
    if (!fs.existsSync(legacyPath)) return null;
    const legacy = this.readLegacy(sessionId, legacyPath);
    return legacyTree(legacy.history, nowIso()).view();
  }

  private replayTree(
    transcriptPath: string,
    keepItems: boolean,
  ): SessionTreeTracker {
    const tree = new SessionTreeTracker(keepItems);
    const lines = fs.readFileSync(transcriptPath, "utf8").split(/\r?\n/);
    for (const line of lines) {
      const trimmed = line.trim();
      if (!trimmed) continue;
      let record: unknown;
      try {
        record = readJsonLine(trimmed);
      } catch {
        // A partial trailing append is not a tree entry.
        continue;
      }
      if (isRecord(record) && typeof record.type === "string") {
        applyTreeRecord(tree, record as unknown as TreeRecordLike);
      }
    }
    return tree;
  }

  /**
   * The entries on the chain at `entryId`, oldest first, with the last
   * compaction applied - the history a session standing at that entry holds.
   */
  pathTo(sessionId: string, entryId: string | null): ChatHistoryItem[] | null {
    assertSessionId(sessionId);
    this.flushPending(sessionId);

    const transcript = getTranscriptPath(sessionId);
    if (fs.existsSync(transcript)) {
      return this.replayTree(transcript, true).historyAt(entryId);
    }

    const legacyPath = getLegacySessionPath(sessionId);
    if (!fs.existsSync(legacyPath)) return null;
    const legacy = this.readLegacy(sessionId, legacyPath);
    return legacyTree(legacy.history, nowIso()).historyAt(entryId);
  }

  /**
   * Move the conversation to another entry of the session tree and make the
   * given history the persisted one.
   *
   * One `checkout` record is written, plus the branch summary when there is
   * one, so switching between two branches any number of times costs neither a
   * copy of either branch nor a rewritten transcript. `session.history` is not
   * touched: the caller installs the returned history, and the next sync finds
   * nothing to append.
   */
  checkout(
    session: Session,
    options: SessionCheckoutOptions,
  ): SessionCheckoutResult {
    assertSessionId(session.sessionId);
    this.flushPending(session.sessionId);
    return this.withWriteLease(session.sessionId, () =>
      this.checkoutLocked(session, options),
    );
  }

  private checkoutLocked(
    session: Session,
    options: SessionCheckoutOptions,
  ): SessionCheckoutResult {
    let previous = this.bound.get(session.sessionId);
    if (!previous) {
      throw new SessionStoreError(
        "NOT_FOUND",
        `Session ${session.sessionId} has no transcript to branch from`,
      );
    }
    // A session still in the flat-file format is converted first, as any other
    // write would: a branch needs parent links, and the flat file has none.
    // The conversion reads the stored history, which is not necessarily the
    // session the caller passed (a caller may hold only its id).
    if (previous.origin === "legacy") {
      const loaded = this.load(session.sessionId);
      if (!loaded) {
        throw new SessionStoreError(
          "NOT_FOUND",
          `Session ${session.sessionId} has no transcript to branch from`,
        );
      }
      if (loaded.origin === "legacy") {
        this.migrateLegacy(loaded.session, loaded.meta);
      }
      previous = this.bound.get(session.sessionId);
    }
    if (!previous || previous.origin !== "v2") {
      throw new SessionStoreError(
        "NOT_FOUND",
        `Session ${session.sessionId} has no transcript to branch from`,
      );
    }
    const transcriptPath = getTranscriptPath(session.sessionId);
    if (!fs.existsSync(transcriptPath)) {
      throw new SessionStoreError(
        "NOT_FOUND",
        `Session ${session.sessionId} transcript is gone`,
      );
    }
    if (fs.statSync(transcriptPath).size !== previous.meta.sizeBytes) {
      throw new SessionStoreError(
        "CONFLICT",
        `Session ${session.sessionId} changed on disk since it was loaded; reload before branching`,
      );
    }

    const tree = this.replayTree(transcriptPath, true);
    const leafId = migratedTarget(tree, options.leafId);
    const path = tree.historyAt(leafId);
    if (!path) {
      throw new SessionStoreError(
        "NOT_FOUND",
        `Session ${session.sessionId} has no entry ${options.leafId ?? "(empty)"} to continue from`,
      );
    }

    const timestamp = nowIso();
    const records: SessionRecord[] = [];
    const history = [...path];
    let nextLeafId = leafId;
    if (options.summaryItem) {
      const item = options.summaryItem;
      const messageId = ensureMessageId(item);
      setMessageTimestamp(item, messageTimestampOf(item) ?? timestamp);
      records.push({
        type: "message",
        messageId,
        parentId: leafId,
        timestamp,
        item,
      });
      history.push(item);
      nextLeafId = messageId;
    }
    records.push({
      type: "checkout",
      timestamp,
      leafId: nextLeafId,
      ...(options.summaryItem && nextLeafId
        ? {
            branch: {
              messageId: nextLeafId,
              fromLeafId: options.summaryOf?.fromLeafId ?? null,
              entries: options.summaryOf?.entries ?? 0,
            },
          }
        : {}),
    });
    this.appendRecords(session.sessionId, records);

    const next = normalizeHistoryForPersist(history);
    const scalars = scalarOf(session);
    const meta = this.buildMeta(
      { ...session, history: next },
      previous.meta.source,
      previous.meta,
    );
    this.bound.set(session.sessionId, {
      history: next,
      scalars,
      meta,
      origin: "v2",
      compactionIds: new Set(
        next.filter(isCompactionItem).map((item) => ensureMessageId(item)),
      ),
      recordsSinceSnapshot: previous.recordsSinceSnapshot + records.length,
    });
    this.writeMeta(session.sessionId, meta);
    return { history, leafId: nextLeafId };
  }

  /**
   * Persist one live session. Appends only what changed; a compaction that
   * replaced the visible history writes a compaction record instead of
   * rewriting or deleting the earlier bodies.
   *
   * Content records (new messages, tool results, compaction, rewind) append
   * before this returns. A sync whose changes are state only - session
   * scalars, a tool status flip with no result - is coalesced for
   * STATE_SYNC_DEBOUNCE_MS instead, because a parallel batch flips state
   * far more often than anyone reads it back. The bound state stays at the
   * persisted projection while deferred, so the next sync (or the timer, a
   * read-back, a lease release, process exit) re-diffs and writes the
   * merged result once. A crash inside the window loses at most that
   * state; content is never in it.
   */
  sync(session: Session): void {
    this.syncInternal(session, false);
  }

  /**
   * Write out deferred state and any throttled meta now, for one session
   * or all of them. The boundaries that call this - read-back, listing,
   * lease release, exit - are where another reader could otherwise see a
   * stale transcript. Failures are logged and the pending entry kept for
   * the next boundary rather than failing the read that triggered it.
   */
  flushPending(sessionId?: string): void {
    const ids =
      sessionId === undefined
        ? [
            ...new Set([
              ...this.pendingSyncs.keys(),
              ...this.pendingMeta.keys(),
            ]),
          ]
        : [sessionId];
    for (const id of ids) {
      const pending = this.pendingSyncs.get(id);
      if (pending) {
        if (!fs.existsSync(getTranscriptPath(id))) {
          // The transcript is gone (deleted under us); resurrecting it from
          // a deferred snapshot would undo that deletion.
          this.discardPending(id);
          continue;
        }
        try {
          this.syncInternal(pending.session, true);
        } catch (error) {
          logger.warn("Could not flush deferred session state", {
            sessionId: id,
            error: error instanceof Error ? error.message : String(error),
          });
        }
      }
      this.flushMeta(id);
    }
  }

  private syncInternal(session: Session, force: boolean): void {
    assertSessionId(session.sessionId);
    this.withWriteLease(session.sessionId, () =>
      this.syncLocked(session, force),
    );
  }

  private syncLocked(session: Session, force: boolean): void {
    const previous = this.bound.get(session.sessionId);
    if (!previous) {
      const loaded = this.load(session.sessionId);
      if (!loaded) {
        this.createFromSession(session, "cli");
        return;
      }
      if (loaded.origin === "legacy") {
        this.migrateLegacy(session, loaded.meta);
        return;
      }
      return this.syncInternal(session, force);
    }

    if (previous.origin === "legacy") {
      // Migration rewrites the transcript from the legacy snapshot. If a
      // transcript already exists, another writer got there first and the
      // snapshot must not overwrite it.
      if (fs.existsSync(getTranscriptPath(session.sessionId))) {
        throw new SessionStoreError(
          "CONFLICT",
          `Session ${session.sessionId} was already migrated by another writer`,
        );
      }
      this.migrateLegacy(session, previous.meta);
      return;
    }

    // The bound snapshot is what this write diffs against. If the transcript
    // changed size since it was bound, another writer appended in between
    // and this diff would replay or clobber their records; refuse and let
    // the caller reload instead of interleaving two histories.
    const transcriptPath = getTranscriptPath(session.sessionId);
    if (
      fs.existsSync(transcriptPath) &&
      fs.statSync(transcriptPath).size !== previous.meta.sizeBytes
    ) {
      throw new SessionStoreError(
        "CONFLICT",
        `Session ${session.sessionId} changed on disk since it was loaded; reload before saving`,
      );
    }

    // A session created in memory (createSession/startNewSession) is bound so
    // its first save can diff, but it has no transcript yet. The first real
    // write creates the header and the current messages.
    if (!fs.existsSync(getTranscriptPath(session.sessionId))) {
      this.createFromSession(session, previous.meta.source);
      return;
    }

    const timestamp = nowIso();
    // Ids and stamps go on the live items first so the normalized copies
    // (which differ only where a tool is `calling`) carry the same ones.
    for (const item of session.history) ensureMessageId(item);
    stampMissingTimestamps(session.history, timestamp);
    const next = normalizeHistoryForPersist(session.history);
    const records = buildHistoryRecords(next, previous, timestamp);

    const scalars = scalarOf(session);
    if (!sameScalars(previous.scalars, scalars)) {
      records.push({
        type: "session-info",
        timestamp,
        title: scalars.title,
        mode: scalars.mode,
        chatModelTitle: scalars.chatModelTitle,
        usage: scalars.usage,
        goal: scalars.goal ?? null,
        outputStyle: scalars.outputStyle,
        promptProfile: scalars.promptProfile,
        activeTeam: scalars.activeTeam,
        teamModelOverrides: scalars.teamModelOverrides,
        teamRuns: scalars.teamRuns,
        pendingSubagentMessages: scalars.pendingSubagentMessages ?? null,
        goalState: scalars.goalState ?? null,
      });
    }

    if (records.length === 0) {
      // Nothing changed against the persisted projection - including the
      // case where a deferred change was reverted before it flushed, which
      // cancels the pending write. The metadata cache is already accurate:
      // a redundant saveSession() must not pay a statSync plus an atomic
      // rewrite, and updatedAt stays the time of the last real change.
      this.discardPendingSync(session.sessionId);
      return;
    }

    if (!force && records.every(isDeferrableRecord)) {
      this.deferSync(session);
      return;
    }

    this.appendRecords(session.sessionId, records);
    // The append carried any deferred change with it (the diff ran against
    // the persisted bound), so the pending entry is spent. It is cleared
    // only after the append succeeds; a failure keeps it for a retry.
    this.discardPendingSync(session.sessionId);

    const projection = this.maintainProjection(
      session,
      next,
      scalars,
      timestamp,
      previous.recordsSinceSnapshot + records.length,
    );

    const meta = this.buildMeta(session, previous.meta.source, previous.meta);
    this.bound.set(session.sessionId, {
      history: next,
      scalars,
      meta,
      origin: "v2",
      compactionIds: previous.compactionIds,
      recordsSinceSnapshot: projection.recordsSinceSnapshot,
    });
    this.scheduleMetaWrite(session.sessionId, meta);
    if (projection.tooLarge) {
      throw new SessionStoreError(
        "TOO_LARGE",
        `Session ${session.sessionId} is ${projection.sizeBytes} bytes, over the ${maxTranscriptBytes()}-byte limit`,
      );
    }
  }

  /**
   * Compact the log over the size cap, otherwise write the periodic snapshot.
   * Compaction drops only bodies the visible history no longer shows; when the
   * visible history alone is over the cap the caller is told too.
   */
  private maintainProjection(
    session: Session,
    history: ChatHistoryItem[],
    scalars: SessionScalars,
    timestamp: string,
    pendingRecords: number,
  ): { recordsSinceSnapshot: number; sizeBytes: number; tooLarge: boolean } {
    const transcriptPath = getTranscriptPath(session.sessionId);
    const sizeBytes = fs.statSync(transcriptPath).size;
    if (sizeBytes > maxTranscriptBytes()) {
      this.compactTranscript(session, history, scalars, timestamp);
      const compactedSize = fs.statSync(transcriptPath).size;
      return {
        recordsSinceSnapshot: 0,
        sizeBytes: compactedSize,
        tooLarge: compactedSize > maxTranscriptBytes(),
      };
    }
    if (pendingRecords >= snapshotEveryRecords()) {
      try {
        this.writeSnapshot(session, history, scalars, timestamp);
        return { recordsSinceSnapshot: 0, sizeBytes, tooLarge: false };
      } catch (error) {
        // The log is the source of truth; a failed projection only costs a
        // slower next load and is retried by the next save.
        logger.warn("Could not write the session snapshot", {
          sessionId: session.sessionId,
          error: error instanceof Error ? error.message : String(error),
        });
      }
    }
    return { recordsSinceSnapshot: pendingRecords, sizeBytes, tooLarge: false };
  }

  private writeSnapshot(
    session: Session,
    history: ChatHistoryItem[],
    scalars: SessionScalars,
    timestamp: string,
  ): void {
    const transcriptPath = getTranscriptPath(session.sessionId);
    const header = this.headerFromDisk(session, scalars);
    const snapshot: SessionSnapshotFile = {
      version: 1,
      timestamp,
      transcriptBytes: fs.statSync(transcriptPath).size,
      generation: header.generation,
      header,
      info: this.infoFields(session.sessionId, scalars),
      history,
    };
    writeFileAtomically(
      getSessionSnapshotPath(session.sessionId),
      JSON.stringify(snapshot),
    );
  }

  private infoFields(
    sessionId: string,
    scalars: SessionScalars,
  ): SessionInfoFields {
    const previousMeta = this.readMeta(sessionId);
    return {
      title: scalars.title || previousMeta?.title,
      mode: scalars.mode,
      chatModelTitle: scalars.chatModelTitle,
      usage: scalars.usage,
      goal: scalars.goal ?? null,
      outputStyle: scalars.outputStyle,
      promptProfile: scalars.promptProfile,
      activeTeam: scalars.activeTeam,
      teamModelOverrides: scalars.teamModelOverrides,
      teamRuns: scalars.teamRuns,
      pendingSubagentMessages: scalars.pendingSubagentMessages ?? null,
      goalState: scalars.goalState ?? null,
    };
  }

  private headerFromDisk(
    session: Session,
    scalars: SessionScalars,
  ): SessionHeaderRecord {
    try {
      const fd = fs.openSync(getTranscriptPath(session.sessionId), "r");
      try {
        const buffer = Buffer.alloc(64 * 1024);
        const read = fs.readSync(fd, buffer, 0, buffer.length, 0);
        const firstLine = buffer
          .subarray(0, read)
          .toString("utf8")
          .split(/\r?\n/, 1)[0]
          ?.trim();
        if (firstLine) {
          const header = readJsonLine(firstLine);
          if (isHeader(header)) return header;
        }
      } finally {
        fs.closeSync(fd);
      }
    } catch {
      // Rebuild from the live session when the header cannot be read.
    }
    return {
      type: "session",
      version: 2,
      sessionId: session.sessionId,
      createdAt: nowIso(),
      cwd: session.workspaceDirectory,
      workspaceIdentity: workspaceIdentityOf(session),
      title: scalars.title,
      source: "cli",
      parentSessionId: session.parentSessionId,
      subagentType: session.subagentType,
      delegationDepth: session.delegationDepth,
    };
  }

  /**
   * Rewrite the transcript as one snapshot of the visible history. Bodies that
   * compaction, rewind or an edit already replaced are dropped; the projection
   * on disk reconstructs the same session, in one line instead of thousands.
   */
  private compactTranscript(
    session: Session,
    history: ChatHistoryItem[],
    scalars: SessionScalars,
    timestamp: string,
  ): void {
    const transcriptPath = getTranscriptPath(session.sessionId);
    const header: SessionHeaderRecord = {
      ...this.headerFromDisk(session, scalars),
      generation: randomUUID(),
    };
    const records: SessionRecord[] = [
      header,
      { type: "snapshot", timestamp, history },
      {
        type: "session-info",
        timestamp,
        ...this.infoFields(session.sessionId, scalars),
      },
    ];
    try {
      fs.rmSync(getSessionSnapshotPath(session.sessionId), { force: true });
    } catch {
      // The persisted generation still rejects a leftover projection.
    }
    writeFileAtomically(
      transcriptPath,
      records.map((record) => JSON.stringify(record)).join("\n") + "\n",
    );
  }

  /** Coalesce a state-only sync; the latest snapshot wins. */
  private deferSync(session: Session): void {
    this.installExitHook();
    const sessionId = session.sessionId;
    const now = Date.now();
    const existing = this.pendingSyncs.get(sessionId);
    if (existing?.timer) clearTimeout(existing.timer);
    const firstDeferredAt = existing?.firstDeferredAt ?? now;
    const delay = Math.max(
      0,
      Math.min(
        STATE_SYNC_DEBOUNCE_MS,
        firstDeferredAt + STATE_SYNC_MAX_WAIT_MS - now,
      ),
    );
    const pending: PendingStateSync = {
      session,
      firstDeferredAt,
      timer: null,
    };
    pending.timer = setTimeout(() => {
      pending.timer = null;
      this.flushPending(sessionId);
    }, delay);
    // A deferred state write must not keep an otherwise-finished process
    // alive; the exit hook flushes it synchronously instead.
    pending.timer.unref?.();
    this.pendingSyncs.set(sessionId, pending);
  }

  private discardPendingSync(sessionId: string): void {
    const pending = this.pendingSyncs.get(sessionId);
    if (pending?.timer) clearTimeout(pending.timer);
    this.pendingSyncs.delete(sessionId);
  }

  /** Drop deferred state and meta for a session being deleted or cleared. */
  private discardPending(sessionId: string): void {
    this.discardPendingSync(sessionId);
    const pendingMeta = this.pendingMeta.get(sessionId);
    if (pendingMeta?.timer) clearTimeout(pendingMeta.timer);
    this.pendingMeta.delete(sessionId);
  }

  /**
   * `meta.json` is a derived listing cache; rewriting it atomically after
   * every append in a tool batch is pure write amplification. The first
   * write in a window lands immediately, later ones coalesce to the
   * window's end with the newest meta. Read paths in this process flush
   * first, and another process's listing rebuilds a meta that lags its
   * transcript by more than the window.
   */
  private scheduleMetaWrite(sessionId: string, meta: SessionMeta): void {
    const now = Date.now();
    const last = this.lastMetaWriteAt.get(sessionId) ?? 0;
    if (now - last >= META_WRITE_THROTTLE_MS) {
      this.writeMeta(sessionId, meta);
      return;
    }
    this.installExitHook();
    const existing = this.pendingMeta.get(sessionId);
    if (existing?.timer) clearTimeout(existing.timer);
    const pending: PendingMetaWrite = { meta, timer: null };
    pending.timer = setTimeout(
      () => {
        pending.timer = null;
        this.flushMeta(sessionId);
      },
      META_WRITE_THROTTLE_MS - (now - last),
    );
    pending.timer.unref?.();
    this.pendingMeta.set(sessionId, pending);
  }

  private flushMeta(sessionId: string): void {
    const pending = this.pendingMeta.get(sessionId);
    if (!pending) return;
    if (!fs.existsSync(getTranscriptPath(sessionId))) {
      this.discardPending(sessionId);
      return;
    }
    try {
      this.writeMeta(sessionId, pending.meta);
    } catch (error) {
      logger.warn("Could not flush session metadata", {
        sessionId,
        error: error instanceof Error ? error.message : String(error),
      });
    }
  }

  list(options: SessionStoreListOptions = {}): SessionMeta[] {
    // The listing answers from meta caches; this process's deferred state
    // and throttled metas land first so it never lists its own stale view.
    this.flushPending();
    this.importLegacySessions();
    const sessions = new Map<string, SessionMeta>();
    const root = getSessionDir();
    const targetCwd = options.cwd
      ? canonicalPath(options.cwd).toLowerCase()
      : undefined;

    for (const entry of fs.readdirSync(root, { withFileTypes: true })) {
      if (!entry.isDirectory()) continue;
      if (entry.name === "tool-results") continue;
      // The directory name comes from the filesystem, so it is anchored to
      // the sessions root before anything is opened under it. A name that
      // somehow does not stay inside is skipped, not fatal: one odd entry
      // must not empty the whole listing.
      let dirPath: string;
      try {
        dirPath = resolveWithin(root, entry.name);
      } catch {
        continue;
      }
      const transcriptPath = resolveWithin(dirPath, "session.jsonl");
      const metaPath = resolveWithin(dirPath, "meta.json");

      if (!fs.existsSync(metaPath)) {
        // A crash between the append and the metadata write leaves a valid
        // transcript with no cache; rebuild it rather than hiding the session.
        const rebuilt = this.refreshMetaFromTranscript(transcriptPath);
        if (rebuilt) sessions.set(rebuilt.sessionId, rebuilt);
        continue;
      }

      try {
        const meta = JSON.parse(
          fs.readFileSync(metaPath, "utf8"),
        ) as SessionMeta;
        if (!meta.sessionId) continue;
        const stat = fs.existsSync(transcriptPath)
          ? fs.statSync(transcriptPath)
          : null;
        const metaTime = Date.parse(meta.updatedAt ?? "");
        if (
          stat &&
          (!Number.isFinite(metaTime) || stat.mtimeMs > metaTime + 1_000)
        ) {
          const rebuilt = this.refreshMetaFromTranscript(transcriptPath);
          if (rebuilt) {
            sessions.set(rebuilt.sessionId, rebuilt);
            continue;
          }
        }
        sessions.set(meta.sessionId, meta);
      } catch (error) {
        logger.warn("Skipping unreadable session metadata", {
          path: metaPath,
          error: error instanceof Error ? error.message : String(error),
        });
      }
    }

    const legacyList = getLegacySessionsListPath();
    if (fs.existsSync(legacyList)) {
      try {
        const rows = JSON.parse(fs.readFileSync(legacyList, "utf8")) as Array<
          BaseSessionMetadata & {
            parentSessionId?: string;
            subagentType?: string;
          }
        >;
        for (const row of rows) {
          if (!row?.sessionId || sessions.has(row.sessionId)) continue;
          const legacyPath = getLegacySessionPath(row.sessionId);
          if (!fs.existsSync(legacyPath)) continue;
          try {
            const session = this.readLegacy(row.sessionId, legacyPath);
            sessions.set(
              row.sessionId,
              legacyMeta(row.sessionId, session, legacyPath),
            );
          } catch {
            // A row with no readable transcript is not a session.
          }
        }
      } catch (error) {
        logger.warn("Could not read the legacy session list", { error });
      }
    }

    const filtered = [...sessions.values()]
      .filter((meta) => {
        if (!options.includeArchived && meta.archived) return false;
        if (!options.includeSubagents && meta.parentSessionId) return false;
        if (
          options.parentSessionId !== undefined &&
          meta.parentSessionId !== options.parentSessionId
        ) {
          return false;
        }
        if (!options.includeEmpty && meta.entryCount === 0) return false;
        if (
          options.excludeLeased &&
          this.isLeasedByAnotherProcess(meta.sessionId)
        ) {
          return false;
        }
        if (targetCwd !== undefined) {
          // The canonical form, then case-folded. `path.resolve` fixes neither the
          // macOS case (`getcwd` says `/private/var`, a caller's `/var` is the same
          // directory) nor Windows' drive case, and this filter is what `tnt ls`
          // and the resume picker answer from: a session recorded under one
          // spelling disappeared when asked with the other.
          const cwd = meta.workspaceDirectory
            ? canonicalPath(meta.workspaceDirectory).toLowerCase()
            : "";
          if (!cwd || cwd !== targetCwd) return false;
        }
        return true;
      })
      .sort(
        (a, b) =>
          new Date(b.updatedAt ?? b.dateCreated).getTime() -
          new Date(a.updatedAt ?? a.dateCreated).getTime(),
      );

    const offset = options.offset ?? 0;
    return options.limit
      ? filtered.slice(offset, offset + options.limit)
      : filtered;
  }

  getMeta(sessionId: string): SessionMeta | null {
    this.flushPending(sessionId);
    const metaPath = getSessionMetaPath(sessionId);
    if (fs.existsSync(metaPath)) {
      try {
        return JSON.parse(fs.readFileSync(metaPath, "utf8")) as SessionMeta;
      } catch {
        // Fall through to the transcript; the cache is not the source of truth.
      }
    }
    return this.load(sessionId)?.meta ?? null;
  }

  /**
   * Marks a session archived without deleting it. Closing an app-server session
   * is an archive, so a process restart must not resurrect it in `session/list`.
   * Returns false when the session does not exist.
   */
  setArchived(sessionId: string, archived: boolean): boolean {
    const meta = this.getMeta(sessionId);
    if (!meta) {
      return false;
    }
    // Archiving rewrites the metadata cache; a session another process is
    // writing keeps its own cache, so the archive waits for the lease.
    if (this.isLeasedByAnotherProcess(sessionId)) {
      return false;
    }
    return this.withWriteLease(sessionId, () => {
      const next: SessionMeta = { ...meta, archived };
      if (!archived) {
        delete next.archived;
      }
      this.writeMeta(sessionId, next);
      const bound = this.bound.get(sessionId);
      if (bound) {
        this.bound.set(sessionId, { ...bound, meta: next });
      }
      return true;
    });
  }

  delete(sessionId: string, options: { force?: boolean } = {}): void {
    assertSessionId(sessionId);
    if (!options.force) {
      // Hold the lease across the move: releasing first would let another
      // process claim the session and start writing into a root that is
      // about to be renamed into the trash. The lock rides along inside
      // the renamed root, and the release afterwards finds no lock path.
      this.withWriteLease(sessionId, () => this.deleteLocked(sessionId));
      this.releaseLease(sessionId);
      return;
    }
    this.deleteLocked(sessionId);
    this.releaseLease(sessionId);
  }

  private deleteLocked(sessionId: string): void {
    // Deferred state belongs to the session being deleted; flushing it
    // first would only write into the trash, and a timer firing after the
    // move must not resurrect the directory.
    this.discardPending(sessionId);
    this.moveToTrash(sessionId);

    for (const file of [
      getLegacySessionPath(sessionId),
      `${getLegacySessionPath(sessionId)}.legacy`,
    ]) {
      try {
        this.moveToTrashPath(file);
      } catch {
        // Best effort.
      }
    }

    for (const kind of ["tool-results", "cache-breaks", "block-overflow"]) {
      try {
        this.moveToTrashPath(getLegacySessionScopedDir(kind, sessionId));
      } catch {
        // Best effort.
      }
    }

    this.removeLegacyIndexRow(sessionId);
    this.bound.delete(sessionId);
  }

  /**
   * Deletion is a rename into the trash, not an unlink. The user asked for it
   * plainly: a conversation must survive even a delete it did not ask for,
   * because one wiped transcript was already unrecoverable. The trash keeps
   * the most recent entries and prunes the rest.
   */
  private moveToTrash(sessionId: string): void {
    const root = getSessionRoot(sessionId);
    if (!fs.existsSync(root)) {
      return;
    }
    const stamped = `${new Date()
      .toISOString()
      .replace(/[:.]/g, "-")}-${fsSessionName(sessionId)}`;
    try {
      fs.renameSync(root, resolveWithin(getSessionsTrashDir(), stamped));
    } catch {
      // A rename across devices fails; keep the old hard-delete behavior
      // rather than leaving a half-deleted session behind.
      fs.rmSync(root, { recursive: true, force: true });
    }
    this.pruneTrash();
  }

  private moveToTrashPath(pathName: string): void {
    if (!fs.existsSync(pathName)) {
      return;
    }
    const stamped = `${new Date()
      .toISOString()
      .replace(/[:.]/g, "-")}-${path.basename(pathName)}`;
    try {
      fs.renameSync(pathName, resolveWithin(getSessionsTrashDir(), stamped));
    } catch {
      fs.rmSync(pathName, { recursive: true, force: true });
    }
  }

  /** Keep the newest trash entries; the rest are past saving. */
  private pruneTrash(): void {
    let entries: fs.Dirent[] = [];
    try {
      entries = fs.readdirSync(getSessionsTrashDir(), { withFileTypes: true });
    } catch {
      return;
    }
    const dirs = entries
      .filter((entry) => entry.isDirectory())
      .map((entry) => {
        const full = resolveWithin(getSessionsTrashDir(), entry.name);
        return { full, time: fs.statSync(full).mtimeMs };
      })
      .sort((left, right) => right.time - left.time);
    for (const entry of dirs.slice(TRASH_KEEP_COUNT)) {
      try {
        fs.rmSync(entry.full, { recursive: true, force: true });
      } catch {
        // Best effort; a locked entry simply survives to the next prune.
      }
    }
  }

  /**
   * Prune finished child sessions past the retention bounds, oldest first.
   *
   * Only sessions with a parent are candidates; root conversations are the
   * user's and are never retention-pruned. A candidate is skipped while it
   * is active: named by the caller, leased by another live process, or
   * leased by this one. Pruning is the ordinary delete, so a pruned child
   * lands in the trash and stays recoverable until the trash bound evicts
   * it — disk reclamation therefore lags the logical bound by the trash.
   *
   * Nothing calls this on a schedule yet; it is the seam a startup or
   * maintenance hook drives, with the live-run registry supplying
   * `activeSessionIds` (see `pruneSubagentSessions` in session/index.ts).
   */
  pruneSubagentSessions(
    options: SubagentRetentionOptions = {},
  ): SubagentRetentionResult {
    const retentionDays =
      options.retentionDays ?? DEFAULT_SUBAGENT_RETENTION_DAYS;
    const maxTotalBytes =
      options.maxTotalBytes ?? DEFAULT_SUBAGENT_RETENTION_MAX_BYTES;
    if (!Number.isFinite(retentionDays) || retentionDays < 0) {
      throw new RangeError("retentionDays must be a non-negative number.");
    }
    if (!Number.isFinite(maxTotalBytes) || maxTotalBytes < 0) {
      throw new RangeError("maxTotalBytes must be a non-negative number.");
    }
    const now = options.now ?? Date.now();
    const maxAgeMs = retentionDays * 24 * 60 * 60 * 1000;
    const active = new Set(options.activeSessionIds ?? []);

    const children = this.list({
      includeSubagents: true,
      includeEmpty: true,
      includeArchived: true,
    })
      .filter((meta) => meta.parentSessionId)
      .map((meta) => ({
        sessionId: meta.sessionId,
        updatedAtMs: Date.parse(meta.updatedAt ?? meta.dateCreated ?? ""),
        sizeBytes:
          Number.isFinite(meta.sizeBytes) && meta.sizeBytes > 0
            ? meta.sizeBytes
            : 0,
      }))
      // Oldest first: both bounds evict from the stale end, and a session
      // whose timestamp cannot be read sorts as oldest for the byte bound
      // rather than being kept forever by a corrupt meta.
      .sort(
        (a, b) =>
          (Number.isFinite(a.updatedAtMs) ? a.updatedAtMs : 0) -
            (Number.isFinite(b.updatedAtMs) ? b.updatedAtMs : 0) ||
          a.sessionId.localeCompare(b.sessionId),
      );

    let remainingBytes = children.reduce(
      (sum, child) => sum + child.sizeBytes,
      0,
    );
    const prunedSessionIds: string[] = [];
    for (const child of children) {
      // An unreadable timestamp never expires a session by age alone; it
      // only loses the byte-bound eviction order above.
      const expired =
        Number.isFinite(child.updatedAtMs) &&
        now - child.updatedAtMs > maxAgeMs;
      if (!expired && remainingBytes <= maxTotalBytes) {
        continue;
      }
      if (
        active.has(child.sessionId) ||
        this.leases.has(child.sessionId) ||
        this.isLeasedByAnotherProcess(child.sessionId)
      ) {
        continue;
      }
      if (!options.dryRun) {
        try {
          this.delete(child.sessionId);
        } catch (error) {
          // A child that cannot be deleted (leased between the check and
          // the delete, a locked file) survives to the next prune; it must
          // not abort pruning the rest.
          logger.warn("Could not prune subagent session", {
            sessionId: child.sessionId,
            error: error instanceof Error ? error.message : String(error),
          });
          continue;
        }
      }
      prunedSessionIds.push(child.sessionId);
      remainingBytes -= child.sizeBytes;
    }
    return {
      prunedSessionIds,
      scanned: children.length,
      remainingBytes,
    };
  }

  clearAll(): void {
    for (const sessionId of [
      ...this.pendingSyncs.keys(),
      ...this.pendingMeta.keys(),
    ]) {
      this.discardPending(sessionId);
    }
    this.lastMetaWriteAt.clear();
    this.releaseAll();
    this.bound.clear();
    fs.rmSync(getSessionDir(), { recursive: true, force: true });
    fs.mkdirSync(getSessionDir(), { recursive: true, mode: 0o700 });
  }

  private refreshMetaFromTranscript(
    transcriptPath: string,
  ): SessionMeta | null {
    if (!fs.existsSync(transcriptPath)) return null;
    try {
      const firstLine = fs
        .readFileSync(transcriptPath, "utf8")
        .split(/\r?\n/, 1)[0]
        ?.trim();
      if (!firstLine) return null;
      const header = readJsonLine(firstLine);
      if (!isHeader(header)) return null;
      const loaded = this.loadTranscript(header.sessionId, transcriptPath);
      const stat = fs.statSync(transcriptPath);
      const meta: SessionMeta = {
        ...loaded.meta,
        updatedAt: new Date(stat.mtimeMs).toISOString(),
        sizeBytes: stat.size,
      };
      this.writeMeta(header.sessionId, meta);
      return meta;
    } catch (error) {
      logger.warn("Could not rebuild session metadata", {
        path: transcriptPath,
        error: error instanceof Error ? error.message : String(error),
      });
      return null;
    }
  }

  /**
   * The projection is only valid while the transcript still contains the
   * prefix it was made from. A log shortened by compaction, or one from an
   * older build, falls back to a full replay of the log.
   */
  private readTranscriptGeneration(transcriptPath: string): string | undefined {
    try {
      const fd = fs.openSync(transcriptPath, "r");
      try {
        const buffer = Buffer.alloc(64 * 1024);
        const read = fs.readSync(fd, buffer, 0, buffer.length, 0);
        const firstLine = buffer
          .subarray(0, read)
          .toString("utf8")
          .split(/\r?\n/, 1)[0]
          ?.trim();
        if (!firstLine) return undefined;
        const header = readJsonLine(firstLine);
        return isHeader(header) && typeof header.generation === "string"
          ? header.generation
          : undefined;
      } finally {
        fs.closeSync(fd);
      }
    } catch {
      return undefined;
    }
  }

  private readSnapshotFile(
    sessionId: string,
    transcriptPath: string,
    transcriptSize: number,
  ): SessionSnapshotFile | null {
    const snapshotPath = getSessionSnapshotPath(sessionId);
    if (!fs.existsSync(snapshotPath)) return null;
    try {
      const parsed = JSON.parse(
        fs.readFileSync(snapshotPath, "utf8"),
      ) as SessionSnapshotFile;
      if (
        parsed?.version !== 1 ||
        typeof parsed.timestamp !== "string" ||
        !Number.isInteger(parsed.transcriptBytes) ||
        !Array.isArray(parsed.history) ||
        !isRecord(parsed.info) ||
        !isHeader(parsed.header) ||
        parsed.header.sessionId !== sessionId ||
        parsed.transcriptBytes < 0 ||
        parsed.transcriptBytes > transcriptSize ||
        parsed.generation !== this.readTranscriptGeneration(transcriptPath)
      ) {
        return null;
      }
      return parsed;
    } catch {
      return null;
    }
  }

  private readTranscriptTail(transcriptPath: string, offset: number): string {
    const fd = fs.openSync(transcriptPath, "r");
    try {
      const size = fs.fstatSync(fd).size;
      if (offset >= size) return "";
      const length = size - offset;
      const buffer = Buffer.alloc(length);
      fs.readSync(fd, buffer, 0, length, offset);
      return buffer.toString("utf8");
    } finally {
      fs.closeSync(fd);
    }
  }

  private loadTranscript(
    sessionId: string,
    transcriptPath: string,
  ): LoadedSession {
    const transcriptSize = fs.statSync(transcriptPath).size;
    const snapshot = this.readSnapshotFile(
      sessionId,
      transcriptPath,
      transcriptSize,
    );
    const raw = snapshot
      ? this.readTranscriptTail(transcriptPath, snapshot.transcriptBytes)
      : fs.readFileSync(transcriptPath, "utf8");
    const lines = raw.split(/\r?\n/);
    const records: SessionRecord[] = [];
    let header: SessionHeaderRecord | undefined = snapshot?.header;

    for (let index = 0; index < lines.length; index += 1) {
      const line = lines[index]?.trim();
      if (!line) continue;
      try {
        const parsed = readJsonLine(line);
        if (!header) {
          if (!isHeader(parsed)) {
            throw new SessionStoreError(
              "CORRUPT",
              `Session ${sessionId} has no valid header`,
            );
          }
          header = parsed;
          records.push(parsed);
          continue;
        }
        // The snapshot's header already covers the log prefix it replaces.
        if (snapshot && index === 0 && isHeader(parsed)) continue;
        records.push(parsed as SessionRecord);
      } catch (error) {
        if (error instanceof SessionStoreError) throw error;
        const atEnd = lines.slice(index + 1).every((rest) => !rest.trim());
        logger.warn("Skipping malformed session record", {
          sessionId,
          line: index + 1,
          atEnd,
          error: error instanceof Error ? error.message : String(error),
        });
        if (atEnd) break;
      }
    }

    if (!header) {
      throw new SessionStoreError(
        "CORRUPT",
        `Session ${sessionId} has no valid header`,
      );
    }

    const projected = projectRecords(records, snapshot ?? undefined);
    const stat = fs.statSync(transcriptPath);
    const metaFromDisk = this.readMeta(sessionId);
    const meta = this.buildMeta(
      {
        sessionId,
        title: projected.scalars.title || projected.header.title,
        workspaceDirectory: projected.header.cwd,
        history: projected.history,
        mode: projected.scalars.mode,
        chatModelTitle: projected.scalars.chatModelTitle,
        usage: projected.scalars.usage,
        goal: projected.scalars.goal,
        outputStyle: projected.scalars.outputStyle,
        promptProfile: projected.scalars.promptProfile,
        activeTeam: projected.scalars.activeTeam,
        teamModelOverrides: projected.scalars.teamModelOverrides,
        teamRuns: projected.scalars.teamRuns,
        pendingSubagentMessages: projected.scalars.pendingSubagentMessages,
        goalState: projected.scalars.goalState,
        parentSessionId: projected.header.parentSessionId,
        subagentType: projected.header.subagentType,
        delegationDepth: projected.header.delegationDepth,
      },
      projected.header.source,
      metaFromDisk ?? undefined,
      {
        createdAt: projected.header.createdAt,
        updatedAt: metaFromDisk?.updatedAt ?? projected.lastTimestamp,
        sizeBytes: stat.size,
      },
    );

    if (!meta.workspaceIdentity && projected.header.workspaceIdentity) {
      meta.workspaceIdentity = projected.header.workspaceIdentity;
    }

    this.bound.set(sessionId, {
      history: projected.history,
      scalars: projected.scalars,
      meta,
      origin: "v2",
      compactionIds: projected.compactionIds,
      recordsSinceSnapshot: 0,
    });

    const session: Session = {
      sessionId,
      title: meta.title,
      workspaceDirectory: meta.workspaceDirectory,
      history: projected.history,
      mode: projected.scalars.mode,
      chatModelTitle: projected.scalars.chatModelTitle,
      usage: projected.scalars.usage,
      goal: projected.scalars.goal,
      outputStyle: projected.scalars.outputStyle,
      promptProfile: projected.scalars.promptProfile,
      activeTeam: projected.scalars.activeTeam,
      teamModelOverrides: projected.scalars.teamModelOverrides,
      teamRuns: projected.scalars.teamRuns,
      pendingSubagentMessages: projected.scalars.pendingSubagentMessages,
      goalState: projected.scalars.goalState,
      parentSessionId: projected.header.parentSessionId,
      subagentType: projected.header.subagentType,
      delegationDepth: projected.header.delegationDepth,
    };
    if (projected.header.workspaceIdentity) {
      (session as Session & { workspaceIdentity?: string }).workspaceIdentity =
        projected.header.workspaceIdentity;
    }

    return {
      session,
      meta,
      origin: "v2",
    };
  }

  private createFromSession(session: Session, source: SessionSource): void {
    const sessionId = session.sessionId;
    // A fresh transcript supersedes anything deferred for this id.
    this.discardPending(sessionId);
    ensureSessionRoot(sessionId);
    const timestamp = nowIso();
    const header: SessionHeaderRecord = {
      type: "session",
      version: 2,
      sessionId,
      createdAt: timestamp,
      cwd: session.workspaceDirectory,
      workspaceIdentity: workspaceIdentityOf(session),
      title: session.title,
      source,
      parentSessionId: session.parentSessionId,
      subagentType: session.subagentType,
      delegationDepth: session.delegationDepth,
    };

    const records: SessionRecord[] = [header];
    let parentId: string | null = null;
    const compactionIds = new Set<string>();
    for (const item of session.history) {
      ensureMessageId(item);
      setMessageTimestamp(item, messageTimestampOf(item) ?? timestamp);
    }
    const persistedHistory = normalizeHistoryForPersist(session.history);
    for (const item of persistedHistory) {
      const messageId = ensureMessageId(item);
      records.push({
        type: "message",
        messageId,
        parentId,
        timestamp: messageTimestampOf(item) ?? timestamp,
        item,
      });
      parentId = messageId;
      if (isCompactionItem(item)) compactionIds.add(messageId);
    }

    const scalars = scalarOf(session);
    records.push({
      type: "session-info",
      timestamp,
      title: scalars.title,
      mode: scalars.mode,
      chatModelTitle: scalars.chatModelTitle,
      usage: scalars.usage,
      goal: scalars.goal ?? null,
      outputStyle: scalars.outputStyle,
      promptProfile: scalars.promptProfile,
      activeTeam: scalars.activeTeam,
      teamModelOverrides: scalars.teamModelOverrides,
      teamRuns: scalars.teamRuns,
      pendingSubagentMessages: scalars.pendingSubagentMessages,
      goalState: scalars.goalState ?? null,
    });

    this.writeTranscript(sessionId, records);
    const meta = this.buildMeta(session, source);
    this.writeMeta(sessionId, meta);
    this.bound.set(sessionId, {
      history: persistedHistory,
      scalars,
      meta,
      origin: "v2",
      compactionIds,
      recordsSinceSnapshot: 0,
    });
  }

  private migrateLegacy(session: Session, meta: SessionMeta): void {
    const legacyPath = getLegacySessionPath(session.sessionId);
    this.createFromSession(session, meta.source);
    try {
      if (fs.existsSync(legacyPath)) {
        fs.renameSync(legacyPath, `${legacyPath}.legacy`);
      }
    } catch (error) {
      logger.warn("Could not archive the legacy session file", {
        sessionId: session.sessionId,
        error: error instanceof Error ? error.message : String(error),
      });
    }
  }

  private readLegacy(sessionId: string, file: string): Session {
    const parsed = JSON.parse(fs.readFileSync(file, "utf8")) as Session;
    if (!parsed || !Array.isArray(parsed.history)) {
      throw new SessionStoreError(
        "CORRUPT",
        `Legacy session ${sessionId} has no history array`,
      );
    }
    return {
      ...parsed,
      sessionId,
      title: parsed.title || DEFAULT_SESSION_TITLE,
      workspaceDirectory: parsed.workspaceDirectory || "",
      history: parsed.history,
    };
  }

  private writeTranscript(sessionId: string, records: SessionRecord[]): void {
    const file = getTranscriptPath(sessionId);
    const body =
      records.map((record) => JSON.stringify(record)).join("\n") + "\n";
    writeFileAtomically(file, body);
    chmodFile(file);
  }

  private appendRecords(sessionId: string, records: SessionRecord[]): void {
    if (records.length === 0) return;
    const file = getTranscriptPath(sessionId);
    if (!fs.existsSync(file)) {
      throw new SessionStoreError(
        "CORRUPT",
        `Cannot append to missing transcript ${file}`,
      );
    }
    const body =
      records.map((record) => JSON.stringify(record)).join("\n") + "\n";
    fs.appendFileSync(file, body, { mode: 0o600 });
  }

  private readMeta(sessionId: string): SessionMeta | null {
    const metaPath = getSessionMetaPath(sessionId);
    if (!fs.existsSync(metaPath)) return null;
    try {
      return JSON.parse(fs.readFileSync(metaPath, "utf8")) as SessionMeta;
    } catch {
      return null;
    }
  }

  private writeMeta(sessionId: string, meta: SessionMeta): void {
    ensureSessionRoot(sessionId);
    const metaPath = getSessionMetaPath(sessionId);
    writeFileAtomically(metaPath, JSON.stringify(meta, null, 2));
    chmodFile(metaPath);
    this.lastMetaWriteAt.set(sessionId, Date.now());
    const pending = this.pendingMeta.get(sessionId);
    if (pending) {
      if (pending.timer) clearTimeout(pending.timer);
      this.pendingMeta.delete(sessionId);
    }
  }

  private buildMeta(
    session: Session,
    source: SessionSource,
    previous?: SessionMeta,
    overrides: {
      createdAt?: string;
      updatedAt?: string;
      sizeBytes?: number;
    } = {},
  ): SessionMeta {
    const transcript = getTranscriptPath(session.sessionId);
    const sizeBytes = fs.existsSync(transcript)
      ? fs.statSync(transcript).size
      : 0;
    return {
      sessionId: session.sessionId,
      title: session.title || previous?.title || DEFAULT_SESSION_TITLE,
      workspaceDirectory: session.workspaceDirectory,
      dateCreated:
        overrides.createdAt ??
        previous?.dateCreated ??
        new Date().toISOString(),
      updatedAt: overrides.updatedAt ?? nowIso(),
      messageCount: messageCount(session.history),
      entryCount: session.history.length,
      firstUserMessage: firstUserPreview(session.history),
      source: previous?.source ?? source,
      parentSessionId: session.parentSessionId,
      subagentType: session.subagentType,
      delegationDepth: session.delegationDepth,
      workspaceIdentity:
        previous?.workspaceIdentity ?? workspaceIdentityOf(session),
      archived: previous?.archived,
      schemaVersion: 2,
      sizeBytes: overrides.sizeBytes ?? sizeBytes,
    };
  }

  private readLease(lockPath: string): SessionLeaseHolder | null {
    try {
      const raw = fs.readFileSync(lockPath, "utf8");
      const parsed = JSON.parse(raw) as SessionLeaseHolder;
      if (
        typeof parsed?.pid === "number" &&
        typeof parsed?.writerId === "string"
      ) {
        return parsed;
      }
      return null;
    } catch {
      return null;
    }
  }

  private isAlive(pid: number): boolean {
    try {
      process.kill(pid, 0);
      return true;
    } catch (error) {
      return (error as NodeJS.ErrnoException).code === "EPERM";
    }
  }

  private removeLegacyIndexRow(sessionId: string): void {
    const listPath = getLegacySessionsListPath();
    if (!fs.existsSync(listPath)) return;
    try {
      const rows = JSON.parse(fs.readFileSync(listPath, "utf8")) as Array<{
        sessionId?: string;
      }>;
      const filtered = rows.filter((row) => row?.sessionId !== sessionId);
      if (filtered.length === rows.length) return;
      writeFileAtomically(listPath, JSON.stringify(filtered, undefined, 2));
    } catch (error) {
      logger.warn("Could not update the legacy session list", { error });
    }
  }

  private installExitHook(): void {
    if (this.exitHookInstalled) return;
    this.exitHookInstalled = true;
    // Synchronous appends only: deferred state and throttled metas flush,
    // then leases release, before the process goes away. Installed when a
    // lease is taken or the first write is deferred, whichever comes first.
    process.once("exit", () => this.releaseAll());
    // `exit` does not fire when a signal kills the process, and the CLI's
    // own SIGTERM handler is only registered after argument parsing (and
    // not at all in some embedding paths), so a SIGTERM inside the
    // debounce window used to drop deferred state. Flush on the signal
    // without swallowing it: see signalFlush.ts for why "another handler
    // exists, let it decide" left SIGTERM swallowed by cleanup-only
    // handlers, and why SIGINT must not release leases on the TUI's
    // first Ctrl+C.
    installSignalFlush({
      flush: () => this.flushPending(),
      release: () => this.releaseAll(),
    });
  }
}

export const sessionStore = new SessionStore();
