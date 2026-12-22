import { DEFAULT_TOOL_RESULT_EXCERPT_CHARS } from "core/util/toolResultCompaction.js";

import { resultBudgetForTool } from "./resultBudget.js";

/**
 * How many characters an older tool result may keep after compaction. The
 * class share of the window bounds the old excerpt the same way it bounds a
 * fresh spill; DEFAULT_TOOL_RESULT_EXCERPT_CHARS stays the absolute ceiling,
 * so a wide window keeps today's behavior while a small window trims Search
 * and Bash harder than Read.
 */
export function compactedResultExcerptCharsForTool(
  toolName: string,
  contextWindow: number | undefined,
): number | undefined {
  if (
    contextWindow === undefined ||
    !Number.isFinite(contextWindow) ||
    contextWindow <= 0
  ) {
    return undefined;
  }
  return Math.max(
    1,
    Math.min(
      DEFAULT_TOOL_RESULT_EXCERPT_CHARS,
      resultBudgetForTool(toolName, contextWindow),
    ),
  );
}
