import fs from "fs";
import os from "os";
import path from "path";

import { readPermissionAudit } from "core/permissions/auditLog.js";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { resetAutoDenialState } from "core/permissions/autoModeBindings.js";
import { services } from "../services/index.js";

import { checkToolPermissionApproval } from "core/stream/streamChatResponse.helpers.js";

const hooks = vi.hoisted(() => ({
  fireNotification: vi.fn(async () => ({ blocked: false, results: [] })),
  firePermissionRequest: vi.fn(),
}));
vi.mock("core/hooks/fireHook.js", () => hooks);

const writeCall = () => ({
  id: "call-1",
  name: "Write",
  arguments: { filepath: "notes.txt", content: "hello" },
});
const writeAskPolicies = {
  policies: [{ tool: "Write", permission: "ask" as const }],
};

let previousGlobalDir: string | undefined;
let testRoot: string;

beforeEach(async () => {
  previousGlobalDir = process.env.TNT_GLOBAL_DIR;
  testRoot = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-hook-audit-"));
  process.env.TNT_GLOBAL_DIR = testRoot;
  resetAutoDenialState();
  hooks.firePermissionRequest.mockReset();
  await services.toolPermissions.doInitialize({ mode: "default" });
});

afterEach(() => {
  fs.rmSync(testRoot, { recursive: true, force: true });
  if (previousGlobalDir === undefined) delete process.env.TNT_GLOBAL_DIR;
  else process.env.TNT_GLOBAL_DIR = previousGlobalDir;
});

describe("hook denials in the permission audit trail", () => {
  it("records a PermissionRequest deny with source hook", async () => {
    hooks.firePermissionRequest.mockResolvedValueOnce({
      blocked: true,
      results: [],
      blockReason: "no writes",
      permissionRequestDecision: { behavior: "deny", message: "no writes" },
    });

    const result = await checkToolPermissionApproval(
      writeAskPolicies as any,
      writeCall() as any,
      undefined,
      false,
    );

    expect(result).toEqual({
      approved: false,
      denialReason: "policy",
      message: "no writes",
    });
    const entries = readPermissionAudit();
    expect(entries).toHaveLength(1);
    expect(entries[0]).toMatchObject({
      toolName: "Write",
      decision: "denied",
      source: "hook",
      mode: "default",
      reason: "no writes",
    });
    expect(entries[0]?.arguments).toContain("notes.txt");
  });

  it("records a blocked hook without a decision", async () => {
    hooks.firePermissionRequest.mockResolvedValueOnce({
      blocked: true,
      results: [],
      blockReason: "blocked by policy hook",
    });

    const result = await checkToolPermissionApproval(
      writeAskPolicies as any,
      writeCall() as any,
      undefined,
      false,
    );

    expect(result).toEqual({
      approved: false,
      denialReason: "policy",
      message: "blocked by policy hook",
    });
    const entries = readPermissionAudit();
    expect(entries).toHaveLength(1);
    expect(entries[0]).toMatchObject({
      source: "hook",
      decision: "denied",
      reason: "blocked by policy hook",
    });
  });
});
