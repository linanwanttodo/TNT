import {
  convertOpenAIToolToGeminiFunction,
  type GeminiToolFunctionDeclaration,
} from "@tnt/openai-adapters";

import { Tool } from "../..";

// Single implementation lives in the adapters package; this path and the
// core Tool-typed name are kept for existing imports.
export {
  mergeConsecutiveGeminiMessages,
  type GeminiChatContent,
  type GeminiChatContentPart,
  type GeminiChatRequestBody,
  type GeminiChatResponse,
  type GeminiChatResponseError,
  type GeminiChatResponseSuccess,
  type GeminiFileDataContentPart,
  type GeminiFunctionCallContentPart,
  type GeminiFunctionResponseContentPart,
  type GeminiGenerationConfig,
  type GeminiInlineDataContentPart,
  type GeminiObjectSchema,
  type GeminiObjectSchemaType,
  type GeminiTextContentPart,
  type GeminiTool,
  type GeminiToolConfig,
  type GeminiToolFunctionDeclaration,
} from "@tnt/openai-adapters";

export function convertToolToGeminiFunction(
  tool: Tool,
): GeminiToolFunctionDeclaration {
  return convertOpenAIToolToGeminiFunction(tool);
}
