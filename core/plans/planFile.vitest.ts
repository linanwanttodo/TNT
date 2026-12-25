import fs from "fs";
import os from "os";
import path from "path";

import { afterEach, describe, expect, it } from "vitest";

import {
  buildPlanStepReminder,
  createPlanFile,
  currentPlanStepReminder,
  parsePlanSteps,
  planFileSlug,
  readPlanSnapshot,
  resolvePlanFile,
  setPlanStepDone,
  writePlanContent,
} from "./planFile.js";

const createdRoots: string[] = [];

function tempRoot(): string {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-plan-"));
  createdRoots.push(root);
  return root;
}

afterEach(() => {
  while (createdRoots.length > 0) {
    const root = createdRoots.pop()!;
    fs.rmSync(root, { recursive: true, force: true });
  }
});

describe("plan file parsing", () => {
  it("reads checkboxes as ordered steps and ignores ordinary bullets", () => {
    const steps = parsePlanSteps(`# Plan

- Not a step
- [ ] First step
- [x] Second step
  * [X] Nested third step
- [ ]
`);

    expect(steps).toEqual([
      { index: 1, text: "First step", done: false, line: 3 },
      { index: 2, text: "Second step", done: true, line: 4 },
      { index: 3, text: "Nested third step", done: true, line: 5 },
    ]);
  });

  it("sanitizes the session id into a file slug", () => {
    expect(planFileSlug("../../etc/passwd")).toMatch(
      /^etc-passwd-[0-9a-f]{8}$/,
    );
    expect(planFileSlug("")).toBe("plan");
    expect(planFileSlug("abc-123_def")).toBe("abc-123_def");
  });

  it("separates session ids that sanitize to the same slug", () => {
    expect(planFileSlug("a:b")).not.toBe(planFileSlug("a-b"));
    expect(planFileSlug("x".repeat(90))).not.toBe(planFileSlug("x".repeat(95)));
  });
});

describe("plan file storage", () => {
  it("creates a skeleton once and keeps it across reads", () => {
    const root = tempRoot();
    const first = createPlanFile({ root, sessionId: "session-a" });
    const second = createPlanFile({ root, sessionId: "session-a" });

    expect(first.created).toBe(true);
    expect(second.created).toBe(false);
    expect(first.location.relativePath).toBe(".tnt/plans/session-a.md");
    expect(fs.existsSync(first.location.path)).toBe(true);
    expect(readPlanSnapshot({ root, sessionId: "session-a" }).total).toBe(0);
  });

  it("tracks progress and updates one checkbox at a time", () => {
    const root = tempRoot();
    writePlanContent(
      `# Plan\n\n- [ ] Add the module\n- [ ] Wire the command\n`,
      { root, sessionId: "session-b" },
    );

    let snapshot = readPlanSnapshot({ root, sessionId: "session-b" });
    expect(snapshot.done).toBe(0);
    expect(snapshot.total).toBe(2);
    expect(snapshot.currentStep?.text).toBe("Add the module");

    const checked = setPlanStepDone(1, true, { root, sessionId: "session-b" });
    expect(checked.error).toBeUndefined();
    expect(checked.snapshot.done).toBe(1);
    expect(checked.snapshot.currentStep?.text).toBe("Wire the command");

    const reopened = setPlanStepDone(1, false, {
      root,
      sessionId: "session-b",
    });
    expect(reopened.snapshot.done).toBe(0);
    expect(reopened.snapshot.steps[0].done).toBe(false);
  });

  it("preserves CRLF line endings when toggling a step", () => {
    const root = tempRoot();
    const plan = "# Plan\r\n\r\n- [ ] First\r\n- [ ] Second\r\n";
    writePlanContent(plan, { root, sessionId: "session-crlf" });

    const result = setPlanStepDone(1, true, {
      root,
      sessionId: "session-crlf",
    });

    expect(result.snapshot.content).toBe(
      "# Plan\r\n\r\n- [x] First\r\n- [ ] Second\r\n",
    );
  });

  it("reports a missing step instead of corrupting the plan", () => {
    const root = tempRoot();
    writePlanContent("- [ ] Only step\n", { root, sessionId: "session-c" });

    const result = setPlanStepDone(5, true, { root, sessionId: "session-c" });

    expect(result.error).toContain("not in the plan");
    expect(result.snapshot.steps[0].done).toBe(false);
  });

  it("resolves under the session's own file in the workspace", () => {
    const root = tempRoot();
    const location = resolvePlanFile({ root, sessionId: "s-1" });

    expect(location.path).toBe(path.join(root, ".tnt", "plans", "s-1.md"));
    expect(location.relativePath).toBe(".tnt/plans/s-1.md");
  });
});

describe("current step reminder", () => {
  it("sends only the current step and progress, not the whole plan", () => {
    const root = tempRoot();
    writePlanContent(
      `# Plan\n\nDecisions that do not belong in every request.\n\n- [x] One\n- [ ] Two\n- [ ] Three\n`,
      { root, sessionId: "session-reminder" },
    );
    const snapshot = readPlanSnapshot({
      root,
      sessionId: "session-reminder",
    });

    const reminder = buildPlanStepReminder(snapshot);

    expect(reminder).toContain("1/3 steps done");
    expect(reminder).toContain("Current step #2: Two");
    expect(reminder).toContain(".tnt/plans/session-reminder.md");
    expect(reminder).toContain('UpdatePlan({ action: "check", step: 2 })');
    expect(reminder).not.toContain("Decisions that do not belong");
    expect(reminder).not.toContain("Three");
  });

  it("stays silent when the plan is complete or absent", () => {
    const root = tempRoot();
    writePlanContent("- [x] Done\n", { root, sessionId: "session-done" });
    writePlanContent("# Plan\n", { root, sessionId: "session-empty" });

    expect(
      currentPlanStepReminder({ root, sessionId: "session-done" }),
    ).toBeUndefined();
    expect(
      currentPlanStepReminder({ root, sessionId: "session-empty" }),
    ).toBeUndefined();
    expect(
      currentPlanStepReminder({ root, sessionId: "session-missing" }),
    ).toBeUndefined();
  });
});
