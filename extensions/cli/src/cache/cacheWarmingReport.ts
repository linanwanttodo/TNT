/**
 * The cache section of the spend report: what the last round did with the
 * prefix, and what keeping the entry warm would be expected to save.
 *
 * This is a report and not a behavior. Nothing here sends a request; it exists
 * so the decision module's numbers can be read against a real session before
 * anything acts on them.
 */
import { t, type TranslationKey } from "core/i18n/index.js";

import {
  MIN_EXPECTED_SAVINGS,
  type CacheWarmingDecision,
  type CacheWarmingReason,
} from "./cacheWarmingDecision.js";

export interface CacheWarmingReportInput {
  decision: CacheWarmingDecision;
  promptTokens: number;
  ttlMs?: number;
  /** Hit rate of the last completed round, as the provider reported it. */
  hitRate?: number;
  remainingSessionMs?: number;
  /** What the provider did with the prefix on the last request. */
  prefixState?: { state: string; reasons: readonly string[] };
}

/** The verdict in a reader's words, one line each. */
const REASON_TEXT: Record<CacheWarmingReason, TranslationKey> = {
  "worth-warming": "cache.reason.worthWarming",
  "savings-below-threshold": "cache.reason.savingsBelowThreshold",
  "session-ends-before-expiry": "cache.reason.sessionEndsBeforeExpiry",
  "no-cache-spread": "cache.reason.noCacheSpread",
  "prompt-unknown": "cache.reason.promptUnknown",
  "prices-unavailable": "cache.reason.pricesUnavailable",
  "cache-lifetime-unavailable": "cache.reason.cacheLifetimeUnavailable",
  "cache-lifetime-too-short": "cache.reason.cacheLifetimeTooShort",
};

function dollars(value: number): string {
  return value < 0 ? `-$${Math.abs(value).toFixed(4)}` : `$${value.toFixed(4)}`;
}

/** Group thousands without depending on the machine's locale. */
function tokens(value: number): string {
  return String(Math.round(value)).replace(/\B(?=(\d{3})+(?!\d))/g, ",");
}

function percent(value: number): string {
  return `${(value * 100).toFixed(1)}%`;
}

function duration(ms: number | undefined): string {
  if (ms === undefined) return t("cache.unknown");
  const minutes = ms / 60_000;
  return minutes >= 1 ? `${minutes.toFixed(0)}m` : `${Math.round(ms / 1000)}s`;
}

/**
 * The report as lines. The first line always names the verdict, so a reader who
 * reads only one line gets the answer; the detail lines follow only when the
 * trade could be priced, because a stop without prices has no numbers to show.
 */
export function cacheWarmingReportLines(
  input: CacheWarmingReportInput,
): string[] {
  const { decision } = input;
  const verdict =
    decision.action === "warm"
      ? t("cache.verdictWarm", {
          savings: dollars(decision.expectedSavings),
        })
      : t("cache.verdictNoWarm", { reason: t(REASON_TEXT[decision.reason]) });
  const lines: string[] = [];
  if (input.prefixState) {
    const reasons =
      input.prefixState.reasons.length > 0
        ? t("cache.prefixReasons", {
            reasons: input.prefixState.reasons.join(", "),
          })
        : "";
    const rate =
      input.hitRate === undefined
        ? ""
        : t("cache.hitRate", { rate: percent(input.hitRate) });
    lines.push(
      t("cache.prefix", {
        state: input.prefixState.state,
        reasons,
        rate,
      }),
    );
  }
  lines.push(t("cache.warming", { verdict }));

  if (!decision.economicsAvailable) {
    return lines;
  }

  const remaining =
    input.remainingSessionMs === undefined
      ? t("cache.remainingUnknown")
      : duration(input.remainingSessionMs);
  lines.push(
    t("cache.promptLine", {
      tokens: tokens(input.promptTokens),
      lifetime: duration(input.ttlMs),
      remaining,
    }),
  );
  lines.push(
    decision.refreshCount === 0
      ? t("cache.noRefresh", { missCost: dollars(decision.missCost) })
      : t("cache.refresh", {
          count: decision.refreshCount,
          warmCostPerRefresh: dollars(decision.warmCostPerRefresh),
          warmCostTotal: dollars(decision.warmCostTotal),
          missCost: dollars(decision.missCost),
        }),
  );
  lines.push(
    t("cache.continuation", {
      continuation: percent(decision.continuationProbability),
      hitRate:
        input.hitRate === undefined
          ? t("cache.unknown")
          : percent(input.hitRate),
      savings: dollars(decision.expectedSavings),
      floor: dollars(MIN_EXPECTED_SAVINGS),
    }),
  );
  return lines;
}
