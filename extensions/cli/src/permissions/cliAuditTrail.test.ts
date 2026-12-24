import fs from "fs";
import os from "os";
import path from "path";

import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { toolPermissionManager } from "core/permissions/permissionManager.js";

let previousGlobalDir: string | undefined;
let previousSessionId: string | undefined;
let testRoot: string;

beforeEach(() => {
  previousGlobalDir = process.env.TNT_GLOBAL_DIR;
  previousSessionId = process.env.TNT_TEST_SESSION_ID;
  testRoot = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-cli-audit-"));
  process.env.TNT_GLOBAL_DIR = testRoot;
  process.env.TNT_TEST_SESSION_ID = "session-cli-audit";
});

afterEach(() => {
  fs.rmSync(testRoot, { recursive: true, force: true });
  if (previousGlobalDir === undefined) delete process.env.TNT_GLOBAL_DIR;
  else process.env.TNT_GLOBAL_DIR = previousGlobalDir;
  if (previousSessionId === undefined) delete process.env.TNT_TEST_SESSION_ID;
  else process.env.TNT_TEST_SESSION_ID = previousSessionId;
});

describe("the CLI permission manager audit binding", () => {
  it("records an answered prompt under the CLI session id", async () => {
    const pending = toolPermissionManager.requestPermission({
      name: "Bash",
      arguments: { command: "git status" },
    });
    const requestId = toolPermissionManager.getPendingRequestIds()[0]!;
    expect(toolPermissionManager.approveRequest(requestId)).toBe(true);
    await pending;

    const file = path.join(testRoot, "audit", "permissions.jsonl");
    expect(fs.existsSync(file)).toBe(true);
    const entries = fs
      .readFileSync(file, "utf-8")
      .trim()
      .split("\n")
      .map((line) => JSON.parse(line));
    expect(entries).toHaveLength(1);
    expect(entries[0]).toMatchObject({
      sessionId: "session-cli-audit",
      toolName: "Bash",
      decision: "approved",
      source: "manual",
    });
    expect(entries[0].arguments).toContain("git status");
  });
});
