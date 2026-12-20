import { MessageCreateParams } from "@anthropic-ai/sdk/resources";

import {
  addCacheControlToLastTwoUserMessages,
  ANTHROPIC_MAX_CACHE_BREAKPOINTS,
} from "./AnthropicUtils.js";

const MAX_CACHING_MESSAGES = ANTHROPIC_MAX_CACHE_BREAKPOINTS;

// Caching strategy type - transforms a clean Anthropic body by adding cache_control
export type CachingStrategy = (
  anthropicBody: MessageCreateParams,
) => MessageCreateParams;

// Utility function to estimate token count
const estimateTokenCount = (text: string): number => Math.ceil(text.length / 4);

// Strategy 1: No Caching
const noCachingStrategy: CachingStrategy = (body) => body;

/**
 * Marks only the last system block. A breakpoint caches everything before
 * it, so marking each block spends the four-breakpoint budget on prefixes
 * that the final marker already covers.
 */
function markLastSystemBlock(body: MessageCreateParams): number {
  if (!body.system || !Array.isArray(body.system) || body.system.length === 0) {
    return 0;
  }
  const last = body.system.length - 1;
  body.system = body.system.map((item, index) =>
    index === last
      ? { ...item, cache_control: { type: "ephemeral" as const } }
      : item,
  );
  return 1;
}

/** Marks only the last tool definition, for the same reason. */
function markLastTool(body: MessageCreateParams): number {
  if (!body.tools || body.tools.length === 0) {
    return 0;
  }
  const last = body.tools.length - 1;
  body.tools = body.tools.map((tool, index) =>
    index === last
      ? { ...tool, cache_control: { type: "ephemeral" as const } }
      : tool,
  );
  return 1;
}

function cloneMessages(body: MessageCreateParams): void {
  body.messages = body.messages.map((msg) => ({
    ...msg,
    content: Array.isArray(msg.content)
      ? msg.content.map((block) => ({ ...block }))
      : msg.content,
  }));
}

// Strategy 2: System Messages Only
const systemOnlyStrategy: CachingStrategy = (body) => {
  const result = { ...body };
  markLastSystemBlock(result);
  return result;
};

// Strategy 3: System and Tools (High Impact)
const systemAndToolsStrategy: CachingStrategy = (body) => {
  const result = { ...body };
  let availableCacheMessages = MAX_CACHING_MESSAGES;
  availableCacheMessages -= markLastSystemBlock(result);
  availableCacheMessages -= markLastTool(result);

  // Cache last two user messages for turn-level caching.
  // Uses the remaining breakpoints (system=1, last tool=1, 2 user=2).
  cloneMessages(result);
  addCacheControlToLastTwoUserMessages(
    result.messages,
    Math.min(2, availableCacheMessages),
  );

  return result;
};

// Strategy 4: Optimized (Intelligent Caching)
const optimizedStrategy: CachingStrategy = (body) => {
  const result = { ...body };
  let availableCacheMessages = MAX_CACHING_MESSAGES;
  availableCacheMessages -= markLastSystemBlock(result);
  availableCacheMessages -= markLastTool(result);
  cloneMessages(result);

  // Mark large messages newest-first. The newest large prefix is the one
  // the next turn re-sends; marking the oldest large messages first (the
  // previous behaviour) left every recent turn uncached once the budget
  // was spent early in a long conversation.
  for (
    let i = result.messages.length - 1;
    i >= 0 && availableCacheMessages > 0;
    i--
  ) {
    const message = result.messages[i];
    if (typeof message.content === "string") {
      if (estimateTokenCount(message.content) > 500) {
        result.messages[i] = {
          ...message,
          content: [
            {
              type: "text",
              text: message.content,
              cache_control: { type: "ephemeral" as const },
            },
          ],
        };
        availableCacheMessages -= 1;
      }
    } else if (Array.isArray(message.content)) {
      // Last large text block: its prefix includes the earlier blocks.
      for (let j = message.content.length - 1; j >= 0; j--) {
        const item = message.content[j];
        if (
          item.type === "text" &&
          item.text &&
          estimateTokenCount(item.text) > 500
        ) {
          message.content[j] = {
            ...item,
            cache_control: { type: "ephemeral" as const },
          };
          availableCacheMessages -= 1;
          break;
        }
      }
    }
  }

  return result;
};

// Available caching strategies
export const CACHING_STRATEGIES = {
  none: noCachingStrategy,
  systemOnly: systemOnlyStrategy,
  systemAndTools: systemAndToolsStrategy,
  optimized: optimizedStrategy,
} as const;

export type CachingStrategyName = keyof typeof CACHING_STRATEGIES;

// Helper function to get available strategies
export const getAvailableStrategies = () => {
  return Object.keys(CACHING_STRATEGIES) as CachingStrategyName[];
};

// Helper function to get strategy description
export const getStrategyDescription = (
  strategy: CachingStrategyName,
): string => {
  const descriptions = {
    none: "No caching - baseline for comparison",
    systemOnly: "Cache only system messages (current implementation)",
    systemAndTools: "Cache system messages and tool definitions (high impact)",
    optimized:
      "Intelligent caching - system, tools, and large content (best performance)",
  };
  return descriptions[strategy];
};
