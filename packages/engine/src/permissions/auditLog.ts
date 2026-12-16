import fs from "fs";
import path from "path";

import { globalDir } from "../config/globalDir.js";
import { logger } from "../utils/logger.js";

export type PermissionDecision = "approved" | "denied" | "timed_out";

export interface PermissionAuditEntry {
  timestamp: string;
  sessionId: string;
  toolName: string;
  decision: PermissionDecision;
  remember?: boolean;
  mode?: string;
  /** The call the human answered, capped; never a credential store dump. */
  arguments?: string;
}

const MAX_ARGUMENT_CHARS = 4_000;

/** `<global>/audit/permissions.jsonl`, one JSON object per line. */
export function permissionAuditPath(): string {
  return path.join(globalDir(), "audit", "permissions.jsonl");
}

function capArguments(value: unknown): string | undefined {
  if (value === undefined) return undefined;
  let text: string;
  try {
    text = JSON.stringify(value);
  } catch {
    text = String(value);
  }
  return text.length > MAX_ARGUMENT_CHARS
    ? `${text.slice(0, MAX_ARGUMENT_CHARS)}... [truncated]`
    : text;
}

/**
 * Append one decision to the audit log.
 *
 * The audit is evidence, not a second permission system: a failed write is
 * logged and otherwise ignored, because losing the record must not change the
 * answer the human already gave.
 */
export function recordPermissionDecision(entry: {
  sessionId: string;
  toolName: string;
  decision: PermissionDecision;
  remember?: boolean;
  mode?: string;
  toolArgs?: unknown;
}): void {
  const record: PermissionAuditEntry = {
    timestamp: new Date().toISOString(),
    sessionId: entry.sessionId,
    toolName: entry.toolName,
    decision: entry.decision,
    ...(entry.remember ? { remember: true } : {}),
    ...(entry.mode ? { mode: entry.mode } : {}),
    ...(entry.toolArgs === undefined
      ? {}
      : { arguments: capArguments(entry.toolArgs) }),
  };
  try {
    const file = permissionAuditPath();
    fs.mkdirSync(path.dirname(file), { recursive: true, mode: 0o700 });
    fs.appendFileSync(file, `${JSON.stringify(record)}\n`, { mode: 0o600 });
  } catch (error) {
    logger.warn("Could not write the permission audit log", { error });
  }
}

/** Entries newest last, optionally only one session's. */
export function readPermissionAudit(
  options: {
    limit?: number;
    sessionId?: string;
  } = {},
): PermissionAuditEntry[] {
  const file = permissionAuditPath();
  if (!fs.existsSync(file)) return [];
  const entries: PermissionAuditEntry[] = [];
  for (const line of fs.readFileSync(file, "utf-8").split(/\r?\n/)) {
    if (!line.trim()) continue;
    try {
      const parsed = JSON.parse(line) as PermissionAuditEntry;
      if (options.sessionId && parsed.sessionId !== options.sessionId) continue;
      entries.push(parsed);
    } catch {
      // A torn tail or a hand edit skips one line, not the whole history.
    }
  }
  const limit = options.limit ?? entries.length;
  return entries.slice(-limit);
}
