import fs from "fs";
import os from "os";
import path from "path";

import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { executeHostCommand, type HostCommandDeps } from "./hostCommands";

describe("/plan in the VS Code host", () => {
  let root: string;
  let opened: string[];

  function makeDeps(): HostCommandDeps {
    return {
      loadSession: () => ({ sessionId: "session-1", history: [] }) as never,
      saveSession: () => undefined,
      sessionExists: () => true,
      getConfigSummary: async () => undefined,
      workspaceRoot: root,
      openFile: (filePath) => {
        opened.push(filePath);
      },
    };
  }

  beforeEach(() => {
    root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-host-plan-"));
    opened = [];
  });

  afterEach(() => {
    fs.rmSync(root, { recursive: true, force: true });
  });

  function writePlan(content: string): string {
    const dir = path.join(root, ".tnt", "plans");
    fs.mkdirSync(dir, { recursive: true });
    const file = path.join(dir, "session-1.md");
    fs.writeFileSync(file, content);
    return file;
  }

  it("shows progress and the current step for /plan", async () => {
    writePlan("- [x] Done\n- [ ] Next\n");

    const result = await executeHostCommand(
      { name: "plan", args: [], sessionId: "session-1" },
      makeDeps(),
    );

    expect(result.type).toBe("message");
    if (result.type === "message") {
      expect(result.text).toContain("1/2 steps done");
      expect(result.text).toContain("Current step 2: Next");
    }
  });

  it("opens the plan file through the editor for /plan edit", async () => {
    const file = writePlan("- [ ] One\n");

    const result = await executeHostCommand(
      { name: "plan", args: ["edit"], sessionId: "session-1" },
      makeDeps(),
    );

    expect(result.type).toBe("message");
    expect(opened).toEqual([file]);
  });

  it("reports the expected path when no plan exists yet", async () => {
    const result = await executeHostCommand(
      { name: "plan", args: ["edit"], sessionId: "session-1" },
      makeDeps(),
    );

    expect(result.type).toBe("message");
    if (result.type === "message") {
      expect(result.text).toContain(".tnt/plans/session-1.md");
    }
  });
});
