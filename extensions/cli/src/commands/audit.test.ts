import fs from "fs";
import os from "os";
import path from "path";

import { recordPermissionDecision } from "core/permissions/auditLog.js";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const output = vi.hoisted(() => ({ text: "" }));
const session: { id: string | undefined } = vi.hoisted(() => ({
  id: "session-a" as string | undefined,
}));
vi.mock("../startup/init.js", () => ({
  safeStdout: (text: string) => {
    output.text += text;
  },
}));
vi.mock("core/session/index.js", () => ({
  currentOrLatestSessionId: () => session.id,
}));

import { auditCommand } from "./audit.js";

let previousGlobalDir: string | undefined;
let testRoot: string;

beforeEach(() => {
  previousGlobalDir = process.env.TNT_GLOBAL_DIR;
  testRoot = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-audit-cli-"));
  process.env.TNT_GLOBAL_DIR = testRoot;
  output.text = "";
  session.id = "session-a";
});

afterEach(() => {
  fs.rmSync(testRoot, { recursive: true, force: true });
  if (previousGlobalDir === undefined) delete process.env.TNT_GLOBAL_DIR;
  else process.env.TNT_GLOBAL_DIR = previousGlobalDir;
});

function record(
  toolName: string,
  command: string,
  sessionId = "session-a",
  source?: "manual" | "auto" | "policy" | "hook",
) {
  recordPermissionDecision({
    sessionId,
    toolName,
    decision: "approved",
    ...(source ? { source } : {}),
    toolArgs: { command },
  });
}

function appendEntry(timestamp: string, command: string, source?: string) {
  fs.appendFileSync(
    path.join(testRoot, "audit", "permissions.jsonl"),
    JSON.stringify({
      timestamp,
      sessionId: "session-a",
      toolName: "Bash",
      decision: "approved",
      ...(source ? { source } : {}),
      arguments: JSON.stringify({ command }),
    }) + "\n",
  );
}

describe("tnt audit", () => {
  it("prints the trail as JSON", async () => {
    record("Bash", "git status");
    await auditCommand({ json: true });

    const entries = JSON.parse(output.text);
    expect(entries).toHaveLength(1);
    expect(entries[0]).toMatchObject({
      toolName: "Bash",
      decision: "approved",
    });
    expect(entries[0].arguments).toContain("git status");
  });

  it("filters by session and limits the newest entries", async () => {
    record("Bash", "one", "session-a");
    record("Bash", "two", "session-b");
    record("Bash", "three", "session-a");

    await auditCommand({ json: true, session: "session-a", limit: "1" });

    const entries = JSON.parse(output.text);
    expect(entries).toHaveLength(1);
    expect(entries[0].arguments).toContain("three");
  });

  it("filters by the current session when no id is given", async () => {
    record("Bash", "one", "session-a");
    record("Bash", "two", "session-b");

    await auditCommand({ json: true, session: true });

    const entries = JSON.parse(output.text);
    expect(entries).toHaveLength(1);
    expect(entries[0].arguments).toContain("one");
  });

  it("shows nothing when a session is requested but none can be named", async () => {
    record("Bash", "one", "session-a");
    session.id = undefined;

    await auditCommand({ json: true, session: true });

    expect(JSON.parse(output.text)).toEqual([]);
  });

  it("prints a table and a message when nothing was recorded", async () => {
    await auditCommand({});
    expect(output.text).toContain("No permission decisions");

    output.text = "";
    record("Write", "file.txt");
    await auditCommand({});
    expect(output.text).toContain("Timestamp");
    expect(output.text).toContain("Source");
    expect(output.text).toContain("Write");
    expect(output.text).toContain("file.txt");
  });

  it("shows the decision source and falls back to manual for older entries", async () => {
    record("Bash", "auto-command", "session-a", "auto");
    record("Bash", "policy-command", "session-a", "policy");
    record("Write", "legacy-command");

    await auditCommand({});

    const [header, ...rows] = output.text.trim().split("\n");
    expect(header).toContain("Source");
    expect(rows[0]).toMatch(/  auto   /);
    expect(rows[0]).toContain("auto-command");
    expect(rows[1]).toMatch(/  policy /);
    expect(rows[1]).toContain("policy-command");
    expect(rows[2]).toMatch(/  manual /);
    expect(rows[2]).toContain("legacy-command");
  });

  it("filters by inclusive --since and --until and keeps JSON unchanged", async () => {
    fs.mkdirSync(path.join(testRoot, "audit"), { recursive: true });
    appendEntry("2026-12-20T10:00:00.000Z", "before");
    appendEntry("2026-12-21T10:00:00.000Z", "start");
    appendEntry("2026-12-22T10:00:00.000Z", "end");
    appendEntry("2026-12-23T10:00:00.000Z", "after");

    await auditCommand({
      json: true,
      since: "2026-12-21T10:00:00Z",
      until: "2026-12-22T10:00:00Z",
    });

    const entries = JSON.parse(output.text);
    expect(
      entries.map((entry: { arguments: string }) => entry.arguments),
    ).toEqual(['{"command":"start"}', '{"command":"end"}']);
    expect(entries[0]).not.toHaveProperty("source");
  });

  it("rejects invalid --since and --until values", async () => {
    await expect(auditCommand({ since: "not-a-date" })).rejects.toThrow(
      'Error: --since expects a valid date or time, got "not-a-date".',
    );
    await expect(auditCommand({ until: "2026-99-99" })).rejects.toThrow(
      'Error: --until expects a valid date or time, got "2026-99-99".',
    );
    expect(output.text).toBe("");
  });
});
