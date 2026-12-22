import fs from "fs";
import os from "os";
import path from "path";

import { recordPermissionDecision } from "core/permissions/auditLog.js";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const output = vi.hoisted(() => ({ text: "" }));
const session = vi.hoisted(() => ({ id: "session-a" }));
vi.mock("../startup/init.js", () => ({
  safeStdout: (text: string) => {
    output.text += text;
  },
}));
vi.mock("../session/index.js", () => ({
  getCurrentSessionId: () => session.id,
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

function record(toolName: string, command: string, sessionId = "session-a") {
  recordPermissionDecision({
    sessionId,
    toolName,
    decision: "approved",
    toolArgs: { command },
  });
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

  it("prints a table and a message when nothing was recorded", async () => {
    await auditCommand({});
    expect(output.text).toContain("No permission decisions");

    output.text = "";
    record("Write", "file.txt");
    await auditCommand({});
    expect(output.text).toContain("Timestamp");
    expect(output.text).toContain("Write");
    expect(output.text).toContain("file.txt");
  });
});
