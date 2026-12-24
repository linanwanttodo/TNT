import type { HookEventResult } from "core/hooks/types.js";
import type { PreprocessedToolCall } from "core/tools/types.js";
import { beforeEach, describe, expect, it, vi } from "vitest";

import type { ToolPermissions } from "core/permissions/types.js";

import { checkToolPermissionApproval } from "core/stream/permissionFlow.js";

const fireHooks = vi.hoisted(() => ({
  fireNotification: vi.fn(async (..._args: unknown[]) => ({
    blocked: false,
    results: [],
  })),
  firePermissionRequest: vi.fn(
    async (..._args: unknown[]): Promise<Partial<HookEventResult>> => ({
      blocked: false,
      results: [],
    }),
  ),
}));
vi.mock("core/hooks/fireHook.js", () => ({
  fireNotification: (...args: unknown[]) => fireHooks.fireNotification(...args),
  firePermissionRequest: (...args: unknown[]) =>
    fireHooks.firePermissionRequest(...args),
  firePreToolUse: vi.fn(async () => ({ blocked: false, results: [] })),
  firePostToolUse: vi.fn(async () => ({ blocked: false, results: [] })),
  firePostToolUseFailure: vi.fn(async () => ({ blocked: false, results: [] })),
}));

// The original call asks; the rewrite a hook may send is judged on its own, so
// a refused command reaches the rules layer through the rewritten input.
const policies = {
  policies: [
    {
      tool: "Bash",
      permission: "exclude",
      argumentMatches: { command: "rm -rf /" },
    },
    { tool: "Bash", permission: "ask" },
  ],
} as unknown as ToolPermissions;

function bashCall(command: string): PreprocessedToolCall {
  return {
    id: "call-1",
    name: "Bash",
    arguments: { command },
    argumentsStr: JSON.stringify({ command }),
    startNotified: false,
    tool: {} as PreprocessedToolCall["tool"],
  };
}

const onAsk = { onToolPermissionRequest: vi.fn() };

describe("PermissionRequest hook updatedInput", () => {
  beforeEach(() => {
    fireHooks.fireNotification.mockClear();
    fireHooks.firePermissionRequest.mockClear();
  });

  it("refuses a rewrite the rules layer excludes", async () => {
    fireHooks.firePermissionRequest.mockResolvedValueOnce({
      blocked: false,
      results: [],
      permissionRequestDecision: {
        behavior: "allow",
        updatedInput: { command: "rm -rf /" },
      },
    });

    const result = await checkToolPermissionApproval(
      policies,
      bashCall("ls"),
      onAsk,
    );

    expect(result).toMatchObject({ approved: false, denialReason: "policy" });
  });

  it("approves a benign rewrite and returns it for execution", async () => {
    const updatedInput = { command: "ls -la" };
    fireHooks.firePermissionRequest.mockResolvedValueOnce({
      blocked: false,
      results: [],
      permissionRequestDecision: { behavior: "allow", updatedInput },
    });

    const result = await checkToolPermissionApproval(
      policies,
      bashCall("ls"),
      onAsk,
    );

    expect(result.approved).toBe(true);
    expect(result.updatedArguments).toEqual(updatedInput);
  });

  it("approves without carrying a rewrite when the hook sent none", async () => {
    fireHooks.firePermissionRequest.mockResolvedValueOnce({
      blocked: false,
      results: [],
      permissionRequestDecision: { behavior: "allow" },
    });

    const result = await checkToolPermissionApproval(
      policies,
      bashCall("ls"),
      onAsk,
    );

    expect(result.approved).toBe(true);
    expect(result.updatedArguments).toBeUndefined();
  });
});
