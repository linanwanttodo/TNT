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
    state.commands.compactingSessionId = state.session.id;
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
});
