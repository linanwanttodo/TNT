import fs from "fs";
import path from "path";

import {
  classifyRelativePath,
  STORAGE_CATEGORIES,
  type StorageCategoryId,
  storageConfigFiles,
} from "./layout.js";
import {
  resolveStorageLimits,
  type ResolvedStorageLimits,
  type StorageLimits,
} from "./limits.js";

export interface StorageFileEntry {
  path: string;
  relativePath: string;
  sizeBytes: number;
  mtimeMs: number;
  category: StorageCategoryId;
  isSymlink: boolean;
}

export interface StorageCategoryUsage {
  id: StorageCategoryId;
  label: string;
  description: string;
  deletable: boolean;
  /** Top-level relative paths that contributed to this category. */
  paths: string[];
  sizeBytes: number;
  fileCount: number;
  /** Configured hard cap, only for capped categories (index, cache). */
  maxBytes?: number;
}

export interface StorageUsageReport {
  root: string;
  generatedAt: string;
  totalBytes: number;
  categories: StorageCategoryUsage[];
  configFiles: string[];
  limits: StorageLimits;
  limitSources: ResolvedStorageLimits["sources"];
  warnings: string[];
}

export function formatStorageBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes < 0) return "0 B";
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

/**
 * Walk the state directory once without following symlinks and flatten it to
 * files tagged with their category. Shared by the usage report, the cap
 * enforcement and the category deletion so all three see the same tree.
 */
export function listStorageFiles(root: string): StorageFileEntry[] {
  const files: StorageFileEntry[] = [];
  const visit = (dir: string, relativeDir: string): void => {
    let entries: fs.Dirent[];
    try {
      entries = fs.readdirSync(dir, { withFileTypes: true });
    } catch {
      return;
    }
    for (const entry of entries) {
      const full = path.join(dir, entry.name);
      const relative = relativeDir
        ? `${relativeDir}/${entry.name}`
        : entry.name;
      let stat: fs.Stats;
      try {
        stat = fs.lstatSync(full);
      } catch {
        continue;
      }
      const category = classifyRelativePath(relative);
      if (stat.isSymbolicLink()) {
        files.push({
          path: full,
          relativePath: relative,
          sizeBytes: stat.size,
          mtimeMs: stat.mtimeMs,
          category: category ?? "other",
          isSymlink: true,
        });
        continue;
      }
      if (stat.isDirectory()) {
        visit(full, relative);
        continue;
      }
      if (!stat.isFile()) continue;
      files.push({
        path: full,
        relativePath: relative,
        sizeBytes: stat.size,
        mtimeMs: stat.mtimeMs,
        category: category ?? "other",
        isSymlink: false,
      });
    }
  };
  visit(root, "");
  return files;
}

export function buildStorageWarnings(
  usage: Pick<
    StorageCategoryUsage,
    "id" | "label" | "sizeBytes" | "maxBytes"
  >[],
  limits: StorageLimits,
): string[] {
  const warnings: string[] = [];
  const index = usage.find((category) => category.id === "index");
  if (index && index.sizeBytes > limits.indexMaxBytes) {
    warnings.push(
      `Index uses ${formatStorageBytes(index.sizeBytes)}, over the ` +
        `${formatStorageBytes(limits.indexMaxBytes)} cap; it will be trimmed ` +
        "(disposable caches first, then the index itself until it is rebuilt).",
    );
  }
  const cache = usage.find((category) => category.id === "cache");
  if (cache && cache.sizeBytes > limits.cacheMaxBytes) {
    warnings.push(
      `Cache uses ${formatStorageBytes(cache.sizeBytes)}, over the ` +
        `${formatStorageBytes(limits.cacheMaxBytes)} cap; the oldest cache ` +
        "files are evicted automatically.",
    );
  }
  return warnings;
}

export function collectStorageUsageSync(
  root: string,
  options: {
    env?: Record<string, string | undefined>;
    now?: number;
    limits?: StorageLimits;
  } = {},
): StorageUsageReport {
  const resolved = resolveStorageLimits(root, options.env);
  const limits = options.limits ?? resolved.limits;
  const files = listStorageFiles(root);
  const byCategory = new Map<
    StorageCategoryId,
    { sizeBytes: number; fileCount: number; paths: Set<string> }
  >();
  for (const category of STORAGE_CATEGORIES) {
    byCategory.set(category.id, {
      sizeBytes: 0,
      fileCount: 0,
      paths: new Set(),
    });
  }
  let totalBytes = 0;
  for (const file of files) {
    const bucket = byCategory.get(file.category);
    if (!bucket) continue;
    bucket.sizeBytes += file.sizeBytes;
    bucket.fileCount += 1;
    bucket.paths.add(
      file.relativePath.split("/")[0] === ".utils"
        ? `.utils/${file.relativePath.split("/")[1] ?? ""}`
        : file.relativePath.split("/")[0],
    );
    totalBytes += file.sizeBytes;
  }
  const categories: StorageCategoryUsage[] = STORAGE_CATEGORIES.map(
    (definition) => {
      const bucket = byCategory.get(definition.id)!;
      const maxBytes =
        definition.id === "index"
          ? limits.indexMaxBytes
          : definition.id === "cache"
            ? limits.cacheMaxBytes
            : undefined;
      return {
        id: definition.id,
        label: definition.label,
        description: definition.description,
        deletable: definition.deletable,
        paths: [...bucket.paths].sort(),
        sizeBytes: bucket.sizeBytes,
        fileCount: bucket.fileCount,
        ...(maxBytes !== undefined ? { maxBytes } : {}),
      };
    },
  );
  return {
    root,
    generatedAt: new Date(options.now ?? Date.now()).toISOString(),
    totalBytes,
    categories,
    configFiles: storageConfigFiles(root),
    limits,
    limitSources: resolved.sources,
    warnings: buildStorageWarnings(categories, limits),
  };
}

export async function collectStorageUsage(
  root: string,
  options: {
    env?: Record<string, string | undefined>;
    now?: number;
    limits?: StorageLimits;
  } = {},
): Promise<StorageUsageReport> {
  return collectStorageUsageSync(root, options);
}

export interface StorageUsageRow {
  id: StorageCategoryId;
  label: string;
  size: string;
  files: number;
  limit?: string;
  status?: "over";
}

export function storageUsageRows(
  report: StorageUsageReport,
): StorageUsageRow[] {
  return report.categories.map((category) => ({
    id: category.id,
    label: category.label,
    size: formatStorageBytes(category.sizeBytes),
    files: category.fileCount,
    ...(category.maxBytes !== undefined
      ? { limit: formatStorageBytes(category.maxBytes) }
      : {}),
    ...(category.maxBytes !== undefined &&
    category.sizeBytes > category.maxBytes
      ? { status: "over" as const }
      : {}),
  }));
}
