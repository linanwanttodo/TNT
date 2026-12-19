import type { ChatHistoryItem } from "core";

/**
 * How full the context window is, as a fraction, or undefined when there is
 * no window to measure against.
 *
 * The anchor is the provider's own count: the latest assistant usage in the
 * effective history reports the prompt tokens of the request that produced
 * it. What that request did not carry - the assistant's own completion and
 * everything appended since (tool results, the next user message) - is
 * estimated from text length, the same measured-plus-tail shape the CLI's
 * readout uses. History before the latest compaction summary no longer
 * reaches the model, so it neither anchors nor counts.
 *
 * With no usage anywhere (a provider that reports none, or a history that
 * was just compacted) the whole effective history is estimated. That
 * undercounts the system prompt and tool definitions the host adds, so it
 * is a floor, not a measurement - but it moves when the history does,
 * which is what the ring is for.
 */
export function computeContextPercentage(
  history: readonly ChatHistoryItem[],
  contextLength: number | undefined,
): number | undefined {
  if (!contextLength || !Number.isFinite(contextLength) || contextLength <= 0) {
    return undefined;
  }
  const effective = effectiveHistory(history);
  if (effective.length === 0) {
    return 0;
  }

  for (let i = effective.length - 1; i >= 0; i--) {
    const message = effective[i].message;
    const usage = message.role === "assistant" ? message.usage : undefined;
    const promptTokens = Number(usage?.promptTokens);
    if (usage && Number.isFinite(promptTokens) && promptTokens > 0) {
      const completionTokens = Number(usage.completionTokens) || 0;
      const tailTokens = estimateHistoryTokens(effective.slice(i + 1));
      return clampFraction(
        (promptTokens + completionTokens + tailTokens) / contextLength,
      );
    }
  }

  return clampFraction(estimateHistoryTokens(effective) / contextLength);
}

/** The slice of history the next request actually carries. */
function effectiveHistory(
  history: readonly ChatHistoryItem[],
): ChatHistoryItem[] {
  for (let i = history.length - 1; i >= 0; i--) {
    if (history[i].conversationSummary) {
      const system =
        history[0]?.message.role === "system" && i > 0 ? [history[0]] : [];
      return [...system, ...history.slice(i)];
    }
  }
  return [...history];
}

function clampFraction(value: number): number {
  return Math.max(0, Math.min(1, value));
}

/** Rough text estimate: four characters per token, per item. */
export function estimateHistoryTokens(
  history: readonly ChatHistoryItem[],
): number {
  let tokens = 0;
  for (const item of history) {
    tokens += estimateTextTokens(messageText(item));
    for (const contextItem of item.contextItems ?? []) {
      tokens += estimateTextTokens(contextItem.content ?? "");
    }
    for (const state of item.toolCallStates ?? []) {
      tokens += estimateTextTokens(state.toolCall.function.arguments ?? "");
      for (const output of state.output ?? []) {
        tokens += estimateTextTokens(output.content ?? "");
      }
    }
    if (item.conversationSummary) {
      // The summary is what reaches the model; the message content of the
      // checkpoint item is the same text, so count it once via the summary
      // only when the content does not already carry it.
      const content = messageText(item);
      if (!content.includes(item.conversationSummary)) {
        tokens += estimateTextTokens(item.conversationSummary);
      }
    }
  }
  return tokens;
}

function messageText(item: ChatHistoryItem): string {
  const content = item.message.content;
  if (typeof content === "string") {
    return content;
  }
  if (Array.isArray(content)) {
    return content
      .map((part) =>
        part.type === "text" ? part.text : part.type === "imageUrl" ? "" : "",
      )
      .join("");
  }
  return "";
}

function estimateTextTokens(text: string): number {
  return text ? Math.ceil(text.length / 4) : 0;
}
