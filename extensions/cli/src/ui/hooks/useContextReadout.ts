import { t } from "core/i18n/index.js";

import { getCacheHitRatio } from "../../cache/cacheRatio.js";
import { getLastRequestCacheState } from "../../cache/lastRequestCacheState.js";
import { getSessionUsage } from "../../session/index.js";
import { lastRoundCacheRate } from "../../stream/usageTelemetry.js";
import {
  formatContextUsage,
  formatStatusReadout,
} from "../utils/contextReadout.js";

interface ContextData {
  tokenCount?: number | null;
  percentage?: number | null;
  contextWindow?: number;
}

/**
 * The footer readout: the session's cache hit rate over the provider's
 * read/write/uncached split, and the provider's measured context share. Both
 * are read from the same numbers `/cost` reports; the last round's own rate is
 * kept only as a fallback when the session ledger has no cache total yet.
 */
export function useContextReadout(
  contextData: ContextData | null | undefined,
): string | undefined {
  const sessionPercent = getCacheHitRatio(getSessionUsage());
  const cache = getLastRequestCacheState();
  const rate =
    sessionPercent === undefined
      ? (cache?.hitRate ?? lastRoundCacheRate())
      : sessionPercent / 100;
  const context = contextData
    ? formatContextUsage({
        tokens: contextData.tokenCount ?? null,
        contextWindow: contextData.contextWindow ?? 0,
        percent: contextData.percentage ?? null,
      })
    : "";
  return (
    formatStatusReadout({
      rate,
      context,
      cacheLabel: t("status.cache"),
    }) || undefined
  );
}
