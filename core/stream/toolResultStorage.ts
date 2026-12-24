import * as fs from "fs";
import * as path from "path";

import { logger } from "../util/log.js";
import { excerptToolOutput } from "../util/toolOutputExcerpt.js";
import { envOrScaledOutputChars } from "../util/truncateOutput.js";

import { resultBudgetForTool } from "../compaction/resultBudget.js";
import {
  sessionToolResultCache,
  toolResultUri,
} from "../tools/toolResultCache.js";

/**
 * How much of a tool result the model is given inline. A search, an MCP server
 * or a build log can return far more, and every character of it is re-paid on
 * every later request. Past the limit the whole result goes to the session's
 * tool-results directory and the model gets an excerpt (head, key lines
 * from the middle, tail) plus the path, so the rest stays reachable
 * instead of being cut off, and an error buried mid-log is not lost.
 */
const DEFAULT_MAX_INLINE_CHARS = 25_000;
const PREVIEW_CHARS = 2_000;

export function maxInlineToolResultChars(contextWindow?: number): number {
  return envOrScaledOutputChars(
    process.env.TNT_MAX_TOOL_RESULT_CHARS,
    DEFAULT_MAX_INLINE_CHARS,
    contextWindow,
  );
}

/**
 * One result must not crowd out the rest of the conversation. The class-based
 * budget is a fraction of the window (Read keeps more than Search), while
 * `TNT_MAX_TOOL_RESULT_CHARS` remains the operator's absolute cap. The lower
 * of the two wins, so an explicit small override can only tighten the budget.
 * Per-class overrides use `RESULT_BUDGET_<CLASS>` as a fraction of the window.
 */
export function inlineLimitForTool(
  toolName: string,
  contextWindow?: number,
): number {
  const generic = maxInlineToolResultChars(contextWindow);
  if (
    contextWindow === undefined ||
    !Number.isFinite(contextWindow) ||
    contextWindow <= 0
  ) {
    return generic;
  }
  return Math.min(generic, resultBudgetForTool(toolName, contextWindow));
}

function safeFileName(callId: string): string {
  return callId.replace(/[^A-Za-z0-9._-]/g, "_").slice(0, 64) || "result";
}

/**
 * Stored results carry this prefix so pruning can tell its own files
 * from anything else that lands in the session's tool-results
 * directory: only marked regular files are ever deleted or counted
 * toward the cap, however old a foreign file is.
 */
const STORED_RESULT_PREFIX = "result-";

export async function spillOversizedToolResult(options: {
  toolName: string;
  callId: string;
  content: string;
  /** The model's context window; the inline cap scales against it. */
  contextWindow?: number;
}): Promise<string> {
  const { content, toolName, callId } = options;
  const limit = inlineLimitForTool(toolName, options.contextWindow);
  if (content.length <= limit) {
    return content;
  }

  let storedPath: string | undefined;
  let storedId: string | undefined;
  try {
    // Loaded on demand: this runs on every tool result, and the session module
    // pulls in the store that not every entry point needs.
    const { getCurrentSession, getToolResultsDir } =
      await import("../session/index.js");
    const sessionId = getCurrentSession().sessionId;
    const resultId = safeFileName(callId);
    const cache = sessionToolResultCache(sessionId);
    const stored = cache.store({
      toolName,
      content,
      id: resultId,
      callId,
    });
    if (stored) {
      storedPath = stored.path;
      storedId = stored.id;
    } else {
      // The cache refused it (an oversized result past the byte cap, or no
      // writable folder): fall back to a plain file in the same directory so
      // the output is still reachable.
      const dir = getToolResultsDir(sessionId);
      const candidate = path.join(
        dir,
        `${STORED_RESULT_PREFIX}${resultId}.txt`,
      );
      fs.writeFileSync(candidate, content, "utf-8");
      storedPath = candidate;
    }
  } catch (error) {
    logger.warn("Could not store oversized tool result", {
      toolName,
      error: error instanceof Error ? error.message : String(error),
    });
  }

  // With nowhere to point the model at, the inline part has to stay within the
  // budget that made this a spill in the first place, or the "shortened" result
  // would be longer than the result itself.
  const preview = excerptToolOutput(
    content,
    storedPath ? Math.min(PREVIEW_CHARS, limit) : limit,
  ).text;
  const tail = storedPath
    ? `Full output of ${toolName} (${content.length.toLocaleString()} characters) saved to ${storedPath}${
        storedId
          ? ` (tool-result id ${storedId}, recallable with Read ${toolResultUri(storedId)})`
          : ""
      }. Read or search that file for the part you need.`
    : `${toolName} returned ${content.length.toLocaleString()} characters and the excess could not be saved; only the excerpt above is available.`;

  return `${preview}\n\n[... ${tail}]`;
}
