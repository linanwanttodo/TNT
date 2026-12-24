import { beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("core/hooks/fireHook.js", () => ({
  firePostToolUse: vi.fn(async () => ({ blocked: false })),
  firePostToolUseFailure: vi.fn(async () => ({ blocked: false })),
}));

vi.mock("core/tools/executeToolCall.js", () => ({
  executeToolCall: vi.fn(),
}));

import { executeToolCall } from "core/tools/executeToolCall.js";

import { dispatchApprovedCall } from "core/stream/toolDispatch.js";

const execute = vi.mocked(executeToolCall);

function approvedCall(id: string) {
  return {
    id,
    name: "Write",
    arguments: {},
    argumentsStr: "{}",
    startNotified: false,
    tool: { name: "Write", run: async () => "" },
  } as any;
}

beforeEach(() => {
  vi.clearAllMocks();
});

describe("dispatch after the user stops the turn", () => {
  it("does not execute an approved call when the signal is already aborted", async () => {
    const controller = new AbortController();
    controller.abort();
    const call = approvedCall("call-1");
    const entriesByIndex = new Map();

    await dispatchApprovedCall({
      index: 0,
      call,
      effectiveCall: call,
      plannedKeys: [],
      parallelCount: 1,
      preHook: { blocked: false } as any,
      entriesByIndex,
      signal: controller.signal,
    });

    expect(execute).not.toHaveBeenCalled();
    expect(entriesByIndex.get(0)).toMatchObject({ status: "canceled" });
  });

  it("does not execute a call that was waiting on the gate when the stop lands", async () => {
    const controller = new AbortController();
    let releaseFirst: () => void = () => {};
    execute.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          releaseFirst = () => resolve("first done" as any);
        }),
    );
    execute.mockResolvedValue("second done" as any);

    const entriesByIndex = new Map();
    const first = approvedCall("call-1");
    const second = approvedCall("call-2");
    const sharedKey = ["write:/tmp/x"];
    const firstDispatch = dispatchApprovedCall({
      index: 0,
      call: first,
      effectiveCall: first,
      plannedKeys: sharedKey,
      parallelCount: 2,
      preHook: { blocked: false } as any,
      entriesByIndex,
      signal: controller.signal,
    });
    const secondDispatch = dispatchApprovedCall({
      index: 1,
      call: second,
      effectiveCall: second,
      plannedKeys: sharedKey,
      parallelCount: 2,
      preHook: { blocked: false } as any,
      entriesByIndex,
      signal: controller.signal,
    });

    // Let the first call claim the gate, then stop the turn while the
    // second is still queued behind it.
    await vi.waitFor(() => expect(execute).toHaveBeenCalledTimes(1));
    controller.abort();
    releaseFirst();
    await Promise.all([firstDispatch, secondDispatch]);

    expect(execute).toHaveBeenCalledTimes(1);
    expect(entriesByIndex.get(1)).toMatchObject({ status: "canceled" });
  });
});
