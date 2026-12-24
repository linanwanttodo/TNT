import { beforeEach, describe, expect, test, vi } from "vitest";

// The engine loads settings rules through the repository port; the
// test controls that list directly.
const repo = vi.hoisted(() => ({
  policies: [] as { tool: string; permission: string }[],
  loads: 0,
}));
vi.mock("core/config/settings.js", () => ({
  permissionRuleRepository: () => ({
    loadPolicies: () => {
      repo.loads += 1;
      return repo.policies;
    },
    appendAllowRule: async () => {},
  }),
}));
import { ToolPermissionPolicy } from "core/permissions/types.js";

import { ToolPermissionService } from "core/services/ToolPermissionService.js";

describe("ToolPermissionService", () => {
  let service: ToolPermissionService;

  beforeEach(() => {
    vi.clearAllMocks();
    repo.policies = [];
    repo.loads = 0;
    service = new ToolPermissionService();
  });

  describe("State Management", () => {
    test("defers engine and rule-repository construction until first use", () => {
      const fresh = new ToolPermissionService();
      expect(repo.loads).toBe(0);
      void fresh.engine.state;
      expect(repo.loads).toBe(1);
    });

    test("should initialize with default state", async () => {
      const state = await service.initialize();

      expect(state.currentMode).toBe("auto");
      expect(state.isHeadless).toBe(false);
      // Default table is present even with no user rules.
      expect(state.permissions.policies.length).toBeGreaterThan(0);
    });

    test("should initialize with runtime overrides", async () => {
      const mockPolicies: ToolPermissionPolicy[] = [
        { tool: "TestTool3", permission: "exclude" },
        { tool: "TestTool2", permission: "ask" },
        { tool: "TestTool1", permission: "allow" },
      ];

      const overrides = {
        allow: ["TestTool1"],
        ask: ["TestTool2"],
        exclude: ["TestTool3"],
      };

      const state = await service.initialize(overrides);

      // Flag policies lead the table, exclude before ask before allow.
      expect(state.permissions.policies.slice(0, 3)).toEqual(mockPolicies);
    });

    test("should initialize with specific mode", async () => {
      const state = await service.initialize({ mode: "plan" });

      expect(state.currentMode).toBe("plan");
      // Plan mode should have mode-specific policies
      expect(state.permissions.policies.length).toBeGreaterThan(0);
      expect(state.permissions.policies).toContainEqual({
        tool: "Write",
        permission: "exclude",
      });
    });
  });

  describe("initializeSync()", () => {
    test("should work synchronously for immediate availability", () => {
      const state = service.initializeSync({ allow: ["Tool1"] });

      expect(state).toBeDefined();
      expect(state.permissions.policies).toContainEqual({
        tool: "Tool1",
        permission: "allow",
      });
    });

    test("should handle empty overrides", () => {
      const state = service.initializeSync({
        allow: [],
        ask: [],
        exclude: [],
      });

      expect(state.permissions.policies.length).toBeGreaterThan(0);
      expect(state.permissions.policies).not.toContainEqual({
        tool: "*",
        permission: "allow",
        allowUnsafeCalls: true,
      });
    });
  });

  describe("Mode-specific policies", () => {
    test("should generate plan mode policies", () => {
      const state = service.initializeSync({ mode: "plan" });
      const policies = state.permissions.policies;

      // Write tools stay available for documentation and are narrowed by path
      expect(policies).toContainEqual({ tool: "Write", permission: "exclude" });
      expect(policies).toContainEqual({ tool: "Edit", permission: "exclude" });

      // Should allow read tools and inspecting shell commands, and only those
      expect(policies).toContainEqual({
        tool: "Bash",
        permission: "allow",
        readOnlyOnly: true,
      });
      expect(policies).toContainEqual({ tool: "Read", permission: "allow" });
      expect(policies).toContainEqual({ tool: "Search", permission: "allow" });
      expect(policies).toContainEqual({ tool: "List", permission: "allow" });

      // Plan mode leaves MCP and other tools at ask
      expect(policies[policies.length - 1]).toEqual({
        tool: "*",
        permission: "ask",
      });
    });

    test("should generate auto mode policies", () => {
      const state = service.initializeSync({ mode: "bypassPermissions" });

      expect(state.permissions.policies).toEqual([
        { tool: "*", permission: "allow", allowUnsafeCalls: true },
      ]);
    });

    test("should generate normal mode policies", () => {
      repo.policies = [
        { tool: "Tool1", permission: "allow" },
        { tool: "Tool2", permission: "ask" },
      ];
      const state = service.initializeSync({ mode: "default" });

      // Settings rules lead, defaults follow.
      expect(state.permissions.policies.slice(0, 2)).toEqual(repo.policies);
    });
  });

  describe("switchMode()", () => {
    beforeEach(() => {});

    test("should switch from normal to plan mode", () => {
      service.initializeSync({ mode: "default" });

      const state = service.switchMode("plan");

      expect(state.currentMode).toBe("plan");
      // Should only have plan mode policies
      expect(state.permissions.policies).toContainEqual({
        tool: "Write",
        permission: "exclude",
      });
      // Should not have user policies
      expect(state.permissions.policies).not.toContainEqual({
        tool: "UserTool1",
        permission: "allow",
      });
    });

    test("switching back re-resolves user policies (no stale snapshot)", () => {
      service.initializeSync({ mode: "default" });
      const originalState = service.getState();

      service.switchMode("plan");
      const backState = service.switchMode("default");

      expect(backState.permissions.policies).toEqual(
        originalState.permissions.policies,
      );
    });

    test("should restore original policies when switching back to normal", () => {
      // Start in normal with user policies
      service.initializeSync({ mode: "default" });
      const originalPolicies = service.getState().permissions.policies;

      // Switch to plan
      service.switchMode("plan");

      // Switch back to normal
      const state = service.switchMode("default");

      // Should restore original user policies
      expect(state.permissions.policies).toEqual(originalPolicies);
    });

    test("should handle multiple mode switches", () => {
      service.initializeSync({ mode: "default" });

      // Switch through all modes
      service.switchMode("plan");
      expect(service.getCurrentMode()).toBe("plan");

      service.switchMode("bypassPermissions");
      expect(service.getCurrentMode()).toBe("bypassPermissions");
      expect(service.getState().permissions.policies).toEqual([
        { tool: "*", permission: "allow", allowUnsafeCalls: true },
      ]);

      service.switchMode("default");
      expect(service.getCurrentMode()).toBe("default");
    });
  });

  describe("updatePermissions()", () => {
    test("should replace all policies", () => {
      service.initializeSync();

      const newPolicies: ToolPermissionPolicy[] = [
        { tool: "NewTool1", permission: "allow" },
        { tool: "NewTool2", permission: "ask" },
      ];

      service.updatePermissions(newPolicies);
      const state = service.getState();

      expect(state.permissions.policies).toEqual(newPolicies);
    });
  });

  describe("getPermissions()", () => {
    test("should return current permissions", () => {
      service.initializeSync({ allow: ["TestTool"] });

      const permissions = service.getPermissions();
      const state = service.getState();

      // getState() returns a deep copy, so references won't match
      expect(permissions).toEqual(state.permissions);
      expect(permissions.policies).toEqual(state.permissions.policies);
    });
  });

  describe("getCurrentMode()", () => {
    test("should return current mode", () => {
      service.initializeSync({ mode: "plan" });
      expect(service.getCurrentMode()).toBe("plan");

      service.switchMode("bypassPermissions");
      expect(service.getCurrentMode()).toBe("bypassPermissions");
    });
  });

  describe("isReady()", () => {
    test("should always return true (service is always ready)", () => {
      // ToolPermissionService is designed to be always ready since it uses synchronous initialization
      expect(service.isReady()).toBe(true);
    });

    test("should return true after initialization", async () => {
      await service.initialize();
      expect(service.isReady()).toBe(true);
    });
  });

  describe("Event Emission", () => {
    test("should emit stateChanged when switching modes", () => {
      service.initializeSync({ mode: "default" });

      const listener = vi.fn();
      service.on("stateChanged", listener);

      service.switchMode("plan");

      expect(listener).toHaveBeenCalledWith(
        expect.objectContaining({ currentMode: "plan" }),
        expect.objectContaining({ currentMode: "default" }),
      );
    });

    test("should emit stateChanged when updating permissions", () => {
      service.initializeSync();

      const listener = vi.fn();
      service.on("stateChanged", listener);

      const newPolicies: ToolPermissionPolicy[] = [
        { tool: "NewTool", permission: "allow" },
      ];
      service.updatePermissions(newPolicies);

      expect(listener).toHaveBeenCalledWith(
        expect.objectContaining({
          permissions: { policies: newPolicies },
        }),
        expect.any(Object),
      );
    });
  });

  describe("Mode Override Behavior", () => {
    test("plan mode should completely override user policies", () => {
      // Initialize with user policies that would allow writes

      const state = service.initializeSync({
        mode: "plan",
        allow: ["Write", "Edit"],
      });

      // Plan mode should override the user preference and narrow these tools
      // to documentation paths
      expect(state.permissions.policies).toContainEqual({
        tool: "Write",
        permission: "exclude",
      });
      expect(state.permissions.policies).toContainEqual({
        tool: "Edit",
        permission: "exclude",
      });
    });

    test("auto mode should completely override user policies", () => {
      // Initialize with user policies that would exclude tools
      const state = service.initializeSync({
        mode: "bypassPermissions",
        exclude: ["DangerousTool"],
      });

      // Bypass allows everything except a flag ban, which still applies.
      expect(state.permissions.policies).toEqual([
        { tool: "DangerousTool", permission: "exclude" },
        { tool: "*", permission: "allow", allowUnsafeCalls: true },
      ]);
    });
  });

  describe("Headless Mode Behavior", () => {
    test("headless does not change the policy table", () => {
      const headless = service.initializeSync({ isHeadless: true });
      const interactive = new ToolPermissionService().initializeSync({
        isHeadless: false,
      });
      expect(headless.permissions.policies).toEqual(
        interactive.permissions.policies,
      );
      expect(headless.isHeadless).toBe(true);
    });

    test("should apply plan mode policies in headless plan mode", () => {
      const state = service.initializeSync({
        isHeadless: true,
        mode: "plan",
      });

      // Plan mode should narrow write tools to documentation paths
      const writeDocsOnlyIndex = state.permissions.policies.findIndex(
        (p) => p.tool === "Write" && p.permission === "exclude",
      );
      expect(writeDocsOnlyIndex).toBeGreaterThanOrEqual(0);

      // Plan mode leaves all other tools at ask
      expect(state.permissions.policies).toContainEqual({
        tool: "*",
        permission: "ask",
      });
      expect(state.isHeadless).toBe(true);
    });

    test("should apply auto mode policies in headless auto mode", () => {
      const state = service.initializeSync({
        isHeadless: true,
        mode: "bypassPermissions",
      });

      // Auto mode has wildcard allow
      expect(state.permissions.policies).toContainEqual({
        tool: "*",
        permission: "allow",
        allowUnsafeCalls: true,
      });
      expect(state.isHeadless).toBe(true);
    });

    test("headless flag is carried in state", () => {
      const headlessState = service.initializeSync({ isHeadless: true });
      expect(headlessState.isHeadless).toBe(true);

      const nonHeadlessService = new ToolPermissionService();
      const nonHeadlessState = nonHeadlessService.initializeSync({
        isHeadless: false,
      });
      expect(nonHeadlessState.isHeadless).toBe(false);
    });
  });

  describe("reloadPermissions", () => {
    test("reload picks up external rule changes and keeps flags", async () => {
      repo.policies = [{ tool: "Edit", permission: "allow" }];
      const service = new ToolPermissionService();
      service.initializeSync({ mode: "default", exclude: ["Bash(rm*)"] });
      expect(service.getPermissions().policies).toContainEqual({
        tool: "Edit",
        permission: "allow",
      });

      repo.policies = [
        { tool: "Edit", permission: "allow" },
        { tool: "Read", permission: "allow" },
      ];
      await service.reloadPermissions();

      expect(service.getPermissions().policies).toContainEqual({
        tool: "Read",
        permission: "allow",
      });
      // The flag exclude survives the reload.
      expect(service.getPermissions().policies).toContainEqual({
        tool: "Bash(rm*)",
        permission: "exclude",
      });
    });

    test("reload in auto mode also re-reads rules", async () => {
      repo.policies = [{ tool: "Read", permission: "allow" }];
      const service = new ToolPermissionService();
      service.initializeSync({ mode: "auto" });
      repo.policies = [{ tool: "Write", permission: "exclude" }];
      await service.reloadPermissions();
      expect(service.getPermissions().policies).toContainEqual({
        tool: "Write",
        permission: "exclude",
      });
    });

    test("reload in plan mode keeps the plan table", async () => {
      const service = new ToolPermissionService();
      service.initializeSync({ mode: "plan" });
      const initialPolicies = service.getPermissions().policies;
      repo.policies = [{ tool: "Write", permission: "allow" }];
      await service.reloadPermissions();
      expect(service.getPermissions().policies).toEqual(initialPolicies);
    });
  });
});
