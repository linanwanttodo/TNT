import {
  DEFAULT_CONTEXT_LENGTH,
  DEFAULT_OLLAMA_CONTEXT_LENGTH,
  defaultMaxOutputTokens,
  resolveModelCapabilities,
} from "@tnt/llm-info";

/**
 * The fallback output reserve for call sites that have no model window to
 * scale with (autocomplete, edit). A chat model's own cap comes from
 * `resolveModelCapabilities`: the user's `maxTokens`, the catalogue cap,
 * or `defaultMaxOutputTokens(window)` for an unknown model - never this
 * small constant.
 */
const DEFAULT_MAX_TOKENS = 4096;
const DEFAULT_TEMPERATURE = 0.5;
/**
 * Pruning plans against the same unknown-model window as everything
 * else. This used to be a third, smaller guess (128k against the CLI's
 * 200k and the core's 32k), so the same unknown model was budgeted
 * three ways in one request.
 */
const DEFAULT_PRUNING_LENGTH = DEFAULT_CONTEXT_LENGTH;

/**
 * Thinking budgets per effort level, for providers whose thinking API takes a
 * token budget (Anthropic-style) rather than an effort string. A fixed small
 * default truncates the model mid-thought, so an unset budget scales with the
 * requested depth instead.
 */
const THINKING_BUDGETS_BY_EFFORT: Record<string, number> = {
  minimal: 1024,
  low: 2048,
  medium: 8192,
  high: 16384,
  xhigh: 32768,
  max: 65536,
};

function thinkingBudgetForEffort(effort?: string): number {
  return THINKING_BUDGETS_BY_EFFORT[effort ?? ""] ?? 16384;
}

const DEFAULT_ARGS = {
  maxTokens: DEFAULT_MAX_TOKENS,
  temperature: DEFAULT_TEMPERATURE,
};

const PROXY_URL = "http://localhost:65433";

const DEFAULT_MAX_CHUNK_SIZE = 500; // 512 - buffer for safety (in case of differing tokenizers)
const DEFAULT_MAX_BATCH_SIZE = 64;

export enum LLMConfigurationStatuses {
  VALID = "valid",
  // Sentinel for "no API key configured". Consumers only compare enum member
  // identity (e.g. getConfigurationStatus() results), never this literal value.
  MISSING_API_KEY = "",
  MISSING_ENV_SECRET = "missing-env-secret",
}

export enum NEXT_EDIT_MODELS {
  MERCURY_CODER = "mercury-coder",
  INSTINCT = "instinct",
}

export {
  DEFAULT_ARGS,
  DEFAULT_CONTEXT_LENGTH,
  DEFAULT_OLLAMA_CONTEXT_LENGTH,
  defaultMaxOutputTokens,
  resolveModelCapabilities,
  DEFAULT_MAX_BATCH_SIZE,
  DEFAULT_MAX_CHUNK_SIZE,
  DEFAULT_MAX_TOKENS,
  DEFAULT_PRUNING_LENGTH,
  thinkingBudgetForEffort,
  PROXY_URL,
};
