import type { ChatHistoryItem } from "core/index.js";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { MockRemoteServer } from "../../../test-utils/mockRemoteServer.js";

const state = vi.hoisted(() => ({
  history: [] as ChatHistoryItem[],
  remoteMode: false,
  systemMessages: [] as string[],
}));

vi.mock("../../services/index.js", () => ({
  services: {
    chatHistory: {
      isRemoteMode: () => state.remoteMode,
      setRemoteMode: (value: boolean) => {
        state.remoteMode = value;
      },
      getHistory: () => state.history,
      setHistory: (history: ChatHistoryItem[]) => {
        state.history = history;
      },
      addSystemMessage: (message: string) => {
        state.systemMessages.push(message);
      },
    },
  },
}));

import {
  handleRemoteMessage,
  handleRemotePause,
  handleRemotePermissionResponse,
} from "./useChat.remote.helpers.js";
import { parseSseBlock, setupRemoteSync } from "./useChat.remote.sync.js";

async function waitFor<T>(
  description: string,
  probe: () => Promise<T | undefined> | T | undefined,
  timeoutMs = 5000,
): Promise<T> {
  const deadline = Date.now() + timeoutMs;
  for (;;) {
    const value = await probe();
    if (value !== undefined) return value;
    if (Date.now() > deadline) {
      throw new Error(`timed out waiting for ${description}`);
    }
    await new Promise((resolve) => setTimeout(resolve, 10));
  }
}

function historyTexts(): string[] {
  return state.history.map((item: any) => String(item.message.content));
}

describe("parseSseBlock", () => {
  it("reads event name and JSON payload, ignoring keep-alive comments", () => {
    const events: Array<{ type: string; data: unknown }> = [];
    parseSseBlock(
      ': keep-alive\n\nevent: turn.completed\ndata: {"type":"turn.completed","content":"hi"}',
      (type, data) => events.push({ type, data }),
    );
    expect(events).toHaveLength(1);
    expect(events[0].type).toBe("turn.completed");
    expect((events[0].data as { content: string }).content).toBe("hi");
  });
});

describe("remote session sync", () => {
  let server: MockRemoteServer;
  let port: number;
  let cleanup: (() => void) | undefined;

  beforeEach(async () => {
    state.history = [];
    state.remoteMode = false;
    state.systemMessages = [];
    server = new MockRemoteServer({
      responses: ["hello from remote"],
      streamDelayMs: 1,
    });
    port = await server.start(0);
  });

  afterEach(async () => {
    cleanup?.();
    cleanup = undefined;
    await server.stop();
  });

  it("reconnects after the event stream drops and refetches state", async () => {
    const remoteUrl = `http://127.0.0.1:${port}`;
    const connectionStates: boolean[] = [];
    cleanup = setupRemoteSync({
      remoteUrl,
      setIsWaitingForResponse: () => undefined,
      setResponseStartTime: () => undefined,
      onConnectionChange: (connected) => connectionStates.push(connected),
      retryInitialMs: 20,
      retryMaxMs: 80,
      fallbackPollMs: 60000,
      refreshDebounceMs: 5,
    });

    await waitFor("the first event stream", () =>
      server.getOpenEventConnections() === 1 ? true : undefined,
    );
    await waitFor("the initial state fetch", () =>
      server.getStateRequestCount() >= 1 ? true : undefined,
    );

    await handleRemoteMessage({ remoteUrl, messageContent: "hi" });
    await waitFor("the assistant answer in state", () =>
      historyTexts().includes("hello from remote") ? true : undefined,
    );

    // Drop the live stream, then take the whole server down briefly. The
    // client has to reconnect and resync from /state once it is back.
    const requestsBeforeDrop = server.getStateRequestCount();
    server.disconnectClients();
    await waitFor("a fresh event stream after the drop", () =>
      server.getOpenEventConnections() === 1 ? true : undefined,
    );
    await waitFor("the reconnect state fetch", () =>
      server.getStateRequestCount() > requestsBeforeDrop ? true : undefined,
    );

    await server.stop();
    await new Promise((resolve) => setTimeout(resolve, 60));
    await server.start(port);
    await waitFor("the event stream after the server restart", () =>
      server.getOpenEventConnections() >= 1 ? true : undefined,
    );
    await waitFor("the restored history after the restart", () =>
      historyTexts().includes("hello from remote") ? true : undefined,
    );
    expect(connectionStates.filter(Boolean).length).toBeGreaterThanOrEqual(2);
  });

  it("surfaces a pending permission and answers it through /permission", async () => {
    const remoteUrl = `http://127.0.0.1:${port}`;
    let active: any = null;
    cleanup = setupRemoteSync({
      remoteUrl,
      setIsWaitingForResponse: () => undefined,
      setResponseStartTime: () => undefined,
      setActivePermissionRequest: (updater: any) => {
        active = typeof updater === "function" ? updater(active) : updater;
      },
      retryInitialMs: 20,
      retryMaxMs: 80,
      fallbackPollMs: 60000,
      refreshDebounceMs: 5,
    });

    await waitFor("the event stream", () =>
      server.getOpenEventConnections() === 1 ? true : undefined,
    );

    server.requestPermission({
      requestId: "req-1",
      toolName: "bash",
      toolArgs: { command: "ls" },
    });

    await waitFor("the pending permission in the UI", () =>
      active ? true : undefined,
    );
    expect(active).not.toBeNull();
    expect(active.requestId).toBe("req-1");
    expect(active.toolName).toBe("bash");

    const answered = await handleRemotePermissionResponse({
      remoteUrl,
      requestId: "req-1",
      approved: true,
    });
    expect(answered).toBe(true);
    expect(server.getPermissionResponses()).toEqual([
      { requestId: "req-1", approved: true },
    ]);
    expect(server.getPendingPermission()).toBeNull();

    await waitFor("the cleared permission in the UI", () =>
      active === null ? true : undefined,
    );
  });

  it("pauses the active run through /pause instead of an empty message", async () => {
    server.setResponses(["a long answer that takes a while to stream"]);
    (server as any).streamDelayMs = 25;
    const remoteUrl = `http://127.0.0.1:${port}`;

    await handleRemoteMessage({ remoteUrl, messageContent: "go" });
    await waitFor("processing to start", () =>
      server.isServerProcessing() ? true : undefined,
    );

    const paused = await handleRemotePause(remoteUrl);
    expect(paused).toBe(true);
    expect(server.getPauseCount()).toBe(1);
    expect(server.isServerProcessing()).toBe(false);
  });

  it("sends the bearer token on authenticated remote calls", async () => {
    await server.stop();
    server = new MockRemoteServer({ token: "s3cret", responses: ["ok"] });
    port = await server.start(0);
    const remoteUrl = `http://127.0.0.1:${port}`;

    await handleRemoteMessage({
      remoteUrl,
      messageContent: "with token",
      token: "s3cret",
    });
    await waitFor("the authenticated message", () =>
      server
        .getMessages()
        .some((message: any) => message.content === "with token")
        ? true
        : undefined,
    );

    await handleRemoteMessage({
      remoteUrl,
      messageContent: "without token",
    });
    await waitFor("the rejected message notice", () =>
      state.systemMessages.some((line) => line.includes("valid serve token"))
        ? true
        : undefined,
    );
    expect(
      server
        .getMessages()
        .some((message: any) => message.content === "without token"),
    ).toBe(false);
  });
});
