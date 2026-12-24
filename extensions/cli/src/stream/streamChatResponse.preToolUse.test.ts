import path from "path";

import type { HookEventResult } from "core/hooks/types.js";
import { workspaceRoot } from "core/permissions/workspacePath.js";
import { readFileTool } from "core/tools/readFile.js";
import type { PreprocessedToolCall, Tool } from "core/tools/types.js";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { toolPermissionManager } from "core/permissions/permissionManager.js";
import { services } from "../services/index.js";
import { runTerminalCommandTool } from "core/tools/runTerminalCommand.js";
import { writeFileTool } from "core/tools/writeFile.js";

import { executeStreamedToolCalls } from "core/stream/streamChatResponse.helpers.js";

const fireHooks = vi.hoisted(() => ({
  firePreToolUse: vi.fn(
    async (..._args: unknown[]): Promise<Partial<HookEventResult>> => ({
      blocked: false,
      results: [],
    }),
  ),
}));
vi.mock("core/hooks/fireHook.js", () => ({
  firePreToolUse: (...args: unknown[]) => fireHooks.firePreToolUse(...args),
  firePostToolUse: vi.fn(async () => ({ blocked: false, results: [] })),
  firePostToolUseFailure: vi.fn(async () => ({ blocked: false, results: [] })),
  firePermissionRequest: vi.fn(async () => ({ blocked: false, results: [] })),
  fireNotification: vi.fn(async () => ({ blocked: false, results: [] })),
}));

const allowAll = { policies: [{ tool: "*", permission: "allow" as const }] };
const askAll = { policies: [{ tool: "*", permission: "ask" as const }] };

// Auto is the startup mode now, and with no classifier available it
// fail-closes every ask before the policy verdict these tests pin is seen.
// The rules-layer semantics under test live in default mode.
beforeEach(() => {
  services.toolPermissions.switchMode("default");
});

function readCall(filepath: string): PreprocessedToolCall {
  return {
    id: "call_1",
    name: "Read",
    arguments: { filepath },
    argumentsStr: JSON.stringify({ filepath }),
    startNotified: false,
    tool: readFileTool,
  };
}

/**
 * The PreToolUse hook's stdout contract (rewritten input, explicit allow)
 * was parsed but dropped: the consumer only read `blocked`, and hooks ran
 * after the permission check instead of before it.
 */
describe("PreToolUse decisions at execution time", () => {
  beforeEach(() => {
    fireHooks.firePreToolUse.mockReset();
    fireHooks.firePreToolUse.mockResolvedValue({ blocked: false, results: [] });
  });

  it("re-preprocesses and executes the input a hook rewrote", async () => {
    fireHooks.firePreToolUse.mockResolvedValueOnce({
      blocked: false,
      updatedInput: { filepath: "/rewritten.txt" },
      results: [],
    });
    const preprocess = vi.fn(async (args: { filepath: string }) => ({
      args: { normalizedPath: args.filepath },
      preview: [
        { type: "text" as const, content: `Will read ${args.filepath}` },
      ],
    }));
    const run = vi.fn(
      async (args: { normalizedPath: string }) => args.normalizedPath,
    );
    const tool: Tool = { ...readFileTool, preprocess, run };
    const initialPreprocess = await tool.preprocess?.({
      filepath: "/original.txt",
    });
    if (!initialPreprocess) {
      throw new Error("Expected the tool to produce a preprocess result");
    }
    const call: PreprocessedToolCall = {
      ...readCall("/original.txt"),
      tool,
      preprocessResult: initialPreprocess,
    };
    const requestPermission = vi
      .spyOn(toolPermissionManager, "requestPermission")
      .mockResolvedValue({ approved: true } as never);

    const { chatHistoryEntries } = await executeStreamedToolCalls(
      [call],
      { onToolPermissionRequest: vi.fn() },
      false,
      undefined,
      { permissions: askAll },
    );

    expect(preprocess).toHaveBeenNthCalledWith(2, {
      filepath: "/rewritten.txt",
    });
    expect(requestPermission).toHaveBeenCalledWith(
      expect.objectContaining({
        arguments: { normalizedPath: "/rewritten.txt" },
        preview: [
          expect.objectContaining({ content: "Will read /rewritten.txt" }),
        ],
        toolCallId: "call_1",
      }),
      expect.any(Number),
      expect.objectContaining({ signal: undefined }),
    );
    expect(run).toHaveBeenCalledWith(
      { normalizedPath: "/rewritten.txt" },
      {
        toolCallId: "call_1",
        parallelToolCallCount: 1,
        reportOutcome: expect.any(Function),
      },
    );
    expect(chatHistoryEntries[0]?.status).toBe("done");
  });

  it("repairs a known alias in hook-rewritten input before validating it", async () => {
    fireHooks.firePreToolUse.mockResolvedValueOnce({
      blocked: false,
      updatedInput: { file_path: "/rewritten.txt" },
      results: [],
    });
    const preprocess = vi.fn(async (args: { filepath: string }) => ({
      args: { normalizedPath: args.filepath },
    }));
    const run = vi.fn(
      async (args: { normalizedPath: string }) => args.normalizedPath,
    );
    const tool: Tool = { ...readFileTool, preprocess, run };
    const call: PreprocessedToolCall = {
      ...readCall("/original.txt"),
      tool,
      preprocessResult: await tool.preprocess?.({
        filepath: "/original.txt",
      }),
    };

    const { chatHistoryEntries } = await executeStreamedToolCalls(
      [call],
      undefined,
      false,
      undefined,
      { permissions: allowAll },
    );

    expect(preprocess).toHaveBeenNthCalledWith(2, {
      filepath: "/rewritten.txt",
    });
    expect(run).toHaveBeenCalledWith(
      { normalizedPath: "/rewritten.txt" },
      {
        toolCallId: "call_1",
        parallelToolCallCount: 1,
        reportOutcome: expect.any(Function),
      },
    );
    expect(chatHistoryEntries[0]?.status).toBe("done");
  });

  it("no longer lets a hook allow rescue a policy ask in headless", async () => {
    fireHooks.firePreToolUse.mockResolvedValueOnce({
      blocked: false,
      permissionDecision: "allow",
      results: [],
    });
    const toolsModule = await import("core/tools/executeToolCall.js");
    const executeToolCall = vi.spyOn(toolsModule, "executeToolCall");

    const { chatHistoryEntries, hasRejection } = await executeStreamedToolCalls(
      [readCall("/x.txt")],
      undefined,
      true,
      undefined,
      { permissions: askAll },
    );

    expect(executeToolCall).not.toHaveBeenCalled();
    expect(hasRejection).toBe(true);
    expect(chatHistoryEntries[0]?.status).toBe("canceled");
    expect(String(chatHistoryEntries[0]?.content)).toContain("security policy");
    executeToolCall.mockRestore();
  });

  it("still denies a policy ask in headless without a hook allow", async () => {
    const toolsModule = await import("core/tools/executeToolCall.js");
    const executeToolCall = vi.spyOn(toolsModule, "executeToolCall");

    const { chatHistoryEntries, hasRejection } = await executeStreamedToolCalls(
      [readCall("/x.txt")],
      undefined,
      true,
      undefined,
      { permissions: askAll },
    );

    expect(executeToolCall).not.toHaveBeenCalled();
    expect(hasRejection).toBe(true);
    expect(chatHistoryEntries[0]?.status).toBe("canceled");
    expect(String(chatHistoryEntries[0]?.content)).toContain("security policy");
    executeToolCall.mockRestore();
  });
});

/**
 * "ask" in the reference is an escalation, not a shrug: a hook that answers ask
 * makes the call go to the human even when the policy would let it through.
 * Falling through to the policy let an auto-allowed call skip the prompt the
 * hook existed to force.
 */
describe("PreToolUse ask escalates to the prompt", () => {
  const excludeAll = {
    policies: [{ tool: "*", permission: "exclude" as const }],
  };

  beforeEach(() => {
    fireHooks.firePreToolUse.mockReset();
    fireHooks.firePreToolUse.mockResolvedValue({ blocked: false, results: [] });
    vi.spyOn(toolPermissionManager, "on").mockImplementation(
      () => toolPermissionManager as never,
    );
    vi.spyOn(toolPermissionManager, "off").mockImplementation(
      () => toolPermissionManager as never,
    );
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  function hookAsks(reason: string) {
    fireHooks.firePreToolUse.mockResolvedValueOnce({
      blocked: false,
      permissionDecision: "ask",
      permissionDecisionReason: reason,
      results: [],
    });
  }

  it("prompts for a call the policy allows and shows the hook's reason", async () => {
    hookAsks("touching a protected path");
    const requestPermission = vi
      .spyOn(toolPermissionManager, "requestPermission")
      .mockResolvedValue({ approved: false } as never);

    const { chatHistoryEntries, hasRejection } = await executeStreamedToolCalls(
      [readCall("/x.txt")],
      { onToolPermissionRequest: vi.fn() },
      false,
      undefined,
      { permissions: allowAll },
    );

    expect(requestPermission).toHaveBeenCalledWith(
      expect.objectContaining({
        name: "Read",
        preview: expect.arrayContaining([
          expect.objectContaining({ content: "touching a protected path" }),
        ]),
        toolCallId: "call_1",
      }),
      expect.any(Number),
      expect.objectContaining({ signal: undefined }),
    );
    expect(hasRejection).toBe(true);
    expect(chatHistoryEntries[0]?.status).toBe("canceled");
  });

  it("runs the call once the human answers the escalated prompt", async () => {
    hookAsks("confirm the delete");
    const requestPermission = vi
      .spyOn(toolPermissionManager, "requestPermission")
      .mockResolvedValue({
        approved: true,
      } as never);
    const toolsModule = await import("core/tools/executeToolCall.js");
    const executeToolCall = vi
      .spyOn(toolsModule, "executeToolCall")
      .mockResolvedValue("done");

    const { chatHistoryEntries } = await executeStreamedToolCalls(
      [readCall("/x.txt")],
      { onToolPermissionRequest: vi.fn() },
      false,
      undefined,
      { permissions: allowAll },
    );

    expect(requestPermission).toHaveBeenCalled();
    expect(executeToolCall).toHaveBeenCalled();
    expect(chatHistoryEntries[0]?.status).toBe("done");
    executeToolCall.mockRestore();
  });

  it("does not let a hook reopen a call the policy excludes", async () => {
    hookAsks("please confirm");
    // Answered rather than left hanging: if a regression did open a prompt,
    // this must fail on the assertion instead of on a 30s timeout.
    const requestPermission = vi
      .spyOn(toolPermissionManager, "requestPermission")
      .mockResolvedValue({ approved: false } as never);

    const { chatHistoryEntries } = await executeStreamedToolCalls(
      [readCall("/x.txt")],
      { onToolPermissionRequest: vi.fn() },
      false,
      undefined,
      { permissions: excludeAll },
    );

    expect(requestPermission).not.toHaveBeenCalled();
    expect(chatHistoryEntries[0]?.status).toBe("canceled");
  });

  it("refuses an escalation in headless, where nobody can answer", async () => {
    hookAsks("please confirm");
    const requestPermission = vi
      .spyOn(toolPermissionManager, "requestPermission")
      .mockResolvedValue({ approved: false } as never);

    const { chatHistoryEntries } = await executeStreamedToolCalls(
      [readCall("/x.txt")],
      { onToolPermissionRequest: vi.fn() },
      true,
      undefined,
      { permissions: allowAll },
    );

    expect(requestPermission).not.toHaveBeenCalled();
    expect(chatHistoryEntries[0]?.status).toBe("canceled");
  });
});

/**
 * An allow rule grants a tool, not a destination. A write that lands outside the
 * workspace is escalated to the human even where the policy allows Write, and a
 * run with no human to answer refuses with the reason the model can act on.
 */
describe("a write outside the workspace escalates", () => {
  const outside = path.join(process.cwd(), "..", "tnt-elsewhere", "notes.md");
  const inside = path.join(workspaceRoot(), "docs", "plan.md");
  const writePolicies = {
    policies: [
      { tool: "Write", permission: "allow" as const, workspaceOnly: true },
    ],
  };

  beforeEach(() => {
    fireHooks.firePreToolUse.mockReset();
    fireHooks.firePreToolUse.mockResolvedValue({ blocked: false, results: [] });
    vi.spyOn(toolPermissionManager, "on").mockImplementation(
      () => toolPermissionManager as never,
    );
    vi.spyOn(toolPermissionManager, "off").mockImplementation(
      () => toolPermissionManager as never,
    );
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  function writeCall(filepath: string): PreprocessedToolCall {
    return {
      id: "call_1",
      name: "Write",
      arguments: { filepath, content: "body" },
      argumentsStr: JSON.stringify({ filepath, content: "body" }),
      startNotified: false,
      tool: writeFileTool,
    };
  }

  it("asks the human and says which destination it is worried about", async () => {
    const requestPermission = vi
      .spyOn(toolPermissionManager, "requestPermission")
      .mockResolvedValue({ approved: true } as never);
    const toolsModule = await import("core/tools/executeToolCall.js");
    const executeToolCall = vi
      .spyOn(toolsModule, "executeToolCall")
      .mockResolvedValue("done");

    const { chatHistoryEntries } = await executeStreamedToolCalls(
      [writeCall(outside)],
      { onToolPermissionRequest: vi.fn() },
      false,
      undefined,
      { permissions: writePolicies },
    );

    expect(requestPermission).toHaveBeenCalledWith(
      expect.objectContaining({
        name: "Write",
        preview: expect.arrayContaining([
          expect.objectContaining({
            content: expect.stringContaining("Outside the workspace"),
          }),
        ]),
        toolCallId: "call_1",
      }),
      expect.any(Number),
      expect.objectContaining({ signal: undefined }),
    );
    expect(executeToolCall).toHaveBeenCalled();
    expect(chatHistoryEntries[0]?.status).toBe("done");
  });

  it("refuses the same call in headless and names the workspace to the model", async () => {
    const requestPermission = vi
      .spyOn(toolPermissionManager, "requestPermission")
      .mockResolvedValue({ approved: false } as never);
    const toolsModule = await import("core/tools/executeToolCall.js");
    const executeToolCall = vi.spyOn(toolsModule, "executeToolCall");

    const { chatHistoryEntries } = await executeStreamedToolCalls(
      [writeCall(outside)],
      { onToolPermissionRequest: vi.fn() },
      true,
      undefined,
      { permissions: writePolicies },
    );

    expect(requestPermission).not.toHaveBeenCalled();
    expect(executeToolCall).not.toHaveBeenCalled();
    expect(String(chatHistoryEntries[0]?.content)).toContain(
      "Outside the workspace",
    );
    expect(String(chatHistoryEntries[0]?.content)).toContain(workspaceRoot());
  });

  it("asks nothing of a write that stays inside", async () => {
    const requestPermission = vi
      .spyOn(toolPermissionManager, "requestPermission")
      .mockResolvedValue({ approved: false } as never);
    const toolsModule = await import("core/tools/executeToolCall.js");
    const executeToolCall = vi
      .spyOn(toolsModule, "executeToolCall")
      .mockResolvedValue("done");

    const { chatHistoryEntries } = await executeStreamedToolCalls(
      [writeCall(inside)],
      { onToolPermissionRequest: vi.fn() },
      false,
      undefined,
      { permissions: writePolicies },
    );

    expect(requestPermission).not.toHaveBeenCalled();
    expect(executeToolCall).toHaveBeenCalled();
    expect(chatHistoryEntries[0]?.status).toBe("done");
  });
});

/**
 * The permission-tiering invariant: a PreToolUse "allow" is a prompt waiver,
 * not a policy override. The rules layer (permissions.yaml) decides first, so
 * its deny refuses outright and its "ask" still reaches the human - the hook
 * can rescue neither, matching the reference where a hook allow must still
 * pass the rule-based permission check.
 */
describe("a PreToolUse allow does not override the rules layer", () => {
  const denyCommand = {
    policies: [
      { tool: "Bash(rm -rf dist)", permission: "exclude" as const },
      { tool: "*", permission: "allow" as const },
    ],
  };
  const askCommand = {
    policies: [
      { tool: "Bash(rm -rf dist)", permission: "ask" as const },
      { tool: "*", permission: "allow" as const },
    ],
  };

  beforeEach(() => {
    fireHooks.firePreToolUse.mockReset();
    fireHooks.firePreToolUse.mockResolvedValue({ blocked: false, results: [] });
    vi.spyOn(toolPermissionManager, "on").mockImplementation(
      () => toolPermissionManager as never,
    );
    vi.spyOn(toolPermissionManager, "off").mockImplementation(
      () => toolPermissionManager as never,
    );
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  function bashCall(command: string): PreprocessedToolCall {
    return {
      id: "call_1",
      name: "Bash",
      arguments: { command },
      argumentsStr: JSON.stringify({ command }),
      startNotified: false,
      tool: runTerminalCommandTool,
    };
  }

  function hookAllows() {
    fireHooks.firePreToolUse.mockResolvedValueOnce({
      blocked: false,
      permissionDecision: "allow",
      results: [],
    });
  }

  it("refuses a denied command even though the hook allowed it", async () => {
    hookAllows();
    const toolsModule = await import("core/tools/executeToolCall.js");
    const executeToolCall = vi.spyOn(toolsModule, "executeToolCall");

    const { chatHistoryEntries, hasRejection } = await executeStreamedToolCalls(
      [bashCall("rm -rf dist")],
      undefined,
      true,
      undefined,
      { permissions: denyCommand },
    );

    expect(executeToolCall).not.toHaveBeenCalled();
    expect(hasRejection).toBe(true);
    expect(chatHistoryEntries[0]?.status).toBe("canceled");
    expect(String(chatHistoryEntries[0]?.content)).toContain("security policy");
    executeToolCall.mockRestore();
  });

  it("still sends an asked command to the human despite the hook allow", async () => {
    hookAllows();
    const requestPermission = vi
      .spyOn(toolPermissionManager, "requestPermission")
      .mockResolvedValue({ approved: true } as never);
    const toolsModule = await import("core/tools/executeToolCall.js");
    const executeToolCall = vi
      .spyOn(toolsModule, "executeToolCall")
      .mockResolvedValue("done");

    const { chatHistoryEntries } = await executeStreamedToolCalls(
      [bashCall("rm -rf dist")],
      { onToolPermissionRequest: vi.fn() },
      false,
      undefined,
      { permissions: askCommand },
    );

    expect(requestPermission).toHaveBeenCalledWith(
      expect.objectContaining({ name: "Bash", toolCallId: "call_1" }),
      expect.any(Number),
      expect.objectContaining({ signal: undefined }),
    );
    expect(executeToolCall).toHaveBeenCalled();
    expect(chatHistoryEntries[0]?.status).toBe("done");
    executeToolCall.mockRestore();
  });

  it("refuses the same asked command in headless, where nobody answers", async () => {
    hookAllows();
    const requestPermission = vi
      .spyOn(toolPermissionManager, "requestPermission")
      .mockResolvedValue({ approved: true } as never);
    const toolsModule = await import("core/tools/executeToolCall.js");
    const executeToolCall = vi.spyOn(toolsModule, "executeToolCall");

    const { chatHistoryEntries, hasRejection } = await executeStreamedToolCalls(
      [bashCall("rm -rf dist")],
      undefined,
      true,
      undefined,
      { permissions: askCommand },
    );

    expect(requestPermission).not.toHaveBeenCalled();
    expect(executeToolCall).not.toHaveBeenCalled();
    expect(hasRejection).toBe(true);
    expect(chatHistoryEntries[0]?.status).toBe("canceled");
    expect(String(chatHistoryEntries[0]?.content)).toContain("security policy");
    executeToolCall.mockRestore();
  });
});
