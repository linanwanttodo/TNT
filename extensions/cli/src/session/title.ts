import type { ModelConfig } from "@tnt/config-yaml";
import type { BaseLlmApi } from "@tnt/openai-adapters";
import type { ChatHistoryItem, Session } from "core/index.js";
import { ChatDescriber } from "core/util/chatDescriber.js";
import { logger } from "core/util/log.js";

import { DEFAULT_SESSION_TITLE } from "core/config/constants.js";
import { engineServices } from "../engine/context.js";
import { splitServedPrompt } from "core/utils/promptNotes.js";

import { updateSessionTitle } from "core/session/index.js";

/**
 * Name an untitled session from its first assistant response.
 *
 * Every surface used to carry its own copy of this: the TUI called the
 * describer, headless called it again, serve added a fallback to the user's
 * own words, and ACP had no title at all. The engine owns the one implementation
 * so the same conversation is named the same way wherever it runs.
 */
export async function generateSessionTitle(
  assistantResponse: string,
  llmApi: BaseLlmApi | undefined,
  model: unknown,
  currentSessionTitle?: string,
  fallbackText?: string,
): Promise<string | undefined> {
  if (currentSessionTitle && currentSessionTitle !== DEFAULT_SESSION_TITLE) {
    return undefined;
  }

  let generated: string | undefined;
  if (assistantResponse && llmApi && model) {
    try {
      const { resolveRoleModel } =
        await import("core/services/modelRouting.js");
      const routed = resolveRoleModel(
        "title",
        { model: model as ModelConfig, llmApi },
        () => engineServices().model.getState(),
      );
      generated = await ChatDescriber.describeWithBaseLlmApi(
        routed.llmApi,
        routed.model,
        assistantResponse,
      );
    } catch (error) {
      // A describer failure never fails the turn; the fallback still names it.
      logger.debug("Session title generation failed", { error });
    }
  }

  if (!generated || !generated.trim()) {
    generated = oneLineTitle(fallbackText);
  }
  return generated;
}

/** Update the session title when the describer and the fallback both have one. */
export async function titleSessionIfUntitled(options: {
  session: Session;
  assistantResponse: string;
  llmApi?: BaseLlmApi;
  model?: unknown;
  fallbackText?: string;
}): Promise<string | undefined> {
  if (!options.assistantResponse || !options.assistantResponse.trim()) {
    return undefined;
  }
  const generated = await generateSessionTitle(
    options.assistantResponse,
    options.llmApi,
    options.model,
    options.session.title,
    options.fallbackText ?? firstUserText(options.session.history),
  );
  if (generated) {
    updateSessionTitle(generated);
  }
  return generated;
}

/** The session's first prompt as a title candidate, without hook notes. */
export function firstUserText(history: ChatHistoryItem[]): string | undefined {
  for (const item of history) {
    if (item.hidden || item.message.role !== "user") continue;
    const content = item.message.content;
    const text =
      typeof content === "string"
        ? content
        : Array.isArray(content)
          ? content
              .map((part) =>
                typeof part === "string"
                  ? part
                  : ((part as { text?: string }).text ?? ""),
              )
              .join(" ")
          : "";
    const served = splitServedPrompt(text).userText.trim();
    if (served) return served.replace(/\s+/g, " ");
  }
  return undefined;
}

function oneLineTitle(text: string | undefined): string | undefined {
  const trimmed = text?.replace(/\s+/g, " ").trim();
  if (!trimmed) return undefined;
  return trimmed.length > 60 ? `${trimmed.slice(0, 57)}...` : trimmed;
}
