import fs from "fs";
import path from "path";

import type { ChatHistoryItem } from "../index.js";
import { writeFileAtomically } from "../util/atomicWrite.js";
import { logger } from "../util/log.js";

import { engineServices } from "../engine/context.js";
import { resolveWithin } from "../utils/pathGuard.js";

import { ensureSessionRoot, getSessionRoot } from "./paths.js";

import { getCurrentSessionId } from "./index.js";

/**
 * File contents before a turn's first write, so rewinding to an earlier
 * message can put the working tree back too.
 *
 * A checkpoint is keyed by the user-message count at the time of the write:
 * every write in one turn shares that count, so the first write keeps the
 * original bytes and later writes of the same file add nothing. Rewinding to a
 * message restores every file whose first edit happened after that message.
 */
interface FileCheckpoint {
  path: string;
  /** `null` means the file did not exist before the turn. */
  content: string | null;
  turnIndex: number;
  createdAt: string;
  /** Permission bits the file had, so a restore keeps them. */
  mode?: number;
}

interface CheckpointFile {
  version: 1;
  sessionId: string;
  entries: FileCheckpoint[];
}

const MAX_ENTRIES = 200;
const MAX_SNAPSHOT_BYTES = 2 * 1024 * 1024;

function checkpointPath(sessionId: string): string {
  ensureSessionRoot(sessionId);
  return resolveWithin(getSessionRoot(sessionId), "checkpoints.json");
}

function safeSessionId(): string | undefined {
  try {
    return getCurrentSessionId();
  } catch {
    return undefined;
  }
}

export function currentCheckpointTurnIndex(): number {
  try {
    return engineServices()
      .chatHistory.getHistory()
      .filter((item) => item.message.role === "user").length;
  } catch {
    return 0;
  }
}

function readCheckpoints(sessionId: string): CheckpointFile {
  try {
    const parsed = JSON.parse(
      fs.readFileSync(checkpointPath(sessionId), "utf-8"),
    ) as CheckpointFile;
    if (parsed?.version === 1 && Array.isArray(parsed.entries)) {
      return parsed;
    }
  } catch {
    // A missing or torn file means no checkpoint, not a failed write.
  }
  return { version: 1, sessionId, entries: [] };
}

function writeCheckpoints(file: CheckpointFile): void {
  writeFileAtomically(checkpointPath(file.sessionId), JSON.stringify(file));
}

/**
 * Record a file's bytes before the first write of the current turn. Called by
 * every write path; a binary or oversized file is skipped rather than blocking
 * the edit it was only meant to make reversible.
 */
export function snapshotBeforeWrite(filePath: string): void {
  const sessionId = safeSessionId();
  if (!sessionId) return;
  const absolute = path.resolve(filePath);
  const turnIndex = currentCheckpointTurnIndex();
  const file = readCheckpoints(sessionId);
  if (
    file.entries.some(
      (entry) => entry.path === absolute && entry.turnIndex === turnIndex,
    )
  ) {
    return;
  }

  let content: string | null = null;
  let mode: number | undefined;
  try {
    if (fs.existsSync(absolute)) {
      const stat = fs.statSync(absolute);
      if (stat.size > MAX_SNAPSHOT_BYTES) return;
      const raw = fs.readFileSync(absolute);
      if (raw.includes(0)) return;
      content = raw.toString("utf-8");
      mode = stat.mode & 0o777;
    }
  } catch {
    return;
  }

  file.entries.push({
    path: absolute,
    content,
    turnIndex,
    createdAt: new Date().toISOString(),
    ...(mode !== undefined ? { mode } : {}),
  });
  while (file.entries.length > MAX_ENTRIES) file.entries.shift();
  try {
    writeCheckpoints(file);
  } catch (error) {
    logger.warn("Could not record a file checkpoint", { error });
  }
}

export interface RestoreResult {
  restored: string[];
  deleted: string[];
}

/**
 * Restore files whose first edit happened after the given user-message index.
 *
 * The caller passes the index of the message being rewound to; any checkpoint
 * recorded while more user messages existed than that is undone. Earlier
 * checkpoints stay, so rewinding twice in a row keeps walking backwards.
 */
export function restoreFilesAfterMessage(
  sessionId: string,
  messageIndex: number,
  historyOverride?: readonly ChatHistoryItem[],
): RestoreResult {
  const file = readCheckpoints(sessionId);
  const history = historyOverride
    ? [...historyOverride]
    : (() => {
        try {
          return engineServices().chatHistory.getHistory();
        } catch {
          return [];
        }
      })();
  const targetTurn = history
    .slice(0, Math.max(0, messageIndex))
    .filter((item) => item.message.role === "user").length;

  const byPath = new Map<string, FileCheckpoint>();
  for (const entry of file.entries) {
    if (entry.turnIndex <= targetTurn) continue;
    const current = byPath.get(entry.path);
    if (
      !current ||
      entry.turnIndex < current.turnIndex ||
      (entry.turnIndex === current.turnIndex &&
        entry.createdAt < current.createdAt)
    ) {
      byPath.set(entry.path, entry);
    }
  }

  const result: RestoreResult = { restored: [], deleted: [] };
  const failed = new Set<FileCheckpoint>();
  for (const [filePath, entry] of byPath) {
    try {
      if (entry.content === null) {
        fs.rmSync(filePath, { force: true });
        result.deleted.push(filePath);
      } else {
        writeFileAtomically(filePath, entry.content);
        if (entry.mode !== undefined) {
          try {
            fs.chmodSync(filePath, entry.mode);
          } catch {
            // An exact mode is best-effort; the content is what matters.
          }
        }
        result.restored.push(filePath);
      }
    } catch (error) {
      failed.add(entry);
      logger.warn("Could not restore a file checkpoint", {
        path: filePath,
        error,
      });
    }
  }

  // A failed restore keeps its entry so a later rewind can retry the file.
  file.entries = file.entries.filter(
    (entry) => entry.turnIndex <= targetTurn || failed.has(entry),
  );
  try {
    writeCheckpoints(file);
  } catch {
    // The restore already happened; a stale list only repeats work.
  }
  return result;
}

/** Remove the session's checkpoints, for a deleted session. */
export function clearCheckpoints(sessionId: string): void {
  try {
    fs.rmSync(checkpointPath(sessionId), { force: true });
  } catch {
    // Nothing to remove.
  }
}
