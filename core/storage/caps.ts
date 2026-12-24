import fs from "fs";
import path from "path";

import { writeFileAtomically } from "../util/atomicWrite.js";
import { resolveStorageLimits, type StorageLimits } from "./limits.js";
import {
  formatStorageBytes,
  listStorageFiles,
  type StorageFileEntry,
} from "./usage.js";

/**
 * Hard caps for the index and the cache.
 *
 * The cache is evicted oldest-first. The index drops disposable artifacts
 * (repo maps, autocomplete and docs caches) before it touches the code index
 * itself; when the cap is still exceeded the code index is dropped too, which
 * degrades retrieval until the next reindex rather than leaving the disk
 * full. Running out of disk on the host is not recoverable by the product.
 */

export type StorageCapActionReason =
  "cache-evict" | "index-cache" | "index-drop";

export interface StorageCapAction {
  path: string;
  relativePath: string;
  sizeBytes: number;
  reason: StorageCapActionReason;
  /** For grouped actions (sqlite sidecars, lancedb tree). */
  paths?: string[];
}

export interface StorageCapReport {
  root: string;
  dryRun: boolean;
  limits: StorageLimits;
  before: { indexBytes: number; cacheBytes: number };
  after: { indexBytes: number; cacheBytes: number };
  actions: StorageCapAction[];
  degraded: boolean;
  freedBytes: number;
  errors: { path: string; message: string }[];
  warnings: string[];
}

export interface EnforceStorageCapsOptions {
  env?: Record<string, string | undefined>;
  limits?: StorageLimits;
  dryRun?: boolean;
}

function removeTarget(target: string): void {
  try {
    fs.rmSync(target, { recursive: true, force: true });
  } catch (error) {
    if ((error as NodeJS.ErrnoException).code === "EPERM") {
      fs.rmSync(target, { force: true });
      return;
    }
    throw error;
  }
}

interface GroupedCandidate {
  relativePath: string;
  paths: StorageFileEntry[];
  sizeBytes: number;
  mtimeMs: number;
  reason: StorageCapActionReason;
  tier: 1 | 2;
}

function groupIndexCandidates(files: StorageFileEntry[]): GroupedCandidate[] {
  const candidates: GroupedCandidate[] = [];
  const lancedb = files.filter((file) =>
    file.relativePath.startsWith("index/lancedb/"),
  );
  if (lancedb.length > 0) {
    candidates.push({
      relativePath: "index/lancedb",
      paths: lancedb,
      sizeBytes: lancedb.reduce((sum, file) => sum + file.sizeBytes, 0),
      mtimeMs: Math.min(...lancedb.map((file) => file.mtimeMs)),
      reason: "index-drop",
      tier: 2,
    });
  }
  const sqliteFamilies = new Map<string, StorageFileEntry[]>();
  const loose: StorageFileEntry[] = [];
  for (const file of files) {
    if (file.relativePath.startsWith("index/lancedb/")) continue;
    const base = path.posix.basename(file.relativePath);
    const match =
      /^(index\.sqlite|autocompleteCache\.sqlite|docs\.sqlite)(-wal|-shm|-journal)?$/.exec(
        base,
      );
    if (match && file.relativePath.startsWith("index/")) {
      const key = `index/${match[1]}`;
      const family = sqliteFamilies.get(key) ?? [];
      family.push(file);
      sqliteFamilies.set(key, family);
      continue;
    }
    loose.push(file);
  }
  for (const [key, family] of sqliteFamilies) {
    const isCore = key === "index/index.sqlite";
    const isDisposable =
      key === "index/autocompleteCache.sqlite" || key === "index/docs.sqlite";
    if (!isCore && !isDisposable) continue;
    candidates.push({
      relativePath: key,
      paths: family,
      sizeBytes: family.reduce((sum, file) => sum + file.sizeBytes, 0),
      mtimeMs: Math.min(...family.map((file) => file.mtimeMs)),
      reason: isCore ? "index-drop" : "index-cache",
      tier: isCore ? 2 : 1,
    });
  }
  for (const file of loose) {
    const sub = file.relativePath.split("/")[1] ?? "";
    // Settings-like state inside the index directory is not disposable.
    if (file.relativePath === "index/globalContext.json") continue;
    if (file.relativePath.startsWith("index/code-mode")) continue;
    if (file.relativePath.startsWith("code-mode/")) continue;
    const disposable =
      file.relativePath.startsWith("index/repo-map") ||
      file.relativePath.startsWith("repo-map/") ||
      sub === "repo-map";
    candidates.push({
      relativePath: file.relativePath,
      paths: [file],
      sizeBytes: file.sizeBytes,
      mtimeMs: file.mtimeMs,
      reason: disposable ? "index-cache" : "index-drop",
      tier: disposable ? 1 : 2,
    });
  }
  return candidates;
}

export async function enforceStorageCaps(
  root: string,
  options: EnforceStorageCapsOptions = {},
): Promise<StorageCapReport> {
  const resolved = resolveStorageLimits(root, options.env);
  const limits = options.limits ?? resolved.limits;
  const dryRun = options.dryRun ?? false;
  const files = listStorageFiles(root);
  const cacheFiles = files.filter((file) => file.category === "cache");
  const indexFiles = files.filter((file) => file.category === "index");
  const before = {
    indexBytes: indexFiles.reduce((sum, file) => sum + file.sizeBytes, 0),
    cacheBytes: cacheFiles.reduce((sum, file) => sum + file.sizeBytes, 0),
  };

  const actions: StorageCapAction[] = [];
  const errors: { path: string; message: string }[] = [];
  let freedBytes = 0;
  let degraded = false;

  const execute = (target: string): boolean => {
    if (dryRun) return true;
    try {
      removeTarget(target);
      return true;
    } catch (error) {
      errors.push({
        path: target,
        message: error instanceof Error ? error.message : String(error),
      });
      return false;
    }
  };

  const cacheExcess = before.cacheBytes - limits.cacheMaxBytes;
  if (cacheExcess > 0) {
    const ordered = [...cacheFiles].sort((a, b) => a.mtimeMs - b.mtimeMs);
    let freed = 0;
    for (const file of ordered) {
      if (freed >= cacheExcess) break;
      if (!execute(file.path)) continue;
      actions.push({
        path: file.path,
        relativePath: file.relativePath,
        sizeBytes: file.sizeBytes,
        reason: "cache-evict",
      });
      freed += file.sizeBytes;
      freedBytes += file.sizeBytes;
    }
  }

  const indexExcess = before.indexBytes - limits.indexMaxBytes;
  if (indexExcess > 0) {
    const candidates = groupIndexCandidates(indexFiles).sort((a, b) => {
      if (a.tier !== b.tier) return a.tier - b.tier;
      return a.mtimeMs - b.mtimeMs;
    });
    let freed = 0;
    for (const candidate of candidates) {
      if (freed >= indexExcess) break;
      const targets = candidate.paths.filter((file) => execute(file.path));
      if (targets.length === 0) continue;
      const bytes = targets.reduce((sum, file) => sum + file.sizeBytes, 0);
      actions.push({
        path: path.join(root, candidate.relativePath),
        relativePath: candidate.relativePath,
        sizeBytes: bytes,
        reason: candidate.reason,
        paths: targets.map((file) => file.path),
      });
      freed += bytes;
      freedBytes += bytes;
      if (candidate.reason === "index-drop") degraded = true;
    }
  }

  const warnings: string[] = [];
  if (degraded && dryRun) {
    warnings.push(
      "Index trim would drop the code index; retrieval is degraded until the next reindex.",
    );
  } else if (degraded) {
    warnings.push(
      "Index cap exceeded: the code index was dropped to stay under the cap; retrieval is degraded until the next reindex.",
    );
  }
  if (errors.length > 0) {
    warnings.push(
      `${errors.length} path(s) could not be removed; the caps will be retried on the next run.`,
    );
  }

  const afterFiles = dryRun ? files : listStorageFiles(root);
  const after = {
    indexBytes: afterFiles
      .filter((file) => file.category === "index")
      .reduce((sum, file) => sum + file.sizeBytes, 0),
    cacheBytes: afterFiles
      .filter((file) => file.category === "cache")
      .reduce((sum, file) => sum + file.sizeBytes, 0),
  };
  if (after.indexBytes > limits.indexMaxBytes && !degraded) {
    warnings.push(
      `Index still uses ${formatStorageBytes(after.indexBytes)} after trimming (cap ${formatStorageBytes(limits.indexMaxBytes)}).`,
    );
  }
  if (after.cacheBytes > limits.cacheMaxBytes) {
    warnings.push(
      `Cache still uses ${formatStorageBytes(after.cacheBytes)} after eviction (cap ${formatStorageBytes(limits.cacheMaxBytes)}).`,
    );
  }

  return {
    root,
    dryRun,
    limits,
    before,
    after,
    actions,
    degraded,
    freedBytes,
    errors,
    warnings,
  };
}

const AUTO_CAPS_STATE_FILE = ".storage-caps-state.json";
const AUTO_CAPS_INTERVAL_MS = 24 * 60 * 60 * 1000;

export interface AutoStorageCapsResult {
  ran: boolean;
  reason: "disabled" | "not-due" | "ran";
  report?: StorageCapReport;
}

/**
 * The startup pass: at most once a day, off with `TNT_STORAGE_CAPS=off`.
 * The throttle state is only stamped after a completed pass, matching the
 * retention pass.
 */
export async function maybeEnforceStorageCaps(
  root: string,
  options: EnforceStorageCapsOptions & {
    now?: number;
    env?: Record<string, string | undefined>;
  } = {},
): Promise<AutoStorageCapsResult> {
  const env = options.env ?? process.env;
  if ((env.TNT_STORAGE_CAPS ?? "").toLowerCase() === "off") {
    return { ran: false, reason: "disabled" };
  }
  const now = options.now ?? Date.now();
  const statePath = path.join(root, AUTO_CAPS_STATE_FILE);
  try {
    const state = JSON.parse(fs.readFileSync(statePath, "utf8")) as {
      lastRunAt?: number;
    };
    if (
      typeof state.lastRunAt === "number" &&
      now - state.lastRunAt < AUTO_CAPS_INTERVAL_MS
    ) {
      return { ran: false, reason: "not-due" };
    }
  } catch {
    // No state file yet: run.
  }
  const report = await enforceStorageCaps(root, options);
  try {
    fs.mkdirSync(root, { recursive: true });
    writeFileAtomically(
      statePath,
      JSON.stringify({ lastRunAt: now, freedBytes: report.freedBytes }),
    );
  } catch {
    // A state file that cannot be written means the next start retries.
  }
  return { ran: true, reason: "ran", report };
}
