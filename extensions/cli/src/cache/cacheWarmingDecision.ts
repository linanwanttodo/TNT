/**
 * Whether keeping the prompt cache entry warm is worth its price.
 *
 * Warming is a purchase: a refresh re-reads the whole prompt from the cache and
 * buys another cache lifetime in which a real request may arrive. It pays off
 * only when the miss it prevents is more expensive than the refreshes it sends.
 * This module is the arithmetic of that trade and nothing else - it sends no
 * request and reads no global state, so the truth table can be tested directly
 * and the same numbers can be shown to a reader before anything acts on them.
 */
import type { ModelTokenPrices } from "core/util/calculateRequestCost.js";

/**
 * Anthropic-shaped prompt caches live five minutes. TNT writes cache_control
 * breakpoints without asking for a longer retention, so this is the lifetime a
 * refreshed entry gets back.
 */
export const DEFAULT_PROMPT_CACHE_TTL_MS = 5 * 60_000;
/**
 * The shortest lifetime worth warming inside: a refresh that leaves less than this
 * margin can be sent late and arrive after expiry, which pays for a full cache
 * write instead of a warm.
 */
export const MIN_WARMABLE_TTL_MS = 10_000;
/**
 * A refresh is sent only when the whole plan is expected to save at least this
 * many dollars. Below the floor the bookkeeping is not worth the extra requests.
 */
export const MIN_EXPECTED_SAVINGS = 0.05;
/** Share of the lifetime spent before a refresh, with the margin kept free. */
export const REFRESH_AT_TTL_RATIO = 0.9;
/**
 * Chance that a real request arrives before an entry expires when the caller
 * has no better number. An agent driving a task keeps talking at a high rate,
 * but a session left alone mostly does not, so the default is the conservative
 * one and a caller with measured cadence should pass its own.
 */
export const DEFAULT_CONTINUATION_PROBABILITY = 0.15;

/** Why the decision came out the way it did. */
export type CacheWarmingReason =
  | "worth-warming"
  | "savings-below-threshold"
  | "session-ends-before-expiry"
  | "no-cache-spread"
  | "prompt-unknown"
  | "prices-unavailable"
  | "cache-lifetime-unavailable"
  | "cache-lifetime-too-short";

export interface CacheWarmingCandidate {
  /** Size of the prompt a refresh would re-send, as the provider reported it. */
  promptTokens: number;
  /** The model's prices, or undefined when no table covers it. */
  prices?: ModelTokenPrices;
  /** Lifetime of the cache entry the last request wrote. */
  ttlMs?: number;
  /** Time left in the session, when the caller can estimate it. */
  remainingSessionMs?: number;
  /** Share of recent rounds the provider read from the cache, 0..1. */
  historicalHitRate?: number;
  /** Chance a real request arrives inside one cache lifetime, 0..1. */
  continuationProbability?: number;
}

export interface CacheWarmingDecision {
  action: "warm" | "stop";
  reason: CacheWarmingReason;
  /**
   * True when the decision is backed by a real price spread over a known
   * prompt. A stop with this set is a judgement about money; a stop without it
   * only says the question could not be priced.
   */
  economicsAvailable: boolean;
  /** Price of one refresh: a cache read of the prompt plus one output token. */
  warmCostPerRefresh: number;
  /** Price of every refresh the remaining session would need. */
  warmCostTotal: number;
  /** Extra price of one real request when the cache entry is gone. */
  missCost: number;
  continuationProbability: number;
  /** How many refreshes the remaining session needs; 1 when that is unknown. */
  refreshCount: number;
  /** Discounted miss avoidance minus the refresh bill, in dollars. */
  expectedSavings: number;
}

/**
 * Gap between refreshes for a cache lifetime, or undefined when the lifetime is
 * too short to keep a margin. A refresh goes out at ninety percent of the
 * lifetime, never later than ten seconds before expiry.
 */
export function cacheRefreshIntervalMs(ttlMs: number): number | undefined {
  if (!Number.isFinite(ttlMs) || ttlMs <= MIN_WARMABLE_TTL_MS) {
    return undefined;
  }
  return Math.max(
    1,
    Math.floor(
      Math.min(ttlMs * REFRESH_AT_TTL_RATIO, ttlMs - MIN_WARMABLE_TTL_MS),
    ),
  );
}

/**
 * Lifetime of the entry a provider's requests write, when TNT knows it. Both
 * Anthropic and Bedrock are sent ephemeral cache breakpoints, which expire
 * after five minutes; a provider with automatic caching has no lifetime to
 * extend and gets no answer.
 */
export function promptCacheTtlMs(
  provider: string | undefined,
): number | undefined {
  switch ((provider ?? "").toLowerCase()) {
    case "anthropic":
    case "bedrock":
      return DEFAULT_PROMPT_CACHE_TTL_MS;
    default:
      return undefined;
  }
}

function amount(value: number | undefined): number | undefined {
  return value !== undefined && Number.isFinite(value) && value >= 0
    ? value
    : undefined;
}

function ratio(value: number | undefined): number | undefined {
  if (value === undefined || !Number.isFinite(value)) return undefined;
  return Math.min(1, Math.max(0, value));
}

function unavailable(
  reason: CacheWarmingReason,
  overrides: Partial<CacheWarmingDecision> = {},
): CacheWarmingDecision {
  return {
    action: "stop",
    reason,
    economicsAvailable: false,
    warmCostPerRefresh: 0,
    warmCostTotal: 0,
    missCost: 0,
    continuationProbability: 0,
    refreshCount: 0,
    expectedSavings: 0,
    ...overrides,
  };
}

/**
 * Price the warm-or-stop trade for one conversation. Every branch that cannot
 * be priced stops with a reason of its own instead of assuming a number: a
 * decision to spend money is not made from a guess.
 */
export function evaluateCacheWarming(
  candidate: CacheWarmingCandidate,
): CacheWarmingDecision {
  const promptTokens = amount(candidate.promptTokens);
  if (promptTokens === undefined || promptTokens <= 0) {
    return unavailable("prompt-unknown");
  }

  const prices = candidate.prices;
  if (!prices) {
    return unavailable("prices-unavailable");
  }
  const input = amount(prices.input);
  const output = amount(prices.output);
  const cacheWrite = amount(prices.cacheWrite);
  const cacheRead = amount(prices.cacheRead);
  if (
    input === undefined ||
    output === undefined ||
    cacheWrite === undefined ||
    cacheRead === undefined
  ) {
    return unavailable("prices-unavailable");
  }
  if (input === 0 && output === 0 && cacheWrite === 0 && cacheRead === 0) {
    return unavailable("prices-unavailable");
  }

  const ttlMs = amount(candidate.ttlMs);
  if (ttlMs === undefined || ttlMs === 0) {
    return unavailable("cache-lifetime-unavailable");
  }
  const intervalMs = cacheRefreshIntervalMs(ttlMs);
  if (intervalMs === undefined) {
    return unavailable("cache-lifetime-too-short");
  }

  // A provider that charges nothing to write a cache entry bills a miss at the
  // plain input price; one that does charge is what a miss re-pays.
  const missPricePerMTok = cacheWrite > 0 ? cacheWrite : input;
  const missCost =
    Math.max(0, (missPricePerMTok - cacheRead) * promptTokens) / 1_000_000;
  const warmCostPerRefresh = (cacheRead * promptTokens + output) / 1_000_000;
  const probability =
    ratio(candidate.continuationProbability) ??
    DEFAULT_CONTINUATION_PROBABILITY;
  // Unknown history is treated as a prefix that keeps being read: the miss cost
  // already prices a lost entry, so only a measured drop should discount it.
  const hitRate = ratio(candidate.historicalHitRate) ?? 1;

  const remaining = amount(candidate.remainingSessionMs);
  const endsFirst = remaining !== undefined && remaining <= ttlMs;
  const refreshCount = endsFirst
    ? 0
    : remaining === undefined
      ? 1
      : Math.max(1, Math.ceil(remaining / intervalMs));

  const warmCostTotal = warmCostPerRefresh * refreshCount;
  const expectedSavings =
    missCost <= 0
      ? -warmCostTotal
      : probability * hitRate * missCost * refreshCount - warmCostTotal;
  const priced: CacheWarmingDecision = {
    action: "stop",
    reason: "savings-below-threshold",
    economicsAvailable: true,
    warmCostPerRefresh,
    warmCostTotal,
    missCost,
    continuationProbability: probability,
    refreshCount,
    expectedSavings,
  };

  // A spread at or below zero means the entry costs as much to read as to
  // rewrite, so a refresh can only add spend.
  if (missCost <= 0) return { ...priced, reason: "no-cache-spread" };
  if (endsFirst) {
    return {
      ...priced,
      reason: "session-ends-before-expiry",
      expectedSavings: 0,
    };
  }
  if (expectedSavings < MIN_EXPECTED_SAVINGS) return priced;
  return { ...priced, action: "warm", reason: "worth-warming" };
}
