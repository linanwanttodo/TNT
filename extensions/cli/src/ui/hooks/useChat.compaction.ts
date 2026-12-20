import type { ChatHistoryItem, Session } from "core/index.js";

import { compactChatHistory } from "../../compaction/index.js";
import { firePreCompact } from "../../hooks/fireHook.js";
import { t } from "../../i18n/index.js";
import { updateSessionHistory } from "../../session/index.js";
import { handleAutoCompaction as coreHandleAutoCompaction } from "../../stream/streamChatResponse.autoCompaction.js";
import { summarizeWithEngine } from "../../stream/summarizeWithEngine.js";
import { formatError } from "../../utils/formatError.js";
import { logger } from "../../utils/logger.js";

interface HandleCompactCommandOptions {
  chatHistory: ChatHistoryItem[];
  model: any;
  llmApi: any;
  setChatHistory: React.Dispatch<React.SetStateAction<ChatHistoryItem[]>>;
  setCompactionIndex: React.Dispatch<React.SetStateAction<number | null>>;
  currentSession: Session;
  setCurrentSession: React.Dispatch<React.SetStateAction<Session>>;
  setIsCompacting: (value: boolean) => void;
  setCompactionStartTime: (time: number | null) => void;
  setCompactionAbortController: (controller: AbortController | null) => void;
}

/**
 * Handle compaction command
 */
export async function handleCompactCommand({
  chatHistory,
  model,
  llmApi,
  setChatHistory,
  setCompactionIndex,
  currentSession,
  setCurrentSession,
  setIsCompacting,
  setCompactionStartTime,
  setCompactionAbortController,
}: HandleCompactCommandOptions): Promise<void> {
  // Create abort controller for cancellation support. The compacting
  // display starts now, not after the hook: Esc is gated on it, and a
  // stop during the hook must reach this controller.
  const compactionController = new AbortController();
  setCompactionAbortController(compactionController);
  setIsCompacting(true);
  setCompactionStartTime(Date.now());

  const preCompact = await firePreCompact(
    "manual",
    null,
    compactionController.signal,
  );
  if (preCompact.blocked) {
    setIsCompacting(false);
    setCompactionStartTime(null);
    setCompactionAbortController(null);
    setChatHistory((prev) => [
      ...prev,
      {
        // The hook's own words, not a UI string: the reason belongs to the hook.
        message: {
          role: "system",
          content: preCompact.blockReason ?? "Blocked by PreCompact hook",
        },
        contextItems: [],
      },
    ]);
    return;
  }

  try {
    if (compactionController.signal.aborted) {
      throw new Error("Compaction cancelled");
    }
    // Compact the chat history directly (already in unified format) with abort controller
    const result = await compactChatHistory(chatHistory, model, llmApi, {
      abortController: compactionController,
      summarize: summarizeWithEngine,
    });

    // Check if operation was aborted before proceeding with success actions
    if (compactionController.signal.aborted) {
      return;
    }

    // Replace chat history with compacted version
    setChatHistory(result.compactedHistory);
    setCompactionIndex(result.compactionIndex);

    // Save the compacted session
    const updatedSession: Session = {
      ...currentSession,
      history: result.compactedHistory,
    };
    updateSessionHistory(result.compactedHistory);
    setCurrentSession(updatedSession);

    // Add success message to chat
    setChatHistory((prev) => [
      ...prev,
      {
        message: {
          role: "system",
          content: t("compaction.done"),
        },
        contextItems: [],
      },
    ]);
  } catch (error) {
    // Check if the error was due to abortion
    if (compactionController.signal.aborted) {
      logger.info("Manual compaction was cancelled by user");
      setChatHistory((prev) => [
        ...prev,
        {
          message: {
            role: "system",
            content: t("compaction.cancelled"),
          },
          contextItems: [],
        },
      ]);
    } else {
      logger.error("Compaction failed:", error);
      setChatHistory((prev) => [
        ...prev,
        {
          message: {
            role: "system",
            content: t("compaction.failed", { error: formatError(error) }),
          },
          contextItems: [],
        },
      ]);
    }
  } finally {
    // Stop compaction status display
    setIsCompacting(false);
    setCompactionStartTime(null);
    setCompactionAbortController(null);
  }
}

interface HandleAutoCompactionOptions {
  chatHistory: ChatHistoryItem[];
  model: any;
  llmApi: any;
  compactionIndex: number | null;
  setChatHistory: React.Dispatch<React.SetStateAction<ChatHistoryItem[]>>;
  setCompactionIndex: React.Dispatch<React.SetStateAction<number | null>>;
  abortController?: AbortController;
}

/**
 * Handle auto-compaction when approaching context limit - TUI wrapper
 */
export async function handleAutoCompaction({
  chatHistory,
  model,
  llmApi,
  compactionIndex: _compactionIndex,
  setChatHistory,
  setCompactionIndex,
  abortController,
}: HandleAutoCompactionOptions): Promise<{
  currentChatHistory: ChatHistoryItem[];
  currentCompactionIndex: number | null;
}> {
  // Delegate to core handleAutoCompaction which decides whether compaction is needed
  // Note: TUI mode doesn't have access to tools/systemMessage at this point,
  // so the core function uses a simplified check.
  //
  // The abort controller rides along: a summary call runs for tens of seconds
  // and an ESC pressed during it has to actually cancel it, not leave it
  // running behind the interrupt to swap the history afterwards.
  const result = await coreHandleAutoCompaction(chatHistory, model, llmApi, {
    isHeadless: false,
    callbacks: {
      setChatHistory,
      setCompactionIndex,
    },
    abortController,
  });

  // PreCompact for the auto trigger is fired by the engine before it summarizes,
  // so a run that reaches this point already told the hooks.

  if (!result.wasCompacted) {
    return {
      currentChatHistory: chatHistory,
      currentCompactionIndex: _compactionIndex,
    };
  }

  return {
    currentChatHistory: result.chatHistory,
    currentCompactionIndex: result.compactionIndex,
  };
}
