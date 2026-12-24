import fs from "fs";
import os from "os";
import path from "path";

import { resolvePlanFile } from "core/plans/planFile.js";
import { serviceContainer } from "core/services/ServiceContainer.js";
import { SERVICE_NAMES } from "core/services/types.js";
import {
  getSessionPromptProfile,
  setSessionPromptProfile,
} from "core/session/index.js";
import { runWithHostedSession } from "core/session/sessionScope.js";
import { getAllAvailableTools } from "core/tools/executeToolCall.js";
import {
  enterPlanModeTool,
  exitPlanModeTool,
  updatePlanTool,
} from "core/tools/planMode.js";
import { runInWorkspaceScope } from "core/util/workspaceScope.js";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

const SESSION_ID = "plan-mode-test";

describe("the plan mode tools", () => {
  let root: string;

  function inPlanWorkspace<T>(task: () => Promise<T>): Promise<T> {
    return runInWorkspaceScope(root, () =>
      runWithHostedSession({ sessionId: SESSION_ID }, task),
    );
  }

  beforeEach(() => {
    root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-plan-mode-"));
    serviceContainer.registerValue(SERVICE_NAMES.MODEL, {
      model: { name: "test-model" },
    } as never);
    serviceContainer.registerValue(SERVICE_NAMES.MCP, {
      connections: [],
      tools: [],
    } as never);
  });

  afterEach(() => {
    setSessionPromptProfile(undefined);
    fs.rmSync(root, { recursive: true, force: true });
  });

  it("is offered to the model, since a tool nobody can call changes nothing", async () => {
    const names = (await getAllAvailableTools(false, false)).map((t) => t.name);

    expect(names).toContain("EnterPlanMode");
    expect(names).toContain("ExitPlanMode");
    expect(names).toContain("UpdatePlan");
  });

  it("enters plan mode when the agent asks for it", async () => {
    const message = await inPlanWorkspace(() => enterPlanModeTool.run({}));

    expect(getSessionPromptProfile()).toBe("plan");
    expect(message).toContain("ExitPlanMode");
    expect(message).toContain("Code cannot be modified");
    expect(message).toContain(".tnt/plans/plan-mode-test.md");
    expect(
      fs.existsSync(resolvePlanFile({ root, sessionId: SESSION_ID }).path),
    ).toBe(true);
  });

  it("leaves plan mode and clears the profile on the way out", async () => {
    const message = await inPlanWorkspace(async () => {
      await enterPlanModeTool.run({});
      await updatePlanTool.run({
        action: "write",
        content: "# Plan\n\n- [ ] First\n- [ ] Second\n",
      });
      return exitPlanModeTool.run({});
    });

    expect(getSessionPromptProfile()).toBeUndefined();
    expect(message).toContain("changes are allowed again");
    expect(message).toContain("0/2 steps done");
    // Exiting keeps the plan file the next execution turn works from.
    expect(
      fs.existsSync(resolvePlanFile({ root, sessionId: SESSION_ID }).path),
    ).toBe(true);
  });

  it("writes the plan file and advances its checkbox progress", async () => {
    const saved = await inPlanWorkspace(() =>
      updatePlanTool.run({
        action: "write",
        content: "# Plan\n\n- [ ] First step\n- [ ] Second step\n",
      }),
    );

    expect(saved).toContain("Progress: 0/2 steps done.");
    expect(saved).toContain("Current step #1: First step");

    const checked = await inPlanWorkspace(() =>
      updatePlanTool.run({ action: "check", step: 1 }),
    );
    expect(checked).toContain("Progress: 1/2 steps done.");
    expect(checked).toContain("Current step #2: Second step");

    const planFile = resolvePlanFile({ root, sessionId: SESSION_ID }).path;
    expect(fs.readFileSync(planFile, "utf8")).toContain("- [x] First step");
  });

  it("says when to enter, and when the request is already clear", () => {
    const description = enterPlanModeTool.description;

    expect(description).toContain("more than two or three files");
    expect(description).toContain("More than one approach would work");
    expect(description).toContain("a typo");
    expect(description).toContain("Write the plan to a documentation file");
  });

  it("says what the exit tool is not for", () => {
    const description = exitPlanModeTool.description;

    expect(description).toContain("does not carry the plan as an argument");
    expect(description).toContain("nothing to plan");
  });
});
