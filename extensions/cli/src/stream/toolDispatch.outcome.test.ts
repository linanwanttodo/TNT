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

function bashCall() {
  return {
    id: "call-1",
    name: "Bash",
    arguments: { command: "npm test" },
    argumentsStr: '{"command":"npm test"}',
    startNotified: false,
    tool: { name: "Bash", run: async () => "" },
  } as any;
}

beforeEach(() => {
  vi.clearAllMocks();
});

describe("dispatchApprovedCall outcome details", () => {
  it("hands the arguments and raw output to the outcome observer", async () => {
    execute.mockResolvedValue("PASS" as any);
    const onToolOutcome = vi.fn();

    await dispatchApprovedCall({
      index: 0,
      call: bashCall(),
      effectiveCall: bashCall(),
      plannedKeys: [],
      parallelCount: 1,
      preHook: { blocked: false } as any,
      entriesByIndex: new Map(),
      onToolOutcome,
    });

    expect(onToolOutcome).toHaveBeenCalledWith("Bash", true, undefined, {
      arguments: { command: "npm test" },
      output: "PASS",
    });
  });

  it("hands the failed command's text to the outcome observer", async () => {
    const error = new Error("Error (exit code 1): the command failed.");
    execute.mockRejectedValue(error);
    const onToolOutcome = vi.fn();

    await dispatchApprovedCall({
      index: 0,
      call: bashCall(),
      effectiveCall: bashCall(),
      plannedKeys: [],
      parallelCount: 1,
      preHook: { blocked: false } as any,
      entriesByIndex: new Map(),
      onToolOutcome,
    });

    expect(onToolOutcome).toHaveBeenCalledWith("Bash", false, error, {
      arguments: { command: "npm test" },
      output: "Error (exit code 1): the command failed.",
    });
  });

  it("hands the outcome of a run that did not finish to the observer", async () => {
    execute.mockImplementation(async (_call: any, options: any) => {
      options.onOutcome?.({
        status: "timeout",
        reason: "the command timed out before it reported a result",
      });
      return "[Command timed out after 180 seconds of no output]" as any;
    });
    const onToolOutcome = vi.fn();

    await dispatchApprovedCall({
      index: 0,
      call: bashCall(),
      effectiveCall: bashCall(),
      plannedKeys: [],
      parallelCount: 1,
      preHook: { blocked: false } as any,
      entriesByIndex: new Map(),
      onToolOutcome,
    });

    expect(onToolOutcome).toHaveBeenCalledWith("Bash", true, undefined, {
      arguments: { command: "npm test" },
      output: "[Command timed out after 180 seconds of no output]",
      outcome: {
        status: "timeout",
        reason: "the command timed out before it reported a result",
      },
    });
  });
});
