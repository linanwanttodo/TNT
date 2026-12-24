import { PermissionEngine } from "core/permissions/engine.js";
import { ruleListsToPolicies } from "core/permissions/rules.js";
import type { PreprocessedToolCall } from "core/tools/types.js";
import { describe, expect, it, vi } from "vitest";

// The process-wide service registry drags in the whole CLI; this
// test supplies its own engine services through the run context.
vi.mock("../services/index.js", () => ({ services: {} }));
vi.mock("core/hooks/fireHook.js", () => ({
  fireNotification: vi.fn(async () => ({ blocked: false, results: [] })),
  firePermissionRequest: vi.fn(async () => ({
    blocked: false,
    results: [],
  })),
}));
// The CLI checker shim registers the built-in tool catalog, which
// drags in every tool; the core checker is the same judgment without
// the catalog.
vi.mock("core/permissions/toolPermissionChecker.js", async () => {
  const core = await import("core/permissions/permissionChecker.js");
  return { checkToolPermission: core.checkToolPermission };
});

import {
  runWithEngineServices,
  type EngineServices,
} from "../engine/context.js";

import { checkToolPermissionApproval } from "core/stream/permissionFlow.js";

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

/**
 * External audit #16 I11: choosing Always re-resolves the engine's
 * policy table, but the caller still holds the table snapshot it
 * captured before the grant. The next call judged against that stale
 * snapshot prompted again for what was just granted. The engine now
 * recognizes its own issued tables, and the grant mirrors the new
 * table into host state.
 */
describe("CLI Always grant syncs the caller policy table", () => {
  it("does not prompt again on the next matching call", async () => {
    const rules: string[] = [];
    const engine = new PermissionEngine({
      mode: "default",
      ruleRepository: {
        loadPolicies: () => ruleListsToPolicies({ allow: rules }),
        appendAllowRule: async (rule: string) => {
          rules.push(rule);
        },
      },
    });
    const refreshFromEngine = vi.fn();
    const services = {
      chatHistory: { getHistory: () => [] },
      toolPermissions: {
        isHeadless: () => false,
        getState: () => engine.state,
        getCurrentMode: () => engine.currentMode,
        refreshFromEngine,
      },
      systemMessage: {
        getSystemMessage: () => "",
        getSystemMessageSections: () => [],
      },
      model: { getState: () => ({}) },
      permissionEngine: engine,
      permissionManager: engine.manager,
    } as unknown as EngineServices;

    const onAsk = vi.fn((_name: string, _args: unknown, requestId: string) => {
      engine.manager.answerRequest(requestId, "always");
    });

    await runWithEngineServices(services, async () => {
      // The snapshot a caller captures before the first call, exactly
      // as toolExecution reads it from service state.
      const staleTable = engine.state.permissions;

      const first = await checkToolPermissionApproval(
        staleTable,
        bashCall("npm test"),
        { onToolPermissionRequest: onAsk },
      );
      expect(first.approved).toBe(true);
      expect(onAsk).toHaveBeenCalledTimes(1);
      expect(rules).toEqual(["Bash(npm test*)"]);
      expect(refreshFromEngine).toHaveBeenCalledTimes(1);

      // Same stale snapshot, different arguments the grant covers:
      // no second prompt.
      const second = await checkToolPermissionApproval(
        staleTable,
        bashCall("npm test --watch"),
        { onToolPermissionRequest: onAsk },
      );
      expect(second.approved).toBe(true);
      expect(onAsk).toHaveBeenCalledTimes(1);
    });
    engine.dispose();
  });

  it("a delegated caller table still judges on its own", async () => {
    const engine = new PermissionEngine({ mode: "default" });
    const services = {
      chatHistory: { getHistory: () => [] },
      toolPermissions: {
        isHeadless: () => false,
        getState: () => engine.state,
        getCurrentMode: () => engine.currentMode,
      },
      systemMessage: {
        getSystemMessage: () => "",
        getSystemMessageSections: () => [],
      },
      model: { getState: () => ({}) },
      permissionEngine: engine,
      permissionManager: engine.manager,
    } as unknown as EngineServices;
    const onAsk = vi.fn();

    await runWithEngineServices(services, async () => {
      // A narrowed delegated table that excludes Bash must not be
      // widened by the engine's own (more permissive) table.
      const result = await checkToolPermissionApproval(
        { policies: [{ tool: "Bash", permission: "exclude" }] },
        bashCall("ls -la"),
        { onToolPermissionRequest: onAsk },
      );
      expect(result.approved).toBe(false);
      expect(result.denialReason).toBe("policy");
      expect(onAsk).not.toHaveBeenCalled();
    });
    engine.dispose();
  });
});
