import type { ChatHistoryItem } from "core/index.js";
import { logger } from "core/util/log.js";
import { assertConfiguredHttpUrl } from "core/util/urlGuard.js";
import type { Dispatch, SetStateAction } from "react";

import { services } from "../../services/index.js";

import { ActivePermissionRequest, RemoteServerState } from "./useChat.types.js";

/**
 * The remote poll runs every 500ms, so this check must stay cheap: the length
 * plus the last item's JSON is enough to skip the redundant setState that
 * would re-render the whole transcript twice a second. Remote history only
 * ever grows at the tail — earlier items are immutable once accepted — so a
 * same-length, same-tail history is treated as unchanged. Only the last item
 * is stringified; deep-comparing every item of a large history costs more
 * than the re-render it saves.
 */
export function historiesEqual(
  a: ChatHistoryItem[],
  b: ChatHistoryItem[],
): boolean {
  if (a.length !== b.length) return false;
  if (a.length === 0) return true;
  return JSON.stringify(a[a.length - 1]) === JSON.stringify(b[b.length - 1]);
}

/**
 * The token a gated serve instance demands. Loopback servers run without one,
 * so the header is added only when the operator set the same environment
 * variable the server reads - one name, one value, both sides.
 */
export function remoteServeHeaders(token?: string): Record<string, string> {
  const value = token?.trim() || process.env.TNT_SERVE_TOKEN?.trim();
  return value ? { Authorization: `Bearer ${value}` } : {};
}

/**
 * Fetch the remote server's full snapshot.
 */
export async function pollRemoteServerState(
  remoteUrl: string,
  token?: string,
): Promise<RemoteServerState | null> {
  try {
    await assertConfiguredHttpUrl(`${remoteUrl}/state`);
    const response = await fetch(`${remoteUrl}/state`, {
      headers: remoteServeHeaders(token),
    });
    if (!response.ok) {
      throw new Error(`Failed to fetch state: ${response.statusText}`);
    }
    return await response.json();
  } catch (error) {
    logger.error("Failed to poll server state:", error);
    return null;
  }
}

/**
 * Open the SSE stream. The caller consumes the body; a closed stream or a
 * rejected fetch is the signal to reconnect.
 */
export async function openRemoteEventStream(
  remoteUrl: string,
  token: string | undefined,
  signal: AbortSignal,
): Promise<Response> {
  await assertConfiguredHttpUrl(`${remoteUrl}/events`);
  return fetch(`${remoteUrl}/events`, {
    headers: {
      Accept: "text/event-stream",
      ...remoteServeHeaders(token),
    },
    signal,
  });
}

export interface RemoteStateHandlers {
  setIsWaitingForResponse: Dispatch<SetStateAction<boolean>>;
  setResponseStartTime: Dispatch<SetStateAction<number | null>>;
  setActivePermissionRequest?: Dispatch<
    SetStateAction<ActivePermissionRequest | null>
  >;
  permissionRef?: { current: string | null };
}

/**
 * Update local state from remote server state
 */
export function updateStateFromRemote(
  state: RemoteServerState,
  handlers: RemoteStateHandlers,
): void {
  const {
    setIsWaitingForResponse,
    setResponseStartTime,
    setActivePermissionRequest,
    permissionRef,
  } = handlers;

  // Update chat history from server - now using session.history directly
  if (state.session && state.session.history) {
    const newHistory = state.session.history as ChatHistoryItem[];
    // Let ChatHistoryService own the history and emit updates to UI
    if (!services.chatHistory.isRemoteMode()) {
      services.chatHistory.setRemoteMode(true);
    }
    // Avoid redundant updates: only set when history actually changed
    try {
      const current = services.chatHistory.getHistory();
      const changed = !historiesEqual(current, newHistory);
      if (changed) services.chatHistory.setHistory(newHistory);
    } catch {
      // As a fallback, attempt to set history (service may handle no-op)
      services.chatHistory.setHistory(newHistory);
    }
  }

  // Update processing state
  setIsWaitingForResponse(state.isProcessing || false);
  if (state.isProcessing) {
    setResponseStartTime((previous) => previous ?? Date.now());
  } else {
    setResponseStartTime(null);
  }

  // Surface a pending permission request; keep it stable across refreshes.
  // The updater compares against the request actually on screen, so a prompt
  // whose answer failed to reach the server appears again on the next poll.
  if (setActivePermissionRequest) {
    const pending = state.pendingPermission;
    if (pending) {
      if (permissionRef) permissionRef.current = pending.requestId;
      setActivePermissionRequest((current: any) => {
        if (current && current.requestId === pending.requestId) return current;
        return {
          toolName: pending.toolName,
          toolArgs: pending.toolArgs,
          requestId: pending.requestId,
          toolCallPreview: pending.toolCallPreview,
          hasDynamicEvaluation: false,
        };
      });
    } else {
      if (permissionRef) permissionRef.current = null;
      setActivePermissionRequest((current: any) => (current ? null : current));
    }
  }
}

/**
 * Handle /exit command in remote mode
 */
export async function handleRemoteExit(
  remoteUrl: string,
  exit: () => void,
  token?: string,
): Promise<void> {
  try {
    await assertConfiguredHttpUrl(`${remoteUrl}/exit`);
    const response = await fetch(`${remoteUrl}/exit`, {
      method: "POST",
      headers: remoteServeHeaders(token),
    });

    if (response.ok) {
      try {
        services.chatHistory.addSystemMessage(
          "Remote environment is shutting down...",
        );
      } catch (err) {
        logger.error("Failed to add system message", err);
      }
      setTimeout(() => exit(), 1000);
    } else {
      const text = await response.text();
      logger.error("Remote shutdown failed:", text);
      try {
        services.chatHistory.addSystemMessage(
          "Failed to shutdown remote environment",
        );
      } catch {}
    }
  } catch (error) {
    logger.error("Failed to send exit request to remote server:", error);
    try {
      services.chatHistory.addSystemMessage(
        "Error: Failed to connect to remote server for shutdown",
      );
    } catch {}
  }
}

interface HandleRemoteMessageOptions {
  remoteUrl: string;
  messageContent: string;
  token?: string;
}

/**
 * Send message to remote server
 */
export async function handleRemoteMessage({
  remoteUrl,
  messageContent,
  token,
}: HandleRemoteMessageOptions): Promise<void> {
  try {
    await assertConfiguredHttpUrl(`${remoteUrl}/message`);
    const response = await fetch(`${remoteUrl}/message`, {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        ...remoteServeHeaders(token),
      },
      body: JSON.stringify({ message: messageContent }),
    });

    if (!response.ok) {
      const error = await response.json();
      try {
        services.chatHistory.addSystemMessage(
          `Error: ${error.error || "Failed to send message"}`,
        );
      } catch {}
    }
    // State will be updated by the event stream or polling
  } catch (error) {
    logger.error("Failed to send message to remote server:", error);
    try {
      services.chatHistory.addSystemMessage(
        "Error: Failed to connect to remote server",
      );
    } catch {}
  }
}

/**
 * Interrupt the run in flight on the remote server. The server rejects an
 * empty /message with 400; /pause is the interrupt route.
 */
export async function handleRemotePause(
  remoteUrl: string,
  token?: string,
): Promise<boolean> {
  try {
    await assertConfiguredHttpUrl(`${remoteUrl}/pause`);
    const response = await fetch(`${remoteUrl}/pause`, {
      method: "POST",
      headers: remoteServeHeaders(token),
    });
    if (!response.ok) {
      const text = await response.text();
      logger.error("Failed to pause remote run:", text);
      return false;
    }
    return true;
  } catch (error) {
    logger.error("Failed to pause remote run:", error);
    return false;
  }
}

interface HandleRemotePermissionOptions {
  remoteUrl: string;
  requestId: string;
  approved: boolean;
  token?: string;
}

/**
 * Answer the pending tool permission request on the remote server.
 */
export async function handleRemotePermissionResponse({
  remoteUrl,
  requestId,
  approved,
  token,
}: HandleRemotePermissionOptions): Promise<boolean> {
  try {
    await assertConfiguredHttpUrl(`${remoteUrl}/permission`);
    const response = await fetch(`${remoteUrl}/permission`, {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        ...remoteServeHeaders(token),
      },
      body: JSON.stringify({ requestId, approved }),
    });

    if (!response.ok) {
      const error = await response.json().catch(() => ({}));
      try {
        services.chatHistory.addSystemMessage(
          `Error: ${(error as { error?: string }).error ?? "Failed to answer permission request"}`,
        );
      } catch {}
      return false;
    }
    return true;
  } catch (error) {
    logger.error("Failed to answer remote permission request:", error);
    try {
      services.chatHistory.addSystemMessage(
        "Error: Failed to connect to remote server",
      );
    } catch {}
    return false;
  }
}

/**
 * Handle /diff command in remote mode
 */
export async function handleRemoteDiff(
  remoteUrl: string,
  token?: string,
): Promise<void> {
  try {
    await assertConfiguredHttpUrl(`${remoteUrl}/diff`);
    const response = await fetch(`${remoteUrl}/diff`, {
      headers: remoteServeHeaders(token),
    });
    if (!response.ok) {
      throw new Error(`Failed to fetch diff: ${response.statusText}`);
    }

    const responseData = await response.json();
    const diffContent = responseData.diff || "";

    if (!diffContent || diffContent.trim() === "") {
      try {
        services.chatHistory.addSystemMessage("No changes to display");
      } catch {}
      return;
    }

    try {
      services.chatHistory.addSystemMessage(`Diff:\n${diffContent}`);
    } catch {}
  } catch (error: any) {
    logger.error("Failed to fetch diff from remote server:", error);
    try {
      services.chatHistory.addSystemMessage(
        `Failed to fetch diff: ${error.message}`,
      );
    } catch {}
  }
}

/**
 * Handle /apply command in remote mode
 */
export async function handleRemoteApply(
  remoteUrl: string,
  token?: string,
): Promise<void> {
  try {
    await assertConfiguredHttpUrl(`${remoteUrl}/diff`);
    const response = await fetch(`${remoteUrl}/diff`, {
      headers: remoteServeHeaders(token),
    });
    if (!response.ok) {
      throw new Error(`Failed to fetch diff: ${response.statusText}`);
    }

    const responseData = await response.json();
    const diffContent = responseData.diff || "";

    if (!diffContent || diffContent.trim() === "") {
      try {
        services.chatHistory.addSystemMessage("No changes to apply");
      } catch {}
      return;
    }

    // Apply the diff using git apply
    const { execFileSync } = await import("child_process");

    try {
      execFileSync("git", ["apply"], {
        input: diffContent,
        stdio: ["pipe", "pipe", "pipe"],
      });

      try {
        services.chatHistory.addSystemMessage(
          "Successfully applied diff to local working tree",
        );
      } catch {}
    } catch (gitError: any) {
      try {
        services.chatHistory.addSystemMessage(
          `Failed to apply diff: ${gitError.message}`,
        );
      } catch {}
    }
  } catch (error: any) {
    logger.error("Failed to fetch diff from remote server:", error);
    try {
      services.chatHistory.addSystemMessage(
        `Failed to fetch diff: ${error.message}`,
      );
    } catch {}
  }
}
