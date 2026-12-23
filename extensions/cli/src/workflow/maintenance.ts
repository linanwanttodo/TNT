import * as fs from "fs";
import * as path from "path";

import { globalDir } from "core/util/globalDir.js";

import { pruneSubagentSessions } from "../session/index.js";
import { logger } from "../utils/logger.js";

/**
 * Low-frequency trigger for subagent-session retention pruning. Workflow
 * runs manufacture child sessions in bulk, so a finished run is the natural
 * moment to sweep — throttled to once a day by a marker file under the
 * global directory, and never allowed to fail the run that triggered it.
 */
export interface PruneTriggerDeps {
  now?: () => number;
  markerPath?: string;
  prune?: () => unknown;
}

const PRUNE_INTERVAL_MS = 24 * 60 * 60 * 1000;

export function maybePruneSubagentSessions(
  deps: PruneTriggerDeps = {},
): boolean {
  const now = deps.now ? deps.now() : Date.now();
  const markerPath =
    deps.markerPath ??
    path.join(globalDir(), "workflows", ".last-subagent-prune");
  try {
    const last = Number(fs.readFileSync(markerPath, "utf8").trim());
    if (Number.isFinite(last) && now - last < PRUNE_INTERVAL_MS) {
      return false;
    }
  } catch {
    // No marker yet: the first sweep is due.
  }
  try {
    // Mark the attempt before sweeping so a failing prune is retried
    // tomorrow, not after every workflow run.
    fs.mkdirSync(path.dirname(markerPath), { recursive: true });
    fs.writeFileSync(markerPath, String(now), "utf8");
    (deps.prune ?? pruneSubagentSessions)();
    return true;
  } catch (error) {
    logger.warn("Subagent session prune failed:", error);
    return false;
  }
}
