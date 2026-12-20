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
} from "core/index.js";
import { writeFileAtomically } from "core/util/atomicWrite.js";

import { DEFAULT_SESSION_TITLE } from "../config/constants.js";
import { globalDirOverride } from "../config/globalDir.js";
import { canonicalPath } from "../utils/canonicalPath.js";
import { logger } from "../utils/logger.js";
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
  getSessionsTrashDir,
  getTranscriptPath,
} from "./paths.js";

/**
 * How many deleted sessions the trash keeps. A conversation the user asked to
 * delete stays recoverable here; older ones than this are past saving, which
 * keeps the trash from growing without bound.
 */
const TRASH_KEEP_COUNT = 50;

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
}

export interface SessionMessageRecord {
  type: "message";
  messageId: string;
  parentId: string | null;
  timestamp: string;
  item: ChatHistoryItem;
}

export interface SessionMessagePatchRecord {
  type: "message-patch";
  messageId: string;
  timestamp: string;
  item: ChatHistoryItem;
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

export type SessionRecord =
  | SessionHeaderRecord
  | SessionMessageRecord
  | SessionMessagePatchRecord
  | SessionCompactionRecord
  | SessionInfoRecord
  | SessionRewindRecord
  | SessionSnapshotRecord;

export interface LoadedSession {
  session: Session;
  meta: SessionMeta;
  origin: "v2" | "legacy";
}

export type SessionStoreErrorCode =
  "INVALID_ID" | "CORRUPT" | "LEASED" | "NOT_FOUND" | "CONFLICT";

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

// eslint-disable-next-line max-statements
function projectRecords(records: SessionRecord[]): {
  header: SessionHeaderRecord;
  history: ChatHistoryItem[];
  scalars: SessionScalars;
  compactionIds: Set<string>;
  lastTimestamp: string;
} {
  let header: SessionHeaderRecord | undefined;
  let history: ChatHistoryItem[] = [];
  let byId = new Map<string, number>();
  const compactionIds = new Set<string>();
  const timestamps = new Map<string, string>();
  let scalars: SessionScalars = { title: DEFAULT_SESSION_TITLE };
  let lastTimestamp = nowIso();

  const rebuildIndex = () => {
    byId = new Map();
    history.forEach((item, index) => {
      byId.set(ensureMessageId(item), index);
    });
  };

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
      continue;
    }

    if (record.type === "message-patch") {
      const index = byId.get(record.messageId);
      if (index === undefined) continue;
      (record.item as ItemWithId).messageId = record.messageId;
      timestamps.set(record.messageId, record.timestamp);
      setMessageTimestamp(record.item, record.timestamp);
      history[index] = record.item;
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
      rebuildIndex();
      continue;
    }

    if (record.type === "rewind") {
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
      rebuildIndex();
      continue;
    }

    if (record.type === "session-info") {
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
      if (record.activeTeam !== undefined)
        scalars.activeTeam = record.activeTeam;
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
  }

  if (!header) {
    throw new SessionStoreError(
      "CORRUPT",
      "Session transcript has no header record",
    );
  }

  return { header, history, scalars, compactionIds, lastTimestamp };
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

function buildHistoryRecords(
  session: Session,
  previous: BoundSession,
  timestamp: string,
): SessionRecord[] {
  const next = session.history;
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

  if (isPrefixExtension) {
    for (let index = 0; index < common; index += 1) {
      if (!isDeepStrictEqual(prev[index], next[index])) {
        const itemTimestamp = messageTimestampOf(next[index]) ?? timestamp;
        setMessageTimestamp(next[index], itemTimestamp);
        records.push({
          type: "message-patch",
          messageId: nextIds[index],
          timestamp: itemTimestamp,
          item: next[index],
        });
      }
    }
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
    records.push({
      type: "rewind",
      timestamp,
      messageId: nextIds.length > 0 ? nextIds[nextIds.length - 1] : null,
    });
  } else {
    stampMissingTimestamps(next, timestamp);
    records.push({
      type: "snapshot",
      timestamp,
      history: next,
    });
  }
  return records;
}

export class SessionStore {
  private readonly writerId = `${process.pid}-${randomUUID().slice(0, 8)}`;
  private readonly bound = new Map<string, BoundSession>();
  private readonly leases = new Map<string, SessionLeaseHolder>();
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
      history: session.history,
      scalars: scalarOf(session),
      meta,
      origin: "v2",
      compactionIds: new Set(),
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
      this.releaseLease(sessionId);
    }
  }

  releaseLease(sessionId: string): void {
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

    const transcript = getTranscriptPath(sessionId);
    if (fs.existsSync(transcript)) {
      return this.loadTranscript(sessionId, transcript);
    }

    const legacyPath = getLegacySessionPath(sessionId);
    if (!fs.existsSync(legacyPath)) return null;

    const session = this.readLegacy(sessionId, legacyPath);
    const meta = legacyMeta(sessionId, session, legacyPath);
    this.bound.set(sessionId, {
      history: session.history,
      scalars: scalarOf(session),
      meta,
      origin: "legacy",
      compactionIds: new Set(),
    });
    return { session, meta, origin: "legacy" };
  }

  /**
   * Persist one live session. Appends only what changed; a compaction that
   * replaced the visible history writes a compaction record instead of
   * rewriting or deleting the earlier bodies.
   */
  sync(session: Session): void {
    assertSessionId(session.sessionId);
    this.withWriteLease(session.sessionId, () => this.syncLocked(session));
  }

  private syncLocked(session: Session): void {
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
      return this.sync(session);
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
    const records = buildHistoryRecords(session, previous, timestamp);
    const next = session.history;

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

    if (records.length > 0) {
      this.appendRecords(session.sessionId, records);
    } else {
      // Nothing changed in the transcript, so the metadata cache is already
      // accurate: a redundant saveSession() must not pay a statSync plus an
      // atomic rewrite, and updatedAt stays the time of the last real change.
      return;
    }

    const meta = this.buildMeta(session, previous.meta.source, previous.meta);
    this.writeMeta(session.sessionId, meta);
    this.bound.set(session.sessionId, {
      history: next,
      scalars,
      meta,
      origin: "v2",
      compactionIds: previous.compactionIds,
    });
  }

  list(options: SessionStoreListOptions = {}): SessionMeta[] {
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

  private loadTranscript(
    sessionId: string,
    transcriptPath: string,
  ): LoadedSession {
    const raw = fs.readFileSync(transcriptPath, "utf8");
    const lines = raw.split(/\r?\n/);
    const records: SessionRecord[] = [];
    let header: SessionHeaderRecord | undefined;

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

    const projected = projectRecords(records);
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
      const messageId = ensureMessageId(item);
      const itemTimestamp = messageTimestampOf(item) ?? timestamp;
      setMessageTimestamp(item, itemTimestamp);
      records.push({
        type: "message",
        messageId,
        parentId,
        timestamp: itemTimestamp,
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
      history: session.history,
      scalars,
      meta,
      origin: "v2",
      compactionIds,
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
    fs.writeFileSync(file, body, { mode: 0o600 });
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
    process.once("exit", () => this.releaseAll());
  }
}

export const sessionStore = new SessionStore();
