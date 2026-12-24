/**
 * Bounds and validation for the configurable context window.
 *
 * Leaf module (no Node imports): the settings schema, the write policy, the
 * `/config` command and the model resolver all speak the same rule, so an
 * invalid value is rejected with one readable sentence on every surface.
 */

export const MIN_CONTEXT_WINDOW_TOKENS = 1_024;
export const MAX_CONTEXT_WINDOW_TOKENS = 10_000_000;

function shown(value: unknown): string {
  if (typeof value === "string") return JSON.stringify(value);
  if (value === undefined) return "undefined";
  if (typeof value === "number" && !Number.isFinite(value))
    return String(value);
  try {
    return JSON.stringify(value) ?? String(value);
  } catch {
    return String(value);
  }
}

/**
 * The readable problem with a configured window, or undefined when the value
 * is a usable token count. Accepts positive whole numbers inside the bounds.
 */
export function contextWindowValueError(value: unknown): string | undefined {
  const bounds = `an integer between ${MIN_CONTEXT_WINDOW_TOKENS} and ${MAX_CONTEXT_WINDOW_TOKENS} tokens`;
  if (typeof value !== "number" || !Number.isFinite(value)) {
    return `must be ${bounds} (got ${shown(value)})`;
  }
  if (!Number.isInteger(value)) {
    return `must be ${bounds} (got ${value})`;
  }
  if (value < MIN_CONTEXT_WINDOW_TOKENS || value > MAX_CONTEXT_WINDOW_TOKENS) {
    return `must be ${bounds} (got ${value})`;
  }
  return undefined;
}

/** The value when it is a valid configured window, otherwise undefined. */
export function validContextWindow(value: unknown): number | undefined {
  return contextWindowValueError(value) === undefined
    ? (value as number)
    : undefined;
}
