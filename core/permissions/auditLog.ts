import fs from "fs";
import os from "os";
import path from "path";

export type PermissionAuditDecision = "approved" | "denied" | "timed_out";
export type PermissionAuditSource = "manual" | "auto" | "policy" | "hook";

export interface PermissionAuditEntry {
  timestamp: string;
  sessionId: string;
  toolName: string;
  decision: PermissionAuditDecision;
  /** Who answered: the human, the auto classifier or a policy refusal. */
  source?: PermissionAuditSource;
  remember?: boolean;
  mode?: string;
  reason?: string;
  /** The call the human answered, capped; never a credential store dump. */
  arguments?: string;
}

const MAX_ARGUMENT_CHARS = 4_000;
const MAX_REASON_CHARS = 1_000;

function capReason(value: string | undefined): string | undefined {
  const trimmed = value?.trim();
  if (!trimmed) return undefined;
  return trimmed.length > MAX_REASON_CHARS
    ? `${trimmed.slice(0, MAX_REASON_CHARS)}... [truncated]`
    : trimmed;
}

/**
 * The state root, read on every call so tests and `TNT_GLOBAL_DIR` overrides
 * apply without module-load caching or directory side effects.
 */
function auditRoot(): string {
  const override = process.env.TNT_GLOBAL_DIR;
  if (override) {
    return path.isAbsolute(override)
      ? override
      : path.resolve(process.cwd(), override);
  }
  return path.join(os.homedir(), ".tnt");
}

/** `<global>/audit/permissions.jsonl`, one JSON object per line. */
export function permissionAuditPath(): string {
  return path.join(auditRoot(), "audit", "permissions.jsonl");
}

function capArguments(value: unknown): string | undefined {
  if (value === undefined) return undefined;
  let text: string;
  try {
    text = JSON.stringify(value) ?? String(value);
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
  decision: PermissionAuditDecision;
  source?: PermissionAuditSource;
  remember?: boolean;
  mode?: string;
  reason?: string;
  toolArgs?: unknown;
}): void {
  const reason = capReason(entry.reason);
  const record: PermissionAuditEntry = {
    timestamp: new Date().toISOString(),
    sessionId: entry.sessionId,
    toolName: entry.toolName,
    decision: entry.decision,
    ...(entry.source ? { source: entry.source } : {}),
    ...(entry.remember ? { remember: true } : {}),
    ...(entry.mode ? { mode: entry.mode } : {}),
    ...(reason ? { reason } : {}),
    ...(entry.toolArgs === undefined
      ? {}
      : { arguments: capArguments(entry.toolArgs) }),
  };
  try {
    const file = permissionAuditPath();
    fs.mkdirSync(path.dirname(file), { recursive: true, mode: 0o700 });
    fs.appendFileSync(file, `${JSON.stringify(record)}\n`, { mode: 0o600 });
  } catch (error) {
    try {
      console.warn("[@tnt] Could not write the permission audit log", error);
    } catch {
      // Logging itself must never break the permission decision.
    }
  }
}

/** Entries newest last, optionally filtered by session and an inclusive epoch-ms time range. */
export function readPermissionAudit(
  options: {
    limit?: number;
    sessionId?: string;
    since?: number;
    until?: number;
  } = {},
): PermissionAuditEntry[] {
  const file = permissionAuditPath();
  if (!fs.existsSync(file)) return [];
  const entries: PermissionAuditEntry[] = [];
  for (const line of fs.readFileSync(file, "utf-8").split(/\r?\n/)) {
    if (!line.trim()) continue;
    try {
      const parsed = JSON.parse(line) as unknown;
      if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) {
        continue;
      }
      const entry = parsed as PermissionAuditEntry;
      if (
        typeof entry.toolName !== "string" ||
        typeof entry.decision !== "string"
      ) {
        continue;
      }
      if (options.sessionId && entry.sessionId !== options.sessionId) continue;
      if (options.since !== undefined || options.until !== undefined) {
        const time = Date.parse(entry.timestamp);
        if (!Number.isFinite(time)) continue;
        if (options.since !== undefined && time < options.since) continue;
        if (options.until !== undefined && time > options.until) continue;
      }
      entries.push(entry);
    } catch {
      // A torn tail or a hand edit skips one line, not the whole history.
    }
  }
  if (options.limit === undefined) return entries;
  if (!Number.isFinite(options.limit) || options.limit <= 0) return [];
  return entries.slice(-Math.floor(options.limit));
}
