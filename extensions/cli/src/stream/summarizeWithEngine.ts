import type { ModelConfig } from "@tnt/config-yaml";
import type { BaseLlmApi } from "@tnt/openai-adapters";

import type { SummarizeHistory } from "../compaction/index.js";
import { engineServices } from "../engine/context.js";
import { resolveRoleModel } from "../services/modelRouting.js";

import { streamChatResponse } from "./streamChatResponse.js";

/**
 * The one place where compaction meets the engine.
 *
 * Compaction used to import this module, and this module imported compaction, so
 * neither could be loaded or tested without the other. The call is handed down
 * from here instead, which is the direction the layers actually run in: the
 * engine knows what a summary request costs, the summarization policy does not.
 */

export const summarizeWithEngine: SummarizeHistory = async (request) => {
  const summarizer = resolveRoleModel(
    "summarize",
    {
      model: request.model as ModelConfig,
      llmApi: request.llmApi,
    },
    () => engineServices().model.getState(),
  );
  const response = await streamChatResponse(
    request.history,
    summarizer.model,
    summarizer.llmApi,
    request.abortController,
    {
      onContent: request.callbacks.onContent,
      onContentComplete: request.callbacks.onContentComplete,
    },
    true,
  );

  // The streamed text has already arrived through the callbacks; a provider that
  // answers in one piece instead is covered by the returned value.
  return typeof response === "string" ? response : "";
};
