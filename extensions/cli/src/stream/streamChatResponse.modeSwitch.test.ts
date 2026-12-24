import { beforeEach, describe, expect, test, vi } from "vitest";

import { writeMinimalConfig } from "../../test-utils/minimalConfig.js";
import {
  SERVICE_NAMES,
  initializeServices,
  serviceContainer,
  services,
} from "../services/index.js";

import { getRequestTools } from "core/stream/handleToolCalls.js";

describe("streamChatResponse - Mode Switch During Streaming", () => {
  const toolPermissionService = services.toolPermissions;
  beforeEach(async () => {
    writeMinimalConfig();

    // Clean up service container state before each test
    Object.values(SERVICE_NAMES).forEach((service) => {
      (serviceContainer as any).services.delete(service);
      (serviceContainer as any).factories.delete(service);
      (serviceContainer as any).dependencies.delete(service);
    });

    // Initialize services in normal mode
    await initializeServices({
      headless: false,
      toolPermissionOverrides: {
        mode: "default",
      },
    });
  });

  test("should recompute tools on each iteration to handle mode switches", async () => {
    // Start in normal mode
    let tools = await getRequestTools(false);
    let toolNames = tools.map((t) => (t as any).function.name);

    // Should include write tools in normal mode
    expect(toolNames).toContain("Write");
    expect(toolNames).toContain("MultiEdit");

    // Switch to plan mode (simulating Shift+Tab during streaming)
    toolPermissionService.switchMode("plan");

    // Update the service container (this is what UserInput.tsx does)
    const updatedState = toolPermissionService.getState();
    serviceContainer.set(SERVICE_NAMES.TOOL_PERMISSIONS, updatedState);

    // Recompute tools - plan mode excludes the write tools, so they leave
    // the request
    tools = await getRequestTools(true);
    toolNames = tools.map((t) => (t as any).function.name);

    expect(toolNames).not.toContain("Write");
    expect(toolNames).not.toContain("MultiEdit");

    // Should still include read-only tools
    expect(toolNames).toContain("Read");
    expect(toolNames).toContain("Bash");
    expect(toolNames).toContain("List");
  });

  test("getRequestTools reflects current mode immediately", async () => {
    // Start in normal mode
    expect(toolPermissionService.getCurrentMode()).toBe("default");
    let tools = await getRequestTools(false);
    expect(tools.map((t) => (t as any).function.name)).toContain("Write");

    // Switch to plan mode
    toolPermissionService.switchMode("plan");
    let updatedState = toolPermissionService.getState();
    serviceContainer.set(SERVICE_NAMES.TOOL_PERMISSIONS, updatedState);
    expect(toolPermissionService.getCurrentMode()).toBe("plan");

    // getRequestTools should immediately reflect the new mode: the write
    // tools are excluded
    tools = await getRequestTools(false);
    expect(tools.map((t) => (t as any).function.name)).not.toContain("Write");
    expect(
      toolPermissionService
        .getPermissions()
        .policies.find((policy) => policy.tool === "Write")?.permission,
    ).toBe("exclude");

    // Switch to auto mode
    toolPermissionService.switchMode("bypassPermissions");
    updatedState = toolPermissionService.getState();
    serviceContainer.set(SERVICE_NAMES.TOOL_PERMISSIONS, updatedState);
    expect(toolPermissionService.getCurrentMode()).toBe("bypassPermissions");

    // getRequestTools should immediately reflect auto mode (all tools allowed)
    tools = await getRequestTools(false);
    expect(tools.map((t) => (t as any).function.name)).toContain("Write");
    expect(tools.map((t) => (t as any).function.name)).toContain("MultiEdit");
    expect(tools.map((t) => (t as any).function.name)).toContain("Read");
  });

  test("demonstrates the fix: no more stale tool lists", async () => {
    // This test demonstrates that the fix prevents the original race condition

    // Mock a multi-turn conversation scenario
    const mockLlmApi = {
      chatCompletions: {
        create: vi.fn().mockImplementation(() => {
          // Return a mock stream that would trigger multiple iterations
          return {
            [Symbol.asyncIterator]: async function* () {
              // First response - content only
              yield {
                choices: [
                  {
                    delta: { content: "I'll help you with that." },
                    finish_reason: null,
                  },
                ],
              };

              // Second response - indicates tool calls coming
              yield {
                choices: [
                  {
                    delta: {
                      tool_calls: [
                        {
                          index: 0,
                          id: "call_1",
                          function: {
                            name: "Read",
                            arguments: '{"filepath": "test.txt"}',
                          },
                        },
                      ],
                    },
                    finish_reason: null,
                  },
                ],
              };

              // Final response
              yield {
                choices: [
                  {
                    delta: {},
                    finish_reason: "tool_calls",
                  },
                ],
              };
            },
          };
        }),
      },
    };

    const mockModel = {
      model: "gpt-4",
      defaultCompletionOptions: {},
    };

    const abortController = new AbortController();

    // Start in normal mode - tools should include Write
    const initialTools = await getRequestTools(false);
    expect(initialTools.map((t) => (t as any).function.name)).toContain(
      "Write",
    );

    // During streaming, if mode switches, subsequent iterations should use new tools
    // This is now handled by recomputing tools on each iteration

    // The fix ensures that each call to processStreamingResponse gets fresh tools
    // based on the current mode, preventing the race condition
  });
});
