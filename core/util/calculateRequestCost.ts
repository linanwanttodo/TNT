import type { Usage } from "..";

export interface CostBreakdown {
  cost: number;
  breakdown: string;
}

/** Pricing per million tokens (MTok) by model family prefix. */
const ANTHROPIC_PRICING: Record<
  string,
  { input: number; output: number; cacheWrite: number; cacheRead: number }
> = {
  // Claude Sonnet 4.6
  "claude-sonnet-4-6": {
    input: 3,
    output: 15,
    cacheWrite: 3.75,
    cacheRead: 0.3,
  },

  // Claude Opus 4.6
  "claude-opus-4-6": {
    input: 5,
    output: 25,
    cacheWrite: 6.25,
    cacheRead: 0.5,
  },

  // Claude Opus 4.5 (previous generation)
  "claude-opus-4-5": {
    input: 5,
    output: 25,
    cacheWrite: 6.25,
    cacheRead: 0.5,
  },

  // Claude Opus 4 (legacy)
  "claude-3-opus": {
    input: 15,
    output: 75,
    cacheWrite: 18.75,
    cacheRead: 1.5,
  },

  // Claude Sonnet 4 (optimal balance)
  "claude-3-5-sonnet": {
    input: 3,
    output: 15,
    cacheWrite: 3.75,
    cacheRead: 0.3,
  },

  // Claude Haiku 3.5 (fastest, most cost-effective)
  "claude-3-5-haiku": {
    input: 0.8,
    output: 4,
    cacheWrite: 1,
    cacheRead: 0.08,
  },

  // Legacy Claude 3 Haiku
  "claude-3-haiku": {
    input: 0.25,
    output: 1.25,
    cacheWrite: 0.3,
    cacheRead: 0.03,
  },
};

/** OpenAI text-model prices per million tokens, keyed by model prefix. */
const OPENAI_PRICING: Record<string, { input: number; output: number }> = {
  "gpt-4o-mini": { input: 0.15, output: 0.6 },
  "gpt-4o": { input: 2.5, output: 10 },
  "gpt-4-turbo": { input: 10, output: 30 },
  "gpt-3.5-turbo-0125": { input: 0.5, output: 1.5 },
  "gpt-3.5-turbo-1106": { input: 1, output: 2 },
  "gpt-3.5-turbo": { input: 1.5, output: 2 },
  "gpt-4": { input: 30, output: 60 },
};

/** Longest-prefix match against the OpenAI pricing table; null when unknown. */
function matchOpenAIPricing(
  model: string,
): { input: number; output: number } | null {
  const normalizedModel = model.toLowerCase();
  const sortedKeys = Object.keys(OPENAI_PRICING).sort(
    (a, b) => b.length - a.length,
  );
  for (const prefix of sortedKeys) {
    if (normalizedModel.startsWith(prefix)) {
      return OPENAI_PRICING[prefix];
    }
  }
  return null;
}

/** Longest-prefix match against the Anthropic pricing table; null when unknown. */
function matchAnthropicPricing(model: string): {
  input: number;
  output: number;
  cacheWrite: number;
  cacheRead: number;
} | null {
  const normalizedModel = model.toLowerCase();
  const sortedKeys = Object.keys(ANTHROPIC_PRICING).sort(
    (a, b) => b.length - a.length,
  );
  for (const prefix of sortedKeys) {
    if (normalizedModel.startsWith(prefix)) {
      return ANTHROPIC_PRICING[prefix];
    }
  }
  return null;
}

/** Per-million-token prices for one model, including the cache read/write spread. */
export interface ModelTokenPrices {
  input: number;
  output: number;
  cacheWrite: number;
  cacheRead: number;
}

/**
 * The price table entry for a model, per million tokens, or undefined when no
 * table covers it. Only a table that prices cache writes and reads has an
 * answer: a provider whose table has no cache column cannot be reasoned about
 * in cache terms, and guessing a spread would invent a decision.
 */
export function modelTokenPrices(
  provider: string,
  model: string,
): ModelTokenPrices | undefined {
  if (provider.toLowerCase() !== "anthropic") {
    return undefined;
  }
  return matchAnthropicPricing(model) ?? undefined;
}

/** Input/output price per million tokens for a model with a price table entry. */
export interface ModelPricePerMTok {
  input: number;
  output: number;
}

/**
 * The input and output price per million tokens, or undefined when no table
 * covers the provider/model pair. Pricing is shown from the tables used to
 * bill a request, so a lookup and a bill can never disagree.
 */
export function modelPricePerMTok(
  provider: string,
  model: string,
): ModelPricePerMTok | undefined {
  switch (provider.toLowerCase()) {
    case "anthropic": {
      const price = matchAnthropicPricing(model);
      return price ? { input: price.input, output: price.output } : undefined;
    }
    case "openai":
      return matchOpenAIPricing(model) ?? undefined;
    default:
      return undefined;
  }
}

/**
 * The provider's cache-read price as a fraction of its full input price, for
 * models with a known table; undefined otherwise. Callers weighing a cache
 * rewrite against the bytes it would re-pay at full price need this ratio —
 * re-reading cached bytes costs `ratio` of what new bytes cost. An unknown
 * model has no answer, and the caller picks its own conservative default.
 */
export function cacheReadDiscountRatio(model: string): number | undefined {
  const modelPricing = matchAnthropicPricing(model);
  if (!modelPricing || modelPricing.input <= 0) {
    return undefined;
  }
  return Math.min(modelPricing.cacheRead / modelPricing.input, 1);
}

function calculateAnthropicCost(
  model: string,
  usage: Usage,
): CostBreakdown | null {
  const modelPricing = matchAnthropicPricing(model);

  if (modelPricing === null) {
    return null; // Unknown model
  }

  // Calculate costs
  const inputCost = (usage.promptTokens / 1_000_000) * modelPricing.input;
  const outputCost = (usage.completionTokens / 1_000_000) * modelPricing.output;

  // Build breakdown components
  const breakdownParts: string[] = [];

  // Input tokens breakdown
  if (usage.promptTokens > 0) {
    breakdownParts.push(
      `Input: ${usage.promptTokens.toLocaleString()} tokens × $${modelPricing.input}/MTok = $${inputCost.toFixed(6)}`,
    );
  }

  // Output tokens breakdown
  if (usage.completionTokens > 0) {
    breakdownParts.push(
      `Output: ${usage.completionTokens.toLocaleString()} tokens × $${modelPricing.output}/MTok = $${outputCost.toFixed(6)}`,
    );
  }

  // Handle prompt caching costs if available
  let cacheCost = 0;
  if (usage.promptTokensDetails) {
    const { cachedTokens, cacheWriteTokens } = usage.promptTokensDetails;

    if (cacheWriteTokens && cacheWriteTokens > 0) {
      const cacheWriteCost =
        (cacheWriteTokens / 1_000_000) * modelPricing.cacheWrite;
      cacheCost += cacheWriteCost;
      breakdownParts.push(
        `Cache Write: ${cacheWriteTokens.toLocaleString()} tokens × $${modelPricing.cacheWrite}/MTok = $${cacheWriteCost.toFixed(6)}`,
      );
    }

    if (cachedTokens && cachedTokens > 0) {
      const cacheReadCost = (cachedTokens / 1_000_000) * modelPricing.cacheRead;
      cacheCost += cacheReadCost;
      breakdownParts.push(
        `Cache Read: ${cachedTokens.toLocaleString()} tokens × $${modelPricing.cacheRead}/MTok = $${cacheReadCost.toFixed(6)}`,
      );
    }
  }

  const totalCost = inputCost + outputCost + cacheCost;

  // Build final breakdown string
  let breakdown = `Model: ${model}\n`;
  breakdown += breakdownParts.join("\n");
  if (breakdownParts.length > 1) {
    breakdown += `\nTotal: $${totalCost.toFixed(6)}`;
  }

  return {
    cost: totalCost,
    breakdown,
  };
}

function calculateOpenAICost(
  model: string,
  usage: Usage,
): CostBreakdown | null {
  const modelPricing = matchOpenAIPricing(model);

  if (!modelPricing) {
    return null; // Unknown model
  }

  // Calculate costs
  const inputCost = (usage.promptTokens / 1_000_000) * modelPricing.input;
  const outputCost = (usage.completionTokens / 1_000_000) * modelPricing.output;

  // Build breakdown components
  const breakdownParts: string[] = [];

  if (usage.promptTokens > 0) {
    breakdownParts.push(
      `Input: ${usage.promptTokens.toLocaleString()} tokens × $${modelPricing.input}/MTok = $${inputCost.toFixed(6)}`,
    );
  }

  if (usage.completionTokens > 0) {
    breakdownParts.push(
      `Output: ${usage.completionTokens.toLocaleString()} tokens × $${modelPricing.output}/MTok = $${outputCost.toFixed(6)}`,
    );
  }

  const totalCost = inputCost + outputCost;

  // Build final breakdown string
  let breakdown = `Model: ${model}\n`;
  breakdown += breakdownParts.join("\n");
  if (breakdownParts.length > 1) {
    breakdown += `\nTotal: $${totalCost.toFixed(6)}`;
  }

  return {
    cost: totalCost,
    breakdown,
  };
}

export function calculateRequestCost(
  provider: string,
  model: string,
  usage: Usage,
): CostBreakdown | null {
  switch (provider.toLowerCase()) {
    case "anthropic":
      return calculateAnthropicCost(model, usage);
    case "openai":
      return calculateOpenAICost(model, usage);
    default:
      return null;
  }
}
