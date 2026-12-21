import type { PowerState } from "./powerState.js";

/**
 * Default battery thresholds, expressed as charge percentage at or below which
 * the policy degrades. `low` reduces concurrency and pauses heavy work;
 * `critical` additionally pauses autonomous goals.
 */
export const DEFAULT_LOW_BATTERY_THRESHOLD = 30;
export const DEFAULT_CRITICAL_BATTERY_THRESHOLD = 15;

/** Default concurrency ceilings while running on a low or critical battery. */
export const DEFAULT_LOW_BATTERY_CONCURRENCY = 2;
export const DEFAULT_CRITICAL_BATTERY_CONCURRENCY = 2;

export const POWER_POLICY_DEFAULTS = {
  lowThreshold: DEFAULT_LOW_BATTERY_THRESHOLD,
  criticalThreshold: DEFAULT_CRITICAL_BATTERY_THRESHOLD,
  lowConcurrency: DEFAULT_LOW_BATTERY_CONCURRENCY,
  criticalConcurrency: DEFAULT_CRITICAL_BATTERY_CONCURRENCY,
} as const;

export type PowerPolicyLevel = "normal" | "low" | "critical" | "unknown";

export interface PowerPolicyOptions {
  /** Charge percentage at or below which work is treated as low battery. */
  lowThreshold?: number;
  /** Charge percentage at or below which goals are also paused. */
  criticalThreshold?: number;
  /** Effective concurrency ceiling at or below the low threshold. */
  lowConcurrency?: number;
  /** Effective concurrency ceiling at or below the critical threshold. */
  criticalConcurrency?: number;
}

export interface PowerPolicy {
  level: PowerPolicyLevel;
  /** Applies this policy's cap to a caller's own base concurrency limit. */
  effectiveConcurrency: (baseLimit: number) => number;
  /** True while on battery in a degraded state: pause parallel heavy work. */
  pauseHeavyTasks: boolean;
  /** True at critical battery: pause autonomous goal execution. */
  pauseAutonomousGoals: boolean;
  /** User-facing reminder to plug in, present only for low/critical. */
  warning?: string;
}

function normalizeThreshold(value: unknown, fallback: number): number {
  if (typeof value !== "number" || !Number.isFinite(value)) {
    return fallback;
  }
  return Math.min(100, Math.max(0, value));
}

function normalizeConcurrency(value: unknown, fallback: number): number {
  if (typeof value !== "number" || !Number.isFinite(value)) {
    return fallback;
  }
  return Math.max(1, Math.floor(value));
}

function normalizeBaseLimit(baseLimit: number): number {
  if (typeof baseLimit !== "number" || !Number.isFinite(baseLimit)) {
    return 1;
  }
  return Math.max(1, Math.floor(baseLimit));
}

function nonDegraded(level: "normal" | "unknown"): PowerPolicy {
  return {
    level,
    effectiveConcurrency: (baseLimit) => normalizeBaseLimit(baseLimit),
    pauseHeavyTasks: false,
    pauseAutonomousGoals: false,
  };
}

function degraded(
  level: "low" | "critical",
  percent: number,
  concurrency: number,
): PowerPolicy {
  return {
    level,
    effectiveConcurrency: (baseLimit) =>
      Math.min(normalizeBaseLimit(baseLimit), concurrency),
    pauseHeavyTasks: true,
    pauseAutonomousGoals: level === "critical",
    warning:
      level === "critical"
        ? `Battery critical (${percent}%): autonomous goals are paused and concurrency is limited. Plug in now.`
        : `Battery low (${percent}%): concurrency is limited and heavy tasks are paused. Plug in to restore normal limits.`,
  };
}

/**
 * Resolves a power state into a pure policy. Unknown, missing, desktop
 * (no-battery) and malformed readings are non-degraded: the policy never
 * throttles or warns unless the state positively identifies battery operation
 * with a usable percentage. External power or charging wins over a low
 * percentage, so charging at 10% is normal rather than critical.
 */
export function resolvePowerPolicy(
  state: PowerState | null | undefined,
  options: PowerPolicyOptions = {},
): PowerPolicy {
  if (!state) {
    return nonDegraded("unknown");
  }

  // Any external-power signal suppresses degradation, including charging at
  // a percentage that would otherwise be critical.
  const onExternalPower =
    state.charging === true || state.plugged === true || state.source === "ac";
  if (onExternalPower) {
    return nonDegraded("normal");
  }

  // Only a positive battery signal may trigger a cap. A partially populated
  // reading with no such signal stays non-degraded.
  const onBattery =
    state.charging === false ||
    state.plugged === false ||
    state.source === "battery";
  if (!onBattery) {
    return nonDegraded("unknown");
  }

  const percent = state.percent;
  if (
    typeof percent !== "number" ||
    !Number.isFinite(percent) ||
    percent < 0 ||
    percent > 100
  ) {
    return nonDegraded("unknown");
  }

  const lowThreshold = normalizeThreshold(
    options.lowThreshold,
    DEFAULT_LOW_BATTERY_THRESHOLD,
  );
  const criticalThreshold = Math.min(
    lowThreshold,
    normalizeThreshold(
      options.criticalThreshold,
      DEFAULT_CRITICAL_BATTERY_THRESHOLD,
    ),
  );
  const lowConcurrency = normalizeConcurrency(
    options.lowConcurrency,
    DEFAULT_LOW_BATTERY_CONCURRENCY,
  );
  const criticalConcurrency = normalizeConcurrency(
    options.criticalConcurrency,
    DEFAULT_CRITICAL_BATTERY_CONCURRENCY,
  );

  if (percent <= criticalThreshold) {
    return degraded("critical", percent, criticalConcurrency);
  }
  if (percent <= lowThreshold) {
    return degraded("low", percent, lowConcurrency);
  }
  return nonDegraded("normal");
}
