import { beforeEach, describe, expect, it, vi } from "vitest";

const mocks = vi.hoisted(() => ({
  addToolResult: vi.fn(),
  dispatchApprovedCall: vi.fn(async () => {}),
  noteToolUpdate: vi.fn(),
  firePreToolUse: vi.fn(async () => ({ blocked: false })),
  checkToolPermissionApproval: vi.fn(async () => ({ approved: true })),
}));

vi.mock("../engine/context.js", () => ({
  engineServices: () => ({
    chatHistory: { addToolResult: mocks.addToolResult },
    toolPermissions: {
      getState: () => ({ permissions: { defaultPermission: "allow" } }),
    },
  }),
}));

vi.mock("../hooks/fireHook.js", () => ({
  firePreToolUse: mocks.firePreToolUse,
}));

vi.mock("../telemetry/telemetryService.js", () => ({
  telemetryService: { logToolResult: vi.fn() },
}));

vi.mock("../tools/index.js", () => ({
  getAllAvailableTools: vi.fn(async () => []),
  validateToolCallArgs: vi.fn(),
  Tool: {},
}));

vi.mock("../tools/inputRepair.js", () => ({
  repairToolInput: (input: unknown) => ({ input, repairs: [] }),
}));

vi.mock("./permissionFlow.js", () => ({
  checkToolPermissionApproval: mocks.checkToolPermissionApproval,
}));

vi.mock("./toolDispatch.js", () => ({
  dispatchApprovedCall: mocks.dispatchApprovedCall,
  noteToolUpdate: mocks.noteToolUpdate,
}));

import { executeStreamedToolCalls } from "./toolExecution.js";

function call(id: string) {
  const tool = {
    name: "Read",
    parameters: { type: "object", properties: {}, required: [] },
    run: vi.fn(),
  };
  return {
    id,
    name: "Read",
    arguments: {},
    argumentsStr: "{}",
    startNotified: false,
    tool,
  } as any;
}

beforeEach(() => {
  vi.clearAllMocks();
});

describe("executeStreamedToolCalls interruptibility", () => {
  it("does not start or prompt any call after the run is aborted", async () => {
    const controller = new AbortController();
    controller.abort();

    const result = await executeStreamedToolCalls(
      [call("call-1"), call("call-2")],
      undefined,
      false,
      undefined,
      { signal: controller.signal },
    );

    expect(mocks.dispatchApprovedCall).not.toHaveBeenCalled();
    expect(mocks.checkToolPermissionApproval).not.toHaveBeenCalled();
    expect(mocks.firePreToolUse).not.toHaveBeenCalled();
    expect(result.chatHistoryEntries).toHaveLength(2);
    for (const entry of result.chatHistoryEntries) {
      expect(entry.status).toBe("canceled");
      expect(String(entry.content)).toContain("interrupted");
    }
    expect(mocks.addToolResult).toHaveBeenCalledTimes(2);
  });
});
