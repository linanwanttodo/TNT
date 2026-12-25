import {
  buildContextUsage,
  type ContextUsage,
  type ContextUsageInput,
} from "./contextUsage.js";

/**
 * Last-request context breakdown keyed by session id. The stream engine
 * records one snapshot per completed request, and every surface reads the
 * same record: CLI `/context` and the VS Code context panel cannot drift
 * because they never count the same request twice.
 */
const MAX_SNAPSHOTS = 64;
const snapshots = new Map<string, ContextUsage>();

export function recordContextUsage(
  key: string | undefined,
  input: ContextUsageInput,
): ContextUsage {
  const usage = buildContextUsage(input);
  if (!key) return usage;
  // Re-insert touched keys so eviction drops the least recently read
  // session, not the oldest one still in use.
  if (snapshots.has(key)) {
    snapshots.delete(key);
  } else if (snapshots.size >= MAX_SNAPSHOTS) {
    const oldest = snapshots.keys().next().value;
    if (oldest !== undefined) snapshots.delete(oldest);
  }
  snapshots.set(key, usage);
  return usage;
}

export function getContextUsage(
  key: string | undefined,
): ContextUsage | undefined {
  if (!key) return undefined;
  const usage = snapshots.get(key);
  if (usage) {
    snapshots.delete(key);
    snapshots.set(key, usage);
  }
  return usage;
}

export function clearContextUsage(): void {
  snapshots.clear();
}
