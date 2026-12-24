import {
  openRemoteEventStream,
  pollRemoteServerState,
  updateStateFromRemote,
  type RemoteStateHandlers,
} from "./useChat.remote.helpers.js";

export interface SetupRemoteSyncOptions extends RemoteStateHandlers {
  remoteUrl: string;
  token?: string;
  onConnectionChange?: (connected: boolean) => void;
  /** Backoff bounds for reconnecting a dropped event stream. */
  retryInitialMs?: number;
  retryMaxMs?: number;
  /** Slow safety poll while the event stream is healthy. */
  fallbackPollMs?: number;
  /** Coalesce event-triggered snapshot refreshes. */
  refreshDebounceMs?: number;
}

/** Content deltas do not change the /state snapshot by themselves. */
const DELTA_EVENTS = new Set(["content.delta", "reasoning.delta"]);

export function parseSseBlock(
  block: string,
  onEvent: (eventType: string, data: unknown) => void,
): void {
  let eventType = "";
  const dataLines: string[] = [];
  for (const line of block.split(/\r?\n/)) {
    if (!line || line.startsWith(":")) continue;
    if (line.startsWith("event:")) {
      eventType = line.slice("event:".length).trim();
    } else if (line.startsWith("data:")) {
      dataLines.push(line.slice("data:".length).trimStart());
    }
  }
  if (dataLines.length === 0) return;
  const raw = dataLines.join("\n");
  let data: unknown = raw;
  try {
    data = JSON.parse(raw);
  } catch {
    // Keep the raw payload for listeners that only care that an event arrived.
  }
  const type =
    eventType ||
    (typeof data === "object" && data !== null && "type" in data
      ? String((data as { type?: unknown }).type ?? "")
      : "");
  onEvent(type, data);
}

async function consumeSseBody(
  body: ReadableStream<Uint8Array>,
  onEvent: (eventType: string, data: unknown) => void,
): Promise<void> {
  const reader = body.getReader();
  const decoder = new TextDecoder();
  let buffer = "";
  try {
    for (;;) {
      const { value, done } = await reader.read();
      if (done) break;
      buffer += decoder.decode(value, { stream: true });
      for (;;) {
        const match = /\r?\n\r?\n/.exec(buffer);
        if (!match || match.index === undefined) break;
        const block = buffer.slice(0, match.index);
        buffer = buffer.slice(match.index + match[0].length);
        parseSseBlock(block, onEvent);
      }
    }
  } finally {
    try {
      reader.releaseLock();
    } catch {
      // The stream may already be closed.
    }
  }
}

/**
 * Keep a remote TUI aligned with `tnt serve`: read the initial snapshot, follow
 * the SSE stream, reconnect with backoff when the stream drops, and re-read
 * `/state` after every reconnect. A slow poll remains as a safety net for
 * missed events.
 */
export function setupRemoteSync({
  remoteUrl,
  token,
  setIsWaitingForResponse,
  setResponseStartTime,
  setActivePermissionRequest,
  onConnectionChange,
  retryInitialMs = 1000,
  retryMaxMs = 15000,
  fallbackPollMs = 5000,
  refreshDebounceMs = 50,
}: SetupRemoteSyncOptions): () => void {
  let disposed = false;
  let retryDelay = retryInitialMs;
  let streamController: AbortController | null = null;
  let reconnectTimer: NodeJS.Timeout | null = null;
  let refreshTimer: NodeJS.Timeout | null = null;
  let refreshing = false;
  let refreshQueued = false;
  const permissionRef: { current: string | null } = { current: null };
  const handlers: RemoteStateHandlers = {
    setIsWaitingForResponse,
    setResponseStartTime,
    setActivePermissionRequest,
    permissionRef,
  };

  const refreshState = async (): Promise<void> => {
    if (disposed) return;
    if (refreshing) {
      refreshQueued = true;
      return;
    }
    refreshing = true;
    try {
      const state = await pollRemoteServerState(remoteUrl, token);
      if (state && !disposed) {
        updateStateFromRemote(state, handlers);
      }
    } finally {
      refreshing = false;
      if (refreshQueued && !disposed) {
        refreshQueued = false;
        void refreshState();
      }
    }
  };

  const scheduleRefresh = (): void => {
    if (disposed || refreshTimer) return;
    refreshTimer = setTimeout(() => {
      refreshTimer = null;
      void refreshState();
    }, refreshDebounceMs);
  };

  const scheduleReconnect = (): void => {
    if (disposed) return;
    const delay = retryDelay;
    retryDelay = Math.min(retryDelay * 2, retryMaxMs);
    reconnectTimer = setTimeout(() => {
      reconnectTimer = null;
      void connectEvents();
    }, delay);
  };

  const connectEvents = async (): Promise<void> => {
    if (disposed) return;
    const controller = new AbortController();
    streamController = controller;
    let opened = false;
    try {
      const response = await openRemoteEventStream(
        remoteUrl,
        token,
        controller.signal,
      );
      if (!response.ok || !response.body) {
        throw new Error(
          `Failed to open event stream: ${response.status} ${response.statusText}`,
        );
      }
      opened = true;
      retryDelay = retryInitialMs;
      onConnectionChange?.(true);
      // The snapshot is authoritative; resync on every fresh stream.
      void refreshState();
      await consumeSseBody(response.body, (eventType) => {
        if (!DELTA_EVENTS.has(eventType)) {
          scheduleRefresh();
        }
      });
    } catch {
      // A dropped or refused stream is handled by the reconnect below.
    } finally {
      if (streamController === controller) {
        streamController = null;
      }
    }
    if (disposed) return;
    if (opened) {
      onConnectionChange?.(false);
    }
    scheduleReconnect();
  };

  void refreshState();
  void connectEvents();
  const fallbackPoll = setInterval(() => {
    void refreshState();
  }, fallbackPollMs);

  return () => {
    disposed = true;
    if (reconnectTimer) clearTimeout(reconnectTimer);
    if (refreshTimer) clearTimeout(refreshTimer);
    clearInterval(fallbackPoll);
    streamController?.abort();
    streamController = null;
  };
}
