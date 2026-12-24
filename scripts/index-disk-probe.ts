/**
 * Probe process for scripts/measure-index-disk.mjs.
 *
 * Runs one real index build against a workspace with TNT_GLOBAL_DIR pointed
 * at a throwaway home, then prints the index directory size as JSON. A
 * `cleanup` mode runs the maintenance pass with a zero TTL to show how much
 * the stale-table sweep reclaims.
 */
import * as fs from "node:fs/promises";
import * as path from "node:path";

import { ConfigHandler } from "../core/config/ConfigHandler.js";
import { CodebaseIndexer } from "../core/indexing/CodebaseIndexer.js";
import {
  measureIndexDirBytes,
  runIndexMaintenance,
} from "../core/indexing/indexMaintenance.js";
import { SqliteDb } from "../core/indexing/refreshIndex.js";
import { LLMLogger } from "../core/llm/logger.js";
import { canonicalPath } from "../core/util/canonicalPath.js";
import FileSystemIde from "../core/util/filesystem.js";
import { getIndexFolderPath } from "../core/util/paths.js";
import { localPathToUri } from "../core/util/pathToUri.js";

async function directoryBytes(root: string): Promise<number> {
  try {
    await fs.stat(root);
  } catch {
    return 0;
  }
  let total = 0;
  const stack = [root];
  while (stack.length > 0) {
    const current = stack.pop()!;
    let stat;
    try {
      stat = await fs.lstat(current);
    } catch {
      continue;
    }
    if (stat.isDirectory()) {
      for (const entry of await fs.readdir(current)) {
        stack.push(path.join(current, entry));
      }
    } else {
      total += stat.size;
    }
  }
  return total;
}

async function indexWorkspace(workspace: string): Promise<void> {
  const workspaceUri = localPathToUri(canonicalPath(workspace));
  const ide = new FileSystemIde(workspaceUri, "cli");
  const configHandler = new ConfigHandler(ide, new LLMLogger());
  const indexer = new CodebaseIndexer(configHandler, ide);
  await indexer.initPromise;
  const startedAt = Date.now();
  await indexer.refreshCodebaseIndex([workspaceUri]);
  const elapsedMs = Date.now() - startedAt;

  const indexDir = getIndexFolderPath();
  const totalBytes = await measureIndexDirBytes(indexDir);
  const sqliteBytes = await directoryBytes(path.join(indexDir, "index.sqlite"));
  const lanceBytes = await directoryBytes(path.join(indexDir, "lancedb"));
  console.log(
    JSON.stringify({
      mode: "index",
      files: await countFiles(workspace),
      totalBytes,
      sqliteBytes,
      lanceBytes,
      elapsedMs,
    }),
  );
}

async function countFiles(root: string): Promise<number> {
  let count = 0;
  const stack = [root];
  while (stack.length > 0) {
    const current = stack.pop()!;
    const stat = await fs.lstat(current);
    if (stat.isDirectory()) {
      for (const entry of await fs.readdir(current)) {
        stack.push(path.join(current, entry));
      }
    } else {
      count++;
    }
  }
  return count;
}

async function cleanup(): Promise<void> {
  const indexDir = getIndexFolderPath();
  const before = await measureIndexDirBytes(indexDir);
  const db = await SqliteDb.get();
  const report = await runIndexMaintenance({
    indexDir,
    now: Date.now(),
    ttlMs: 0,
    activeTags: [],
    activeTableNames: [],
    db,
  });
  console.log(
    JSON.stringify({
      mode: "cleanup",
      before,
      after: report.totalBytesAfter,
      removedTables: report.removedTables.length,
      removedStaleTagPairs: report.removedStaleTagPairs,
      vacuumed: report.vacuumed,
    }),
  );
}

async function main(): Promise<void> {
  const mode = process.argv[2];
  if (mode === "cleanup") {
    await cleanup();
  } else if (mode === "index") {
    const workspace = process.argv[3];
    if (!workspace) {
      throw new Error("usage: index-disk-probe index <workspace>");
    }
    await indexWorkspace(workspace);
  } else {
    throw new Error(`unknown mode: ${mode}`);
  }
  process.exit(0);
}

void main();
