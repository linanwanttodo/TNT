import { ChatHistoryItem, InputModifiers } from "core";
import { FromWebviewProtocol } from "core/protocol";
import { describe, expect, it, vi } from "vitest";
import { resolveEditorContent } from "../../components/mainInput/TipTapEditor/utils/resolveEditorContent";
import { getEmptyRootState, createMockStore } from "../../util/test/mockStore";
import { RootState } from "../../redux/store";
import { streamResponseThunk } from "./streamResponse";

vi.mock(
  "../../components/mainInput/TipTapEditor/utils/resolveEditorContent",
  () => ({
    resolveEditorContent: vi.fn(),
  }),
);

const mockResolveEditorContent = vi.mocked(resolveEditorContent);

const editorState = {
  type: "doc",
  content: [{ type: "paragraph", content: [{ type: "text", text: "Hello" }] }],
};

const modifiers: InputModifiers = { useCodebase: false, noContext: false };

function stateWithModel() {
  const state = getEmptyRootState();
  state.config.config.selectedModelByRole = {
    ...state.config.config.selectedModelByRole,
    chat: {
      title: "Claude 3.5 Sonnet",
      model: "claude-3-5-sonnet-20241022",
      provider: "anthropic",
      underlyingProviderName: "anthropic",
      contextLength: 100_000,
    },
  };
  return state;
}

function engineResult(history: ChatHistoryItem[]) {
  return { turnId: "turn-1", history };
}

beforeEach(() => {
  vi.clearAllMocks();
  mockResolveEditorContent.mockResolvedValue({
    selectedContextItems: [],
    selectedCode: [],
    content: "Hello",
  });
});

describe("engine turn transport", () => {
  it("sends one engine turn and never compiles or streams chat in the webview", async () => {
    const store = createMockStore(stateWithModel());
    const messenger = store.mockIdeMessenger;
    const persisted: ChatHistoryItem[] = [
      { message: { role: "user", content: "Hello" }, contextItems: [] },
      {
        message: {
          role: "assistant",
          content: "Hi",
          usage: { promptTokens: 40_000, completionTokens: 1_000 },
        },
        contextItems: [],
      },
    ];
    let received: FromWebviewProtocol["agent/runTurn"][0] | undefined;

    messenger.responseHandlers["agent/runTurn"] = async (turn) => {
      received = turn;
      return engineResult(persisted);
    };
    messenger.responseHandlers["history/load"] = async ({ id }) => ({
      sessionId: id,
      title: "Engine turn",
      workspaceDirectory: "",
      history: persisted,
    });

    const streamSpy = vi.spyOn(messenger, "llmStreamChat");
    const requestSpy = vi.spyOn(messenger, "request");

    await (store.dispatch as any)(
      streamResponseThunk({ editorState, modifiers }),
    );

    expect(received?.sessionId).toBe(
      (store.getState() as RootState).session.id,
    );
    expect(received?.mode).toBe("auto");
    expect(received?.agentMode).toBe("agent");
    expect(received?.modelTitle).toBe("Claude 3.5 Sonnet");

    expect(streamSpy).not.toHaveBeenCalled();
    expect(
      requestSpy.mock.calls.some(([type]) => type === "llm/compileChat"),
    ).toBe(false);

    const state = store.getState() as RootState;
    expect(state.session.history.map((item) => item.message)).toEqual(
      persisted.map((item) => item.message),
    );
    expect(state.session.isStreaming).toBe(false);
    expect(state.session.engineTurnActive).toBe(false);
    // The context meter is dispatched from the persisted usage:
    // (40000 prompt + 1000 completion) / 100000 window.
    expect(state.session.contextPercentage).toBeCloseTo(0.41);
  });

  it("drops the trailing empty assistant placeholder before the turn", async () => {
    const store = createMockStore(stateWithModel());
    const messenger = store.mockIdeMessenger;
    let received: FromWebviewProtocol["agent/runTurn"][0] | undefined;

    messenger.responseHandlers["agent/runTurn"] = async (turn) => {
      received = turn;
      return engineResult(turn.history);
    };
    messenger.responseHandlers["history/load"] = async ({ id }) => ({
      sessionId: id,
      title: "Engine turn",
      workspaceDirectory: "",
      history: received?.history ?? [],
    });

    await (store.dispatch as any)(
      streamResponseThunk({ editorState, modifiers }),
    );

    expect(received?.history.at(-1)?.message.role).toBe("user");
    expect(
      received?.history.some(
        (item) =>
          item.message.role === "assistant" && item.message.content === "",
      ),
    ).toBe(false);
  });

  it("passes the session mode and permission mode to the engine", async () => {
    const initial = stateWithModel();
    initial.session.mode = "plan";
    initial.session.permissionMode = "acceptEdits";
    const store = createMockStore(initial);
    const messenger = store.mockIdeMessenger;
    let received: FromWebviewProtocol["agent/runTurn"][0] | undefined;

    messenger.responseHandlers["agent/runTurn"] = async (turn) => {
      received = turn;
      return engineResult(turn.history);
    };
    messenger.responseHandlers["history/load"] = async ({ id }) => ({
      sessionId: id,
      title: "Engine turn",
      workspaceDirectory: "",
      history: received?.history ?? [],
    });

    await (store.dispatch as any)(
      streamResponseThunk({ editorState, modifiers }),
    );

    expect(received?.agentMode).toBe("plan");
    expect(received?.mode).toBe("acceptEdits");
  });

  it("mirrors a tool-driven host mode change back into the session", async () => {
    const store = createMockStore(stateWithModel());
    const messenger = store.mockIdeMessenger;
    messenger.responseHandlers["agent/runTurn"] = async (turn) => ({
      ...engineResult(turn.history),
      mode: "plan",
    });
    messenger.responseHandlers["history/load"] = async ({ id }) => ({
      sessionId: id,
      title: "Engine turn",
      workspaceDirectory: "",
      history: [],
    });

    await (store.dispatch as any)(
      streamResponseThunk({ editorState, modifiers }),
    );

    expect((store.getState() as RootState).session.permissionMode).toBe("plan");
  });

  it("does not fall back to the webview loop when the engine turn fails", async () => {
    const store = createMockStore(stateWithModel());
    const messenger = store.mockIdeMessenger;
    messenger.responseHandlers["agent/runTurn"] = async () => {
      throw new Error("engine unavailable");
    };

    const streamSpy = vi.spyOn(messenger, "llmStreamChat");
    const requestSpy = vi.spyOn(messenger, "request");

    await (store.dispatch as any)(
      streamResponseThunk({ editorState, modifiers }),
    );

    expect(streamSpy).not.toHaveBeenCalled();
    expect(
      requestSpy.mock.calls.some(
        ([type]) => type === "llm/compileChat" || type === "llm/streamChat",
      ),
    ).toBe(false);

    const state = store.getState() as RootState;
    expect(state.session.engineTurnActive).toBe(false);
    expect(state.ui.showDialog).toBe(true);
  });
});
