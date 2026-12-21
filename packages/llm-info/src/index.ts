import { Anthropic } from "./providers/anthropic.js";
import { Azure } from "./providers/azure.js";
import { Bedrock } from "./providers/bedrock.js";
import { Cohere } from "./providers/cohere.js";
import { CometAPI } from "./providers/cometapi.js";
import { DeepSeek } from "./providers/deepseek.js";
import { Gemini } from "./providers/gemini.js";
import { Inception } from "./providers/inception.js";
import { MiniMax } from "./providers/minimax.js";
import { Moonshot } from "./providers/moonshot.js";
import { Mistral } from "./providers/mistral.js";
import { Ollama } from "./providers/ollama.js";
import { OpenAi } from "./providers/openai.js";
import { Vllm } from "./providers/vllm.js";
import { Voyage } from "./providers/voyage.js";
import { xAI } from "./providers/xAI.js";
import { zAI } from "./providers/zai.js";
import { LlmInfoWithProvider, ModelProvider, UseCase } from "./types.js";

export const allModelProviders: ModelProvider[] = [
  OpenAi,
  Gemini,
  Anthropic,
  Mistral,
  Voyage,
  Azure,
  Ollama,
  Vllm,
  Bedrock,
  Cohere,
  CometAPI,
  Inception,
  MiniMax,
  DeepSeek,
  Moonshot,
  xAI,
  zAI,
];

export const allLlms: LlmInfoWithProvider[] = allModelProviders.flatMap(
  (provider) =>
    provider.models.map((model) => ({ ...model, provider: provider.id })),
);

export function findLlmInfo(
  model: string,
  preferProviderId?: string,
): LlmInfoWithProvider | undefined {
  if (preferProviderId) {
    const provider = allModelProviders.find((p) => p.id === preferProviderId);
    const info = provider?.models.find((llm) =>
      llm.regex ? llm.regex.test(model) : llm.model === model,
    );
    if (info) {
      return {
        ...info,
        provider: preferProviderId,
      };
    }
  }
  return allLlms.find((llm) =>
    llm.regex ? llm.regex.test(model) : llm.model === model,
  );
}

export function getAllRecommendedFor(useCase: UseCase): LlmInfoWithProvider[] {
  return allLlms.filter((llm) => llm.recommendedFor?.includes(useCase));
}

/**
 * The window assumed for a model nobody declared: neither the user's
 * config nor this catalogue. One number, shared by every layer, so an
 * unknown model plans against the same budget in the IDE, the CLI and
 * the pruning code instead of three different guesses. It is a planning
 * default, never a limit: a configured `contextLength` always wins.
 */
export const DEFAULT_CONTEXT_LENGTH = 200_000;

/**
 * The floor a local Ollama model is assumed to run with when neither the
 * config nor the server's probe produced a window. The generic default
 * would have an 8k-window local model planning prompts far over budget.
 * Configurable per model (`contextLength`) and per settings
 * (`context.ollamaContextLength`).
 */
export const DEFAULT_OLLAMA_CONTEXT_LENGTH = 8192;

/** The output assumed for an unknown model, before the window is known. */
export const DEFAULT_MAX_OUTPUT_TOKENS = 128_000;

/**
 * The output budget assumed for a model with no declared cap: half the
 * window, at most 128k. Generous enough that a long answer is not cut
 * off by a guessed 4k/64k ceiling, bounded enough that the reserve does
 * not swallow the whole window. A configured `maxTokens` always wins,
 * and a declared catalogue cap is used as-is.
 */
export function defaultMaxOutputTokens(contextLength: number): number {
  if (!Number.isFinite(contextLength) || contextLength <= 0) {
    return DEFAULT_MAX_OUTPUT_TOKENS;
  }
  return Math.max(
    1024,
    Math.min(Math.floor(contextLength / 2), DEFAULT_MAX_OUTPUT_TOKENS),
  );
}

export interface ModelCapabilityInput {
  provider?: string;
  model?: string;
  /** The user's configured window; wins over the catalogue. */
  contextLength?: number;
  /** The user's configured output cap; wins over the catalogue. */
  maxTokens?: number;
  /** Settings-level unknown-window defaults, below the user's model config. */
  defaultContextLength?: number;
  ollamaContextLength?: number;
}

export interface ModelCapabilities {
  contextLength: number;
  maxOutputTokens: number;
  /** Whether the window came from the user or the catalogue. */
  contextLengthKnown: boolean;
  /** Whether the output cap came from the user or the catalogue. */
  maxOutputTokensKnown: boolean;
}

function positive(value: number | undefined): number | undefined {
  return value !== undefined && Number.isFinite(value) && value > 0
    ? value
    : undefined;
}

/**
 * Resolves a model's window and output cap with one precedence
 * everywhere: the user's model config, then this catalogue, then a
 * settings default, then the shared unknown-model default. An unknown
 * model is never an error and never silently crippled; every number
 * here can be overridden in the model config.
 */
export function resolveModelCapabilities(
  input: ModelCapabilityInput,
): ModelCapabilities {
  const info = input.model
    ? findLlmInfo(input.model, input.provider)
    : undefined;
  const userContext = positive(input.contextLength);
  const catalogueContext = positive(info?.contextLength);
  const contextLength =
    userContext ??
    catalogueContext ??
    (input.provider === "ollama"
      ? (positive(input.ollamaContextLength) ?? DEFAULT_OLLAMA_CONTEXT_LENGTH)
      : (positive(input.defaultContextLength) ?? DEFAULT_CONTEXT_LENGTH));

  const userMax = positive(input.maxTokens);
  const catalogueMax = positive(info?.maxCompletionTokens);
  const maxOutputTokens =
    userMax ?? catalogueMax ?? defaultMaxOutputTokens(contextLength);

  return {
    contextLength,
    maxOutputTokens,
    contextLengthKnown:
      userContext !== undefined || catalogueContext !== undefined,
    maxOutputTokensKnown: userMax !== undefined || catalogueMax !== undefined,
  };
}
