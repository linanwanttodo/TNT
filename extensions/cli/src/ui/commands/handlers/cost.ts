import { modelTokenPrices } from "core/util/calculateRequestCost.js";

import { recallCacheRound } from "../../../cache/cacheBreakReport.js";
import {
  evaluateCacheWarming,
  promptCacheTtlMs,
} from "../../../cache/cacheWarmingDecision.js";
import { cacheWarmingReportLines } from "../../../cache/cacheWarmingReport.js";
import { getLastRequestCacheState } from "../../../cache/lastRequestCacheState.js";
import { currentPromptCacheKey } from "../../../cache/promptCacheKey.js";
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
    // The last request's prompt is the context the next one re-sends, so the
    // session's prompt sum overstates occupancy; the ratio uses the limit
    // against what the model will actually carry.
    const contextTokens = usage.promptTokens;
    if (contextTokens > 0) {
      lines.push(
        `Context: ${compactTokenCount(contextTokens)} / ${compactTokenCount(limit)} (${percent(contextTokens / limit)})`,
      );
    }
  }

  const input = usage.promptTokens;
  const cached = usage.promptTokensDetails?.cachedTokens ?? 0;
  if (input > 0 && cached > 0) {
    lines.push(
      `Cache hit: ${percent(cached / input)} (${compactTokenCount(cached)})`,
    );
  }

  lines.push(`Output: ${compactTokenCount(usage.completionTokens)} tokens`);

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
