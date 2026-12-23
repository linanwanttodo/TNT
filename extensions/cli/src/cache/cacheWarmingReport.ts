/**
 * The cache section of the spend report: what the last round did with the
 * prefix, and what keeping the entry warm would be expected to save.
 *
 * This is a report and not a behavior. Nothing here sends a request; it exists
 * so the decision module's numbers can be read against a real session before
 * anything acts on them.
 */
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
const REASON_TEXT: Record<CacheWarmingReason, string> = {
  "worth-warming": "worth warming",
  "savings-below-threshold": "expected savings below the floor",
  "session-ends-before-expiry":
    "the session ends before the entry expires, so there is nothing to extend",
  "no-cache-spread":
    "a cache miss costs no more than a cache read, so a refresh can only add cost",
  "prompt-unknown": "the prompt size is unknown",
  "prices-unavailable": "no cache price table covers this model",
  "cache-lifetime-unavailable":
    "the cache lifetime is unknown for this provider",
  "cache-lifetime-too-short":
    "the cache lifetime is too short to refresh inside",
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
  if (ms === undefined) return "unknown";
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
      ? `warm, expected savings ${dollars(decision.expectedSavings)}`
      : `no warm, ${REASON_TEXT[decision.reason]}`;
  const lines: string[] = [];
  if (input.prefixState) {
    const reasons =
      input.prefixState.reasons.length > 0
        ? `: ${input.prefixState.reasons.join(", ")}`
        : "";
    const rate =
      input.hitRate === undefined
        ? ""
        : ` (last round hit rate ${percent(input.hitRate)})`;
    lines.push(`Cache prefix: ${input.prefixState.state}${reasons}${rate}`);
  }
  lines.push(`Cache warming: ${verdict}`);

  if (!decision.economicsAvailable) {
    return lines;
  }

  const remaining =
    input.remainingSessionMs === undefined
      ? "unknown (one refresh window assumed)"
      : duration(input.remainingSessionMs);
  lines.push(
    `  Prompt ${tokens(input.promptTokens)} tokens, cache lifetime ${duration(input.ttlMs)}, session remaining ${remaining}`,
  );
  lines.push(
    decision.refreshCount === 0
      ? `  No refresh inside this session; a miss costs ${dollars(decision.missCost)} more`
      : `  Refresh ${decision.refreshCount} x ${dollars(decision.warmCostPerRefresh)} = ${dollars(decision.warmCostTotal)}; a miss costs ${dollars(decision.missCost)} more`,
  );
  lines.push(
    `  Continuation ${percent(decision.continuationProbability)}, hit rate ${input.hitRate === undefined ? "unknown" : percent(input.hitRate)}, savings ${dollars(decision.expectedSavings)} against a ${dollars(MIN_EXPECTED_SAVINGS)} floor`,
  );
  return lines;
}
