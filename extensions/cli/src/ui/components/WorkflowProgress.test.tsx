import * as fs from "fs";
import * as os from "os";
import * as path from "path";

import { render } from "ink-testing-library";
import React from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { getLocale, setLocale, type Locale } from "../../i18n/index.js";
import {
  clearWorkflowRunsForTest,
  startWorkflowRun,
} from "../../workflow/runs.js";

import {
  formatWorkflowOverflowLine,
  formatWorkflowProgressLine,
  formatWorkflowSummaryLine,
  selectWorkflowProgressRuns,
  workflowProgressBar,
  workflowRunningAgents,
  WorkflowProgress,
  type WorkflowProgressRun,
} from "./WorkflowProgress.js";
import { WorkflowProgressIndicator } from "./WorkflowProgressIndicator.js";

const NOW = 1_000_000;

function run(
  overrides: Partial<WorkflowProgressRun> = {},
): WorkflowProgressRun {
  return {
    runId: "wf-1",
    name: "audit-repo",
    status: "running",
    startedAt: NOW,
    currentPhase: "Verify",
    agentsStarted: 30,
    agentsFinished: 12,
    ...overrides,
  };
}

function frameOf(element: React.ReactElement): string {
  const tree = render(element);
  const frame = tree.lastFrame() ?? "";
  tree.unmount();
  return frame;
}

describe("workflowProgressBar", () => {
  it("fills in proportion to settled over started agents", () => {
    expect(workflowProgressBar(12, 30)).toBe("████░░░░░░");
    expect(workflowProgressBar(30, 30)).toBe("██████████");
    expect(workflowProgressBar(1, 3)).toBe("███░░░░░░░");
  });

  it("is empty before any agent has started, never full", () => {
    expect(workflowProgressBar(0, 0)).toBe("░░░░░░░░░░");
    expect(workflowProgressBar(0, 5)).toBe("░░░░░░░░░░");
  });

  it("clamps a settled count past the started count", () => {
    expect(workflowProgressBar(9, 4)).toBe("██████████");
    expect(
      workflowRunningAgents(run({ agentsStarted: 4, agentsFinished: 9 })),
    ).toBe(0);
  });
});

describe("formatWorkflowProgressLine", () => {
  const originalLocale: Locale = getLocale();

  beforeEach(() => setLocale("en"));
  afterEach(() => setLocale(originalLocale));

  it("names the workflow, phase, bar, counts and elapsed time", () => {
    // 12 settled of 30 started leaves 18 in flight.
    expect(formatWorkflowProgressLine(run(), NOW + 65_000)).toBe(
      "Workflow audit-repo · Verify · ████░░░░░░ 12/30 · 18 running · 1m 5s",
    );
  });

  it("omits the phase segment until the script declares one", () => {
    const line = formatWorkflowProgressLine(
      run({ currentPhase: undefined, agentsStarted: 0, agentsFinished: 0 }),
      NOW + 500,
    );
    expect(line).toBe(
      "Workflow audit-repo · ░░░░░░░░░░ 0/0 · 0 running · 0.5s",
    );
  });

  it("adds phase counts and the settled token total when known", () => {
    const line = formatWorkflowProgressLine(
      run({
        phaseAgentsStarted: 17,
        phaseAgentsFinished: 3,
        tokens: 637_500,
      }),
      NOW + 88_000,
    );
    expect(line).toContain("Verify 3/17 ·");
    expect(line).toContain("637.5k tokens");
  });

  it("names failed agents separately from the settled count", () => {
    const line = formatWorkflowProgressLine(
      run({ agentsFailed: 2 }),
      NOW + 1000,
    );
    expect(line).toContain("12/30 · 18 running · 2 failed");
  });
});

describe("selectWorkflowProgressRuns", () => {
  it("keeps running runs oldest first and aggregates past the cap", () => {
    const runs = [4, 2, 1, 3, 0].map((index) =>
      run({
        runId: `wf-${index}`,
        startedAt: NOW + index * 1000,
        agentsStarted: 2,
        agentsFinished: 1,
      }),
    );
    const selection = selectWorkflowProgressRuns(runs, NOW + 10_000);
    expect(selection.running.map((entry) => entry.runId)).toEqual([
      "wf-0",
      "wf-1",
      "wf-2",
    ]);
    expect(selection.hiddenRunning.map((entry) => entry.runId)).toEqual([
      "wf-3",
      "wf-4",
    ]);
    expect(formatWorkflowOverflowLine(selection.hiddenRunning)).toBe(
      "Workflow · +2 more running · 2 agents",
    );
  });

  it("shows a settled summary only inside its linger window", () => {
    const settled = run({
      status: "completed",
      finishedAt: NOW + 60_000,
    });
    expect(
      selectWorkflowProgressRuns([settled], NOW + 65_000).summaries,
    ).toHaveLength(1);
    expect(
      selectWorkflowProgressRuns([settled], NOW + 95_000).summaries,
    ).toHaveLength(0);
  });

  it("caps summaries at the newest ones", () => {
    const settled = [0, 1, 2].map((index) =>
      run({
        runId: `wf-done-${index}`,
        status: "completed" as const,
        finishedAt: NOW + index * 1000,
      }),
    );
    const selection = selectWorkflowProgressRuns(settled, NOW + 5000);
    expect(selection.summaries.map((entry) => entry.runId)).toEqual([
      "wf-done-2",
      "wf-done-1",
    ]);
  });
});

describe("formatWorkflowSummaryLine", () => {
  const originalLocale: Locale = getLocale();

  beforeEach(() => setLocale("en"));
  afterEach(() => setLocale(originalLocale));

  it("collapses a completed run to outcome, time, agents and tokens", () => {
    const line = formatWorkflowSummaryLine(
      run({
        status: "completed",
        finishedAt: NOW + 65_000,
        agentsStarted: 30,
        agentsFinished: 30,
        tokens: 12_300,
      }),
    );
    expect(line).toBe(
      "✓ Workflow audit-repo · Done · 1m 5s · 30 agents · 12.3k tokens",
    );
  });

  it("reports failure and cancellation without a token segment", () => {
    expect(
      formatWorkflowSummaryLine(
        run({
          status: "failed",
          finishedAt: NOW + 3000,
          agentsStarted: 4,
          agentsFinished: 4,
          agentsFailed: 1,
        }),
      ),
    ).toBe("✗ Workflow audit-repo · Failed · 3.0s · 4 agents · 1 failed");
    expect(
      formatWorkflowSummaryLine(
        run({ status: "cancelled", finishedAt: NOW + 3000 }),
      ),
    ).toContain("⊘ Workflow audit-repo · Cancelled");
  });
});

describe("WorkflowProgress", () => {
  const originalLocale: Locale = getLocale();

  beforeEach(() => setLocale("en"));
  afterEach(() => setLocale(originalLocale));

  it("renders one bar line per running run, phase included", () => {
    const frame = frameOf(
      <WorkflowProgress
        runs={[
          run(),
          run({
            runId: "wf-2",
            name: "migrate",
            currentPhase: "Rewrite",
            startedAt: NOW + 1000,
            agentsStarted: 4,
            agentsFinished: 4,
          }),
        ]}
        now={() => NOW + 65_000}
      />,
    );
    expect(frame).toContain("Workflow audit-repo · Verify · ████░░░░░░ 12/30");
    expect(frame).toContain("Workflow migrate · Rewrite · ██████████ 4/4");
    expect(frame).toContain("0 running");
  });

  it("follows a phase change on the next frame", () => {
    const tree = render(
      <WorkflowProgress runs={[run()]} now={() => NOW + 1000} />,
    );
    expect(tree.lastFrame()).toContain("· Verify ·");
    tree.rerender(
      <WorkflowProgress
        runs={[run({ currentPhase: "Report" })]}
        now={() => NOW + 2000}
      />,
    );
    expect(tree.lastFrame()).toContain("· Report ·");
    expect(tree.lastFrame()).not.toContain("· Verify ·");
    tree.unmount();
  });

  it("collapses a settled run to its summary and then to nothing", () => {
    const settled = run({
      status: "completed",
      finishedAt: NOW + 60_000,
      agentsFinished: 30,
      tokens: 900,
    });
    const fresh = frameOf(
      <WorkflowProgress runs={[settled]} now={() => NOW + 65_000} />,
    );
    expect(fresh).toContain("✓ Workflow audit-repo · Done");
    expect(fresh).not.toContain("█");

    const stale = frameOf(
      <WorkflowProgress runs={[settled]} now={() => NOW + 120_000} />,
    );
    expect(stale).not.toContain("audit-repo");
  });

  it("renders nothing when no workflow run exists", () => {
    // Ordinary subagent dispatches never enter the run registry, so an
    // empty run list is exactly their case: no bar.
    expect(
      frameOf(<WorkflowProgress runs={[]} now={() => NOW} />),
    ).not.toContain("Workflow");
  });
});

describe("WorkflowProgressIndicator (live registry)", () => {
  const originalLocale: Locale = getLocale();
  let root: string;

  beforeEach(() => {
    setLocale("en");
    root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-workflow-progress-"));
    clearWorkflowRunsForTest();
  });

  afterEach(() => {
    setLocale(originalLocale);
    clearWorkflowRunsForTest();
    fs.rmSync(root, { recursive: true, force: true });
  });

  it("tracks a real run from phase through agents to the summary", async () => {
    const releases: Array<() => void> = [];
    const dispatch = vi.fn(
      () =>
        new Promise<{ text: string; usage: object }>((resolve) => {
          releases.push(() =>
            resolve({
              text: "done",
              usage: { promptTokens: 100, completionTokens: 50 },
            }),
          );
        }),
    );
    const tree = render(<WorkflowProgressIndicator />);
    expect(tree.lastFrame() ?? "").not.toContain("Workflow");

    // The same entry point the Workflow tool and `/workflow confirm` use.
    const record = startWorkflowRun({
      script: [
        'export const meta = { name: "audit-repo", phases: ["Scan", "Verify"] };',
        'phase("Scan");',
        'await agent("scan");',
        'phase("Verify");',
        'const out = await parallel([() => agent("a"), () => agent("b")]);',
        "return out;",
      ].join("\n"),
      dispatch: dispatch as never,
      runsDir: root,
      skipPrune: true,
    });

    await vi.waitFor(() =>
      expect(tree.lastFrame()).toContain("Workflow audit-repo · Scan 0/1 ·"),
    );
    await vi.waitFor(() =>
      expect(tree.lastFrame()).toContain("0/1 · 1 running"),
    );

    releases[0]();
    await vi.waitFor(() =>
      expect(tree.lastFrame()).toContain("Workflow audit-repo · Verify 0/2 ·"),
    );
    await vi.waitFor(() =>
      expect(tree.lastFrame()).toContain("1/3 · 2 running"),
    );
    expect(tree.lastFrame()).toContain("███░░░░░░░");
    expect(tree.lastFrame()).toContain("150 tokens");

    releases[1]();
    releases[2]();
    const result = await record.promise;
    expect(result.status).toBe("completed");
    await vi.waitFor(() =>
      expect(tree.lastFrame()).toContain("✓ Workflow audit-repo · Done"),
    );
    expect(tree.lastFrame()).toContain("3 agents · 450 tokens");
    expect(tree.lastFrame()).not.toContain("running");
    tree.unmount();
  });
});
