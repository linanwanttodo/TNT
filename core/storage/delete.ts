import fs from "fs";
import path from "path";

import {
  classifyRelativePath,
  STORAGE_CATEGORIES,
  type StorageCategoryId,
} from "./layout.js";
import { listStorageFiles } from "./usage.js";

export interface StorageDeleteResult {
  category: StorageCategoryId;
  deletedPaths: { path: string; relativePath: string; sizeBytes: number }[];
  freedBytes: number;
  errors: { path: string; message: string }[];
}

export interface DeleteStorageCategoriesResult {
  root: string;
  results: StorageDeleteResult[];
  freedBytes: number;
  errors: { path: string; message: string }[];
}

function categoryDeletable(category: StorageCategoryId): boolean {
  return (
    STORAGE_CATEGORIES.find((definition) => definition.id === category)
      ?.deletable ?? false
  );
}

function measurePath(target: string): number {
  let stat: fs.Stats;
  try {
    stat = fs.lstatSync(target);
  } catch {
    return 0;
  }
  if (stat.isSymbolicLink() || stat.isFile()) return stat.size;
  if (!stat.isDirectory()) return 0;
  let total = 0;
  let entries: fs.Dirent[];
  try {
    entries = fs.readdirSync(target, { withFileTypes: true });
  } catch {
    return 0;
  }
  for (const entry of entries) {
    total += measurePath(path.join(target, entry.name));
  }
  return total;
}

/**
 * Delete one category from the state directory. Files are matched with the
 * same classifier the usage report uses, so the two can never disagree about
 * what "cache" means. Symlinks are removed as links, never followed.
 */
export function deleteStorageCategory(
  root: string,
  category: StorageCategoryId,
): StorageDeleteResult {
  const result: StorageDeleteResult = {
    category,
    deletedPaths: [],
    freedBytes: 0,
    errors: [],
  };
  if (!STORAGE_CATEGORY_IDS_SET.has(category)) {
    result.errors.push({
      path: root,
      message: `unknown storage category: ${String(category)}`,
    });
    return result;
  }
  if (!categoryDeletable(category)) {
    result.errors.push({
      path: root,
      message: `storage category "${category}" is not deletable`,
    });
    return result;
  }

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
      // `.utils` mixes voice models (models) with disposable tools (cache);
      // descend instead of deleting the mixed root.
      if (relative === ".utils") {
        visit(full, relative);
        continue;
      }
      const categoryOfEntry = classifyRelativePath(relative);
      if (categoryOfEntry === category) {
        const sizeBytes = measurePath(full);
        try {
          fs.rmSync(full, { recursive: true, force: true });
          result.deletedPaths.push({
            path: full,
            relativePath: relative,
            sizeBytes,
          });
          result.freedBytes += sizeBytes;
        } catch (error) {
          result.errors.push({
            path: full,
            message: error instanceof Error ? error.message : String(error),
          });
        }
        continue;
      }
      if (
        categoryOfEntry === null &&
        stat.isDirectory() &&
        !stat.isSymbolicLink()
      ) {
        visit(full, relative);
      }
    }
  };
  visit(root, "");
  return result;
}

const STORAGE_CATEGORY_IDS_SET = new Set<string>(
  STORAGE_CATEGORIES.map((definition) => definition.id),
);

/**
 * Delete several categories. Each is processed independently so one refusal
 * does not stop the rest; the caller shows per-category outcomes.
 */
export function deleteStorageCategories(
  root: string,
  categories: StorageCategoryId[],
): DeleteStorageCategoriesResult {
  const results = categories.map((category) =>
    deleteStorageCategory(root, category),
  );
  return {
    root,
    results,
    freedBytes: results.reduce((sum, result) => sum + result.freedBytes, 0),
    errors: results.flatMap((result) =>
      result.errors.map((error) => ({
        path: error.path,
        message: `${result.category}: ${error.message}`,
      })),
    ),
  };
}

/** Delete every deletable category (used by "clean all" and purge UI). */
export function deleteAllDeletableCategories(root: string) {
  const deletable = STORAGE_CATEGORIES.filter(
    (definition) => definition.deletable,
  ).map((definition) => definition.id);
  const result = deleteStorageCategories(root, deletable);
  // A sanity check for callers that want the remaining occupancy.
  const remaining = listStorageFiles(root).reduce(
    (sum, file) => sum + file.sizeBytes,
    0,
  );
  return { ...result, remainingBytes: remaining };
}
