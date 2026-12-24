import { modelTokenPrices } from "core/util/calculateRequestCost.js";

import { recallCacheRound } from "../../../cache/cacheBreakReport.js";
import { cacheSplitFromUsage } from "../../../cache/cacheUsage.js";
import {
  evaluateCacheWarming,
  promptCacheTtlMs,
} from "../../../cache/cacheWarmingDecision.js";
import { cacheWarmingReportLines } from "../../../cache/cacheWarmingReport.js";
import { getLastRequestCacheState } from "../../../cache/lastRequestCacheState.js";
import { currentPromptCacheKey } from "../../../cache/promptCacheKey.js";
import { measuredRequestFor } from "../../../compaction/measuredContext.js";
import { services } from "../../../services/index.js";
import { getSessionUsage } from "../../../session/index.js";
import { getModelContextLimit } from "../../../utils/tokenizer.js";
import {
  compactTokenCount,
  formatCostAmount,
} from "../../utils/contextUsageLine.js";
import type { SlashCommandResult } from "../types.js";

function percent(ratio: number): string {
  return `${(Math.min(100, Math.max(0, ratio)) * 100).toFixed(1)}%`;
}

function tokens(value: number): string {
  return String(Math.round(value)).replace(/\B(?=(\d{3})+(?!\d))/g, ",");
}

/**
 * What the last round did with the prompt cache and what keeping it warm would
 * be expected to save. Nothing here sends a request: the decision is priced and
 * shown, so it can be read against a real session before any warming exists.
 */
function cacheReportLines(): string[] {
  const key = currentPromptCacheKey();
  const promptTokens = recallCacheRound(key)?.inputTokens ?? 0;
  if (promptTokens <= 0) {
    return [];
  }
  const model = services.model?.getState()?.model;
  const provider = model?.provider;
  const ttlMs = promptCacheTtlMs(provider);
  const lastRequest = getLastRequestCacheState();
  const hitRate = lastRequest?.hitRate;
  const decision = evaluateCacheWarming({
    promptTokens,
    prices: provider
      ? modelTokenPrices(provider, model?.model ?? "")
      : undefined,
    ttlMs,
    historicalHitRate: hitRate,
  });
  return [
    "",
    ...cacheWarmingReportLines({
      decision,
      promptTokens,
      ttlMs,
      hitRate,
      ...(lastRequest
        ? {
            prefixState: {
              state: lastRequest.state,
              reasons: lastRequest.reasons,
            },
          }
        : {}),
    }),
  ];
}

/**
 * The spend and context report the status row no longer carries: context
 * occupancy, the cache hit ratio, output tokens and the cost - the numbers
 * a reader watches live, on demand instead of always.
 */
export function handleCost(): SlashCommandResult {
  const usage = getSessionUsage();
  const lines: string[] = [];

  const model = services.model?.getState().model as
    Parameters<typeof getModelContextLimit>[0] | null | undefined;
  if (model) {
    const limit = getModelContextLimit(model);
    // The context the next request re-sends is the prompt the provider just
    // measured, the same record the footer reads. The session's prompt sum is
    // cumulative across every round and repeats the cache on each, so it
    // overstates occupancy by an order of magnitude.
    const contextTokens =
      measuredRequestFor(currentPromptCacheKey())?.promptTokens ?? 0;
    if (contextTokens > 0) {
      lines.push(
        `Context: ${compactTokenCount(contextTokens)} / ${compactTokenCount(limit)} (${percent(contextTokens / limit)})`,
      );
    }
  }

  const split = cacheSplitFromUsage(usage);
  if (split) {
    const requests = usage.reportedUsageRequests ?? 0;
    const unreported = usage.unreportedUsageRequests ?? 0;
    const details = [
      `read ${tokens(split.readTokens)}`,
      `miss ${tokens(split.missTokens)}`,
      ...(requests > 0
        ? [
            `${requests} request${requests === 1 ? "" : "s"}${
              unreported > 0 ? ` +${unreported} unreported` : ""
            }`,
          ]
        : []),
    ];
    lines.push(`Cache hit: ${percent(split.hitRate)} (${details.join(", ")})`);
  }

  lines.push(
    `Output: ${compactTokenCount(usage.completionTokens)} tokens (session)`,
  );

  if (usage.totalCost > 0) {
    lines.push(
      `Cost: ${formatCostAmount(usage.totalCost)}${
        usage.unpricedRequests ? ` (+${usage.unpricedRequests} unpriced)` : ""
      }`,
    );
  }

  if (usage.compaction) {
    lines.push(
      `Compaction: ${usage.compaction.requests} request(s), ${formatCostAmount(usage.compaction.cost)}`,
    );
  }

  if (lines.length === 0) {
    return { output: "No usage yet this session." };
  }
  lines.push(...cacheReportLines());
  return { output: lines.join("\n") };
}
