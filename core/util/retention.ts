import fs from "fs";
import os from "os";
import path from "path";

import { writeFileAtomically } from "./atomicWrite.js";
import { withSessionsListLock } from "./sessionsListLock.js";

/**
 * Retention for the state directory (`~/.tnt`, or `TNT_GLOBAL_DIR`).
 *
 * Sessions and the trash used to grow without bound: neither surface expired
 * anything, the Delete tool's trash had no cap at all, and a transcript only
 * ever appended. This module is the one place that decides what may go:
 *
 * - Sessions are kept for 90 days or 2 GiB in total, whichever comes first.
 *   Past either limit the oldest go first, and "go" means a rename into
 *   `trash/sessions/` (the same stamped name the CLI store uses), never an
 *   unlink, so a retention mistake stays recoverable until the trash itself
 *   is pruned.
 * - The trash is kept for 30 days or 1 GiB, whichever comes first. Past that
 *   entries are deleted outright; the trash is already the second chance.
 * - A single session over 50 MiB is reported as oversize. There is no
 *   transcript-rewrite entry point to reclaim it with today (compaction
 *   appends a record and keeps the older bodies), so this only detects and
 *   surfaces it rather than pretending to compact.
 * - Attachments (`attachments/`, when an attachment store exists) are
 *   measured, and files past 90 days are pruned only when a reference
 *   provider is registered to say which files sessions still point at.
 *   Without reference information nothing is deleted, only reported.
 *
 * A session is never removed while it is active: leased by a live process,
 * modified within the last hour, or named by the caller as protected (the
 * current session). Child sessions follow their parent - a subagent
 * transcript without its parent has lost the context that made it readable -
 * unless the child itself is active, in which case it stays and expires on
 * its own age.
 *
 * The planning half is pure (`planSessionRetention`, `planTrashRetention`)
 * so the boundaries are testable without a file system; the scanning and
 * executing half is the only part that touches disk, and it refuses to act
 * on anything outside the state root or behind a symlink.
 */

const DAY_MS = 24 * 60 * 60 * 1000;
const MIB = 1024 * 1024;
const GIB = 1024 * MIB;

export interface RetentionPolicy {
  /** Sessions idle longer than this are moved to the trash. */
  sessionMaxAgeMs: number;
  /** Total session bytes kept; past this the oldest are moved to the trash. */
  sessionMaxTotalBytes: number;
  /** A single session past this is reported as needing compaction. */
  sessionOversizeBytes: number;
  /** Trash entries older than this are deleted. */
  trashMaxAgeMs: number;
  /** Total trash bytes kept; past this the oldest entries are deleted. */
  trashMaxTotalBytes: number;
  /** Anything modified this recently is active and never removed. */
  activeWindowMs: number;
  /** Attachment files older than this may be pruned when unreferenced. */
  attachmentsMaxAgeMs: number;
}

export const DEFAULT_RETENTION_POLICY: RetentionPolicy = {
  sessionMaxAgeMs: 90 * DAY_MS,
  sessionMaxTotalBytes: 2 * GIB,
  sessionOversizeBytes: 50 * MIB,
  trashMaxAgeMs: 30 * DAY_MS,
  trashMaxTotalBytes: 1 * GIB,
  activeWindowMs: 60 * 60 * 1000,
  attachmentsMaxAgeMs: 90 * DAY_MS,
};

/** How often the automatic pass may run: at most once a day. */
export const AUTO_RETENTION_INTERVAL_MS = DAY_MS;

export interface ResolvedRetention {
  enabled: boolean;
  policy: RetentionPolicy;
  /** Where the on/off decision came from, for `tnt doctor` to show. */
  source: "default" | "env" | "settings";
}

function positiveNumber(value: unknown): number | undefined {
  return typeof value === "number" && Number.isFinite(value) && value > 0
    ? value
    : undefined;
}

/**
 * The `retention` key of `~/.tnt/settings.json`: `false` turns the automatic
 * pass off, an object tunes the limits. Unknown or malformed fields are
 * ignored rather than failing startup over a housekeeping preference.
 */
export interface RetentionSettings {
  enabled?: boolean;
  sessionMaxAgeDays?: number;
  sessionMaxTotalBytes?: number;
  sessionOversizeBytes?: number;
  trashMaxAgeDays?: number;
  trashMaxTotalBytes?: number;
  attachmentsMaxAgeDays?: number;
}

export function resolveRetention(
  env: Record<string, string | undefined> = process.env,
  settings?: boolean | RetentionSettings | null,
): ResolvedRetention {
  const policy = { ...DEFAULT_RETENTION_POLICY };
  let enabled = true;
  let source: ResolvedRetention["source"] = "default";

  if (settings === false) {
    enabled = false;
    source = "settings";
  } else if (settings && typeof settings === "object") {
    if (typeof settings.enabled === "boolean") {
      enabled = settings.enabled;
      source = "settings";
    }
    const sessionDays = positiveNumber(settings.sessionMaxAgeDays);
    if (sessionDays !== undefined)
      policy.sessionMaxAgeMs = sessionDays * DAY_MS;
    const sessionBytes = positiveNumber(settings.sessionMaxTotalBytes);
    if (sessionBytes !== undefined) policy.sessionMaxTotalBytes = sessionBytes;
    const oversize = positiveNumber(settings.sessionOversizeBytes);
    if (oversize !== undefined) policy.sessionOversizeBytes = oversize;
    const trashDays = positiveNumber(settings.trashMaxAgeDays);
    if (trashDays !== undefined) policy.trashMaxAgeMs = trashDays * DAY_MS;
    const trashBytes = positiveNumber(settings.trashMaxTotalBytes);
    if (trashBytes !== undefined) policy.trashMaxTotalBytes = trashBytes;
    const attachmentDays = positiveNumber(settings.attachmentsMaxAgeDays);
    if (attachmentDays !== undefined) {
      policy.attachmentsMaxAgeMs = attachmentDays * DAY_MS;
    }
  }

  // The environment wins over the file: `TNT_RETENTION=off` is the switch a
  // user reaches for when something is wrong right now.
  const envValue = env.TNT_RETENTION?.trim().toLowerCase();
  if (envValue === "off" || envValue === "false" || envValue === "0") {
    enabled = false;
    source = "env";
  } else if (envValue === "on" || envValue === "true" || envValue === "1") {
    enabled = true;
    source = "env";
  }

  return { enabled, policy, source };
}

/**
 * The state root, mirroring `paths.ts` / the CLI's `globalDir()` without
 * importing either: this module must be safe to load for a read-only report,
 * and both of those create directories as a side effect. Callers that already
 * resolved the root pass it in explicitly.
 */
export function retentionRoot(
  env: Record<string, string | undefined> = process.env,
): string {
  const override = env.TNT_GLOBAL_DIR;
  if (override) {
    return path.isAbsolute(override)
      ? override
      : path.resolve(process.cwd(), override);
  }
  return path.join(os.homedir(), ".tnt");
}

/** Read the `retention` key from `<root>/settings.json`, if it parses. */
export function readRetentionSettings(
  root: string,
): boolean | RetentionSettings | undefined {
  try {
    const parsed = JSON.parse(
      fs.readFileSync(path.join(root, "settings.json"), "utf8"),
    ) as Record<string, unknown>;
    const value = parsed?.retention;
    if (typeof value === "boolean") return value;
    if (value && typeof value === "object" && !Array.isArray(value)) {
      return value as RetentionSettings;
    }
    return undefined;
  } catch {
    return undefined;
  }
}

// ---------------------------------------------------------------------------
// Scanning
// ---------------------------------------------------------------------------

export type SessionKind = "cli-dir" | "vscode-file";

export interface SessionEntry {
  id: string;
  kind: SessionKind;
  /** Absolute path of the session directory or file. */
  path: string;
  sizeBytes: number;
  /** Newest mtime inside the session; the activity signal. */
  mtimeMs: number;
  /** Last update per metadata when known, else the mtime; the age signal. */
  updatedAtMs: number;
  parentSessionId?: string;
  title?: string;
  /** A live process holds the session lease. */
  leased: boolean;
  /** Behind a symlink: measured, never removed. */
  symlinked: boolean;
}

export interface TrashEntry {
  path: string;
  sizeBytes: number;
  /** When it entered the trash: the name stamp when present, else mtime. */
  trashedAtMs: number;
  mtimeMs: number;
  symlinked: boolean;
}

export interface AttachmentFile {
  path: string;
  sizeBytes: number;
  mtimeMs: number;
}

export interface TreeMeasure {
  sizeBytes: number;
  fileCount: number;
  newestMtimeMs: number;
  oldestMtimeMs: number;
}

/**
 * Recursive size of a file or directory. Symlinks are measured as the link
 * itself and never followed, so a link planted in the state directory cannot
 * make a report (or a deletion) reach outside it.
 */
export function measureTree(target: string): TreeMeasure {
  const result: TreeMeasure = {
    sizeBytes: 0,
    fileCount: 0,
    newestMtimeMs: 0,
    oldestMtimeMs: Number.POSITIVE_INFINITY,
  };
  const stack = [target];
  while (stack.length > 0) {
    const current = stack.pop() as string;
    let stat: fs.Stats;
    try {
      stat = fs.lstatSync(current);
    } catch {
      continue;
    }
    result.newestMtimeMs = Math.max(result.newestMtimeMs, stat.mtimeMs);
    result.oldestMtimeMs = Math.min(result.oldestMtimeMs, stat.mtimeMs);
    if (stat.isDirectory()) {
      let names: string[] = [];
      try {
        names = fs.readdirSync(current);
      } catch {
        names = [];
      }
      for (const name of names) stack.push(path.join(current, name));
    } else {
      result.sizeBytes += stat.size;
      result.fileCount += 1;
    }
  }
  if (!Number.isFinite(result.oldestMtimeMs)) result.oldestMtimeMs = 0;
  return result;
}

function readJsonFile(target: string): Record<string, unknown> | undefined {
  try {
    const parsed = JSON.parse(fs.readFileSync(target, "utf8")) as unknown;
    return parsed && typeof parsed === "object" && !Array.isArray(parsed)
      ? (parsed as Record<string, unknown>)
      : undefined;
  } catch {
    return undefined;
  }
}

function parseTimeMs(value: unknown): number | undefined {
  if (typeof value !== "string") return undefined;
  const parsed = Date.parse(value);
  return Number.isFinite(parsed) ? parsed : undefined;
}

function pidAlive(pid: number): boolean {
  try {
    process.kill(pid, 0);
    return true;
  } catch (error) {
    // EPERM means the process exists but is not ours to signal.
    return (error as NodeJS.ErrnoException).code === "EPERM";
  }
}

/**
 * Whether a session directory's lease is held by a live process. A lock left
 * by a crashed process (dead pid) does not protect the session forever; an
 * unreadable lock only protects it while it is recent, which the activity
 * window would have covered anyway.
 */
function leaseHeld(sessionDir: string, now: number, activeWindowMs: number) {
  const lockPath = path.join(sessionDir, "lock");
  let stat: fs.Stats;
  try {
    stat = fs.lstatSync(lockPath);
  } catch {
    return false;
  }
  const holder = readJsonFile(lockPath);
  const pid = holder?.pid;
  if (typeof pid === "number" && Number.isInteger(pid) && pid > 0) {
    return pidAlive(pid);
  }
  return now - stat.mtimeMs < activeWindowMs;
}

export interface ScanOptions {
  now?: number;
  activeWindowMs?: number;
}

/**
 * Every session under `<root>/sessions/`: CLI `<id>/` directories and VS Code
 * `<id>.json` files (plus the `.json.legacy` leftovers the CLI store moves
 * aside). `sessions.json` is the VS Code index, not a session.
 */
export function scanSessions(
  root: string,
  options: ScanOptions = {},
): SessionEntry[] {
  const now = options.now ?? Date.now();
  const activeWindowMs =
    options.activeWindowMs ?? DEFAULT_RETENTION_POLICY.activeWindowMs;
  const sessionsDir = path.join(root, "sessions");
  let names: string[];
  try {
    names = fs.readdirSync(sessionsDir);
  } catch {
    return [];
  }

  // The VS Code index carries titles and creation dates for its files.
  const indexById = new Map<string, Record<string, unknown>>();
  try {
    const parsed = JSON.parse(
      fs.readFileSync(path.join(sessionsDir, "sessions.json"), "utf8"),
    ) as unknown;
    if (Array.isArray(parsed)) {
      for (const row of parsed) {
        if (row && typeof row === "object") {
          const record = row as Record<string, unknown>;
          if (typeof record.sessionId === "string") {
            indexById.set(record.sessionId, record);
          }
        }
      }
    }
  } catch {
    // No index, or an unreadable one: the files still scan on their own.
  }

  const entries: SessionEntry[] = [];
  for (const name of names) {
    if (name === "sessions.json") continue;
    const full = path.join(sessionsDir, name);
    let stat: fs.Stats;
    try {
      stat = fs.lstatSync(full);
    } catch {
      continue;
    }
    const symlinked = stat.isSymbolicLink();

    if (stat.isDirectory() || (symlinked && isDirectoryThroughLink(full))) {
      const measure = measureTree(full);
      const meta = symlinked
        ? undefined
        : readJsonFile(path.join(full, "meta.json"));
      const id = typeof meta?.sessionId === "string" ? meta.sessionId : name;
      entries.push({
        id,
        kind: "cli-dir",
        path: full,
        sizeBytes: measure.sizeBytes,
        mtimeMs: Math.max(measure.newestMtimeMs, stat.mtimeMs),
        updatedAtMs:
          parseTimeMs(meta?.updatedAt) ??
          Math.max(measure.newestMtimeMs, stat.mtimeMs),
        parentSessionId:
          typeof meta?.parentSessionId === "string"
            ? meta.parentSessionId
            : undefined,
        title: typeof meta?.title === "string" ? meta.title : undefined,
        leased: symlinked ? false : leaseHeld(full, now, activeWindowMs),
        symlinked,
      });
    } else if (name.endsWith(".json") || name.endsWith(".json.legacy")) {
      const id = name.replace(/\.json(\.legacy)?$/, "");
      const indexed = indexById.get(id);
      entries.push({
        id,
        kind: "vscode-file",
        path: full,
        sizeBytes: stat.size,
        mtimeMs: stat.mtimeMs,
        updatedAtMs: Math.max(
          stat.mtimeMs,
          parseTimeMs(indexed?.dateCreated) ?? 0,
        ),
        title: typeof indexed?.title === "string" ? indexed.title : undefined,
        leased: false,
        symlinked,
      });
    }
    // Anything else in sessions/ is not a session this module understands;
    // it is left alone and still shows up in the directory totals.
  }
  return entries;
}

function isDirectoryThroughLink(target: string): boolean {
  try {
    return fs.statSync(target).isDirectory();
  } catch {
    return false;
  }
}

/** The stamp both trash writers prefix names with: `2026-12-19T09-39-33-123Z-`. */
const TRASH_STAMP = /^(\d{4}-\d{2}-\d{2})T(\d{2})-(\d{2})-(\d{2})-(\d{3})Z-/;

export function trashStampMs(name: string): number | undefined {
  const match = TRASH_STAMP.exec(name);
  if (!match) return undefined;
  const parsed = Date.parse(
    `${match[1]}T${match[2]}:${match[3]}:${match[4]}.${match[5]}Z`,
  );
  return Number.isFinite(parsed) ? parsed : undefined;
}

/**
 * Trash entries: stamped children of `trash/sessions/` (deleted sessions)
 * and stamped children of `trash/` itself (files the Delete tool moved).
 * The two writers share the directory, so both shapes are one pool for
 * the limits.
 *
 * Only names carrying a writer stamp are entries at all. Anything else
 * under `trash/` — a file the user parked there, another tool's data, a
 * half-finished manual restore — is not ours to age out, and previously
 * any such entry older than the trash limit was hard-deleted. Unstamped
 * entries are left alone entirely (they still show in doctor's directory
 * totals, which measure the tree independently).
 */
export function scanTrash(root: string): TrashEntry[] {
  const trashDir = path.join(root, "trash");
  const entries: TrashEntry[] = [];
  const collect = (dir: string, skip?: string) => {
    let names: string[];
    try {
      names = fs.readdirSync(dir);
    } catch {
      return;
    }
    for (const name of names) {
      if (name === skip) continue;
      const stampedAtMs = trashStampMs(name);
      if (stampedAtMs === undefined) continue;
      const full = path.join(dir, name);
      let stat: fs.Stats;
      try {
        stat = fs.lstatSync(full);
      } catch {
        continue;
      }
      const measure = measureTree(full);
      entries.push({
        path: full,
        sizeBytes: measure.sizeBytes,
        trashedAtMs: stampedAtMs,
        mtimeMs: Math.max(measure.newestMtimeMs, stat.mtimeMs),
        symlinked: stat.isSymbolicLink(),
      });
    }
  };
  collect(trashDir, "sessions");
  collect(path.join(trashDir, "sessions"));
  return entries;
}

/** Attachment files under `<root>/attachments/`, when the directory exists. */
export function scanAttachments(root: string): AttachmentFile[] | undefined {
  const dir = path.join(root, "attachments");
  let stat: fs.Stats;
  try {
    stat = fs.lstatSync(dir);
  } catch {
    return undefined;
  }
  if (!stat.isDirectory()) return undefined;
  const files: AttachmentFile[] = [];
  const stack = [dir];
  while (stack.length > 0) {
    const current = stack.pop() as string;
    let names: string[] = [];
    try {
      names = fs.readdirSync(current);
    } catch {
      continue;
    }
    for (const name of names) {
      const full = path.join(current, name);
      let child: fs.Stats;
      try {
        child = fs.lstatSync(full);
      } catch {
        continue;
      }
      if (child.isDirectory()) {
        stack.push(full);
      } else if (child.isFile()) {
        files.push({
          path: full,
          sizeBytes: child.size,
          mtimeMs: child.mtimeMs,
        });
      }
    }
  }
  return files;
}

// ---------------------------------------------------------------------------
// Planning (pure)
// ---------------------------------------------------------------------------

export type SessionRemovalReason = "age" | "size" | "parent";

export interface PlannedSessionRemoval {
  entry: SessionEntry;
  reason: SessionRemovalReason;
}

export interface SessionRetentionPlan {
  remove: PlannedSessionRemoval[];
  keep: SessionEntry[];
  /** Kept sessions past the single-session threshold; reported, not removed. */
  oversize: SessionEntry[];
  totalBytes: number;
  keptBytes: number;
  removedBytes: number;
}

export function isActiveSession(
  entry: SessionEntry,
  policy: RetentionPolicy,
  now: number,
  protectedIds: ReadonlySet<string> = new Set(),
): boolean {
  return (
    entry.symlinked ||
    entry.leased ||
    protectedIds.has(entry.id) ||
    now - entry.mtimeMs < policy.activeWindowMs
  );
}

export function planSessionRetention(
  entries: SessionEntry[],
  policy: RetentionPolicy,
  now: number,
  protectedIds: ReadonlySet<string> = new Set(),
): SessionRetentionPlan {
  // Entries are keyed by path, not id: the same session can exist as a
  // CLI `<id>/` directory and a `<id>.json.legacy` file at once, and
  // keying by id made one of the two vanish from the plan (neither kept
  // nor removed, its bytes unaccounted). Parent/child links still join
  // on id, since that is what a child's metadata names.
  const ids = new Set(entries.map((entry) => entry.id));
  const childrenOf = new Map<string, SessionEntry[]>();
  for (const entry of entries) {
    if (entry.parentSessionId && ids.has(entry.parentSessionId)) {
      const siblings = childrenOf.get(entry.parentSessionId) ?? [];
      siblings.push(entry);
      childrenOf.set(entry.parentSessionId, siblings);
    }
  }

  const removed = new Map<string, PlannedSessionRemoval>();
  const removable = (entry: SessionEntry) =>
    !removed.has(entry.path) &&
    !isActiveSession(entry, policy, now, protectedIds);

  const removeWithChildren = (
    entry: SessionEntry,
    reason: SessionRemovalReason,
  ) => {
    if (removed.has(entry.path)) return;
    removed.set(entry.path, { entry, reason });
    for (const child of childrenOf.get(entry.id) ?? []) {
      // An active child outlives its parent and expires on its own age.
      if (removable(child)) removeWithChildren(child, "parent");
    }
  };

  // Age first: past the limit, whichever limit the total is under.
  for (const entry of entries) {
    if (removable(entry) && now - entry.updatedAtMs > policy.sessionMaxAgeMs) {
      removeWithChildren(entry, "age");
    }
  }

  // Then size: oldest first until the kept total fits. Active sessions count
  // toward the total but are never taken, so the cap can stay exceeded while
  // a large session is open; it converges once the session goes idle.
  const totalBytes = entries.reduce((sum, e) => sum + e.sizeBytes, 0);
  let keptBytes = entries
    .filter((entry) => !removed.has(entry.path))
    .reduce((sum, e) => sum + e.sizeBytes, 0);
  if (keptBytes > policy.sessionMaxTotalBytes) {
    const oldestFirst = entries
      .filter((entry) => removable(entry))
      .sort((a, b) => a.updatedAtMs - b.updatedAtMs);
    for (const entry of oldestFirst) {
      if (keptBytes <= policy.sessionMaxTotalBytes) break;
      if (!removable(entry)) continue;
      const before = keptBytes;
      removeWithChildren(entry, "size");
      keptBytes = entries
        .filter((e) => !removed.has(e.path))
        .reduce((sum, e) => sum + e.sizeBytes, 0);
      if (keptBytes === before) break;
    }
  }

  const keep = entries.filter((entry) => !removed.has(entry.path));
  return {
    remove: [...removed.values()].sort(
      (a, b) => a.entry.updatedAtMs - b.entry.updatedAtMs,
    ),
    keep,
    oversize: keep.filter(
      (entry) => entry.sizeBytes > policy.sessionOversizeBytes,
    ),
    totalBytes,
    keptBytes,
    removedBytes: totalBytes - keptBytes,
  };
}

export type TrashRemovalReason = "age" | "size";

export interface PlannedTrashRemoval {
  entry: TrashEntry;
  reason: TrashRemovalReason;
}

export interface TrashRetentionPlan {
  remove: PlannedTrashRemoval[];
  keep: TrashEntry[];
  totalBytes: number;
  keptBytes: number;
  removedBytes: number;
}

export function planTrashRetention(
  entries: TrashEntry[],
  policy: RetentionPolicy,
  now: number,
): TrashRetentionPlan {
  const removed = new Map<string, PlannedTrashRemoval>();
  for (const entry of entries) {
    if (!entry.symlinked && now - entry.trashedAtMs > policy.trashMaxAgeMs) {
      removed.set(entry.path, { entry, reason: "age" });
    }
  }
  const totalBytes = entries.reduce((sum, e) => sum + e.sizeBytes, 0);
  let keptBytes = entries
    .filter((entry) => !removed.has(entry.path))
    .reduce((sum, e) => sum + e.sizeBytes, 0);
  if (keptBytes > policy.trashMaxTotalBytes) {
    // Size-driven removal still spares what was trashed within the activity
    // window: a file deleted a minute ago is the one most likely to be
    // restored, and the cap is a housekeeping limit, not an emergency.
    const oldestFirst = entries
      .filter(
        (entry) =>
          !removed.has(entry.path) &&
          !entry.symlinked &&
          now - entry.trashedAtMs >= policy.activeWindowMs,
      )
      .sort((a, b) => a.trashedAtMs - b.trashedAtMs);
    for (const entry of oldestFirst) {
      if (keptBytes <= policy.trashMaxTotalBytes) break;
      removed.set(entry.path, { entry, reason: "size" });
      keptBytes -= entry.sizeBytes;
    }
  }
  return {
    remove: [...removed.values()].sort(
      (a, b) => a.entry.trashedAtMs - b.entry.trashedAtMs,
    ),
    keep: entries.filter((entry) => !removed.has(entry.path)),
    totalBytes,
    keptBytes,
    removedBytes: totalBytes - keptBytes,
  };
}

// ---------------------------------------------------------------------------
// Prune hooks (attachments and future stores)
// ---------------------------------------------------------------------------

export interface PruneHookContext {
  root: string;
  policy: RetentionPolicy;
  now: number;
  dryRun: boolean;
}

export interface PruneHookReport {
  name: string;
  /** Bytes the hook's store occupies, when it can say. */
  sizeBytes?: number;
  fileCount?: number;
  /** Files past the age limit that a prune would consider. */
  expiredCount?: number;
  expiredBytes?: number;
  /**
   * Expired files a prune would actually remove. Differs from
   * `expiredCount` when removal is blocked (e.g. attachments with no
   * reference information): cleanup plans must list this, not the
   * expired total, or they promise deletions that cannot happen.
   * Undefined means the hook does not distinguish the two.
   */
  actionableCount?: number;
  removedCount: number;
  removedBytes: number;
  /** Why nothing was removed, when that needs explaining. */
  note?: string;
}

/**
 * A store that retention does not understand registers a hook instead of
 * growing this module. `scan` reports; `prune` removes what the policy
 * allows and reports what it did. Hooks run during `tnt doctor` (scan) and
 * during a retention pass (prune, or scan when dry-running).
 */
export interface RetentionPruneHook {
  name: string;
  scan(context: PruneHookContext): PruneHookReport | Promise<PruneHookReport>;
  prune?(context: PruneHookContext): PruneHookReport | Promise<PruneHookReport>;
}

const pruneHooks = new Map<string, RetentionPruneHook>();

export function registerRetentionPruneHook(
  hook: RetentionPruneHook,
): () => void {
  pruneHooks.set(hook.name, hook);
  return () => {
    if (pruneHooks.get(hook.name) === hook) pruneHooks.delete(hook.name);
  };
}

export function registeredPruneHooks(): RetentionPruneHook[] {
  return [...pruneHooks.values()];
}

/**
 * Which attachment files sessions still reference, as absolute paths. The
 * attachment store (when it lands) registers this; until then the built-in
 * attachments hook reports sizes and deletes nothing, because an unreferenced
 * guess would destroy files a transcript still points at.
 */
export type AttachmentReferenceProvider = () =>
  ReadonlySet<string> | Promise<ReadonlySet<string>>;

let attachmentReferenceProvider: AttachmentReferenceProvider | undefined;

export function registerAttachmentReferenceProvider(
  provider: AttachmentReferenceProvider,
): () => void {
  attachmentReferenceProvider = provider;
  return () => {
    if (attachmentReferenceProvider === provider) {
      attachmentReferenceProvider = undefined;
    }
  };
}

async function attachmentsReport(
  context: PruneHookContext,
  prune: boolean,
): Promise<PruneHookReport> {
  const files = scanAttachments(context.root);
  if (files === undefined) {
    return {
      name: "attachments",
      removedCount: 0,
      removedBytes: 0,
      note: "no attachments directory",
    };
  }
  const expired = files.filter(
    (file) => context.now - file.mtimeMs > context.policy.attachmentsMaxAgeMs,
  );
  const report: PruneHookReport = {
    name: "attachments",
    sizeBytes: files.reduce((sum, f) => sum + f.sizeBytes, 0),
    fileCount: files.length,
    expiredCount: expired.length,
    expiredBytes: expired.reduce((sum, f) => sum + f.sizeBytes, 0),
    removedCount: 0,
    removedBytes: 0,
  };
  if (expired.length === 0) {
    report.actionableCount = 0;
    return report;
  }
  if (!attachmentReferenceProvider) {
    // Reported, never listed as cleanable: without reference
    // information nothing can prove a file is unreferenced, so a prune
    // would remove none of these.
    report.actionableCount = 0;
    report.note =
      "expired attachments kept: no reference information registered, so " +
      "nothing can prove a file is unreferenced";
    return report;
  }
  const referenced = await attachmentReferenceProvider();
  const actionable = expired.filter(
    (file) =>
      !referenced.has(file.path) && isReallyWithin(context.root, file.path),
  );
  report.actionableCount = actionable.length;
  if (!prune) return report;
  for (const file of actionable) {
    if (!context.dryRun) {
      try {
        fs.rmSync(file.path, { force: true });
      } catch {
        continue;
      }
    }
    report.removedCount += 1;
    report.removedBytes += file.sizeBytes;
  }
  return report;
}

/** The built-in attachments hook; always part of a retention pass. */
export const attachmentsPruneHook: RetentionPruneHook = {
  name: "attachments",
  scan: (context) => attachmentsReport(context, false),
  prune: (context) => attachmentsReport(context, true),
};

// ---------------------------------------------------------------------------
// Execution
// ---------------------------------------------------------------------------

export interface RetentionRunOptions {
  policy?: RetentionPolicy;
  now?: number;
  dryRun?: boolean;
  /**
   * Session ids never to remove (the current session, open tabs, ...).
   * A provider function is re-resolved at planning time and again before
   * each rename: the automatic pass is scheduled before the current
   * session exists, so a set captured at schedule time was usually empty
   * and protected nothing, and a session opened (or switched to) while
   * the pass runs must not be expired out from under the user.
   */
  protectedIds?:
    | ReadonlySet<string>
    | (() => ReadonlySet<string> | Promise<ReadonlySet<string>>);
  /** Extra hooks beyond the registered ones and the attachments hook. */
  hooks?: RetentionPruneHook[];
}

export interface RemovedSession {
  id: string;
  kind: SessionKind;
  path: string;
  sizeBytes: number;
  reason: SessionRemovalReason;
  /** Where it went in the trash; absent on a dry run. */
  trashedTo?: string;
}

export interface RemovedTrashEntry {
  path: string;
  sizeBytes: number;
  reason: TrashRemovalReason;
}

export interface RetentionReport {
  root: string;
  dryRun: boolean;
  policy: RetentionPolicy;
  sessions: {
    totalBytes: number;
    keptBytes: number;
    removed: RemovedSession[];
    oversize: { id: string; path: string; sizeBytes: number }[];
  };
  trash: {
    totalBytes: number;
    keptBytes: number;
    removed: RemovedTrashEntry[];
  };
  hooks: PruneHookReport[];
  /** Bytes actually freed (trash deletions + hook removals; sessions moved
   *  to the trash free nothing until the trash itself is pruned). */
  freedBytes: number;
  errors: { path: string; message: string }[];
  /** Another process held the retention lock; nothing was touched. */
  skipped?: boolean;
}

function isWithin(root: string, target: string): boolean {
  const resolvedRoot = path.resolve(root);
  const resolved = path.resolve(target);
  return (
    resolved === resolvedRoot || resolved.startsWith(resolvedRoot + path.sep)
  );
}

/**
 * Containment after resolving symlinks, for the paths retention is about
 * to rename or delete. The lexical check alone is fooled by a symlinked
 * parent: `trash/` (or `sessions/`) pointing outside the state root made
 * every entry under it look inside while `rm -rf` landed elsewhere. The
 * root itself may legitimately be a symlink, so both sides are resolved.
 * A target that no longer exists resolves through its parent.
 */
function isReallyWithin(root: string, target: string): boolean {
  if (!isWithin(root, target)) return false;
  let realRoot: string;
  try {
    realRoot = fs.realpathSync(root);
  } catch {
    return false;
  }
  let realTarget: string;
  try {
    realTarget = fs.realpathSync(target);
  } catch {
    try {
      realTarget = path.join(
        fs.realpathSync(path.dirname(target)),
        path.basename(target),
      );
    } catch {
      return false;
    }
  }
  return realTarget === realRoot || realTarget.startsWith(realRoot + path.sep);
}

/** True when `dir` exists and is a symlink (never write through one). */
function isSymlink(dir: string): boolean {
  try {
    return fs.lstatSync(dir).isSymbolicLink();
  } catch {
    return false;
  }
}

function trashStamp(now: number): string {
  return new Date(now).toISOString().replace(/[:.]/g, "-");
}

/**
 * One retention pass: plan sessions, move the expired ones into the trash,
 * prune the trash (including what was just moved, though its fresh stamp
 * keeps it safe from both limits), then run the prune hooks.
 *
 * A session whose rename fails is left in place and reported, never
 * hard-deleted as a fallback: the trash lives in the same tree, so a rename
 * failure means something is wrong that deleting would only hide.
 */
const RETENTION_LOCK_FILE = ".retention.lock";
const RETENTION_LOCK_STALE_MS = 60 * 60 * 1000;

interface RetentionLockHolder {
  pid?: number;
  startedAt?: number;
  token?: string;
}

function readRetentionLock(pathToLock: string): RetentionLockHolder | null {
  try {
    return JSON.parse(
      fs.readFileSync(pathToLock, "utf8"),
    ) as RetentionLockHolder;
  } catch {
    return null;
  }
}

function retentionLockIsStale(
  pathToLock: string,
  holder: RetentionLockHolder | null,
): boolean {
  if (!holder) {
    // Unreadable lock: fall back to its age.
    try {
      return (
        Date.now() - fs.statSync(pathToLock).mtimeMs > RETENTION_LOCK_STALE_MS
      );
    } catch {
      return true; // Vanished; retry the create.
    }
  }
  if (
    typeof holder.startedAt === "number" &&
    Date.now() - holder.startedAt > RETENTION_LOCK_STALE_MS
  ) {
    return true;
  }
  if (
    typeof holder.pid === "number" &&
    holder.pid !== process.pid &&
    holder.pid > 0
  ) {
    try {
      process.kill(holder.pid, 0);
    } catch (killError) {
      return (killError as NodeJS.ErrnoException).code === "ESRCH";
    }
  }
  return false;
}

/**
 * One retention pass at a time across processes. Two windows starting
 * together both passed the daily throttle and ran passes concurrently:
 * renames raced, the trash plan double-counted, and one pass could
 * delete entries the other had just moved. The lock is an O_EXCL file
 * naming its holder pid; a lock whose holder is dead (or implausibly
 * old) is broken. Dry runs are read-only and do not take it.
 *
 * Returns a release function, or null when a live pass holds the lock.
 */
function acquireRetentionLock(root: string): (() => void) | null {
  const lockPath = path.join(root, RETENTION_LOCK_FILE);
  try {
    fs.mkdirSync(root, { recursive: true });
  } catch {
    return null;
  }
  const token = `${process.pid}:${Date.now()}:${Math.random()
    .toString(36)
    .slice(2)}`;
  for (let attempt = 0; attempt < 3; attempt++) {
    try {
      const fd = fs.openSync(lockPath, "wx");
      try {
        fs.writeSync(
          fd,
          JSON.stringify({ pid: process.pid, startedAt: Date.now(), token }),
        );
      } finally {
        fs.closeSync(fd);
      }
      return () => {
        try {
          const holder = readRetentionLock(lockPath);
          if (holder?.token === token) fs.unlinkSync(lockPath);
        } catch {
          // Already gone or replaced; nothing of ours to release.
        }
      };
    } catch (error) {
      if ((error as NodeJS.ErrnoException).code !== "EEXIST") return null;
      if (!retentionLockIsStale(lockPath, readRetentionLock(lockPath))) {
        return null;
      }
      // Park the stale lock atomically, then verify what we moved is
      // still stale. If a successor replaced it in between, hang the
      // live lock back instead of deleting it.
      const parked = `${lockPath}.stale.${process.pid}.${Math.random()
        .toString(36)
        .slice(2)}`;
      try {
        fs.renameSync(lockPath, parked);
      } catch {
        continue;
      }
      if (!retentionLockIsStale(parked, readRetentionLock(parked))) {
        try {
          fs.linkSync(parked, lockPath);
        } catch {
          // Another contender already made a new lock; leave theirs.
        }
        try {
          fs.rmSync(parked, { force: true });
        } catch {
          // A leftover parked copy does not hold the live lock.
        }
        return null;
      }
      try {
        fs.rmSync(parked, { force: true });
      } catch {
        // Same as above; the stale lock is no longer at lockPath.
      }
    }
  }
  return null;
}

export async function runRetention(
  root: string,
  options: RetentionRunOptions = {},
): Promise<RetentionReport> {
  const policy = options.policy ?? DEFAULT_RETENTION_POLICY;
  if (!options.dryRun) {
    const release = acquireRetentionLock(root);
    if (!release) {
      return {
        root,
        dryRun: false,
        policy,
        sessions: { totalBytes: 0, keptBytes: 0, removed: [], oversize: [] },
        trash: { totalBytes: 0, keptBytes: 0, removed: [] },
        hooks: [],
        freedBytes: 0,
        errors: [
          {
            path: path.join(root, RETENTION_LOCK_FILE),
            message: "another retention pass is running; skipped",
          },
        ],
        skipped: true,
      };
    }
    try {
      return await runRetentionLocked(root, options);
    } finally {
      release();
    }
  }
  return runRetentionLocked(root, options);
}

async function runRetentionLocked(
  root: string,
  options: RetentionRunOptions = {},
): Promise<RetentionReport> {
  const policy = options.policy ?? DEFAULT_RETENTION_POLICY;
  const now = options.now ?? Date.now();
  const dryRun = options.dryRun ?? false;
  const errors: RetentionReport["errors"] = [];

  const resolveProtectedIds = async (): Promise<ReadonlySet<string>> => {
    try {
      return typeof options.protectedIds === "function"
        ? await options.protectedIds()
        : (options.protectedIds ?? new Set());
    } catch {
      // A provider that cannot answer protects nothing extra; the lease
      // and activity-window checks still apply.
      return new Set();
    }
  };

  const sessionPlan = planSessionRetention(
    scanSessions(root, { now, activeWindowMs: policy.activeWindowMs }),
    policy,
    now,
    await resolveProtectedIds(),
  );

  const removedSessions: RemovedSession[] = [];
  const removedVscodeIds = new Set<string>();
  const sessionsTrashDir = path.join(root, "trash", "sessions");
  for (const { entry, reason } of sessionPlan.remove) {
    const record: RemovedSession = {
      id: entry.id,
      kind: entry.kind,
      path: entry.path,
      sizeBytes: entry.sizeBytes,
      reason,
    };
    if (dryRun) {
      removedSessions.push(record);
      continue;
    }
    if ((await resolveProtectedIds()).has(entry.id)) {
      // Became the current/open session after planning; leave it in place.
      continue;
    }
    if (!isReallyWithin(root, entry.path) || entry.symlinked) {
      errors.push({
        path: entry.path,
        message: "refused: outside the state root or behind a symlink",
      });
      continue;
    }
    if (isSymlink(path.join(root, "trash")) || isSymlink(sessionsTrashDir)) {
      errors.push({
        path: sessionsTrashDir,
        message: "refused: trash directory is a symlink",
      });
      continue;
    }
    try {
      fs.mkdirSync(sessionsTrashDir, { recursive: true, mode: 0o700 });
      let destination = path.join(
        sessionsTrashDir,
        `${trashStamp(now)}-${path.basename(entry.path)}`,
      );
      // Two sessions can share a basename across kinds (`<id>/` and
      // `<id>.json` differ, but a repeated pass in the same millisecond
      // would collide); never rename onto an existing trash entry.
      let suffix = 1;
      while (fs.existsSync(destination)) {
        suffix += 1;
        destination = path.join(
          sessionsTrashDir,
          `${trashStamp(now)}-${suffix}-${path.basename(entry.path)}`,
        );
      }
      fs.renameSync(entry.path, destination);
      record.trashedTo = destination;
      removedSessions.push(record);
      if (entry.kind === "vscode-file") removedVscodeIds.add(entry.id);
      moveLegacyScopedDirs(root, entry.id, sessionsTrashDir, now, errors);
    } catch (error) {
      errors.push({
        path: entry.path,
        message: error instanceof Error ? error.message : String(error),
      });
    }
  }

  if (!dryRun && removedVscodeIds.size > 0) {
    pruneSessionsIndex(root, removedVscodeIds, errors);
  }

  const trashPlan = planTrashRetention(scanTrash(root), policy, now);
  const removedTrash: RemovedTrashEntry[] = [];
  for (const { entry, reason } of trashPlan.remove) {
    if (!dryRun) {
      if (!isReallyWithin(root, entry.path) || entry.symlinked) {
        errors.push({
          path: entry.path,
          message: "refused: outside the state root or behind a symlink",
        });
        continue;
      }
      try {
        fs.rmSync(entry.path, { recursive: true, force: true });
      } catch (error) {
        errors.push({
          path: entry.path,
          message: error instanceof Error ? error.message : String(error),
        });
        continue;
      }
    }
    removedTrash.push({
      path: entry.path,
      sizeBytes: entry.sizeBytes,
      reason,
    });
  }

  const context: PruneHookContext = { root, policy, now, dryRun };
  const hooks = [
    attachmentsPruneHook,
    ...registeredPruneHooks().filter((hook) => hook.name !== "attachments"),
    ...(options.hooks ?? []),
  ];
  const hookReports: PruneHookReport[] = [];
  for (const hook of hooks) {
    try {
      hookReports.push(
        dryRun || !hook.prune
          ? await hook.scan(context)
          : await hook.prune(context),
      );
    } catch (error) {
      errors.push({
        path: root,
        message: `prune hook ${hook.name}: ${
          error instanceof Error ? error.message : String(error)
        }`,
      });
    }
  }

  return {
    root,
    dryRun,
    policy,
    sessions: {
      totalBytes: sessionPlan.totalBytes,
      keptBytes: sessionPlan.keptBytes,
      removed: removedSessions,
      oversize: sessionPlan.oversize.map((entry) => ({
        id: entry.id,
        path: entry.path,
        sizeBytes: entry.sizeBytes,
      })),
    },
    trash: {
      totalBytes: trashPlan.totalBytes,
      keptBytes: trashPlan.keptBytes,
      removed: removedTrash,
    },
    hooks: hookReports,
    freedBytes:
      removedTrash.reduce((sum, e) => sum + e.sizeBytes, 0) +
      hookReports.reduce((sum, h) => sum + h.removedBytes, 0),
    errors,
  };
}

/**
 * Pre-v2 sidecars (`<root>/tool-results/<id>` and friends) belong to the
 * session being trashed; they follow it, matching the CLI store's delete.
 *
 * This rename gets the same containment checks as the session rename
 * itself. It previously had none: with `<root>/tool-results` a symlink to
 * a directory outside the state root, `lstat` on
 * `tool-results/<id>` saw a real directory (the link is in the parent,
 * not the leaf) and the outside directory was renamed into the trash,
 * where a later pass would delete it. A session id of `..` (kept intact
 * by the sanitizer) likewise resolved the scoped path to the root
 * itself. Anything that does not provably live directly under
 * `<root>/<kind>/` is refused and recorded, never moved.
 */
function moveLegacyScopedDirs(
  root: string,
  sessionId: string,
  sessionsTrashDir: string,
  now: number,
  errors: RetentionReport["errors"],
): void {
  const safe = sessionId.replace(/[^A-Za-z0-9._-]/g, "_").slice(0, 64);
  if (!safe || safe === "." || safe === "..") {
    errors.push({
      path: root,
      message: `refused: legacy sidecars for session id ${JSON.stringify(sessionId)} do not name a scoped directory`,
    });
    return;
  }
  for (const kind of ["tool-results", "cache-breaks", "block-overflow"]) {
    const kindDir = path.join(root, kind);
    const scoped = path.join(kindDir, safe);
    let scopedStat: fs.Stats;
    try {
      scopedStat = fs.lstatSync(scoped);
    } catch {
      continue; // No sidecar for this session; the common case.
    }
    if (scopedStat.isSymbolicLink() || !scopedStat.isDirectory()) {
      if (scopedStat.isSymbolicLink()) {
        errors.push({
          path: scoped,
          message: "refused: legacy sidecar is a symlink",
        });
      }
      continue;
    }
    // Source containment after resolving symlinks: the scoped directory
    // must sit directly under the real `<root>/<kind>/`, which also
    // refuses a symlinked `<kind>` parent pointing outside the root.
    let realScoped: string;
    let realKindDir: string;
    try {
      realScoped = fs.realpathSync(scoped);
      realKindDir = fs.realpathSync(kindDir);
    } catch (error) {
      errors.push({
        path: scoped,
        message: `legacy sidecar not moved: ${
          error instanceof Error ? error.message : String(error)
        }`,
      });
      continue;
    }
    if (
      path.dirname(realScoped) !== realKindDir ||
      !isReallyWithin(root, scoped)
    ) {
      errors.push({
        path: scoped,
        message:
          "refused: legacy sidecar resolves outside the state root " +
          "(symlinked parent?)",
      });
      continue;
    }
    // Destination containment, checked the same way before the rename.
    let destination = path.join(
      sessionsTrashDir,
      `${trashStamp(now)}-${kind}-${safe}`,
    );
    let suffix = 1;
    while (fs.existsSync(destination)) {
      suffix += 1;
      destination = path.join(
        sessionsTrashDir,
        `${trashStamp(now)}-${suffix}-${kind}-${safe}`,
      );
    }
    if (
      isSymlink(sessionsTrashDir) ||
      !isReallyWithin(root, destination) ||
      path.dirname(path.resolve(destination)) !== path.resolve(sessionsTrashDir)
    ) {
      errors.push({
        path: destination,
        message: "refused: legacy sidecar destination is outside the trash",
      });
      continue;
    }
    try {
      fs.renameSync(scoped, destination);
    } catch (error) {
      // Best effort, but no longer silent: a sidecar left behind is
      // measured by doctor, and the report says why it stayed.
      errors.push({
        path: scoped,
        message: `legacy sidecar not moved: ${
          error instanceof Error ? error.message : String(error)
        }`,
      });
    }
  }
}

/** Drop removed VS Code sessions from `sessions.json`, preserving the rest. */
function pruneSessionsIndex(
  root: string,
  removedIds: ReadonlySet<string>,
  errors: RetentionReport["errors"],
): void {
  const indexPath = path.join(root, "sessions", "sessions.json");
  if (
    isSymlink(path.join(root, "sessions")) ||
    !isReallyWithin(root, indexPath)
  ) {
    errors.push({
      path: indexPath,
      message:
        "sessions index not updated: outside the state root or behind a symlink",
    });
    return;
  }
  try {
    // Same cross-process lock the history index flush uses, with the
    // re-read inside it: filtering a snapshot taken before the lock
    // would drop rows another window or CLI process added meanwhile.
    withSessionsListLock(indexPath, () => {
      const parsed = JSON.parse(fs.readFileSync(indexPath, "utf8")) as unknown;
      if (!Array.isArray(parsed)) return;
      const kept = parsed.filter(
        (row) =>
          !(
            row &&
            typeof row === "object" &&
            removedIds.has((row as Record<string, unknown>).sessionId as string)
          ),
      );
      if (kept.length !== parsed.length) {
        writeFileAtomically(indexPath, JSON.stringify(kept));
      }
    });
  } catch (error) {
    errors.push({
      path: indexPath,
      message: `sessions index not updated: ${
        error instanceof Error ? error.message : String(error)
      }`,
    });
  }
}

// ---------------------------------------------------------------------------
// Automatic pass (throttled)
// ---------------------------------------------------------------------------

const STATE_FILE = ".retention-state.json";

export interface AutoRetentionResult {
  ran: boolean;
  reason: "disabled" | "not-due" | "ran";
  report?: RetentionReport;
}

/**
 * The startup pass: at most once a day, only when enabled. The timestamp is
 * written after a completed pass, so a process that exits before finishing
 * simply leaves the next start to try again.
 */
export async function maybeRunAutoRetention(
  root: string,
  options: RetentionRunOptions & {
    env?: Record<string, string | undefined>;
  } = {},
): Promise<AutoRetentionResult> {
  const now = options.now ?? Date.now();
  const resolved = resolveRetention(
    options.env ?? process.env,
    readRetentionSettings(root),
  );
  if (!resolved.enabled) return { ran: false, reason: "disabled" };

  const statePath = path.join(root, STATE_FILE);
  const state = readJsonFile(statePath);
  const lastRunAt =
    typeof state?.lastRunAt === "number" ? state.lastRunAt : undefined;
  if (lastRunAt !== undefined && now - lastRunAt < AUTO_RETENTION_INTERVAL_MS) {
    return { ran: false, reason: "not-due" };
  }

  const report = await runRetention(root, {
    ...options,
    policy: options.policy ?? resolved.policy,
    now,
  });
  if (report.skipped) {
    // Another process is running the pass; do not stamp the daily
    // throttle on its behalf — if it dies mid-pass, the next start
    // should retry rather than wait a day.
    return { ran: false, reason: "not-due", report };
  }
  try {
    fs.mkdirSync(root, { recursive: true });
    writeFileAtomically(
      statePath,
      JSON.stringify({ lastRunAt: now, freedBytes: report.freedBytes }),
    );
  } catch {
    // A state file that cannot be written means the next start retries;
    // housekeeping must never fail the session it rode in on.
  }
  return { ran: true, reason: "ran", report };
}
