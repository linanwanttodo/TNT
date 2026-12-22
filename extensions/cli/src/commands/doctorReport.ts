import fs from "fs";
import path from "path";

import {
  attachmentsPruneHook,
  measureTree,
  planSessionRetention,
  planTrashRetention,
  readRetentionSettings,
  registeredPruneHooks,
  resolveRetention,
  scanSessions,
  scanTrash,
  type PruneHookReport,
  type RetentionPolicy,
} from "core/util/retention.js";

import { globalDir } from "../config/globalDir.js";

/**
 * The data half of `tnt doctor`: measure the state directory and build the
 * report both renderings (text and `--json`) share. Read-only throughout -
 * the index database is opened OPEN_READONLY and nothing here writes.
 */

const KNOWN_DIRS = [
  "sessions",
  "index",
  "dev_data",
  "logs",
  "plugins",
  "trash",
  "attachments",
] as const;

export interface DoctorDirEntry {
  name: string;
  path: string;
  present: boolean;
  sizeBytes: number;
  fileCount: number;
}

export interface DoctorIndexReport {
  present: boolean;
  sqliteBytes: number;
  walBytes: number;
  /** Read-only row counts; absent when the database could not be read. */
  tables?: Record<string, number>;
  /**
   * Rows that look orphaned: chunk_tags pointing at deleted chunks, and
   * duplicate (cacheKey, idx) chunk rows left by a delete that removed only
   * the first match. An estimate, not a proof - doctor never writes here.
   */
  orphanEstimate?: { danglingChunkTags: number; duplicateChunks: number };
  /** Bytes SQLite could reclaim with a VACUUM (freelist pages). */
  reclaimableBytes?: number;
  note?: string;
}

export interface DoctorReport {
  root: string;
  generatedAt: string;
  totalBytes: number;
  directories: DoctorDirEntry[];
  rootFilesBytes: number;
  sessions: {
    count: number;
    totalBytes: number;
    largest: {
      id: string;
      kind: string;
      path: string;
      sizeBytes: number;
      updatedAt: string;
      title?: string;
    }[];
    oversize: { id: string; path: string; sizeBytes: number }[];
  };
  index: DoctorIndexReport;
  trash: { entries: number; totalBytes: number };
  retention: {
    enabled: boolean;
    source: string;
    policy: RetentionPolicy;
    /** What a clean would do right now, from the pure planners. */
    wouldRemoveSessions: { id: string; sizeBytes: number; reason: string }[];
    wouldRemoveTrash: { path: string; sizeBytes: number; reason: string }[];
  };
  hooks: PruneHookReport[];
  recommendations: string[];
}

export function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  const units = ["KiB", "MiB", "GiB", "TiB"];
  let value = bytes;
  let unit = "B";
  for (const next of units) {
    value /= 1024;
    unit = next;
    if (value < 1024) break;
  }
  const rendered =
    value >= 100 || Number.isInteger(value)
      ? value.toFixed(0)
      : value.toFixed(1);
  return `${rendered} ${unit}`;
}

function fileSize(target: string): number {
  try {
    return fs.lstatSync(target).size;
  } catch {
    return 0;
  }
}

/**
 * Read-only index statistics. Opens `index.sqlite` with OPEN_READONLY so a
 * doctor run can never create, checkpoint, or repair the database it is
 * reporting on; any failure degrades to sizes plus a note.
 */
async function collectIndexReport(root: string): Promise<DoctorIndexReport> {
  const sqlitePath = path.join(root, "index", "index.sqlite");
  const report: DoctorIndexReport = {
    present: fs.existsSync(sqlitePath),
    sqliteBytes: fileSize(sqlitePath),
    walBytes: fileSize(`${sqlitePath}-wal`),
  };
  if (!report.present) return report;

  try {
    const sqlite3 = (await import("sqlite3")).default;
    const db = await new Promise<InstanceType<typeof sqlite3.Database>>(
      (resolve, reject) => {
        const opened = new sqlite3.Database(
          sqlitePath,
          sqlite3.OPEN_READONLY,
          (error) => (error ? reject(error) : resolve(opened)),
        );
      },
    );
    const get = (sql: string) =>
      new Promise<Record<string, unknown> | undefined>((resolve, reject) => {
        db.get(sql, (error, row) =>
          error ? reject(error) : resolve(row as Record<string, unknown>),
        );
      });
    const all = (sql: string) =>
      new Promise<Record<string, unknown>[]>((resolve, reject) => {
        db.all(sql, (error, rows) =>
          error ? reject(error) : resolve(rows as Record<string, unknown>[]),
        );
      });
    try {
      const tableRows = await all(
        "SELECT name FROM sqlite_master WHERE type = 'table'",
      );
      const tables = new Set(tableRows.map((row) => String(row.name)));
      report.tables = {};
      for (const table of [
        "chunks",
        "chunk_tags",
        "lance_db_cache",
        "code_snippets",
      ]) {
        if (!tables.has(table)) continue;
        const row = await get(`SELECT COUNT(*) AS n FROM "${table}"`);
        report.tables[table] = Number(row?.n ?? 0);
      }
      if (tables.has("chunks") && tables.has("chunk_tags")) {
        const dangling = await get(
          "SELECT COUNT(*) AS n FROM chunk_tags " +
            "WHERE chunkId NOT IN (SELECT id FROM chunks)",
        );
        const duplicates = await get(
          "SELECT COALESCE(SUM(n - 1), 0) AS n FROM " +
            "(SELECT COUNT(*) AS n FROM chunks GROUP BY cacheKey, idx " +
            "HAVING COUNT(*) > 1)",
        );
        report.orphanEstimate = {
          danglingChunkTags: Number(dangling?.n ?? 0),
          duplicateChunks: Number(duplicates?.n ?? 0),
        };
      }
      const pageSize = await get("PRAGMA page_size");
      const freelist = await get("PRAGMA freelist_count");
      const pageBytes = Number(Object.values(pageSize ?? {})[0] ?? 0);
      const freePages = Number(Object.values(freelist ?? {})[0] ?? 0);
      if (pageBytes > 0) report.reclaimableBytes = pageBytes * freePages;
    } finally {
      // sqlite3 closes asynchronously; waiting for the callback releases the
      // OS handle before a caller (or Windows test cleanup) removes the file.
      await new Promise<void>((resolve) => {
        db.close(() => resolve());
      });
    }
  } catch (error) {
    report.note = `index database not readable read-only: ${
      error instanceof Error ? error.message : String(error)
    }`;
  }
  return report;
}

export async function collectDoctorReport(
  root: string = globalDir(),
  now: number = Date.now(),
): Promise<DoctorReport> {
  const resolved = resolveRetention(process.env, readRetentionSettings(root));
  const policy = resolved.policy;

  let topLevel: string[] = [];
  try {
    topLevel = fs.readdirSync(root);
  } catch {
    topLevel = [];
  }
  const directories: DoctorDirEntry[] = [];
  let rootFilesBytes = 0;
  const seen = new Set<string>();
  const measureEntry = (name: string): DoctorDirEntry => {
    const full = path.join(root, name);
    let present = false;
    try {
      present = fs.lstatSync(full).isDirectory();
    } catch {
      present = false;
    }
    if (!present) {
      return { name, path: full, present, sizeBytes: 0, fileCount: 0 };
    }
    const measure = measureTree(full);
    return {
      name,
      path: full,
      present,
      sizeBytes: measure.sizeBytes,
      fileCount: measure.fileCount,
    };
  };
  for (const name of KNOWN_DIRS) {
    seen.add(name);
    directories.push(measureEntry(name));
  }
  const others: DoctorDirEntry[] = [];
  for (const name of topLevel) {
    if (seen.has(name)) continue;
    const full = path.join(root, name);
    let stat: fs.Stats;
    try {
      stat = fs.lstatSync(full);
    } catch {
      continue;
    }
    if (stat.isDirectory()) {
      others.push(measureEntry(name));
    } else {
      rootFilesBytes += stat.size;
    }
  }
  others.sort((a, b) => b.sizeBytes - a.sizeBytes);
  directories.push(...others);

  const sessions = scanSessions(root, {
    now,
    activeWindowMs: policy.activeWindowMs,
  });
  const sessionPlan = planSessionRetention(sessions, policy, now);
  const trashEntries = scanTrash(root);
  const trashPlan = planTrashRetention(trashEntries, policy, now);
  const index = await collectIndexReport(root);

  const hookContext = { root, policy, now, dryRun: true };
  const hooks: PruneHookReport[] = [];
  for (const hook of [
    attachmentsPruneHook,
    ...registeredPruneHooks().filter((h) => h.name !== "attachments"),
  ]) {
    try {
      hooks.push(await hook.scan(hookContext));
    } catch (error) {
      hooks.push({
        name: hook.name,
        removedCount: 0,
        removedBytes: 0,
        note: `scan failed: ${
          error instanceof Error ? error.message : String(error)
        }`,
      });
    }
  }

  const report: DoctorReport = {
    root,
    generatedAt: new Date(now).toISOString(),
    totalBytes:
      directories.reduce((sum, dir) => sum + dir.sizeBytes, 0) + rootFilesBytes,
    directories,
    rootFilesBytes,
    sessions: {
      count: sessions.length,
      totalBytes: sessionPlan.totalBytes,
      largest: [...sessions]
        .sort((a, b) => b.sizeBytes - a.sizeBytes)
        .slice(0, 5)
        .map((entry) => ({
          id: entry.id,
          kind: entry.kind,
          path: entry.path,
          sizeBytes: entry.sizeBytes,
          updatedAt: new Date(entry.updatedAtMs).toISOString(),
          title: entry.title,
        })),
      oversize: sessionPlan.oversize.map((entry) => ({
        id: entry.id,
        path: entry.path,
        sizeBytes: entry.sizeBytes,
      })),
    },
    index,
    trash: {
      entries: trashEntries.length,
      totalBytes: trashPlan.totalBytes,
    },
    retention: {
      enabled: resolved.enabled,
      source: resolved.source,
      policy,
      wouldRemoveSessions: sessionPlan.remove.map(({ entry, reason }) => ({
        id: entry.id,
        sizeBytes: entry.sizeBytes,
        reason,
      })),
      wouldRemoveTrash: trashPlan.remove.map(({ entry, reason }) => ({
        path: entry.path,
        sizeBytes: entry.sizeBytes,
        reason,
      })),
    },
    hooks,
    recommendations: [],
  };
  report.recommendations = buildRecommendations(report);
  return report;
}

function buildRecommendations(report: DoctorReport): string[] {
  const out: string[] = [];
  const policy = report.retention.policy;
  const dir = (name: string) =>
    report.directories.find((entry) => entry.name === name);

  if (!report.retention.enabled) {
    out.push(
      `Automatic retention is off (${report.retention.source}); sessions ` +
        "and trash will grow until `tnt doctor --clean` is run by hand.",
    );
  }
  const expiredSessions = report.retention.wouldRemoveSessions.length;
  if (expiredSessions > 0) {
    const bytes = report.retention.wouldRemoveSessions.reduce(
      (sum, s) => sum + s.sizeBytes,
      0,
    );
    out.push(
      `${expiredSessions} session(s) (${formatBytes(bytes)}) are past the ` +
        "retention limits; `tnt doctor --clean` moves them to the trash.",
    );
  }
  if (report.sessions.totalBytes > policy.sessionMaxTotalBytes) {
    out.push(
      `Sessions total ${formatBytes(report.sessions.totalBytes)}, over the ` +
        `${formatBytes(policy.sessionMaxTotalBytes)} cap; active sessions ` +
        "are kept regardless, so this converges as they go idle.",
    );
  }
  for (const oversize of report.sessions.oversize) {
    out.push(
      `Session ${oversize.id} is ${formatBytes(oversize.sizeBytes)}, over ` +
        `the ${formatBytes(policy.sessionOversizeBytes)} single-session ` +
        "threshold. Compaction shrinks the visible history but does not " +
        "yet rewrite the transcript, so the file will not shrink until " +
        "transcript rewrite lands; deleting the session is the only " +
        "reclaim today.",
    );
  }
  if (report.retention.wouldRemoveTrash.length > 0) {
    const bytes = report.retention.wouldRemoveTrash.reduce(
      (sum, t) => sum + t.sizeBytes,
      0,
    );
    out.push(
      `${report.retention.wouldRemoveTrash.length} trash entr(ies) ` +
        `(${formatBytes(bytes)}) are past the trash limits and would be ` +
        "deleted by `tnt doctor --clean`.",
    );
  }
  const devData = dir("dev_data");
  if (devData?.present && devData.sizeBytes > 100 * 1024 * 1024) {
    out.push(
      `dev_data is ${formatBytes(devData.sizeBytes)}; event logs there ` +
        "are not covered by retention.",
    );
  }
  const orphans = report.index.orphanEstimate;
  if (orphans && orphans.danglingChunkTags + orphans.duplicateChunks > 0) {
    out.push(
      `Index looks like it holds ~${
        orphans.danglingChunkTags + orphans.duplicateChunks
      } orphaned row(s) (${orphans.danglingChunkTags} dangling chunk tags, ` +
        `${orphans.duplicateChunks} duplicate chunks); a force reindex ` +
        "rebuilds it clean.",
    );
  }
  if (
    report.index.reclaimableBytes !== undefined &&
    report.index.reclaimableBytes > 16 * 1024 * 1024
  ) {
    out.push(
      `Index database has ${formatBytes(report.index.reclaimableBytes)} ` +
        "of free pages a VACUUM or force reindex would reclaim.",
    );
  }
  const attachments = report.hooks.find((h) => h.name === "attachments");
  if (attachments?.expiredCount) {
    out.push(
      `${attachments.expiredCount} attachment file(s) ` +
        `(${formatBytes(attachments.expiredBytes ?? 0)}) are past the ` +
        "attachment age limit" +
        (attachments.note ? `; ${attachments.note}.` : "."),
    );
  }
  if (out.length === 0) {
    out.push("Nothing to clean up; the state directory is within limits.");
  }
  return out;
}
