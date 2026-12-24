import { cacheSplitFromUsage } from "core/cache/cacheUsage.js";
import type { SessionUsage } from "core/index.js";

/**
 * Cache hit ratio for the session, as a percentage with two decimals.
 *
 * The rate is cache_read / (cache_read + cache_creation + uncached input), the
 * same three-way split the provider bills. Providers disagree on whether the
 * prompt total includes the cache slices, so the split infers that from the
 * counts: a prompt total that covers the slices is the denominator, a smaller
 * one is the uncached remainder with the cache billed on top. Returns
 * undefined when no cache activity was reported, so callers hide the field
 * instead of showing a misleading 0%.
 */
export function getCacheHitRatio(
  usage?: SessionUsage | null,
): number | undefined {
  const split = cacheSplitFromUsage(usage);
  if (!split) {
    return undefined;
  }

  // Two decimals, because the status line prints two decimals. Rounding to a
  // whole percent here first printed 85.30 as "85.00" and made the session
  // disagree with what the provider's own console billed.
  return Number((split.hitRate * 100).toFixed(2));
}
