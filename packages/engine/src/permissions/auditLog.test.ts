import fs from "fs";
import os from "os";
import path from "path";

import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { createSession, getCurrentSessionId } from "../session/index.js";

import { permissionAuditPath, readPermissionAudit } from "./auditLog.js";
import { ToolPermissionManager } from "./permissionManager.js";

let previousGlobalDir: string | undefined;
let testRoot: string;
let manager: ToolPermissionManager;

beforeEach(() => {
  previousGlobalDir = process.env.TNT_GLOBAL_DIR;
  testRoot = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-audit-"));
  process.env.TNT_GLOBAL_DIR = testRoot;
  createSession([]);
  manager = new ToolPermissionManager();
});

afterEach(() => {
  fs.rmSync(testRoot, { recursive: true, force: true });
  if (previousGlobalDir === undefined) delete process.env.TNT_GLOBAL_DIR;
  else process.env.TNT_GLOBAL_DIR = previousGlobalDir;
});

describe("permission audit", () => {
  it("records an approval with the call it answered", async () => {
    const pending = manager.requestPermission({
      name: "Bash",
      arguments: { command: "git status" },
    });
    const requestId = manager.getPendingRequestIds()[0]!;
    expect(manager.approveRequest(requestId, true)).toBe(true);
    await pending;

    expect(fs.existsSync(permissionAuditPath())).toBe(true);
    const entries = readPermissionAudit({ sessionId: getCurrentSessionId() });
    expect(entries).toHaveLength(1);
    expect(entries[0]).toMatchObject({
      sessionId: getCurrentSessionId(),
      toolName: "Bash",
      decision: "approved",
      remember: true,
    });
    expect(entries[0]?.arguments).toContain("git status");
    expect(entries[0]?.timestamp).toMatch(/^\d{4}-\d{2}-\d{2}T/);
  });

  it("records a denial", async () => {
    const pending = manager.requestPermission({
      name: "Write",
      arguments: { file_path: "/etc/passwd" },
    });
    const requestId = manager.getPendingRequestIds()[0]!;
    expect(manager.rejectRequest(requestId)).toBe(true);
    await pending;

    expect(readPermissionAudit()[0]).toMatchObject({
      toolName: "Write",
      decision: "denied",
    });
  });

  it("records a timeout as a refusal", async () => {
    const pending = manager.requestPermission(
      { name: "Bash", arguments: { command: "rm -rf build" } },
      5,
    );
    await pending;

    expect(readPermissionAudit()[0]).toMatchObject({
      toolName: "Bash",
      decision: "timed_out",
    });
  });

  it("filters the trail by session", async () => {
    const first = manager.requestPermission({
      name: "Bash",
      arguments: { command: "one" },
    });
    manager.approveRequest(manager.getPendingRequestIds()[0]!);
    await first;

    createSession([]);
    const second = manager.requestPermission({
      name: "Bash",
      arguments: { command: "two" },
    });
    manager.rejectRequest(manager.getPendingRequestIds()[0]!);
    await second;

    expect(
      readPermissionAudit({ sessionId: getCurrentSessionId() }),
    ).toHaveLength(1);
    expect(readPermissionAudit()).toHaveLength(2);
  });
});
