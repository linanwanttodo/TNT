import { InputModifiers } from "core";
import { describe, expect, it, vi } from "vitest";
import { resolveEditorContent } from "../../components/mainInput/TipTapEditor/utils/resolveEditorContent";
import { RootState } from "../store";
import { createMockStore, getEmptyRootState } from "../../util/test/mockStore";
import { streamResponseThunk } from "./streamResponse";

vi.mock(
  "../../components/mainInput/TipTapEditor/utils/resolveEditorContent",
  () => ({
    resolveEditorContent: vi.fn(),
  }),
);

const mockResolveEditorContent = vi.mocked(resolveEditorContent);
const modifiers: InputModifiers = { useCodebase: false, noContext: true };

function editorState(text: string) {
  return {
    type: "doc",
    content: [{ type: "paragraph", content: [{ type: "text", text }] }],
  };
}

function stateWithModel() {
  const state = getEmptyRootState();
  state.config.config.selectedModelByRole = {
    ...state.config.config.selectedModelByRole,
    chat: {
      title: "Test Model",
      model: "test-model",
      provider: "test",
      underlyingProviderName: "test",
    },
  } as any;
  return state;
}

beforeEach(() => {
  vi.clearAllMocks();
  mockResolveEditorContent.mockImplementation(async ({ editorState }) => ({
    selectedContextItems: [],
    selectedCode: [],
    content: editorState.content?.[0]?.content?.[0]?.text ?? "",
  }));
});

describe("system command send-path interception", () => {
  it("executes /help locally without a model turn or history entry", async () => {
    const store = createMockStore(stateWithModel());
    const runTurn = vi.fn(async ({ history }: any) => ({
      turnId: "t",
      history,
    }));
    store.mockIdeMessenger.responseHandlers["agent/runTurn"] = runTurn as any;

    await (store.dispatch as any)(
      streamResponseThunk({ editorState: editorState("/help"), modifiers }),
    );

    const state = store.getState() as RootState;
    expect(runTurn).not.toHaveBeenCalled();
    expect(state.session.history).toEqual([]);
    expect(state.session.localCommandMessages).toHaveLength(1);
    expect(state.session.localCommandMessages[0].text).toContain("/clear");
    // Descriptors were fetched and cached on the way through.
    expect(state.commands.loaded).toBe(true);
    expect(state.commands.descriptors.map((cmd) => cmd.name)).toContain("help");
  });

  it("works with no model selected", async () => {
    const store = createMockStore(getEmptyRootState());

    await (store.dispatch as any)(
      streamResponseThunk({ editorState: editorState("/todos"), modifiers }),
    );

    const state = store.getState() as RootState;
    expect(state.session.localCommandMessages).toHaveLength(1);
    expect(state.session.localCommandMessages[0].text).toContain("No todos");
    expect(state.ui.showDialog).toBeFalsy();
  });

  it("/clear starts a new session", async () => {
    const initial = stateWithModel();
    initial.session.history = [
      {
        message: { id: "u1", role: "user", content: "hi" },
        contextItems: [],
      },
      {
        message: { id: "a1", role: "assistant", content: "hello" },
        contextItems: [],
      },
    ] as any;
    const store = createMockStore(initial);
    const beforeId = (store.getState() as RootState).session.id;
    const saved: any[] = [];
    store.mockIdeMessenger.responseHandlers["history/save"] = async (
      session: any,
    ) => {
      saved.push(session);
      return undefined;
    };

    await (store.dispatch as any)(
      streamResponseThunk({ editorState: editorState("/clear"), modifiers }),
    );

    const state = store.getState() as RootState;
    expect(state.session.id).not.toBe(beforeId);
    expect(state.session.history).toEqual([]);
    expect(state.session.localCommandMessages).toEqual([]);
    // The outgoing session was saved, not dropped.
    expect(saved).toHaveLength(1);
    expect(saved[0].sessionId).toBe(beforeId);
    expect(saved[0].history).toHaveLength(2);
  });

  it("/clear reports a failed save and stays in the unsaved session", async () => {
    const initial = stateWithModel();
    initial.session.history = [
      {
        message: { id: "u1", role: "user", content: "hi" },
        contextItems: [],
      },
      {
        message: { id: "a1", role: "assistant", content: "hello" },
        contextItems: [],
      },
    ] as any;
    const store = createMockStore(initial);
    const beforeId = (store.getState() as RootState).session.id;
    // The host answers history/save with an error status (a full disk,
    // a broken sessions.json, ...). That used to be swallowed: /clear
    // switched to a fresh session as if the old one were saved.
    const originalRequest = store.mockIdeMessenger.request.bind(
      store.mockIdeMessenger,
    );
    store.mockIdeMessenger.request = (async (
      messageType: string,
      data: any,
    ) => {
      if (messageType === "history/save") {
        return {
          status: "error",
          error: "no space left on device",
          done: true,
        };
      }
      return originalRequest(messageType as any, data);
    }) as any;

    await (store.dispatch as any)(
      streamResponseThunk({ editorState: editorState("/clear"), modifiers }),
    );

    const state = store.getState() as RootState;
    // Not cleared, not pretending to be saved: same session, history
    // intact, and a visible local error saying so.
    expect(state.session.id).toBe(beforeId);
    expect(state.session.history).toHaveLength(2);
    expect(state.session.localCommandMessages).toHaveLength(1);
    expect(state.session.localCommandMessages[0].error).toBe(true);
    expect(state.session.localCommandMessages[0].text).toContain(
      "could not be saved",
    );
    expect(state.session.localCommandMessages[0].text).toContain(
      "no space left on device",
    );
    expect(state.session.localCommandMessages[0].text).toContain(
      "has not been cleared",
    );
  });

  it("/title on a never-saved session errors locally and creates nothing", async () => {
    const store = createMockStore(stateWithModel());
    const runTurn = vi.fn(async ({ history }: any) => ({
      turnId: "t",
      history,
    }));
    store.mockIdeMessenger.responseHandlers["agent/runTurn"] = runTurn as any;

    await (store.dispatch as any)(
      streamResponseThunk({
        editorState: editorState('/title "My Session"'),
        modifiers,
      }),
    );

    const state = store.getState() as RootState;
    expect(runTurn).not.toHaveBeenCalled();
    expect(state.session.title).not.toBe("My Session");
    expect(state.session.localCommandMessages[0].error).toBe(true);
    expect(state.session.localCommandMessages[0].text).toContain(
      "has not been saved yet",
    );
  });

  it("/title sets the session title locally and in redux once saved", async () => {
    const store = createMockStore(stateWithModel());

    // A normal turn persists the session in the mock host.
    await (store.dispatch as any)(
      streamResponseThunk({ editorState: editorState("hi"), modifiers }),
    );
    const historyLength = (store.getState() as RootState).session.history
      .length;
    expect(historyLength).toBeGreaterThan(0);

    await (store.dispatch as any)(
      streamResponseThunk({
        editorState: editorState('/rename "My Session"'),
        modifiers,
      }),
    );

    const state = store.getState() as RootState;
    expect(state.session.title).toBe("My Session");
    expect(state.session.history).toHaveLength(historyLength);
    expect(state.session.localCommandMessages.at(-1)?.text).toContain(
      "My Session",
    );
  });

  it("unimplemented and CLI-only commands error locally, never reaching the model", async () => {
    for (const text of ["/brief", "/theme", "/fork"]) {
      const store = createMockStore(stateWithModel());
      const runTurn = vi.fn(async ({ history }: any) => ({
        turnId: "t",
        history,
      }));
      store.mockIdeMessenger.responseHandlers["agent/runTurn"] = runTurn as any;

      await (store.dispatch as any)(
        streamResponseThunk({ editorState: editorState(text), modifiers }),
      );

      const state = store.getState() as RootState;
      expect(runTurn).not.toHaveBeenCalled();
      expect(state.session.history).toEqual([]);
      expect(state.session.localCommandMessages).toHaveLength(1);
      expect(state.session.localCommandMessages[0].error).toBe(true);
    }
  });

  it("/title/foo is ordinary text, not a title change", async () => {
    const store = createMockStore(stateWithModel());
    let received: any;
    store.mockIdeMessenger.responseHandlers["agent/runTurn"] = async (
      turn: any,
    ) => {
      received = turn;
      return { turnId: "t", history: turn.history };
    };

    await (store.dispatch as any)(
      streamResponseThunk({
        editorState: editorState("/title/foo"),
        modifiers,
      }),
    );

    expect(received).toBeDefined();
    expect(received.history.at(-1).message.content).toBe("/title/foo");
    const state = store.getState() as RootState;
    expect(state.session.localCommandMessages).toEqual([]);
  });

  it("/init expands to a prompt and runs a normal turn", async () => {
    const store = createMockStore(stateWithModel());
    let received: any;
    store.mockIdeMessenger.responseHandlers["agent/runTurn"] = async (
      turn: any,
    ) => {
      received = turn;
      return { turnId: "t", history: turn.history };
    };

    await (store.dispatch as any)(
      streamResponseThunk({ editorState: editorState("/init"), modifiers }),
    );

    expect(received).toBeDefined();
    const userMessage = received.history.at(-1).message;
    expect(userMessage.role).toBe("user");
    expect(userMessage.content).toContain("AGENTS.md");
    expect(userMessage.content).not.toContain("/init");
  });

  it("sends unknown slash input to the model as ordinary text", async () => {
    const store = createMockStore(stateWithModel());
    let received: any;
    store.mockIdeMessenger.responseHandlers["agent/runTurn"] = async (
      turn: any,
    ) => {
      received = turn;
      return { turnId: "t", history: turn.history };
    };

    await (store.dispatch as any)(
      streamResponseThunk({
        editorState: editorState("/usr/bin is a path"),
        modifiers,
      }),
    );

    expect(received).toBeDefined();
    expect(received.history.at(-1).message.content).toBe("/usr/bin is a path");
    const state = store.getState() as RootState;
    expect(state.session.localCommandMessages).toEqual([]);
  });

  it("a normal turn is refused while compaction is in flight", async () => {
    const initial = stateWithModel();
    initial.commands.compactingSessionIds = [initial.session.id];
    const store = createMockStore(initial);
    const runTurn = vi.fn(async ({ history }: any) => ({
      turnId: "t",
      history,
    }));
    store.mockIdeMessenger.responseHandlers["agent/runTurn"] = runTurn as any;

    await (store.dispatch as any)(
      streamResponseThunk({ editorState: editorState("hello"), modifiers }),
    );

    const state = store.getState() as RootState;
    expect(runTurn).not.toHaveBeenCalled();
    expect(state.session.history).toEqual([]);
    expect(state.session.localCommandMessages.at(-1)?.error).toBe(true);
    expect(state.session.localCommandMessages.at(-1)?.text).toContain(
      "Compaction is in progress",
    );
  });
});
