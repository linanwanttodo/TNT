import fs from "fs";
import os from "os";
import path from "path";

import { writePlanContent } from "core/plans/planFile.js";
import { runWithHostedSession } from "core/session/sessionScope.js";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { handlePlan } from "./plan.js";

const SESSION_ID = "cli-plan-test";

describe("/plan", () => {
  let root: string;
  let previousCwd: string;

  beforeEach(() => {
    root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-cli-plan-"));
    previousCwd = process.cwd();
    process.chdir(root);
  });

  afterEach(() => {
    process.chdir(previousCwd);
    fs.rmSync(root, { recursive: true, force: true });
  });

  function runPlan(
    args: string[] = [],
  ): Promise<ReturnType<typeof handlePlan>> {
    return runWithHostedSession({ sessionId: SESSION_ID }, async () =>
      handlePlan(args),
    );
  }

  it("explains where the plan file will be when none exists yet", async () => {
    const result = await runPlan();

    expect(result.output).toContain(".tnt/plans/cli-plan-test.md");
    expect(result.output).toContain("No plan for this session yet");
  });

  it("shows progress, the plan markdown and the current step", async () => {
    writePlanContent("# Plan\n\n- [x] Read the code\n- [ ] Write the fix\n", {
      root,
      sessionId: SESSION_ID,
    });

    const result = await runPlan();
    const output = String(result.output);

    expect(output).toContain("1/2 steps done");
    expect(output).toContain("- [x] Read the code");
    expect(output).toContain("Current step 2: Write the fix");
  });

  it("prints the plan path for /plan edit in the terminal", async () => {
    writePlanContent("- [ ] One step\n", { root, sessionId: SESSION_ID });

    const result = await runPlan(["edit"]);

    expect(String(result.output)).toContain(
      path.join(root, ".tnt", "plans", `${SESSION_ID}.md`),
    );
  });

  it("rejects an unknown subcommand with the usage", async () => {
    const result = await runPlan(["bogus"]);

    expect(String(result.output)).toContain("Unknown /plan subcommand: bogus");
    expect(String(result.output)).toContain("/plan [edit]");
  });
});
