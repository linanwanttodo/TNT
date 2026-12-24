import { ModelConfig } from "@tnt/config-yaml";
import type { ChatHistoryItem } from "../index.js";
import {
  DEFAULT_CONTEXT_LENGTH,
  DEFAULT_OLLAMA_CONTEXT_LENGTH,
  resolveModelCapabilities,
} from "../llm/constants.js";
import { getAdjustedTokenCountFromModel } from "../llm/getAdjustedTokenCount.js";
import { calculateMaxOutputTokens } from "../util/contextPolicy.js";
import { logger } from "../util/log.js";
import { encode } from "gpt-tokenizer";
import type { ChatCompletionTool } from "openai/resources";

// One unknown-model window everywhere (core, pruning, CLI): the shared
// default from the model catalogue package, re-exported for callers that
// already import it from here.
export { DEFAULT_CONTEXT_LENGTH, DEFAULT_OLLAMA_CONTEXT_LENGTH };

/** Settings-level unknown-window defaults (see config/settings). */
export interface ModelCapabilityDefaults {
  /** Global context window override; undefined keeps metadata. */
  contextWindow?: number;
  defaultContextLength?: number;
  ollamaContextLength?: number;
}

let warnedOllamaFallback = false;

/**
 * Settings-level defaults registered by config/settings when it loads.
 * A setter rather than an import: settings pulls in the permission
 * loaders, and the tokenizer sits under half the engine - importing
 * settings here would drag that graph into every token count.
 */
let registeredDefaults: ModelCapabilityDefaults = {};

export function setModelCapabilityDefaults(
  defaults: ModelCapabilityDefaults,
): void {
  registeredDefaults = { ...defaults };
}

function capabilitiesFor(
  model: ModelConfig,
  defaults: ModelCapabilityDefaults = {},
) {
  // The schema accepts `contextLength`/`maxTokens` at the model level as
  // well as inside `defaultCompletionOptions`; the model-level value is
  // the user's explicit declaration and wins, then the nested one, then
  // the catalogue, then the shared unknown-model defaults. An unknown
  // model is never an error and never silently crippled: both numbers
  // are configurable per model and in settings.
  const declaredContext =
    model.contextLength ?? model.defaultCompletionOptions?.contextLength;
  const declaredContextLength =
    typeof declaredContext === "number" &&
    Number.isFinite(declaredContext) &&
    declaredContext > 0
      ? declaredContext
      : undefined;
  const globalContextWindow =
    defaults.contextWindow ?? registeredDefaults.contextWindow;
  return resolveModelCapabilities({
    provider: model.provider,
    model: model.model,
    contextLength: declaredContextLength ?? globalContextWindow,
    maxTokens: model.maxTokens ?? model.defaultCompletionOptions?.maxTokens,
    defaultContextLength:
      defaults.defaultContextLength ?? registeredDefaults.defaultContextLength,
    ollamaContextLength:
      defaults.ollamaContextLength ?? registeredDefaults.ollamaContextLength,
  });
}

/**
 * Get the context length limit for a model
 * @param modelName The model name
 * @returns The context length limit in tokens
 */
export function getModelContextLimit(
  model: ModelConfig,
  defaults: ModelCapabilityDefaults = {},
): number {
  const capabilities = capabilitiesFor(model, defaults);
  if (
    model.provider === "ollama" &&
    !capabilities.contextLengthKnown &&
    !warnedOllamaFallback
  ) {
    warnedOllamaFallback = true;
    logger.warn(
      `Ollama context window is unknown (the /api/show probe found nothing); assuming ${capabilities.contextLength}. Set contextLength in config.yaml to override.`,
    );
  }
  return capabilities.contextLength;
}

/**
 * The model's output cap: the user's `maxTokens`, then the catalogue cap
 * as declared (DeepSeek 384K, not a 64k slice of it), then a
 * window-scaled default for an unknown model.
 */
export function getModelMaxTokens(
  model: ModelConfig,
  defaults: ModelCapabilityDefaults = {},
): number {
  return capabilitiesFor(model, defaults).maxOutputTokens;
}

/**
 * Count tokens in message content (string or multimodal array)
 */
function countContentTokens(
  content: string | any[],
  model: ModelConfig,
): number {
  if (typeof content === "string") {
    const count = encode(content).length;
    return getAdjustedTokenCountFromModel(count, model.model ?? "");
  }

  if (Array.isArray(content)) {
    let tokenCount = 0;
    for (const part of content) {
      if (part.type === "text" && part.text) {
        tokenCount += encode(part.text).length;
      }
      if (part.type === "imageUrl") {
        tokenCount += 1024; // Rough estimate for image tokens
      }
      if (part.type === "attachment" && part.attachment?.kind === "image") {
        tokenCount += 1024; // Same estimate as an inline image
      }
      if (part.type === "audio") {
        tokenCount += 1024; // Rough estimate for audio tokens
      }
    }
    return getAdjustedTokenCountFromModel(tokenCount, model.model ?? "");
  }

  return 0;
}

/**
 * Count tokens in a single tool call function
 */
function countToolCallFunctionTokens(
  toolCallFunction: { name?: string; arguments?: string } | undefined,
): number {
  if (!toolCallFunction) {
    return 0;
  }

  let tokenCount = 0;
  tokenCount += encode(toolCallFunction.name ?? "").length + 10; // Function name and structure overhead
  tokenCount += encode(toolCallFunction.arguments ?? "").length; // Arguments
  return tokenCount;
}

/**
 * Count tokens in tool call outputs
 */
function countToolOutputTokens(
  output: Array<{ content?: string; name?: string }> | undefined,
): number {
  if (!output) {
    return 0;
  }

  let tokenCount = 0;
  for (const item of output) {
    if (item.content) {
      tokenCount += encode(item.content).length;
    }
    // Note: item.name is not sent to the model, only used for internal tracking
    tokenCount += 5; // Output structure overhead
  }
  return tokenCount;
}

/**
 * Estimate the token count for a single ChatHistoryItem
 * @param historyItem The ChatHistoryItem to count tokens for
 * @returns The estimated token count
 */
export function countChatHistoryItemTokens(
  historyItem: ChatHistoryItem,
  model: ModelConfig,
): number {
  try {
    let tokenCount = 0;

    const message = historyItem.message;

    // Count tokens in content
    tokenCount += countContentTokens(message.content, model);

    // Add tokens for role (roughly 1-2 tokens)
    tokenCount += 2;

    // Add tokens for tool calls if present
    // Skip if toolCallStates exists to avoid double-counting (toolCallStates includes the tool calls)
    if (
      "toolCalls" in message &&
      message.toolCalls &&
      !historyItem.toolCallStates
    ) {
      for (const toolCall of message.toolCalls) {
        tokenCount += countToolCallFunctionTokens(toolCall.function);
      }
    }

    // Add tokens for tool call results
    if (message.role === "tool" && "content" in message) {
      tokenCount += 5; // Tool message structure overhead
    }

    // Add tokens for context items
    for (const contextItem of historyItem.contextItems) {
      tokenCount += encode(contextItem.content).length;
      tokenCount += encode(contextItem.name).length;
      tokenCount += 5; // Context item structure overhead
    }

    // Add tokens for tool call states (tool results/outputs)
    if (historyItem.toolCallStates) {
      for (const toolState of historyItem.toolCallStates) {
        // Count tokens in tool call function (name + arguments)
        tokenCount += countToolCallFunctionTokens(toolState.toolCall?.function);
        // Count tokens in tool outputs (can be very large - thousands of tokens)
        tokenCount += countToolOutputTokens(toolState.output);
      }
    }

    return tokenCount;
  } catch (error) {
    logger.error("Error counting tokens for history item", error);
    // Return a rough estimate based on character count
    const message = historyItem.message;
    const content =
      typeof message.content === "string"
        ? message.content
        : JSON.stringify(message.content);
    // Add rough estimate for context items
    const contextContent = historyItem.contextItems
      .map((item) => item.content + item.name)
      .join("");
    return Math.ceil((content.length + contextContent.length) / 4); // Rough estimate: 4 chars per token
  }
}

/**
 * Estimate the total token count for a chat history
 * @param chatHistory The chat history to count tokens for
 * @returns The estimated total token count
 */
export function countChatHistoryTokens(
  chatHistory: ChatHistoryItem[],
  model: ModelConfig,
): number {
  let totalTokens = 0;

  for (const historyItem of chatHistory) {
    totalTokens += countChatHistoryItemTokens(historyItem, model);
  }

  // Add some overhead for message structure (roughly 3 tokens per message)
  totalTokens += chatHistory.length * 3;

  return totalTokens;
}

/**
 * Calculate the percentage of context used
 * @param tokenCount Current token count
 * @param modelName The model name
 * @returns The percentage of context used (0-100)
 */
export function calculateContextUsagePercentage(
  tokenCount: number,
  model: ModelConfig,
): number {
  const limit = getModelContextLimit(model);
  return Math.min(100, Math.round((tokenCount / limit) * 100));
}

/**
 * Count tokens for a single parameter field in a tool definition.
 * @param fields The field definition object
 * @returns Token count for this field
 */
function countParameterFieldTokens(
  fields: Record<string, unknown> | undefined,
): number {
  if (!fields) {
    return 0;
  }

  let tokens = 0;
  const fieldType = fields["type"];
  const fieldDesc = fields["description"];
  const fieldEnum = fields["enum"];

  if (fieldType && typeof fieldType === "string") {
    tokens += 2; // Structure overhead for type
    tokens += encode(fieldType).length;
  }

  if (fieldDesc && typeof fieldDesc === "string") {
    tokens += 2; // Structure overhead for description
    tokens += encode(fieldDesc).length;
  }

  if (fieldEnum && Array.isArray(fieldEnum) && fieldEnum.length > 0) {
    tokens -= 3;
    for (const e of fieldEnum) {
      tokens += 3;
      tokens += typeof e === "string" ? encode(e).length : 5;
    }
  }

  return tokens;
}

/**
 * Count tokens for a single tool's function definition.
 * @param tool The ChatCompletionTool to count
 * @returns Token count for this tool
 */
function countSingleToolTokens(tool: ChatCompletionTool): number {
  if (!("function" in tool) || !tool.function) {
    return 0;
  }
  const fn = tool.function as {
    name?: string;
    description?: string;
    parameters?: unknown;
  };
  let tokens = encode(fn.name ?? "").length;

  if (fn.description) {
    tokens += encode(fn.description).length;
  }

  const params = fn.parameters as
    { properties?: Record<string, unknown> } | undefined;
  const props = params?.properties;

  if (props) {
    for (const key in props) {
      tokens += encode(key).length;
      tokens += countParameterFieldTokens(
        props[key] as Record<string, unknown> | undefined,
      );
    }
  }

  return tokens;
}

/**
 * Count tokens for tool definitions sent to the API.
 * Based on OpenAI's token counting for function calling.
 * @see https://community.openai.com/t/how-to-calculate-the-tokens-when-using-function-call/266573/10
 * @param tools Array of ChatCompletionTool objects
 * @returns Estimated token count for all tool definitions
 */
export function countToolDefinitionTokens(tools: ChatCompletionTool[]): number {
  if (!tools || tools.length === 0) {
    return 0;
  }

  // Base overhead for the tools array structure
  let numTokens = 12;

  for (const tool of tools) {
    numTokens += countSingleToolTokens(tool);
  }

  // Additional overhead for the tools wrapper
  return numTokens + 12;
}

/**
 * Parameters for calculating total input tokens including all components
 */
export interface TotalInputTokenParams {
  chatHistory: ChatHistoryItem[];
  model: ModelConfig;
  systemMessage?: string;
  tools?: ChatCompletionTool[];
}

/**
 * Calculate total input tokens including chat history, system message, and tool definitions.
 * This provides a complete picture of tokens that will be sent to the API.
 * @param params Object containing chatHistory, optional systemMessage, optional tools, and optional modelName
 * @returns Total estimated input token count
 */
export function countTotalInputTokens(params: TotalInputTokenParams): number {
  const { chatHistory, systemMessage, tools } = params;

  let totalTokens = countChatHistoryTokens(chatHistory, params.model);

  // Add system message tokens if provided and not already in history
  if (systemMessage) {
    const hasSystemInHistory = chatHistory.some(
      (item) => item.message.role === "system",
    );
    if (!hasSystemInHistory) {
      totalTokens += encode(systemMessage).length;
      totalTokens += 4; // Message structure overhead (role + formatting)
    }
  }

  // Add tool definition tokens
  if (tools && tools.length > 0) {
    totalTokens += countToolDefinitionTokens(tools);
  }

  return totalTokens;
}

/**
 * Parameters for context length validation
 */
export interface ValidateContextLengthParams {
  chatHistory: ChatHistoryItem[];
  model: ModelConfig;
  safetyBuffer?: number;
  systemMessage?: string;
  tools?: ChatCompletionTool[];
}

/**
 * Validates that the input tokens + max_tokens don't exceed context limit.
 * Accounts for system message and tool definitions in the calculation.
 * @param params Object containing chatHistory, model, optional safetyBuffer, systemMessage, and tools
 * @returns Validation result with error details if invalid
 */
export function validateContextLength(params: ValidateContextLengthParams): {
  isValid: boolean;
  error?: string;
  inputTokens?: number;
  contextLimit?: number;
  maxTokens: number;
} {
  const { chatHistory, model, safetyBuffer = 0, systemMessage, tools } = params;

  const inputTokens = countTotalInputTokens({
    chatHistory,
    systemMessage,
    tools,
    model,
  });
  const contextLimit = getModelContextLimit(model);
  const configuredMaxTokens = getModelMaxTokens(model);
  const reservedForOutput = calculateMaxOutputTokens(
    contextLimit,
    inputTokens,
    configuredMaxTokens,
    Math.max(safetyBuffer, 64),
  );
  const totalRequired = inputTokens + reservedForOutput + safetyBuffer;

  if (reservedForOutput <= 0 || totalRequired > contextLimit) {
    return {
      isValid: false,
      error:
        reservedForOutput <= 0
          ? "No output capacity remains after reserving context headroom"
          : `Context length exceeded: input (${inputTokens.toLocaleString()}) + max_tokens (${reservedForOutput.toLocaleString()})${safetyBuffer > 0 ? ` + buffer (${safetyBuffer})` : ""} = ${totalRequired.toLocaleString()} > context_limit (${contextLimit.toLocaleString()})`,
      inputTokens,
      contextLimit,
      maxTokens: reservedForOutput,
    };
  }

  return {
    isValid: true,
    inputTokens,
    contextLimit,
    maxTokens: reservedForOutput,
  };
}
