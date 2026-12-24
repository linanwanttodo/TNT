import {
  linkedAbortController,
  PreprocessedToolCall,
} from "core/tools/types.js";
import { describe, expect, it, vi } from "vitest";

import { ToolPermissionManager } from "core/permissions/permissionManager.js";

import { requestUserPermission } from "core/stream/permissionFlow.js";

function askCall(): PreprocessedToolCall {
  return {
    id: "call_1",
    name: "writeFile",
    arguments: { filepath: "/a.txt", content: "data" },
    argumentsStr: "{}",
    startNotified: false,
    tool: {} as PreprocessedToolCall["tool"],
  };
}

describe("permission prompt and turn stop", () => {
  it("settles a pending prompt immediately when the turn is stopped", async () => {
    const manager = new ToolPermissionManager();
    const controller = new AbortController();
    const promise = requestUserPermission(
      askCall(),
      { onToolPermissionRequest: vi.fn() },
      undefined,
      {
        permissionManager: manager,
        timeoutMs: 300_000,
        signal: controller.signal,
      },
    );
    expect(manager.getPendingRequestIds()).toHaveLength(1);

    controller.abort();

    await expect(promise).resolves.toBe(false);
    expect(manager.getPendingRequestIds()).toHaveLength(0);
  });

  it("does not approve when the stop lands before the prompt opens", async () => {
    const manager = new ToolPermissionManager();
    const controller = new AbortController();
    controller.abort();

    await expect(
      requestUserPermission(
        askCall(),
        { onToolPermissionRequest: vi.fn() },
        undefined,
        {
          permissionManager: manager,
          timeoutMs: 300_000,
          signal: controller.signal,
        },
      ),
    ).resolves.toBe(false);
    expect(manager.getPendingRequestIds()).toHaveLength(0);
  });
});

describe("linkedAbortController", () => {
  it("follows the parent signal", () => {
    const parent = new AbortController();
    const child = linkedAbortController(parent.signal);
    expect(child.signal.aborted).toBe(false);
    parent.abort();
    expect(child.signal.aborted).toBe(true);
  });

  it("starts aborted when the parent already aborted", () => {
    const parent = new AbortController();
    parent.abort();
    expect(linkedAbortController(parent.signal).signal.aborted).toBe(true);
    expect(linkedAbortController(undefined).signal.aborted).toBe(false);
  });
});
