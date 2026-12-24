import { runTerminalCommandTool } from "core/tools/runTerminalCommand.js";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { services } from "../../services/index.js";

import { handleBashModeProcessing } from "./useChat.shellMode.js";

// Mock the runTerminalCommandTool with the correct path for the import in shellMode.ts
vi.mock("core/tools/runTerminalCommand.js", () => ({
  runTerminalCommandTool: {
    run: vi.fn(),
  },
}));

// Mock the services
vi.mock("../../services/index.js", () => ({
  services: {
    chatHistory: {
      addAssistantMessage: vi.fn(),
      updateToolStatus: vi.fn(),
      addToolResult: vi.fn(),
    },
  },
}));

const { permissionState, firePreToolUseMock } = vi.hoisted(() => ({
  permissionState: {
    policies: [{ tool: "Bash", permission: "allow" }],
  } as { policies: Array<{ tool: string; permission: string }> },
  firePreToolUseMock: vi.fn(),
}));

vi.mock("core/engine/context.js", () => ({
  registerDefaultEngineServices: () => {},
  engineServices: () => ({
    toolPermissions: {
      getState: () => ({ permissions: permissionState }),
      isHeadless: () => false,
    },
  }),
}));

vi.mock("core/hooks/fireHook.js", () => ({
  firePreToolUse: firePreToolUseMock,
  firePermissionRequest: vi.fn(async () => ({
    blocked: false,
    results: [],
  })),
  fireNotification: vi.fn(async () => ({ blocked: false, results: [] })),
}));

describe("handleBashModeProcessing", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    permissionState.policies = [{ tool: "Bash", permission: "allow" }];
    firePreToolUseMock.mockResolvedValue({ blocked: false, results: [] });
  });

  it("should detect bash mode when message starts with !", async () => {
    const mockRun = vi.mocked(runTerminalCommandTool.run);
    mockRun.mockResolvedValue(
      "total 5\ndrwxr-xr-x 2 user user 4096 Jan 1 12:00 .\ndrwxr-xr-x 3 user user 4096 Jan 1 12:00 ..",
    );

    const result = await handleBashModeProcessing("!ls -la");

    expect(result).toBe(null); // Processed, no further handling needed
    expect(services.chatHistory.addAssistantMessage).toHaveBeenCalled();
    expect(services.chatHistory.updateToolStatus).toHaveBeenCalledWith(
      expect.any(String),
      "calling",
    );

    // Use vi.waitFor to wait for async operations in the void expression
    await vi.waitFor(
      () => {
        expect(mockRun).toHaveBeenCalledWith(
          { command: "ls -la" },
          { toolCallId: expect.any(String), parallelToolCallCount: 1 },
        );
      },
      { timeout: 1000 },
    );

    await vi.waitFor(
      () => {
        expect(services.chatHistory.addToolResult).toHaveBeenCalledWith(
          expect.any(String),
          "total 5\ndrwxr-xr-x 2 user user 4096 Jan 1 12:00 .\ndrwxr-xr-x 3 user user 4096 Jan 1 12:00 ..",
          "done",
        );
      },
      { timeout: 1000 },
    );
  });

  it("should handle bash command errors", async () => {
    const mockRun = vi.mocked(runTerminalCommandTool.run);
    mockRun.mockRejectedValue(new Error("Command not found"));

    const result = await handleBashModeProcessing("!invalidcommand");

    expect(result).toBe(null); // Processed, no further handling needed
    expect(services.chatHistory.addAssistantMessage).toHaveBeenCalled();
    expect(services.chatHistory.updateToolStatus).toHaveBeenCalledWith(
      expect.any(String),
      "calling",
    );

    // Use vi.waitFor to wait for async operations in the void expression
    await vi.waitFor(
      () => {
        expect(mockRun).toHaveBeenCalledWith(
          { command: "invalidcommand" },
          { toolCallId: expect.any(String), parallelToolCallCount: 1 },
        );
      },
      { timeout: 1000 },
    );

    await vi.waitFor(
      () => {
        expect(services.chatHistory.addToolResult).toHaveBeenCalledWith(
          expect.any(String),
          "Bash command failed: Command not found",
          "errored",
        );
      },
      { timeout: 1000 },
    );
  });

  it("should not trigger bash mode for regular messages", async () => {
    const mockRun = vi.mocked(runTerminalCommandTool.run);

    const result = await handleBashModeProcessing("Hello! How are you?");

    expect(result).toBe("Hello! How are you?"); // Pass through unchanged
    expect(mockRun).not.toHaveBeenCalled();
    expect(services.chatHistory.addAssistantMessage).not.toHaveBeenCalled();
  });

  it("should handle empty bash command", async () => {
    const mockRun = vi.mocked(runTerminalCommandTool.run);

    const result = await handleBashModeProcessing("!");

    expect(result).toBe("!"); // Pass through unchanged for empty command
    expect(mockRun).not.toHaveBeenCalled();
    expect(services.chatHistory.addAssistantMessage).not.toHaveBeenCalled();
  });

  it("should block a command refused by a PreToolUse hook", async () => {
    const mockRun = vi.mocked(runTerminalCommandTool.run);
    firePreToolUseMock.mockResolvedValue({
      blocked: true,
      blockReason: "blocked by hook",
      results: [],
    });

    const result = await handleBashModeProcessing("!rm -rf x");

    expect(result).toBe(null);
    expect(mockRun).not.toHaveBeenCalled();
    expect(services.chatHistory.addToolResult).toHaveBeenCalledWith(
      expect.any(String),
      "blocked by hook",
      "canceled",
    );
  });

  it("should refuse a command excluded by the permission policy", async () => {
    const mockRun = vi.mocked(runTerminalCommandTool.run);
    permissionState.policies = [{ tool: "Bash", permission: "exclude" }];

    const result = await handleBashModeProcessing("!ls -la");

    expect(result).toBe(null);
    expect(mockRun).not.toHaveBeenCalled();
    expect(services.chatHistory.addToolResult).toHaveBeenCalledWith(
      expect.any(String),
      expect.stringMatching(/blocked by security policy/i),
      "canceled",
    );
  });

  it("should handle bash command with leading whitespace", async () => {
    const mockRun = vi.mocked(runTerminalCommandTool.run);
    mockRun.mockResolvedValue("echo test output");

    const result = await handleBashModeProcessing("   !echo hello");

    expect(result).toBe(null); // Processed, no further handling needed
    expect(services.chatHistory.addAssistantMessage).toHaveBeenCalled();

    // Use vi.waitFor to wait for async operations in the void expression
    await vi.waitFor(
      () => {
        expect(mockRun).toHaveBeenCalledWith(
          { command: "echo hello" },
          { toolCallId: expect.any(String), parallelToolCallCount: 1 },
        );
      },
      { timeout: 1000 },
    );

    await vi.waitFor(
      () => {
        expect(services.chatHistory.addToolResult).toHaveBeenCalledWith(
          expect.any(String),
          "echo test output",
          "done",
        );
      },
      { timeout: 1000 },
    );
  });
});
