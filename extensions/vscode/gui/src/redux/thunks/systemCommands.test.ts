import { describe, expect, it, vi } from "vitest";
import { createMockStore, getEmptyRootState } from "../../util/test/mockStore";
import { executeSystemCommand } from "./systemCommands";

function stateWithModel() {
  const state = getEmptyRootState();
  // Pickers mounted, as in the chat view.
  state.ui.modelPickerMounted = 1;
  state.ui.historyPopoverMounted = 1;
  state.config.config.modelsByRole = {
    ...state.config.config.modelsByRole,
    chat: [
      { title: "DeepSeek Flash", model: "deepseek-flash" },
      { title: "Test Model", model: "test-model" },
    ],
  } as any;
  state.config.config.selectedModelByRole = {
    ...state.config.config.selectedModelByRole,
    chat: { title: "Test Model", model: "test-model" },
  } as any;
  return state;
}

describe("executeSystemCommand host actions", () => {
  it("/model bare requests the model picker", async () => {
    const store = createMockStore(stateWithModel());
    await (store.dispatch as any)(
      executeSystemCommand({ name: "model", args: [] }),
    );
    expect((store.getState() as any).ui.modelPickerOpenRequests).toBe(1);
  });

  it("/model <name> switches the selected model in redux", async () => {
    const store = createMockStore(stateWithModel());
    await (store.dispatch as any)(
      executeSystemCommand({ name: "model", args: ["DeepSeek Flash"] }),
    );
    expect(
      (store.getState() as any).config.config.selectedModelByRole.chat?.title,
    ).toBe("DeepSeek Flash");
  });

  it("/resume bare requests the history popover", async () => {
    const store = createMockStore(stateWithModel());
    await (store.dispatch as any)(
      executeSystemCommand({ name: "resume", args: [] }),
    );
    expect((store.getState() as any).ui.historyPopoverOpenRequests).toBe(1);
  });

  it("/plugins asks Layout to navigate to the plugins config tab", async () => {
    const store = createMockStore(stateWithModel());
    await (store.dispatch as any)(
      executeSystemCommand({ name: "plugins", args: [] }),
    );
    expect((store.getState() as any).ui.pendingRoute).toBe(
      "/config?tab=plugins",
    );
  });

  it("unknown host actions degrade to a local error entry", async () => {
    const store = createMockStore(stateWithModel());
    store.mockIdeMessenger.responseHandlers["commands/execute"] =
      (async () => ({
        type: "hostAction",
        action: { kind: "teleport" },
      })) as any;
    const result = await (store.dispatch as any)(
      executeSystemCommand({ name: "model", args: [] }),
    );
    expect(result.payload.type).toBe("hostAction");
    const messages = (store.getState() as any).session.localCommandMessages;
    const last = messages[messages.length - 1];
    expect(last.error).toBe(true);
    expect(last.text).toContain("does not know");
  });

  it("/compact is refused while streaming without calling the host", async () => {
    const state = stateWithModel();
    state.session.isStreaming = true;
    const store = createMockStore(state);
    const execute = vi.fn(async () => ({ type: "none" }));
    store.mockIdeMessenger.responseHandlers["commands/execute"] =
      execute as any;
    const result = await (store.dispatch as any)(
      executeSystemCommand({ name: "compact", args: [] }),
    );
    expect(execute).not.toHaveBeenCalled();
    expect(result.payload.type).toBe("error");
    expect(result.payload.message).toContain("turn is running");
  });

  it("/model bare with no picker mounted explains instead of dropping", async () => {
    const state = stateWithModel();
    state.ui.modelPickerMounted = 0;
    const store = createMockStore(state);
    await (store.dispatch as any)(
      executeSystemCommand({ name: "model", args: [] }),
    );
    expect((store.getState() as any).ui.modelPickerOpenRequests).toBe(0);
    const messages = (store.getState() as any).session.localCommandMessages;
    expect(messages.at(-1).error).toBe(true);
    expect(messages.at(-1).text).toContain("isn't visible");
  });

  it("/resume bare with no popover mounted explains instead of dropping", async () => {
    const state = stateWithModel();
    state.ui.historyPopoverMounted = 0;
    const store = createMockStore(state);
    await (store.dispatch as any)(
      executeSystemCommand({ name: "resume", args: [] }),
    );
    expect((store.getState() as any).ui.historyPopoverOpenRequests).toBe(0);
    const messages = (store.getState() as any).session.localCommandMessages;
    expect(messages.at(-1).error).toBe(true);
    expect(messages.at(-1).text).toContain("isn't visible");
  });

  it("a second /compact while one is in flight is refused locally", async () => {
    const state = stateWithModel();
    state.commands.compactingSessionIds = [state.session.id];
    const store = createMockStore(state);
    const execute = vi.fn(async () => ({ type: "none" }));
    store.mockIdeMessenger.responseHandlers["commands/execute"] =
      execute as any;
    const result = await (store.dispatch as any)(
      executeSystemCommand({ name: "compact", args: [] }),
    );
    expect(execute).not.toHaveBeenCalled();
    expect(result.payload.type).toBe("error");
    expect(result.payload.message).toContain("already in progress");
  });

  it("compacted change for a session no longer open does not yank the view back", async () => {
    const state = stateWithModel();
    const currentId = state.session.id;
    const store = createMockStore(state);
    const load = vi.fn(async ({ id }: any) => ({
      sessionId: id,
      title: "Other",
      workspaceDirectory: "",
      history: [],
    }));
    store.mockIdeMessenger.responseHandlers["history/load"] = load as any;
    store.mockIdeMessenger.responseHandlers["commands/execute"] =
      (async () => ({
        type: "stateChange",
        change: {
          kind: "compacted",
          sessionId: "some-other-session",
          historyLength: 2,
          message: "Conversation compacted: 9 history items.",
        },
      })) as any;
    await (store.dispatch as any)(
      executeSystemCommand({ name: "compact", args: [] }),
    );
    expect(load).not.toHaveBeenCalled();
    expect((store.getState() as any).session.id).toBe(currentId);
    const messages = (store.getState() as any).session.localCommandMessages;
    expect(messages.at(-1).text).toContain("not open right now");
    expect((store.getState() as any).commands.compactingSessionIds).toEqual([]);
  });

  it("compacted change for the open session reloads it", async () => {
    const state = stateWithModel();
    const currentId = state.session.id;
    const store = createMockStore(state);
    const load = vi.fn(async ({ id }: any) => ({
      sessionId: id,
      title: "Compacted title",
      workspaceDirectory: "",
      history: [
        {
          message: { role: "assistant", content: "summary" },
          contextItems: [],
        },
      ],
    }));
    store.mockIdeMessenger.responseHandlers["history/load"] = load as any;
    store.mockIdeMessenger.responseHandlers["commands/execute"] =
      (async () => ({
        type: "stateChange",
        change: {
          kind: "compacted",
          sessionId: currentId,
          historyLength: 1,
          message: "Conversation compacted.",
        },
      })) as any;
    await (store.dispatch as any)(
      executeSystemCommand({ name: "compact", args: [] }),
    );
    expect(load).toHaveBeenCalledWith({ id: currentId, purpose: "display" });
    expect((store.getState() as any).session.title).toBe("Compacted title");
  });

  it("another session compacting does not block this session's /compact", async () => {
    const state = stateWithModel();
    state.commands.compactingSessionIds = ["some-other-session"];
    const store = createMockStore(state);
    const execute = vi.fn(async () => ({
      type: "message",
      text: "done",
      localOnly: true,
    }));
    store.mockIdeMessenger.responseHandlers["commands/execute"] =
      execute as any;
    await (store.dispatch as any)(
      executeSystemCommand({ name: "compact", args: [] }),
    );
    expect(execute).toHaveBeenCalled();
    // The other session's in-flight marker survives this command.
    expect((store.getState() as any).commands.compactingSessionIds).toEqual([
      "some-other-session",
    ]);
  });
});
