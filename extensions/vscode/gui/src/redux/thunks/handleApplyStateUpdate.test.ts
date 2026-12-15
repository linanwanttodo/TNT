import { ApplyState } from "core";
import { EDIT_MODE_STREAM_ID } from "core/edit/constants";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { RootState } from "../../redux/store";
import { createMockStore, getEmptyRootState } from "../../util/test/mockStore";
import { exitEdit } from "./edit";
import { handleApplyStateUpdate } from "./handleApplyStateUpdate";

vi.mock("./edit", () => ({
  exitEdit: vi.fn(() => ({ type: "edit/exit" })),
}));

function editApplyState(overrides: Partial<ApplyState> = {}): ApplyState {
  return {
    streamId: EDIT_MODE_STREAM_ID,
    status: "streaming",
    ...overrides,
  };
}

describe("handleApplyStateUpdate (edit mode)", () => {
  beforeEach(() => vi.clearAllMocks());

  it("ignores apply states that do not belong to edit mode", async () => {
    const store = createMockStore(getEmptyRootState());

    await (store.dispatch as any)(
      handleApplyStateUpdate(
        editApplyState({ streamId: "some-chat-stream", status: "closed" }),
      ),
    );

    const state = store.getState() as RootState;
    expect(state.editModeState.applyState.status).toBe("not-started");
    expect(state.session.isInEdit).toBe(false);
  });

  it("reflects edit apply progress in edit mode state", async () => {
    const store = createMockStore(getEmptyRootState());
    const state = editApplyState({
      status: "streaming",
      filepath: "/repo/src/a.ts",
      numDiffs: 2,
    });

    await (store.dispatch as any)(handleApplyStateUpdate(state));

    expect(
      (store.getState() as RootState).editModeState.applyState,
    ).toMatchObject({
      status: "streaming",
      filepath: "/repo/src/a.ts",
      numDiffs: 2,
    });
  });

  it("logs the applied edit and leaves edit mode once the stream closes", async () => {
    const initial = getEmptyRootState();
    initial.session.history = [
      {
        message: { role: "assistant", content: "", id: "m1" },
        contextItems: [],
        toolCallStates: [
          {
            toolCallId: "tool-1",
            toolCall: {
              id: "tool-1",
              type: "function",
              function: { name: "edit_file", arguments: "{}" },
            },
            status: "done",
          } as any,
        ],
      },
    ];
    const store = createMockStore(initial);
    const log = vi.fn();
    store.mockIdeMessenger.post = log;

    await (store.dispatch as any)(
      handleApplyStateUpdate(
        editApplyState({ status: "closed", toolCallId: "tool-1" }),
      ),
    );

    expect(log).toHaveBeenCalledWith(
      "devdata/log",
      expect.objectContaining({
        name: "toolUsage",
        data: expect.objectContaining({
          toolCallId: "tool-1",
          accepted: true,
          succeeded: true,
        }),
      }),
    );
    expect(exitEdit).toHaveBeenCalledWith({});
  });
});
