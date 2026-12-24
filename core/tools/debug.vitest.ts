import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";

import { afterEach, describe, expect, it } from "vitest";

import { resetDebugSessionsForTests } from "../dap/session";
import { runInWorkspaceScope } from "../util/workspaceScope";

import { debugTool } from "./debug";

const fixture = path.resolve(
  path.dirname(fileURLToPath(import.meta.url)),
  "..",
  "dap",
  "fakeAdapter.mjs",
);

interface Workspace {
  dir: string;
  run: (args: Record<string, unknown>) => Promise<string>;
}

const workspaces: Workspace[] = [];

function makeWorkspace(): Workspace {
  const dir = mkdtempSync(path.join(os.tmpdir(), "tnt-debug-tool-"));
  mkdirSync(path.join(dir, ".tnt"));
  writeFileSync(
    path.join(dir, ".tnt", "dap.json"),
    JSON.stringify({
      adapters: {
        fake: {
          command: process.execPath,
          args: [fixture],
          fileTypes: [".py"],
        },
      },
    }),
  );
  writeFileSync(
    path.join(dir, "prog.py"),
    "def main():\n    x = 1\n    y = x + 1\n    return y\n",
  );
  const workspace: Workspace = {
    dir,
    run: (args) =>
      runInWorkspaceScope(dir, () =>
        debugTool.run(args, { toolCallId: "test", parallelToolCallCount: 1 }),
      ) as Promise<string>,
  };
  workspaces.push(workspace);
  return workspace;
}

afterEach(async () => {
  resetDebugSessionsForTests();
  for (const workspace of workspaces.splice(0)) {
    rmSync(workspace.dir, { recursive: true, force: true });
  }
});

describe("the Debug tool surface", () => {
  it("walks a whole session through tool calls", async () => {
    const { run } = makeWorkspace();

    const launched = await run({
      action: "launch",
      program: "prog.py",
      adapter: "fake",
    });
    expect(launched).toContain("session debug-1: running");

    const placed = await run({
      action: "set_breakpoints",
      file: "prog.py",
      lines: [3],
    });
    expect(placed).toContain("line 3: verified");

    const hit = await run({ action: "continue" });
    expect(hit).toContain("Continue: stopped (breakpoint)");
    expect(hit).toContain("prog.py:3");

    const stack = await run({ action: "stack_trace" });
    expect(stack).toContain("main @");
    expect(stack).toContain("prog.py:3:3");

    const scopes = await run({ action: "scopes" });
    expect(scopes).toContain("Locals: ref=2000");

    const variables = await run({ action: "variables", variable_ref: 2000 });
    expect(variables).toContain("x = 42 (int)");
    expect(variables).toContain("items = list (list) [ref=2001]");

    const evaluated = await run({ action: "evaluate", expression: "x" });
    expect(evaluated).toBe("Result: 42 (str)");

    const stepped = await run({ action: "step_over" });
    expect(stepped).toContain("Step over: stopped (step)");
    expect(stepped).toContain("prog.py:4");

    const finished = await run({ action: "continue" });
    expect(finished).toContain("program exited with code 0");

    const disconnected = await run({ action: "disconnect" });
    expect(disconnected).toContain("Debug session terminated.");
    expect(await run({ action: "sessions" })).toBe("No debug session.");
  });

  it("rejects paths outside the workspace and missing required fields", async () => {
    const { run } = makeWorkspace();
    await expect(
      run({ action: "launch", program: "/etc/passwd", adapter: "fake" }),
    ).rejects.toThrow("must be inside the workspace");
    await expect(run({ action: "variables" })).rejects.toThrow(
      "requires variable_ref",
    );
    await expect(run({ action: "evaluate" })).rejects.toThrow(
      "requires expression",
    );
    await expect(run({ action: "stack_trace" })).rejects.toThrow(
      "No active debug session",
    );
  });

  it("reports a failed evaluation as an error, not a result", async () => {
    const { run } = makeWorkspace();
    await run({ action: "launch", program: "prog.py", adapter: "fake" });
    await run({ action: "set_breakpoints", file: "prog.py", lines: [3] });
    await run({ action: "continue" });
    await expect(
      run({ action: "evaluate", expression: "boom" }),
    ).rejects.toThrow("NameError");
    await run({ action: "disconnect" });
  });
});

describe("Debug tool permissions", () => {
  const policy = debugTool.evaluateToolCallPolicy!;

  it("always asks before launching, attaching or evaluating", () => {
    for (const action of ["launch", "attach", "evaluate"]) {
      expect(policy("allowedWithoutPermission", { action })).toBe(
        "allowedWithPermission",
      );
    }
  });

  it("leaves inspection and breakpoint actions on the configured policy", () => {
    for (const action of ["stack_trace", "variables", "set_breakpoints"]) {
      expect(policy("allowedWithoutPermission", { action })).toBe(
        "allowedWithoutPermission",
      );
    }
  });

  it("never upgrades a disabled tool", () => {
    expect(policy("disabled", { action: "launch" })).toBe("disabled");
  });

  it("is not a read-only tool, so plan mode refuses it", () => {
    expect(debugTool.readonly).toBe(false);
  });
});
