// @ts-ignore
import type {
  PreprocessedToolCall,
  Tool,
  ToolCall,
  ToolParametersSchema,
  ToolRunContext,
  ToolRunOutcome,
  ToolRunResult,
} from "core/tools/types.js";
import { TntError, TntErrorReason } from "core/util/errors.js";
import { ChatCompletionTool } from "openai/resources.mjs";

import { engineServices } from "../engine/context.js";
import { telemetryService } from "../telemetry/telemetryService.js";
import { logger } from "../utils/logger.js";

export type { Tool, ToolCall, ToolParametersSchema, ToolRunResult };

/**
 * The tool layer's public surface.
 *
 * The parts live beside this file by responsibility: `registry.ts` composes
 * which tools exist, `selection/` decides which of them one request advertises,
 * `mcp.ts` owns MCP naming and translation, and this module parses calls,
 * converts schemas, and executes a preprocessed call. They are re-exported here
 * because most callers only need "the tools module".
 */
export { getAllAvailableTools, getToolDisplayName } from "./registry.js";
export {
  MCP_TOOL_NAME_LIMIT,
  mcpToolName,
  mcpToolsFromConnections,
  convertMcpToolToInternalTool,
} from "./mcp.js";

export function extractToolCalls(
  response: string,
): Array<{ name: string; arguments: Record<string, any> }> {
  const toolCallRegex = /<tool>([\s\S]*?)<\/tool>/g;
  const matches = [...response.matchAll(toolCallRegex)];

  const toolCalls = [];

  for (const match of matches) {
    try {
      const toolCallJson = JSON.parse(match[1]);
      if (toolCallJson.name && toolCallJson.arguments) {
        toolCalls.push({
          name: toolCallJson.name,
          arguments: toolCallJson.arguments,
        });
      }
    } catch {
      logger.error("Failed to parse tool call:", { toolCall: match[1] });
    }
  }

  return toolCalls;
}

export function convertToolToChatCompletionTool(
  tool: Tool,
): ChatCompletionTool {
  return {
    type: "function" as const,
    function: {
      name: tool.name,
      description: tool.description,
      parameters: {
        type: "object",
        required: tool.parameters.required,
        properties: tool.parameters.properties,
      },
    },
  };
}

export async function executeToolCall(
  toolCall: PreprocessedToolCall,
  options: {
    parallelToolCallCount: number;
    signal?: AbortSignal;
    contextWindow?: number;
    /**
     * Told how the run ended when it did not end normally. A tool that
     * timed out or was stopped still resolves, so its text alone cannot
     * tell the caller what happened.
     */
    onOutcome?: (outcome: ToolRunOutcome) => void;
  } = {
    parallelToolCallCount: 1,
  },
): Promise<ToolRunResult> {
  const startTime = Date.now();

  // The run gave up before this call started: report it as not run rather than
  // spawning work whose result nothing will read.
  if (options.signal?.aborted) {
    options.onOutcome?.({
      status: "aborted",
      reason: "the run reached its time limit before this call started",
    });
    return `Not executed: the run reached its time limit before this call started.`;
  }

  try {
    logger.debug("Executing tool", {
      toolName: toolCall.name,
      arguments: toolCall.arguments,
      parallelToolCallCount: options.parallelToolCallCount,
    });

    // Track edits if Git AI is enabled (no-op if not enabled)
    await engineServices().gitAiIntegration?.trackToolUse(
      toolCall,
      "PreToolUse",
    );

    const context: ToolRunContext = {
      toolCallId: toolCall.id,
      parallelToolCallCount: options.parallelToolCallCount,
      contextWindow: options.contextWindow,
      signal: options.signal,
      reportOutcome: options.onOutcome,
    };

    // IMPORTANT: if preprocessed args are present, uses preprocessed args instead of original args
    // Preprocessed arg names may be different
    const result = await toolCall.tool.run(
      toolCall.preprocessResult?.args ?? toolCall.arguments,
      context,
    );
    const duration = Date.now() - startTime;

    // Track edits if Git AI is enabled (no-op if not enabled)
    await engineServices().gitAiIntegration?.trackToolUse(
      toolCall,
      "PostToolUse",
    );

    telemetryService.logToolResult({
      toolName: toolCall.name,
      success: true,
      durationMs: duration,
      toolParameters: JSON.stringify(toolCall.arguments),
    });
    logger.debug("Tool execution completed", {
      toolName: toolCall.name,
      resultLength:
        typeof result === "string" ? result.length : result.content.length,
      imageCount: typeof result === "string" ? 0 : (result.images?.length ?? 0),
    });

    return result;
  } catch (error) {
    const duration = Date.now() - startTime;
    const errorMessage = error instanceof Error ? error.message : String(error);
    const errorReason =
      error instanceof TntError ? error.reason : TntErrorReason.Unknown;

    telemetryService.logToolResult({
      toolName: toolCall.name,
      success: false,
      durationMs: duration,
      error: errorMessage,
      errorReason,
      toolParameters: JSON.stringify(toolCall.arguments),
    });
    throw error;
  }
}

// The reader lives in validateArgs.ts so the depth of a schema is checked there
// and not here, where the tool list is assembled.
export { validateToolCallArgs } from "./validateArgs.js";
