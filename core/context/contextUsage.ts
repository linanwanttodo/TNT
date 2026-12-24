/**
 * The context-window report shared by every surface.
 *
 * The CLI's `/context` breakpoint, the VS Code context panel and the GUI
 * fallback all build their numbers here, so "system prompt", "tool
 * definitions", "conversation", "remaining" and the percentages mean the
 * same thing everywhere. A caller may pass exact counts from a real
 * request or let the shared estimator fill the missing parts.
 */

export interface ContextHistoryMessageLike {
  role?: string;
  content?: unknown;
  usage?: {
    promptTokens?: number;
    completionTokens?: number;
    promptTokensDetails?: {
      cachedTokens?: number;
      cacheWriteTokens?: number;
    };
  };
}

export interface ContextHistoryItemLike {
  message?: ContextHistoryMessageLike;
  contextItems?: readonly { content?: string; name?: string }[];
  toolCallStates?: readonly {
    toolCall?: { function?: { arguments?: string } };
    output?: readonly { content?: string }[];
  }[];
  conversationSummary?: string;
}

export interface ContextUsageInput {
  contextWindow?: number;
  systemPrompt?: number;
  tools?: number;
  mcp?: number;
  skills?: number;
  conversation?: number;
  messageCount?: number;
  measuredPromptTokens?: number;
  completionTokens?: number;
  cacheReadTokens?: number;
  cacheWriteTokens?: number;
}

export interface ContextUsage {
  contextWindow: number;
  systemPrompt: number;
  tools: number;
  mcp: number;
  skills: number;
  conversation: number;
  messageCount: number;
  used: number;
  remaining: number;
  /** Share of the window in use, 0-100. */
  usedPercent: number;
  /** Share of the window left, 0-100. */
  remainingPercent: number;
  measuredPromptTokens?: number;
  completionTokens?: number;
  cacheReadTokens?: number;
  cacheWriteTokens?: number;
  cacheHitRate?: number;
}

function count(value: unknown): number {
  return typeof value === "number" && Number.isFinite(value) && value > 0
    ? Math.round(value)
    : 0;
}

function optionalCount(value: unknown): number | undefined {
  return typeof value === "number" && Number.isFinite(value) && value >= 0
    ? Math.round(value)
    : undefined;
}

/** Rough text estimate at four characters per token. */
export function estimateContextTextTokens(text: string): number {
  return text ? Math.ceil(text.length / 4) : 0;
}

function messageText(item: ContextHistoryItemLike): string {
  const content = item.message?.content;
  if (typeof content === "string") return content;
  if (Array.isArray(content)) {
    return content
      .map((part) => (part && part.type === "text" ? part.text : ""))
      .join("");
  }
  return "";
}

/** Estimate the conversation tokens of a history slice. */
export function estimateContextHistoryTokens(
  history: readonly ContextHistoryItemLike[],
): number {
  let tokens = 0;
  for (const item of history) {
    tokens += estimateContextTextTokens(messageText(item));
    for (const contextItem of item.contextItems ?? []) {
      tokens += estimateContextTextTokens(contextItem.content ?? "");
    }
    for (const state of item.toolCallStates ?? []) {
      tokens += estimateContextTextTokens(
        state.toolCall?.function?.arguments ?? "",
      );
      for (const output of state.output ?? []) {
        tokens += estimateContextTextTokens(output.content ?? "");
      }
    }
    if (item.conversationSummary) {
      const content = messageText(item);
      if (!content.includes(item.conversationSummary)) {
        tokens += estimateContextTextTokens(item.conversationSummary);
      }
    }
  }
  return tokens;
}

/** Build the normalized report from raw part counts. */
export function buildContextUsage(input: ContextUsageInput): ContextUsage {
  const contextWindow = count(input.contextWindow);
  const systemPrompt = count(input.systemPrompt);
  const tools = count(input.tools);
  const mcp = count(input.mcp);
  const skills = count(input.skills);
  const conversation = count(input.conversation);
  const used = systemPrompt + tools + mcp + skills + conversation;
  const remaining = Math.max(0, contextWindow - used);
  const usedPercent =
    contextWindow > 0 ? Math.min(100, (used / contextWindow) * 100) : 0;
  const remainingPercent =
    contextWindow > 0 ? Math.min(100, (remaining / contextWindow) * 100) : 0;
  const cacheReadTokens = optionalCount(input.cacheReadTokens);
  const cacheWriteTokens = optionalCount(input.cacheWriteTokens);
  const cacheHitRate =
    cacheReadTokens !== undefined &&
    input.measuredPromptTokens !== undefined &&
    input.measuredPromptTokens > 0
      ? cacheReadTokens / input.measuredPromptTokens
      : undefined;
  const measuredPromptTokens = optionalCount(input.measuredPromptTokens);
  const completionTokens = optionalCount(input.completionTokens);

  return {
    contextWindow,
    systemPrompt,
    tools,
    mcp,
    skills,
    conversation,
    messageCount: count(input.messageCount),
    used,
    remaining,
    usedPercent,
    remainingPercent,
    ...(measuredPromptTokens === undefined ? {} : { measuredPromptTokens }),
    ...(completionTokens === undefined ? {} : { completionTokens }),
    ...(cacheReadTokens === undefined ? {} : { cacheReadTokens }),
    ...(cacheWriteTokens === undefined ? {} : { cacheWriteTokens }),
    ...(cacheHitRate === undefined ? {} : { cacheHitRate }),
  };
}

/** Latest provider usage in a history slice, or undefined when none exists. */
export function latestContextUsage(history: readonly ContextHistoryItemLike[]):
  | {
      promptTokens: number;
      completionTokens: number;
      cacheReadTokens?: number;
      cacheWriteTokens?: number;
    }
  | undefined {
  for (let index = history.length - 1; index >= 0; index--) {
    const item = history[index];
    if (item.conversationSummary) break;
    const usage = item.message?.usage;
    if (item.message?.role !== "assistant" || !usage) continue;
    const promptTokens = count(usage.promptTokens);
    if (promptTokens <= 0) continue;
    return {
      promptTokens,
      completionTokens: count(usage.completionTokens),
      ...(usage.promptTokensDetails?.cachedTokens === undefined
        ? {}
        : { cacheReadTokens: count(usage.promptTokensDetails.cachedTokens) }),
      ...(usage.promptTokensDetails?.cacheWriteTokens === undefined
        ? {}
        : {
            cacheWriteTokens: count(usage.promptTokensDetails.cacheWriteTokens),
          }),
    };
  }
  return undefined;
}

/**
 * Build a report from a history slice and an optional window. Used when no
 * last-request snapshot exists (a resumed session, the first turn before any
 * response); a snapshot from a real request wins over this estimate.
 */
export function contextUsageFromHistory(input: {
  history: readonly ContextHistoryItemLike[];
  contextWindow?: number;
  systemPrompt?: number;
  tools?: number;
  messageCount?: number;
}): ContextUsage {
  const latest = latestContextUsage(input.history);
  return buildContextUsage({
    contextWindow: input.contextWindow,
    systemPrompt: input.systemPrompt,
    tools: input.tools,
    conversation: estimateContextHistoryTokens(input.history),
    messageCount: input.messageCount ?? input.history.length,
    measuredPromptTokens: latest?.promptTokens,
    completionTokens: latest?.completionTokens,
    cacheReadTokens: latest?.cacheReadTokens,
    cacheWriteTokens: latest?.cacheWriteTokens,
  });
}
