/**
 * The provider's three-way split of one request's input: cache reads, cache
 * writes, and uncached input. A cache hit rate is the read share of that total,
 *
 *   cache_read / (cache_read + cache_creation + input_uncached)
 *
 * so a cache write is a miss: the provider processed those tokens fresh and
 * billed them as cache creation.
 *
 * A provider that reported no cache activity at all has no rate, not a rate of
 * zero, and a payload without an input count cannot say what the read covered;
 * both return undefined so callers leave the number out instead of inventing
 * one.
 */
export interface CacheTokenSplit {
  /** Input the provider served from the prompt cache. */
  readTokens: number;
  /** Input the provider wrote into the cache on this request. */
  writeTokens: number;
  /** Input the provider processed uncached. */
  uncachedTokens: number;
  /** readTokens + writeTokens + uncachedTokens. */
  totalTokens: number;
  /** Input that missed the cache: writeTokens + uncachedTokens. */
  missTokens: number;
  /** readTokens / totalTokens, in 0..1. */
  hitRate: number;
}

/**
 * The hit rate of a round whose input count is already the billed total
 * (uncached input plus cache reads and writes), as the normalized OpenAI shape
 * reports it. A read larger than the reported total is rounded or under-
 * reported, not a ratio above one.
 */
export function cacheHitRateFromTotal(
  totalInputTokens: number,
  cacheReadTokens: number,
  cacheWriteTokens = 0,
): number {
  const read = Math.max(0, cacheReadTokens);
  const write = Math.max(0, cacheWriteTokens);
  const total = Math.max(Math.max(0, totalInputTokens), read + write);
  return total > 0 ? Math.min(1, read / total) : 0;
}

function count(value: unknown): number | undefined {
  return typeof value === "number" && Number.isFinite(value) && value >= 0
    ? value
    : undefined;
}

function firstCount(values: unknown[]): number | undefined {
  for (const value of values) {
    const parsed = count(value);
    if (parsed !== undefined) return parsed;
  }
  return undefined;
}

/**
 * Splits one input count and its cache slices into the three buckets. When
 * `inputIncludesCache` is left unset the shape is inferred: a count that
 * covers both cache slices is the total, a smaller one is the uncached
 * remainder reported beside separately billed cache.
 */
export function splitCacheTokens(input: {
  cacheReadTokens?: number | null;
  cacheWriteTokens?: number | null;
  inputTokens?: number | null;
  inputIncludesCache?: boolean;
}): CacheTokenSplit | undefined {
  const read = Math.max(0, input.cacheReadTokens ?? 0);
  const write = Math.max(0, input.cacheWriteTokens ?? 0);
  if (read <= 0 && write <= 0) return undefined;
  if (input.inputTokens === undefined || input.inputTokens === null) {
    return undefined;
  }
  const reported = Math.max(0, input.inputTokens);
  const cache = read + write;
  const includes = input.inputIncludesCache ?? reported >= cache;
  const uncached = includes ? Math.max(0, reported - cache) : reported;
  const total = read + write + uncached;
  if (total <= 0) return undefined;
  return {
    readTokens: read,
    writeTokens: write,
    uncachedTokens: uncached,
    totalTokens: total,
    missTokens: write + uncached,
    hitRate: Math.min(1, read / total),
  };
}

/**
 * The cache split of one provider usage payload, across the spellings the
 * adapters and the session store emit: the normalized OpenAI shape
 * (`prompt_tokens` with `prompt_tokens_details.cached_tokens` /
 * `cache_read_tokens` and `cache_write_tokens`), Anthropic's raw stream usage
 * (`input_tokens` as the uncached remainder, `cache_read_input_tokens`,
 * `cache_creation_input_tokens`), the AI SDK's camelCase (`inputTokens`,
 * `inputTokenDetails.cacheReadTokens` / `cacheWriteTokens`), and the session
 * store's cumulative totals (`promptTokens`, `promptTokensDetails`).
 */
export function cacheSplitFromUsage(
  usage: unknown,
): CacheTokenSplit | undefined {
  if (typeof usage !== "object" || usage === null) return undefined;
  const raw = usage as Record<string, any>;
  const details =
    raw.prompt_tokens_details ??
    raw.promptTokensDetails ??
    raw.input_tokens_details ??
    raw.inputTokenDetails ??
    {};
  const read = firstCount([
    details.cache_read_tokens,
    details.cached_tokens,
    details.cachedTokens,
    details.cacheReadTokens,
    details.cached_input_tokens,
    raw.cache_read_input_tokens,
    raw.cache_read_tokens,
    raw.cached_tokens,
    raw.cacheReadTokens,
    raw.cachedContentTokenCount,
    raw.prompt_cache_hit_tokens,
  ]);
  const write = firstCount([
    details.cache_write_tokens,
    details.cache_creation_tokens,
    details.cacheWriteTokens,
    raw.cache_creation_input_tokens,
    raw.cache_write_tokens,
    raw.cache_creation_tokens,
    raw.cacheWriteTokens,
  ]);

  const prompt = firstCount([
    raw.prompt_tokens,
    raw.promptTokens,
    raw.inputTokens,
  ]);
  if (prompt !== undefined) {
    return splitCacheTokens({
      cacheReadTokens: read,
      cacheWriteTokens: write,
      inputTokens: prompt,
    });
  }
  // Anthropic's raw stream usage names the uncached remainder input_tokens and
  // reports the cache slices beside it, so the total is the sum of all three.
  const uncached = firstCount([
    raw.input_tokens,
    raw.uncached_input_tokens,
    raw.uncachedInputTokens,
  ]);
  if (uncached !== undefined) {
    return splitCacheTokens({
      cacheReadTokens: read,
      cacheWriteTokens: write,
      inputTokens: uncached,
      inputIncludesCache: false,
    });
  }
  return undefined;
}
