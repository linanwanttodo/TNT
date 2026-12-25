/**
 * How much of the context window one tool result may occupy.
 *
 * A command's output, a file read and a search result are not the same kind of
 * text: a read is often the thing the next edit needs verbatim, while a search
 * list is a set of pointers that survives aggressive shortening. The ratios are
 * a starting point, overridable per class with
 * `RESULT_BUDGET_READ`/`_COMMAND`/`_SEARCH`/`_IMAGE`/`_OTHER` (a fraction
 * of the window, clamped to 0.01-0.5).
 */
import { logger } from "../util/log.js";

export type ResultClass = "read" | "command" | "search" | "image" | "other";

const DEFAULT_RATIOS: Record<ResultClass, number> = {
  read: 0.2,
  command: 0.12,
  search: 0.1,
  image: 0.05,
  other: 0.08,
};

const MIN_RATIO = 0.01;
const MAX_RATIO = 0.5;

export function classifyResult(toolName: string): ResultClass {
  if (toolName === "Read" || toolName === "NotebookEdit") return "read";
  if (toolName === "Bash" || toolName === "CheckBackgroundJob")
    return "command";
  if (
    toolName === "Search" ||
    toolName === "CodebaseSearch" ||
    toolName === "Glob" ||
    toolName === "List" ||
    toolName === "AstSearch" ||
    toolName === "ToolSearch"
  ) {
    return "search";
  }
  if (
    toolName === "Browser" ||
    toolName === "Computer" ||
    toolName === "ViewDiff"
  ) {
    return "image";
  }
  return "other";
}

const warnedLegacyEnv = new Set<string>();

function ratioFromEnv(
  resultClass: ResultClass,
  env: NodeJS.ProcessEnv,
): number {
  const key = `RESULT_BUDGET_${resultClass.toUpperCase()}`;
  const legacyKey = `TNT_${key}`;
  let raw = env[key];
  if (
    (raw === undefined || raw.trim() === "") &&
    env[legacyKey] !== undefined
  ) {
    raw = env[legacyKey];
    if (!warnedLegacyEnv.has(legacyKey)) {
      warnedLegacyEnv.add(legacyKey);
      logger.warn(
        `${legacyKey} is deprecated; rename it to ${key} (still honoured for now)`,
      );
    }
  }
  if (raw === undefined || raw.trim() === "") {
    return DEFAULT_RATIOS[resultClass];
  }
  const parsed = Number(raw);
  if (!Number.isFinite(parsed)) return DEFAULT_RATIOS[resultClass];
  return Math.min(MAX_RATIO, Math.max(MIN_RATIO, parsed));
}

export function resultBudgetRatio(
  resultClass: ResultClass,
  env: NodeJS.ProcessEnv = process.env,
): number {
  return ratioFromEnv(resultClass, env);
}

/** Tokens this class of result may occupy in a window of `contextWindow`. */
export function resultBudget(
  resultClass: ResultClass,
  contextWindow: number,
  env: NodeJS.ProcessEnv = process.env,
): number {
  if (!Number.isFinite(contextWindow) || contextWindow <= 0) return 0;
  return Math.max(
    1,
    Math.floor(contextWindow * ratioFromEnv(resultClass, env)),
  );
}

export function resultBudgetForTool(
  toolName: string,
  contextWindow: number,
  env: NodeJS.ProcessEnv = process.env,
): number {
  return resultBudget(classifyResult(toolName), contextWindow, env);
}
