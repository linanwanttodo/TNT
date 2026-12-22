import { engineServices } from "../../engine/context.js";
import { firePreToolUse } from "../../hooks/fireHook.js";
import { services } from "../../services/index.js";
import { checkToolPermissionApproval } from "../../stream/permissionFlow.js";
import type { StreamCallbacks } from "../../stream/streamChatResponse.types.js";
import { MARKER_PERMISSION_DENIED } from "../../tools/resultMarkers.js";
import { runTerminalCommandTool } from "../../tools/runTerminalCommand.js";
import type { PreprocessedToolCall } from "../../tools/types.js";
import { getErrorString } from "../../utils/error.js";

export interface ShellModeCallbacks {
  onToolPermissionRequest?: StreamCallbacks["onToolPermissionRequest"];
}

const isPlainObject = (value: unknown): value is Record<string, any> =>
  typeof value === "object" && value !== null && !Array.isArray(value);

export const handleBashModeProcessing = async (
  message: string,
  callbacks?: ShellModeCallbacks,
): Promise<string | null> => {
  // Handle shell mode commands (starting with !)
  if (!message.trimStart().startsWith("!")) {
    return message;
  }

  // Extract the command after the !
  const bashCommand = message.trimStart().slice(1).trim();

  if (!bashCommand) {
    return message; // No command provided, treat as regular message
  }

  // Show tool call immediately, then run asynchronously and populate result
  const toolCallId = `shell-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`;
  const toolCall = {
    id: toolCallId,
    type: "function" as const,
    function: {
      name: "Bash",
      arguments: JSON.stringify({ command: bashCommand }),
    },
  };

  // Add assistant message with tool call immediately
  services.chatHistory.addAssistantMessage("", [toolCall]);
  // Mark as calling for immediate UI feedback
  services.chatHistory.updateToolStatus(toolCallId, "calling");

  // Shell mode is a tool call like any other: it must honor PreToolUse hooks
  // and the active permission rules instead of running the command directly.
  const preprocessedCall: PreprocessedToolCall = {
    id: toolCallId,
    name: "Bash",
    arguments: { command: bashCommand },
    argumentsStr: JSON.stringify({ command: bashCommand }),
    startNotified: true,
    tool: runTerminalCommandTool as PreprocessedToolCall["tool"],
  };

  const preHook = await firePreToolUse(
    preprocessedCall.name,
    preprocessedCall.arguments,
    toolCallId,
  );
  if (preHook.blocked) {
    const blockMessage = preHook.blockReason ?? "Hook blocked Bash";
    services.chatHistory.addToolResult(toolCallId, blockMessage, "canceled");
    return null;
  }

  let effectiveCall: PreprocessedToolCall = preprocessedCall;
  if (isPlainObject(preHook.updatedInput)) {
    effectiveCall = {
      ...preprocessedCall,
      arguments: preHook.updatedInput,
      argumentsStr: JSON.stringify(preHook.updatedInput),
    };
  }

  let permissionResult: Awaited<ReturnType<typeof checkToolPermissionApproval>>;
  try {
    const toolPermissions = engineServices().toolPermissions;
    permissionResult = await checkToolPermissionApproval(
      toolPermissions.getState().permissions,
      effectiveCall,
      callbacks as StreamCallbacks | undefined,
      toolPermissions.isHeadless?.() ?? false,
      {
        hookAllowSkipPrompt: preHook.permissionDecision === "allow",
        hookAskReason:
          preHook.permissionDecision === "ask"
            ? preHook.permissionDecisionReason ||
              "A PreToolUse hook asked you to confirm this call."
            : undefined,
      },
    );
  } catch (error) {
    const errorMessage = `Bash command failed: ${getErrorString(error)}`;
    services.chatHistory.addToolResult(toolCallId, errorMessage, "errored");
    return null;
  }

  if (!permissionResult.approved) {
    const deniedMessage =
      permissionResult.message ??
      (permissionResult.denialReason === "policy"
        ? "Command blocked by security policy"
        : MARKER_PERMISSION_DENIED);
    services.chatHistory.addToolResult(toolCallId, deniedMessage, "canceled");
    return null;
  }

  if (isPlainObject(permissionResult.updatedArguments)) {
    effectiveCall = {
      ...effectiveCall,
      arguments: permissionResult.updatedArguments,
      argumentsStr: JSON.stringify(permissionResult.updatedArguments),
    };
  }

  const finalArgs = isPlainObject(effectiveCall.arguments)
    ? effectiveCall.arguments
    : { command: bashCommand };

  // Execute the approved command asynchronously - don't block UI
  void runTerminalCommandTool
    .run(finalArgs, { toolCallId, parallelToolCallCount: 1 })
    .then((result) => {
      const content = typeof result === "string" ? result : result.content;
      services.chatHistory.addToolResult(toolCallId, content, "done");
    })
    .catch((error) => {
      const errorMessage = `Bash command failed: ${getErrorString(error)}`;
      services.chatHistory.addToolResult(toolCallId, errorMessage, "errored");
    });

  return null; // Processed, no further message handling needed
};
