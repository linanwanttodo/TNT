import fs from "fs";
import path from "path";

import { writeFileAtomically } from "../util/atomicWrite.js";
import { scanSessions, type SessionKind } from "../util/retention.js";

export type { SessionKind };

/**
 * Session file management for the storage surfaces: list every session under
 * `<root>/sessions` with its size, and delete one by moving it into
 * `<root>/trash/sessions` (the same recoverable trash the CLI delete and the
 * retention pass use). A live lease or a symlinked entry is never removed.
 */

export interface StorageSessionInfo {
  id: string;
  kind: SessionKind;
  title?: string;
  sizeBytes: number;
  updatedAtMs: number;
  leased: boolean;
  symlinked: boolean;
}

export interface SessionDeleteResult {
  ok: boolean;
  trashedTo?: string;
  error?: string;
}

export function listStorageSessions(
  root: string,
  options: { now?: number } = {},
): StorageSessionInfo[] {
  return scanSessions(root, { now: options.now })
    .map((entry) => ({
      id: entry.id,
      kind: entry.kind,
      ...(entry.title ? { title: entry.title } : {}),
      sizeBytes: entry.sizeBytes,
      updatedAtMs: entry.updatedAtMs,
      leased: entry.leased,
      symlinked: entry.symlinked,
    }))
    .sort((a, b) => b.updatedAtMs - a.updatedAtMs);
}

function stamp(now: number): string {
  return new Date(now).toISOString().replace(/[:.]/g, "-");
}

function isWithin(root: string, target: string): boolean {
  const resolvedRoot = path.resolve(root);
  const resolvedTarget = path.resolve(target);
  return (
    resolvedTarget === resolvedRoot ||
    resolvedTarget.startsWith(resolvedRoot + path.sep)
  );
}

function pruneSessionsIndex(root: string, id: string): void {
  const indexPath = path.join(root, "sessions", "sessions.json");
  try {
    const parsed = JSON.parse(fs.readFileSync(indexPath, "utf8")) as unknown;
    if (!Array.isArray(parsed)) return;
    const kept = parsed.filter(
      (row) =>
        !(
          row &&
          typeof row === "object" &&
          (row as Record<string, unknown>).sessionId === id
        ),
    );
    if (kept.length !== parsed.length) {
      writeFileAtomically(indexPath, JSON.stringify(kept));
    }
  } catch {
    // No index or an unreadable one: the session file is what matters.
  }
}

export function deleteStorageSession(
  root: string,
  target: { id: string; kind?: SessionKind },
  options: { now?: number } = {},
): SessionDeleteResult {
  const now = options.now ?? Date.now();
  const matches = scanSessions(root, { now }).filter(
    (entry) =>
      entry.id === target.id && (!target.kind || entry.kind === target.kind),
  );
  if (matches.length === 0) {
    return { ok: false, error: `session not found: ${target.id}` };
  }
  const entry = matches[0];
  if (entry.symlinked) {
    return { ok: false, error: "refused: session entry is a symlink" };
  }
  if (entry.leased) {
    return {
      ok: false,
      error: "refused: session is open in another process",
    };
  }
  const sessionsDir = path.join(root, "sessions");
  let realEntry: string;
  let realSessionsDir: string;
  try {
    realEntry = fs.realpathSync(entry.path);
    realSessionsDir = fs.realpathSync(sessionsDir);
  } catch (error) {
    return {
      ok: false,
      error: error instanceof Error ? error.message : String(error),
    };
  }
  if (path.dirname(realEntry) !== realSessionsDir) {
    return { ok: false, error: "refused: session path escapes sessions/" };
  }
  const trashDir = path.join(root, "trash", "sessions");
  try {
    fs.mkdirSync(trashDir, { recursive: true, mode: 0o700 });
    let destination = path.join(
      trashDir,
      `${stamp(now)}-${path.basename(entry.path)}`,
    );
    let suffix = 1;
    while (fs.existsSync(destination)) {
      suffix += 1;
      destination = path.join(
        trashDir,
        `${stamp(now)}-${suffix}-${path.basename(entry.path)}`,
      );
    }
    if (!isWithin(root, destination)) {
      return { ok: false, error: "refused: trash destination escapes root" };
    }
    fs.renameSync(entry.path, destination);
    if (entry.kind === "vscode-file") pruneSessionsIndex(root, entry.id);
    return { ok: true, trashedTo: destination };
  } catch (error) {
    return {
      ok: false,
      error: error instanceof Error ? error.message : String(error),
    };
  }
}
