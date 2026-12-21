import * as path from "node:path";

import { attachmentRefForPath } from "core/attachments/attachmentStore.js";
import type { ChatHistoryItem } from "core/index.js";
import { getLastNPathParts } from "core/util/uri.js";
import { v4 as uuidv4 } from "uuid";

import { expandMentions, isImageFilePath } from "../../agent/atMentions.js";
import { DEFAULT_SESSION_TITLE } from "../../config/constants.js";
import { engineServices } from "../../engine/context.js";
import { resolveRoleModel } from "../../services/modelRouting.js";
import { loadSession, startNewSession } from "../../session/index.js";
import { telemetryService } from "../../telemetry/telemetryService.js";
import { logger } from "../../utils/logger.js";
import { assertConfiguredHttpUrl } from "../../utils/urlGuard.js";
import { appendSessionNotice, clearSessionNotices } from "../sessionNotices.js";
import { symbols } from "../symbols.js";
import { sanitizeTerminalText } from "../utils/terminalTextSafety.js";

import { processImagePlaceholder } from "./useChat.imageProcessing.js";
import { SlashCommandResult } from "./useChat.types.js";

/**
 * Initialize chat history
 */
export async function initChatHistory(
  resume?: boolean,
  _additionalRules?: string[],
): Promise<ChatHistoryItem[]> {
  if (resume) {
    const savedSession = loadSession();
    if (savedSession) {
      return savedSession.history;
    }
  }

  // Start with empty history - system message will be injected when needed
  return [];
}

interface ProcessSlashCommandResultOptions {
  result: SlashCommandResult;
  chatHistory: ChatHistoryItem[];
  setChatHistory: React.Dispatch<React.SetStateAction<ChatHistoryItem[]>>;
  onShowModelSelector?: () => void;
  onShowUpdateSelector?: () => void;
  onShowThemeSelector?: () => void;
  onShowConfigSelector?: () => void;
  onShowMCPSelector?: () => void;
  onShowMcpMarketplace?: () => void;
  onShowPluginsBrowser?: () => void;
  onShowSessionSelector?: () => void;
  onShowSubagentsSelector?: () => void;
  onShowTeamTasksSelector?: () => void;
  onLoadSession?: (sessionId: string) => void | Promise<void>;
  onShowJobsSelector?: () => void;
  onShowExportSelector?: () => void;
  onClear?: () => void;
}

/**
 * Process slash command results
 */
export function processSlashCommandResult({
  result,
  chatHistory,
  setChatHistory,
  onShowUpdateSelector,
  onShowThemeSelector,
  onShowConfigSelector,
  onShowModelSelector,
  onShowMCPSelector,
  onShowMcpMarketplace,
  onShowPluginsBrowser,
  onShowSessionSelector,
  onShowSubagentsSelector,
  onShowTeamTasksSelector,
  onLoadSession,
  onShowJobsSelector,
  onShowExportSelector,
  onClear,
}: ProcessSlashCommandResultOptions): string | null {
  if (result.exit) {
    void import("../../utils/exit.js").then(({ gracefulExit }) =>
      gracefulExit(0),
    );
  }

  // Screen-only answers stay out of the conversation: writing them into chat
  // history would persist a URL with its token into the session file and
  // replay it in every shared web view. They become a transcript row anchored
  // to the message count at command time, so the answer reads like a message
  // left where it was typed and never follows the bottom or reaches a prompt.
  if (result.localOnly) {
    if (result.output) {
      // The transcript hides empty system rows; anchor to the count it renders
      // so the answer lands exactly after the last visible message.
      const visibleLength = chatHistory.filter(
        (item) =>
          !item.hidden &&
          (item.message.role !== "system" || item.message.content),
      ).length;
      appendSessionNotice(sanitizeTerminalText(result.output), visibleLength);
    }
    return null;
  }

  // The selector-open requests are one table: the first flag the result set,
  // with a handler present, opens its screen. Order is the priority a result
  // carrying two flags resolves by.
  const selectorOpeners: Array<
    [boolean | undefined, (() => void) | undefined]
  > = [
    [result.openMcpSelector, onShowMCPSelector],
    [result.openMcpMarketplace, onShowMcpMarketplace],
    [result.openPluginsBrowser, onShowPluginsBrowser],
    [result.openUpdateSelector, onShowUpdateSelector],
    [result.openThemeSelector, onShowThemeSelector],
    [result.openConfigSelector, onShowConfigSelector],
    [result.openModelSelector, onShowModelSelector],
    [result.openSessionSelector, onShowSessionSelector],
    [result.openSubagentsSelector, onShowSubagentsSelector],
    [result.openTeamTasksSelector, onShowTeamTasksSelector],
    [result.openJobsSelector, onShowJobsSelector],
    [result.openExportSelector, onShowExportSelector],
  ];
  for (const [requested, open] of selectorOpeners) {
    if (requested && open) {
      open();
      return null;
    }
  }

  if (result.loadSessionId && onLoadSession) {
    clearSessionNotices();
    void onLoadSession(result.loadSessionId);
    return null;
  }

  if (result.clear) {
    // A fresh session must not inherit the previous screen's token URLs.
    clearSessionNotices();
    const systemMessage = chatHistory.find(
      (item) => item.message.role === "system",
    );
    const newHistory = systemMessage ? [systemMessage] : [];

    // Start a new session with a new sessionId
    startNewSession(newHistory);

    setChatHistory(newHistory);

    // Reset intro message state to show it again after clearing
    if (onClear) {
      onClear();
    }

    if (result.output) {
      setChatHistory([
        {
          message: {
            role: "system",
            content: result.output,
          },
          contextItems: [],
        },
      ]);
    }
    return null;
  }

  if (result.diffContent) {
    setChatHistory((prev) => [
      ...prev,
      {
        message: {
          role: "system",
          content: `Diff:\n${result.diffContent}`,
        },
        contextItems: [],
      },
    ]);
    return null;
  } else if (result.output) {
    setChatHistory((prev) => [
      ...prev,
      {
        message: {
          role: "system",
          content: result.output || "",
        },
        contextItems: [],
      },
    ]);
    return null;
  }

  return result.newInput || null;
}

/**
 * Format message with attached files and images - returns a complete ChatHistoryItem
 */
export async function formatMessageWithFiles(
  message: string,
  attachedFiles: Array<{ path: string; content: string }>,
  imageMap?: Map<string, Buffer>,
  userText?: string,
): Promise<import("core/index.js").ChatHistoryItem> {
  // Image files picked from the `@` list are referenced by path as
  // attachment parts; reading them as utf-8 into a context item only ever
  // produced binary garbage. Non-image files keep the context-item path.
  const attachmentParts: import("core/index.js").MessagePart[] = [];
  const textFiles: typeof attachedFiles = [];
  for (const file of attachedFiles) {
    if (!isImageFilePath(file.path)) {
      textFiles.push(file);
      continue;
    }
    try {
      const ref = attachmentRefForPath(file.path);
      if (!ref) {
        throw new Error("attachment reference unavailable");
      }
      attachmentParts.push({ type: "attachment", attachment: ref });
    } catch (error) {
      attachmentParts.push({
        type: "text",
        text: `[Image not attached: ${path.basename(file.path)} (${error instanceof Error ? error.message : String(error)})]`,
      });
    }
  }

  const contextItems = textFiles.map((file) => ({
    id: {
      providerTitle: "file",
      itemId: uuidv4(),
    },
    content: file.content,
    name: path.basename(file.path),
    description: getLastNPathParts(file.path, 2),
    uri: {
      type: "file" as const,
      value: `file://${file.path}`,
    },
  }));

  // `@path` in the typed prompt is the user pointing at code: expand it into
  // context here rather than letting the model spend a round on Read for
  // something it was already told. Files picked from the autocomplete are
  // already attached, so they are not attached a second time - image picks
  // are named here too even though they ride as attachment parts.
  const mentions = expandMentions(message, process.cwd(), [
    ...contextItems,
    ...attachedFiles
      .filter((file) => isImageFilePath(file.path))
      .map((file) => ({
        id: { providerTitle: "file", itemId: file.path },
        content: "",
        name: path.basename(file.path),
        description: "",
        uri: { type: "file" as const, value: `file://${file.path}` },
      })),
  ]);
  const allContextItems = [...contextItems, ...mentions.contextItems];
  for (const attachment of mentions.attachments) {
    attachmentParts.push({ type: "attachment", attachment });
  }

  let messageContent: import("core/index.js").MessageContent = message;

  if ((imageMap && imageMap.size > 0) || attachmentParts.length > 0) {
    const messageParts: import("core/index.js").MessagePart[] = [];
    let textContent = message;

    for (const [placeholder, originalImageBuffer] of imageMap ?? []) {
      const result = await processImagePlaceholder(
        placeholder,
        originalImageBuffer,
        textContent,
        messageParts,
      );
      textContent = result.textContent;
    }

    if (textContent) {
      messageParts.push({ type: "text", text: textContent });
    }
    messageParts.push(...attachmentParts);

    if (messageParts.length > 0) {
      messageContent = messageParts;
    }
  }

  return {
    message: {
      role: "user",
      content: messageContent,
    },
    // Display-only: message content may carry hook notes prepended for the
    // model; surfaces render userText so every surface shows the same words.
    userText,
    contextItems: allContextItems,
  };
}

/**
 * Track telemetry for user message
 */
export function trackUserMessage(message: string, _model?: any): void {
  telemetryService.startActiveTime();
  telemetryService.logUserPrompt(message.length, message);
}

interface HandleSpecialCommandsOptions {
  message: string;
  isRemoteMode: boolean;
  remoteUrl?: string;
  exit: () => void;
  onShowDiff?: (diffContent: string) => void;
  onShowStatusMessage?: (message: string) => void;
}

/**
 * Handle /diff command in remote mode
 */
async function handleRemoteDiffCommand(
  remoteUrl: string,
  onShowDiff?: (diffContent: string) => void,
): Promise<void> {
  try {
    await assertConfiguredHttpUrl(`${remoteUrl}/diff`);
    const response = await fetch(`${remoteUrl}/diff`);
    if (!response.ok) {
      throw new Error(`Failed to fetch diff: ${response.statusText}`);
    }

    const responseData = await response.json();
    const diffContent = responseData.diff || "";

    if (onShowDiff) {
      onShowDiff(diffContent);
    }
  } catch (error: any) {
    logger.error("Failed to fetch diff from remote server:", error);
    if (onShowDiff) {
      onShowDiff(`Error: Failed to fetch diff - ${error.message}`);
    }
  }
}

/**
 * Handle /apply command in remote mode
 */
async function handleRemoteApplyCommand(
  remoteUrl: string,
  onShowStatusMessage?: (message: string) => void,
): Promise<void> {
  try {
    await assertConfiguredHttpUrl(`${remoteUrl}/diff`);
    const response = await fetch(`${remoteUrl}/diff`);
    if (!response.ok) {
      throw new Error(`Failed to fetch diff: ${response.statusText}`);
    }

    const responseData = await response.json();
    const diffContent = responseData.diff || "";

    if (!diffContent || diffContent.trim() === "") {
      if (onShowStatusMessage) {
        onShowStatusMessage("No changes to apply");
      }
      return;
    }

    // Apply the diff using git apply
    const { execFileSync } = await import("child_process");

    try {
      execFileSync("git", ["apply"], {
        input: diffContent,
        stdio: ["pipe", "pipe", "pipe"],
      });

      if (onShowStatusMessage) {
        onShowStatusMessage(
          `${symbols().check} Successfully applied diff to local working tree`,
        );
      }
    } catch (gitError: any) {
      if (onShowStatusMessage) {
        onShowStatusMessage(`✗ Failed to apply diff: ${gitError.message}`);
      }
    }
  } catch (error: any) {
    logger.error("Failed to fetch diff from remote server:", error);
    if (onShowStatusMessage) {
      onShowStatusMessage(`✗ Failed to fetch diff: ${error.message}`);
    }
  }
}

/**
 * Handle special TUI commands
 */
export async function handleSpecialCommands({
  message,
  isRemoteMode,
  remoteUrl,
  exit,
  onShowDiff,
  onShowStatusMessage,
}: HandleSpecialCommandsOptions): Promise<boolean> {
  const trimmedMessage = message.trim();

  // Handle /exit command in remote mode
  if (isRemoteMode && remoteUrl && trimmedMessage === "/exit") {
    const { handleRemoteExit } = await import("./useChat.remote.helpers.js");
    await handleRemoteExit(remoteUrl, exit);
    return true;
  }

  // Handle /diff command in remote mode - show overlay instead of adding to history
  if (
    isRemoteMode &&
    remoteUrl &&
    (trimmedMessage === "/diff" || trimmedMessage.startsWith("/diff "))
  ) {
    await handleRemoteDiffCommand(remoteUrl, onShowDiff);
    return true;
  }

  // Handle /apply command in remote mode - show temporary status message
  if (
    isRemoteMode &&
    remoteUrl &&
    (trimmedMessage === "/apply" || trimmedMessage.startsWith("/apply "))
  ) {
    await handleRemoteApplyCommand(remoteUrl, onShowStatusMessage);
    return true;
  }

  return false;
}

/**
 * Generate a title for the session based on the first assistant response
 */
export async function generateSessionTitle(
  assistantResponse: string,
  llmApi: any,
  model: any,
  currentSessionTitle?: string,
): Promise<string | undefined> {
  // Only generate title for untitled sessions
  if (currentSessionTitle && currentSessionTitle !== DEFAULT_SESSION_TITLE) {
    return undefined;
  }

  if (!assistantResponse || !llmApi || !model) {
    return undefined;
  }

  try {
    const { ChatDescriber } = await import("core/util/chatDescriber.js");
    const routed = resolveRoleModel("title", { model, llmApi }, () =>
      engineServices().model.getState(),
    );
    const generatedTitle = await ChatDescriber.describeWithBaseLlmApi(
      routed.llmApi,
      routed.model,
      assistantResponse,
    );

    logger.debug("Generated session title", {
      original: currentSessionTitle,
      generated: generatedTitle,
    });

    return generatedTitle;
  } catch (error) {
    logger.error("Failed to generate session title:", error);
    return undefined;
  }
}
