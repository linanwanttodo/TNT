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

    await (store.dispatch as any)(
      streamResponseThunk({ editorState: editorState("/clear"), modifiers }),
    );

    const state = store.getState() as RootState;
    expect(state.session.id).not.toBe(beforeId);
    expect(state.session.history).toEqual([]);
    expect(state.session.localCommandMessages).toEqual([]);
  });

  it("/title sets the session title locally and in redux", async () => {
    const store = createMockStore(stateWithModel());

    await (store.dispatch as any)(
      streamResponseThunk({
        editorState: editorState('/title "My Session"'),
        modifiers,
      }),
    );

    const state = store.getState() as RootState;
    expect(state.session.title).toBe("My Session");
    expect(state.session.history).toEqual([]);
    expect(state.session.localCommandMessages[0].text).toContain("My Session");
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
});
