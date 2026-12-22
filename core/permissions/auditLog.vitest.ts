import fs from "fs";
import os from "os";
import path from "path";

import { afterEach, beforeEach, describe, expect, it } from "vitest";

import {
  permissionAuditPath,
  readPermissionAudit,
  recordPermissionDecision,
} from "./auditLog";
import { ToolPermissionManager } from "./permissionManager";

let previousGlobalDir: string | undefined;
let testRoot: string;
let currentSession: string;
let manager: ToolPermissionManager;

beforeEach(() => {
  previousGlobalDir = process.env.TNT_GLOBAL_DIR;
  testRoot = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-audit-"));
  process.env.TNT_GLOBAL_DIR = testRoot;
  currentSession = "session-a";
  manager = new ToolPermissionManager({
    sessionIdProvider: () => currentSession,
  });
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
    const entries = readPermissionAudit({ sessionId: currentSession });
    expect(entries).toHaveLength(1);
    expect(entries[0]).toMatchObject({
      sessionId: "session-a",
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

    currentSession = "session-b";
    const second = manager.requestPermission({
      name: "Bash",
      arguments: { command: "two" },
    });
    manager.rejectRequest(manager.getPendingRequestIds()[0]!);
    await second;

    expect(readPermissionAudit({ sessionId: currentSession })).toHaveLength(1);
    expect(readPermissionAudit()).toHaveLength(2);
    expect(readPermissionAudit({ limit: 1 })[0]?.arguments).toContain("two");
  });

  it("skips torn lines and caps recorded arguments", () => {
    recordPermissionDecision({
      sessionId: "session-a",
      toolName: "Bash",
      decision: "approved",
      toolArgs: { command: "x".repeat(5_000) },
    });
    fs.appendFileSync(permissionAuditPath(), "{torn json\n");

    const entries = readPermissionAudit();
    expect(entries).toHaveLength(1);
    expect(entries[0]?.arguments).toContain("... [truncated]");
    expect(entries[0]?.arguments?.length).toBeLessThanOrEqual(4_020);
  });

  it("can hold the audit trail off", async () => {
    const quiet = new ToolPermissionManager({ audit: false });
    const pending = quiet.requestPermission({
      name: "Bash",
      arguments: { command: "git status" },
    });
    quiet.approveRequest(quiet.getPendingRequestIds()[0]!);
    await pending;

    expect(readPermissionAudit()).toEqual([]);
  });

  it("records automatic source and capped reason fields", () => {
    recordPermissionDecision({
      sessionId: "session-a",
      toolName: "Bash",
      decision: "denied",
      source: "auto",
      mode: "auto",
      reason: `blocked: ${"why ".repeat(400)}`,
      toolArgs: { command: "rm -rf build" },
    });

    const entries = readPermissionAudit({ sessionId: "session-a" });
    expect(entries).toHaveLength(1);
    expect(entries[0]).toMatchObject({
      toolName: "Bash",
      decision: "denied",
      source: "auto",
      mode: "auto",
    });
    expect(entries[0]?.reason).toContain("blocked: why");
    expect(entries[0]?.reason?.length).toBeLessThanOrEqual(1_020);
  });

  it("filters by inclusive since and until bounds", () => {
    const timestamps = [
      "2026-12-20T10:00:00.000Z",
      "2026-12-21T10:00:00.000Z",
      "2026-12-22T10:00:00.000Z",
      "2026-12-23T10:00:00.000Z",
    ];
    fs.mkdirSync(path.dirname(permissionAuditPath()), { recursive: true });
    fs.appendFileSync(
      permissionAuditPath(),
      timestamps
        .map((timestamp, index) =>
          JSON.stringify({
            timestamp,
            sessionId: "session-a",
            toolName: `Tool${index}`,
            decision: "approved",
          }),
        )
        .join("\n") + "\n",
    );

    const tools = (options: Parameters<typeof readPermissionAudit>[0]) =>
      readPermissionAudit(options).map((entry) => entry.toolName);

    expect(
      tools({
        since: Date.parse("2026-12-21T10:00:00.000Z"),
        until: Date.parse("2026-12-22T10:00:00.000Z"),
      }),
    ).toEqual(["Tool1", "Tool2"]);
    expect(tools({ since: Date.parse("2026-12-22T10:00:00.000Z") })).toEqual([
      "Tool2",
      "Tool3",
    ]);
    expect(tools({ until: Date.parse("2026-12-21T10:00:00.000Z") })).toEqual([
      "Tool0",
      "Tool1",
    ]);
    expect(
      tools({
        since: Date.parse("2026-12-21T10:00:00.000Z"),
        sessionId: "session-b",
      }),
    ).toEqual([]);
  });

  it("skips entries with unparseable timestamps when a time bound is set", () => {
    fs.mkdirSync(path.dirname(permissionAuditPath()), { recursive: true });
    fs.appendFileSync(
      permissionAuditPath(),
      [
        {
          timestamp: "not-a-date",
          sessionId: "session-a",
          toolName: "Bad",
          decision: "approved",
        },
        {
          timestamp: "2026-12-22T10:00:00.000Z",
          sessionId: "session-a",
          toolName: "Good",
          decision: "approved",
        },
      ]
        .map((entry) => JSON.stringify(entry))
        .join("\n") + "\n",
    );

    expect(readPermissionAudit({ since: 0 }).map((e) => e.toolName)).toEqual([
      "Good",
    ]);
    expect(readPermissionAudit()).toHaveLength(2);
  });
});
