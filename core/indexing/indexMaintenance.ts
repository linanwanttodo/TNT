import * as fs from "node:fs/promises";
import * as path from "node:path";

import { parseByteSize } from "../storage/limits.js";
import { Logger } from "../util/Logger.js";
import { parseEnvNumber } from "../util/truncateOutput.js";

import { DatabaseConnection, runInTransaction } from "./refreshIndex.js";
import { tagToString } from "./utils.js";

/**
 * Index disk governance.
 *
 * The index directory used to grow without bound: every branch and every
 * embedding model left a full LanceDB table behind, deleted chunks left
 * orphan rows in index.sqlite, and nothing ever VACUUMed, so deletions did
 * not return space. This pass runs at most weekly (marker file) and:
 *
 *  - deletes LanceDB tables untouched for {@link STALE_INDEX_TTL_MS},
 *  - enforces a total size cap by deleting the oldest non-active tables,
 *  - drops tag-catalog rows for (dir, branch) pairs untouched past the TTL
 *    plus the chunk/snippet/FTS rows they orphaned,
 *  - VACUUMs index.sqlite when the last vacuum is over a week old or the
 *    freelist is a large share of the file.
 *
 * Tables/tags the caller declares active (current workspace dirs, branch,
 * embedding model) are never deleted, however old or however far over the
 * cap the directory is; that case is reported via `overCap` instead. When a
 * LanceDB table is deleted, the vectordb tag-catalog rows for non-active
 * (dir, branch) pairs go with it, so returning to that workspace re-embeds
 * rather than trusting a catalog that points at a missing table.
 */

export const MAX_INDEX_BYTES = 2 * 1024 * 1024 * 1024;
export const STALE_INDEX_TTL_MS = 30 * 24 * 60 * 60 * 1000;
export const INDEX_MAINTENANCE_INTERVAL_MS = 7 * 24 * 60 * 60 * 1000;
export const VACUUM_FREELIST_RATIO = 0.25;

/** The configured hard cap on the index directory; `TNT_INDEX_MAX_BYTES`. */
export function resolveIndexMaxBytes(
  env: NodeJS.ProcessEnv = process.env,
): number {
  return parseByteSize(env.TNT_INDEX_MAX_BYTES) ?? MAX_INDEX_BYTES;
}

/** How long an unused project index survives; `TNT_INDEX_TTL_DAYS`. */
export function resolveIndexTtlMs(
  env: NodeJS.ProcessEnv = process.env,
): number {
  const days = parseEnvNumber(
    env.TNT_INDEX_TTL_DAYS,
    STALE_INDEX_TTL_MS / (24 * 60 * 60 * 1000),
  );
  return days * 24 * 60 * 60 * 1000;
}

export function formatIndexBytes(bytes: number): string {
  const units = ["B", "KB", "MB", "GB", "TB"];
  let value = bytes;
  let unit = 0;
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024;
    unit++;
  }
  return `${unit === 0 ? value : value.toFixed(1)} ${units[unit]}`;
}

/** Recursive byte size of the index directory; missing means zero. */
export async function measureIndexDirBytes(indexDir: string): Promise<number> {
  if (!(await pathExists(indexDir))) {
    return 0;
  }
  return (await measureTree(indexDir)).sizeBytes;
}

const MARKER_FILENAME = ".index-maintenance.json";
const LANCE_DIRNAME = "lancedb";

export interface ActiveTag {
  directory: string;
  branch: string;
}

export interface IndexMaintenanceOptions {
  /** The `~/.tnt/index` directory. Never created by this pass. */
  indexDir: string;
  now?: number;
  maxBytes?: number;
  ttlMs?: number;
  /** LanceDB table names (without `.lance`) in current use. */
  activeTableNames?: Iterable<string>;
  /**
   * Table-name prefixes to spare when the caller cannot name the exact
   * active table (e.g. `docs` when no embedding model is configured).
   */
  protectedTablePrefixes?: string[];
  /** (dir, branch) pairs in current use, spared from stale-tag cleanup. */
  activeTags?: ActiveTag[];
  /**
   * Connection to index.sqlite, or null/undefined when the file does not
   * exist. The caller must not open it just for maintenance: opening would
   * create the very file a no-provider startup is supposed to avoid.
   */
  db?: DatabaseConnection | null;
  lastVacuumAt?: number | null;
}

export interface IndexMaintenanceReport {
  totalBytesBefore: number;
  totalBytesAfter: number;
  removedTables: string[];
  removedStaleTagPairs: number;
  vacuumed: boolean;
  /** Still over the cap after deleting everything deletable. */
  overCap: boolean;
}

interface LanceTableInfo {
  name: string;
  dirPath: string;
  sizeBytes: number;
  newestMtimeMs: number;
}

async function pathExists(p: string): Promise<boolean> {
  try {
    await fs.lstat(p);
    return true;
  } catch {
    return false;
  }
}

/** Recursive size + newest mtime; symlinks are counted, not followed. */
async function measureTree(
  root: string,
): Promise<{ sizeBytes: number; newestMtimeMs: number }> {
  let sizeBytes = 0;
  let newestMtimeMs = 0;
  const stack = [root];
  while (stack.length > 0) {
    const current = stack.pop()!;
    let stat;
    try {
      stat = await fs.lstat(current);
    } catch {
      continue;
    }
    newestMtimeMs = Math.max(newestMtimeMs, stat.mtimeMs);
    if (stat.isDirectory()) {
      let entries: string[] = [];
      try {
        entries = await fs.readdir(current);
      } catch {
        entries = [];
      }
      for (const entry of entries) {
        stack.push(path.join(current, entry));
      }
    } else {
      sizeBytes += stat.size;
    }
  }
  return { sizeBytes, newestMtimeMs };
}

async function listLanceTables(indexDir: string): Promise<LanceTableInfo[]> {
  const lanceDir = path.join(indexDir, LANCE_DIRNAME);
  // Maintenance deletes what this lists, so the walk must never leave the
  // index directory: a symlinked lancedb (or a symlinked table) would point
  // fs.rm at someone else's data.
  let realIndexDir: string;
  let realLanceDir: string;
  try {
    const lanceStat = await fs.lstat(lanceDir);
    if (lanceStat.isSymbolicLink() || !lanceStat.isDirectory()) return [];
    realIndexDir = await fs.realpath(indexDir);
    realLanceDir = await fs.realpath(lanceDir);
  } catch {
    return [];
  }
  const inside = (candidate: string): boolean =>
    candidate === realIndexDir || candidate.startsWith(realIndexDir + path.sep);
  if (!inside(realLanceDir)) return [];
  let entries: string[];
  try {
    entries = await fs.readdir(lanceDir);
  } catch {
    return [];
  }
  const tables: LanceTableInfo[] = [];
  for (const entry of entries) {
    // vectordb stores each table as `<tableName>.lance/`; anything else in
    // the directory is not a table and is never a deletion target.
    if (!entry.endsWith(".lance")) continue;
    const dirPath = path.join(lanceDir, entry);
    let stat;
    try {
      stat = await fs.lstat(dirPath);
    } catch {
      continue;
    }
    if (stat.isSymbolicLink() || !stat.isDirectory()) {
      continue;
    }
    try {
      const resolved = await fs.realpath(dirPath);
      if (!inside(resolved) || resolved === realLanceDir) continue;
    } catch {
      continue;
    }
    const { sizeBytes, newestMtimeMs } = await measureTree(dirPath);
    tables.push({
      // vectordb stores each table as `<tableName>.lance/`.
      name: entry.endsWith(".lance") ? entry.slice(0, -".lance".length) : entry,
      dirPath,
      sizeBytes,
      newestMtimeMs,
    });
  }
  return tables;
}

async function existingTables(db: DatabaseConnection): Promise<Set<string>> {
  const rows = await db.all(
    "SELECT name FROM sqlite_master WHERE type IN ('table', 'view')",
  );
  return new Set(rows.map((row) => row.name));
}

/**
 * SQLite side of the pass, in one transaction: stale (dir, branch) catalog
 * rows, the tag rows they owned, and every orphan the old delete paths left
 * behind (chunks without tags, FTS rows without chunks, and so on).
 * Returns how many stale tag pairs were removed.
 */
async function cleanSqlite(
  db: DatabaseConnection,
  cutoffMs: number,
  activeTags: ActiveTag[],
  lanceTableRemoved: boolean,
): Promise<number> {
  const tables = await existingTables(db);
  const activePair = (dir: string, branch: string) =>
    activeTags.some((t) => t.directory === dir && t.branch === branch);

  return runInTransaction(db, async () => {
    let removedStaleTagPairs = 0;

    if (tables.has("tag_catalog")) {
      const pairs = await db.all(
        `SELECT dir, branch, MAX(lastUpdated) AS newest
         FROM tag_catalog GROUP BY dir, branch`,
      );
      for (const { dir, branch, newest } of pairs) {
        if (newest >= cutoffMs || activePair(dir, branch)) {
          continue;
        }
        removedStaleTagPairs++;
        await db.run("DELETE FROM tag_catalog WHERE dir = ? AND branch = ?", [
          dir,
          branch,
        ]);
        if (tables.has("global_cache")) {
          await db.run(
            "DELETE FROM global_cache WHERE dir = ? AND branch = ?",
            [dir, branch],
          );
        }
        // chunk_tags / code_snippets_tags key rows by the tag string of
        // their own artifact; dropping the pair's tags orphans its chunks
        // and snippets, which the orphan sweep below then removes.
        if (tables.has("chunk_tags")) {
          await db.run("DELETE FROM chunk_tags WHERE tag = ?", [
            tagToString({ directory: dir, branch, artifactId: "chunks" }),
          ]);
        }
        if (tables.has("code_snippets_tags")) {
          await db.run("DELETE FROM code_snippets_tags WHERE tag = ?", [
            tagToString({
              directory: dir,
              branch,
              artifactId: "codeSnippets",
            }),
          ]);
        }
      }

      if (lanceTableRemoved) {
        // A deleted table must not leave catalog rows claiming those files
        // are embedded; clear vectordb rows for every non-active pair so
        // the next visit re-embeds instead of searching a missing table.
        const vectordbPairs = await db.all(
          `SELECT DISTINCT dir, branch FROM tag_catalog
           WHERE artifactId LIKE 'vectordb::%'`,
        );
        for (const { dir, branch } of vectordbPairs) {
          if (activePair(dir, branch)) {
            continue;
          }
          await db.run(
            `DELETE FROM tag_catalog
             WHERE dir = ? AND branch = ? AND artifactId LIKE 'vectordb::%'`,
            [dir, branch],
          );
          if (tables.has("global_cache")) {
            await db.run(
              `DELETE FROM global_cache
               WHERE dir = ? AND branch = ? AND artifactId LIKE 'vectordb::%'`,
              [dir, branch],
            );
          }
        }
      }
    }

    // Orphan sweep. Chunk+tag inserts are transactional, so a chunk with
    // no tag is debris from the old delete path or a dropped stale pair,
    // never a half-written row.
    if (tables.has("chunks") && tables.has("chunk_tags")) {
      if (tables.has("fts_metadata")) {
        if (tables.has("fts")) {
          await db.run(
            `DELETE FROM fts WHERE rowid IN (
               SELECT id FROM fts_metadata WHERE chunkId IN (
                 SELECT id FROM chunks
                 WHERE id NOT IN (SELECT chunkId FROM chunk_tags)
               ) OR chunkId NOT IN (SELECT id FROM chunks)
             )`,
          );
        }
        await db.run(
          `DELETE FROM fts_metadata WHERE chunkId IN (
             SELECT id FROM chunks
             WHERE id NOT IN (SELECT chunkId FROM chunk_tags)
           ) OR chunkId NOT IN (SELECT id FROM chunks)`,
        );
      }
      await db.run(
        `DELETE FROM chunks
         WHERE id NOT IN (SELECT chunkId FROM chunk_tags)`,
      );
      await db.run(
        `DELETE FROM chunk_tags
         WHERE chunkId NOT IN (SELECT id FROM chunks)`,
      );
    }
    if (tables.has("code_snippets") && tables.has("code_snippets_tags")) {
      await db.run(
        `DELETE FROM code_snippets
         WHERE id NOT IN (SELECT snippetId FROM code_snippets_tags)`,
      );
      await db.run(
        `DELETE FROM code_snippets_tags
         WHERE snippetId NOT IN (SELECT id FROM code_snippets)`,
      );
    }
    if (tables.has("global_cache") && tables.has("tag_catalog")) {
      await db.run(
        `DELETE FROM global_cache WHERE NOT EXISTS (
           SELECT 1 FROM tag_catalog
           WHERE tag_catalog.cacheKey = global_cache.cacheKey
             AND tag_catalog.dir = global_cache.dir
             AND tag_catalog.branch = global_cache.branch
             AND tag_catalog.artifactId = global_cache.artifactId
         )`,
      );
    }

    return removedStaleTagPairs;
  });
}

async function maybeVacuum(
  db: DatabaseConnection,
  now: number,
  lastVacuumAt: number | null | undefined,
): Promise<boolean> {
  const pageCountRow = await db.get("PRAGMA page_count");
  const freelistRow = await db.get("PRAGMA freelist_count");
  const pageCount = pageCountRow?.page_count ?? 0;
  const freelist = freelistRow?.freelist_count ?? 0;
  const freelistRatio = pageCount > 0 ? freelist / pageCount : 0;
  const vacuumOverdue =
    lastVacuumAt === null ||
    lastVacuumAt === undefined ||
    now - lastVacuumAt >= INDEX_MAINTENANCE_INTERVAL_MS;
  if (!vacuumOverdue && freelistRatio < VACUUM_FREELIST_RATIO) {
    return false;
  }
  if (pageCount === 0) {
    return false;
  }
  await db.exec("PRAGMA wal_checkpoint(TRUNCATE)");
  await db.exec("VACUUM");
  await db.exec("PRAGMA wal_checkpoint(TRUNCATE)");
  return true;
}

export async function runIndexMaintenance(
  options: IndexMaintenanceOptions,
): Promise<IndexMaintenanceReport> {
  const now = options.now ?? Date.now();
  const maxBytes = options.maxBytes ?? resolveIndexMaxBytes();
  const ttlMs = options.ttlMs ?? resolveIndexTtlMs();
  const activeTableNames = new Set(options.activeTableNames ?? []);
  const protectedPrefixes = options.protectedTablePrefixes ?? [];
  const isProtected = (table: LanceTableInfo) =>
    activeTableNames.has(table.name) ||
    protectedPrefixes.some((prefix) => table.name.startsWith(prefix));

  const empty: IndexMaintenanceReport = {
    totalBytesBefore: 0,
    totalBytesAfter: 0,
    removedTables: [],
    removedStaleTagPairs: 0,
    vacuumed: false,
    overCap: false,
  };
  if (!(await pathExists(options.indexDir))) {
    return empty;
  }

  const totalBytesBefore = (await measureTree(options.indexDir)).sizeBytes;
  const tables = await listLanceTables(options.indexDir);
  const removedTables: string[] = [];
  let removedBytes = 0;

  const removeTable = async (table: LanceTableInfo) => {
    await fs.rm(table.dirPath, { recursive: true, force: true });
    removedTables.push(table.name);
    removedBytes += table.sizeBytes;
  };

  // TTL: untouched past the cutoff and not in current use.
  const cutoffMs = now - ttlMs;
  const survivors: LanceTableInfo[] = [];
  for (const table of tables) {
    if (!isProtected(table) && table.newestMtimeMs < cutoffMs) {
      await removeTable(table);
    } else {
      survivors.push(table);
    }
  }

  // Size cap: oldest non-active tables first. Active tables and the sqlite
  // files themselves are never deleted to meet the cap.
  let projectedTotal = totalBytesBefore - removedBytes;
  if (projectedTotal > maxBytes) {
    const candidates = survivors
      .filter((table) => !isProtected(table))
      .sort((a, b) => a.newestMtimeMs - b.newestMtimeMs);
    for (const table of candidates) {
      if (projectedTotal <= maxBytes) {
        break;
      }
      await removeTable(table);
      projectedTotal -= table.sizeBytes;
    }
  }

  let removedStaleTagPairs = 0;
  let vacuumed = false;
  if (options.db) {
    removedStaleTagPairs = await cleanSqlite(
      options.db,
      cutoffMs,
      options.activeTags ?? [],
      removedTables.length > 0,
    );
    vacuumed = await maybeVacuum(options.db, now, options.lastVacuumAt);
  }

  const totalBytesAfter = (await measureTree(options.indexDir)).sizeBytes;
  const report: IndexMaintenanceReport = {
    totalBytesBefore,
    totalBytesAfter,
    removedTables,
    removedStaleTagPairs,
    vacuumed,
    overCap: totalBytesAfter > maxBytes,
  };
  if (
    removedTables.length > 0 ||
    removedStaleTagPairs > 0 ||
    vacuumed ||
    report.overCap
  ) {
    Logger.debug("Index maintenance", { ...report });
  }
  return report;
}

interface MaintenanceMarker {
  lastRunAt: number;
  lastVacuumAt: number | null;
}

async function readMarker(indexDir: string): Promise<MaintenanceMarker | null> {
  try {
    const raw = await fs.readFile(path.join(indexDir, MARKER_FILENAME), "utf8");
    const parsed = JSON.parse(raw);
    if (typeof parsed?.lastRunAt !== "number") {
      return null;
    }
    return {
      lastRunAt: parsed.lastRunAt,
      lastVacuumAt:
        typeof parsed.lastVacuumAt === "number" ? parsed.lastVacuumAt : null,
    };
  } catch {
    return null;
  }
}

/**
 * Weekly gate around {@link runIndexMaintenance}. The options factory is
 * only invoked when a run is due, so the common startup path costs one
 * small file read and never walks the index directory, opens sqlite, or
 * resolves workspace branches. Returns null when not due (including when
 * the index directory does not exist, which it must not create).
 */
export async function maybeRunIndexMaintenance(
  indexDir: string,
  prepare: () => Promise<Omit<IndexMaintenanceOptions, "indexDir">>,
  now: number = Date.now(),
  intervalMs: number = INDEX_MAINTENANCE_INTERVAL_MS,
  force: boolean = false,
): Promise<IndexMaintenanceReport | null> {
  if (!(await pathExists(indexDir))) {
    return null;
  }
  const marker = await readMarker(indexDir);
  if (!force && marker && now - marker.lastRunAt < intervalMs) {
    return null;
  }

  const writeMarker = async (lastVacuumAt: number | null) => {
    try {
      await fs.writeFile(
        path.join(indexDir, MARKER_FILENAME),
        JSON.stringify({ lastRunAt: now, lastVacuumAt }),
      );
    } catch {
      // A marker we cannot write just means maintenance retries next
      // startup; not worth failing indexing over.
    }
  };

  try {
    const options = await prepare();
    const report = await runIndexMaintenance({
      ...options,
      indexDir,
      now,
      lastVacuumAt: options.lastVacuumAt ?? marker?.lastVacuumAt ?? null,
    });
    await writeMarker(report.vacuumed ? now : (marker?.lastVacuumAt ?? null));
    return report;
  } catch (e) {
    // Record the attempt so a persistently failing pass (e.g. sqlite busy
    // from another window) does not rerun on every startup.
    await writeMarker(marker?.lastVacuumAt ?? null);
    throw e;
  }
}
