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
  if (snapshots.size >= MAX_SNAPSHOTS && !snapshots.has(key)) {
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
  return snapshots.get(key);
}

export function clearContextUsage(): void {
  snapshots.clear();
}
