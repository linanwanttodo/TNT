import * as fs from "fs";
import * as os from "os";
import * as path from "path";

import {
  clearWorkflowRunsForTest,
  listWorkflowRuns,
} from "core/workflow/runs.js";
import type { SavedWorkflowDirs } from "core/workflow/savedDefaults.js";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import {
  clearPendingConfirmationsForTest,
  handleWorkflowCommand,
  handleWorkflowsCommand,
} from "./commandHandler.js";

let root: string;
let dirs: SavedWorkflowDirs;
let runsDir: string;

const SCRIPT = [
  'export const meta = { name: "audit", description: "Audit things", phases: ["scan", "report"] };',
  'phase("scan");',
  'const out = await agent("scan it", { label: "scanner" });',
  "return out;",
].join("\n");

beforeEach(() => {
  root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-workflow-cmd-"));
  dirs = {
    projectDir: path.join(root, "project"),
    globalDirPath: path.join(root, "global"),
  };
  runsDir = path.join(root, "runs");
  fs.mkdirSync(dirs.projectDir, { recursive: true });
  fs.writeFileSync(path.join(dirs.projectDir, "audit.ts"), SCRIPT, "utf8");
  clearWorkflowRunsForTest();
  clearPendingConfirmationsForTest();
});

afterEach(() => {
  fs.rmSync(root, { recursive: true, force: true });
});

function deps(dispatch = vi.fn(async () => ({ text: "found it" }))) {
  return {
    dirs,
    runsDir,
    dispatch: dispatch as never,
    skipPrune: true,
  };
}

describe("/workflows", () => {
  it("lists saved workflows and history", async () => {
    const output = handleWorkflowsCommand(deps());
    expect(output).toContain("Running: none");
    expect(output).toContain("audit (project) — Audit things [scan → report]");
  });
});

describe("/workflow", () => {
  it("shows a plan first and runs only after the one-time confirm", async () => {
    const dispatch = vi.fn(async () => ({ text: "found it" }));
    const plan = handleWorkflowCommand(
      ["audit", '{"depth":2}'],
      deps(dispatch),
    );
    expect(plan).toContain("Workflow: audit");
    expect(plan).toContain("Phases: scan → report");
    expect(plan).toContain("Concurrency: 8");
    expect(dispatch).not.toHaveBeenCalled();

    const token = plan.match(/\/workflow confirm (\S+)/)?.[1];
    expect(token).toBeTruthy();
    const started = handleWorkflowCommand(
      ["confirm", token as string],
      deps(dispatch),
    );
    expect(started).toContain("started in the background");

    const record = listWorkflowRuns()[0];
    const result = await record.promise;
    expect(result.status).toBe("completed");
    expect(result.result).toBe("found it");
    expect(dispatch).toHaveBeenCalledTimes(1);

    // The ledger landed on disk and /workflows can read it back.
    expect(fs.existsSync(path.join(runsDir, `${record.runId}.jsonl`))).toBe(
      true,
    );
    expect(handleWorkflowsCommand(deps(dispatch))).toContain("History:");

    // The token is one-time.
    const again = handleWorkflowCommand(
      ["confirm", token as string],
      deps(dispatch),
    );
    expect(again).toContain("unknown or expired");
  });

  it("expires confirmations", () => {
    let now = 1_000_000;
    const plan = handleWorkflowCommand(["audit"], {
      ...deps(),
      now: () => now,
    });
    const token = plan.match(/\/workflow confirm (\S+)/)?.[1] as string;
    now += 6 * 60 * 1000;
    const output = handleWorkflowCommand(["confirm", token], {
      ...deps(),
      now: () => now,
    });
    expect(output).toContain("unknown or expired");
  });

  it("stops a running workflow", async () => {
    const dispatch = vi.fn(
      (_req: unknown, signal: AbortSignal) =>
        new Promise((_resolve, reject) => {
          signal.addEventListener("abort", () => reject(new Error("aborted")));
        }),
    );
    const plan = handleWorkflowCommand(["audit"], deps(dispatch as never));
    const token = plan.match(/\/workflow confirm (\S+)/)?.[1] as string;
    handleWorkflowCommand(["confirm", token], deps(dispatch as never));
    const record = listWorkflowRuns()[0];
    expect(record.status).toBe("running");

    expect(handleWorkflowCommand(["stop", record.runId], deps())).toContain(
      "Stopping",
    );
    const result = await record.promise;
    expect(result.status).toBe("cancelled");
    expect(handleWorkflowCommand(["stop", record.runId], deps())).toContain(
      "No running workflow",
    );
  });

  it("never executes free text; it guides toward the Workflow tool", () => {
    const dispatch = vi.fn(async () => ({ text: "x" }));
    const output = handleWorkflowCommand(
      ["audit", "the", "whole", "repo", "for", "bugs"],
      deps(dispatch),
    );
    expect(output).toContain("Not running");
    expect(output).toContain("Use the Workflow tool to:");
    expect(dispatch).not.toHaveBeenCalled();
    expect(listWorkflowRuns()).toEqual([]);
  });

  it("rejects unparsable JSON args", () => {
    expect(handleWorkflowCommand(["audit", "{nope"], deps())).toContain(
      "Could not parse JSON args",
    );
  });
});

describe("/workflows agent detail", () => {
  it("shows phase counts, per-agent model/tokens/idle/tools from real events", async () => {
    let release: (() => void) | undefined;
    const dispatch = vi.fn(
      (
        req: { prompt: string },
        _signal: AbortSignal,
        report: (progress: unknown) => void,
      ) => {
        if (req.prompt === "first") {
          report({ model: "model-a" });
          report({
            toolCall: { id: "t1", name: "Read", status: "completed" },
          });
          return Promise.resolve({
            text: "done",
            model: "model-a",
            toolCalls: [{ id: "t1", name: "Read", status: "completed" }],
            usage: { promptTokens: 50_000, completionTokens: 6_900 },
          });
        }
        report({ model: "model-b" });
        return new Promise((resolve) => {
          release = () => resolve({ text: "late" });
        });
      },
    );
    const { startWorkflowRun } = await import("core/workflow/runs.js");
    const record = startWorkflowRun({
      script: [
        'export const meta = { name: "audit", phases: ["Review", "Verify"] };',
        'phase("Review");',
        'await agent("first", { label: "review:pr10" });',
        'await agent("second", { label: "review:pr11" });',
        "return 1;",
      ].join("\n"),
      dispatch: dispatch as never,
      runsDir,
      skipPrune: true,
    });
    await vi.waitFor(() => expect(record.agentsFinished).toBe(1));
    await vi.waitFor(() => expect(record.agents).toHaveLength(2));

    // 90s later the second agent has been silent since it started.
    const output = handleWorkflowsCommand({
      ...deps(),
      now: () => record.startedAt + 90_000,
    });
    expect(output).toContain("agents 1/2");
    expect(output).toContain("56.9k tokens");
    expect(output).toContain("Review 1/2");
    expect(output).toContain("review:pr10 · model-a · 56.9k tokens · 1 tool");
    expect(output).toContain("review:pr11 · model-b · idle");
    // The running agent has no token segment: no live usage source.
    const secondLine = output
      .split("\n")
      .find((line) => line.includes("review:pr11"));
    expect(secondLine).not.toContain("tokens");

    release?.();
    await record.promise;
    const history = handleWorkflowsCommand(deps());
    expect(history).toContain("agents 2/2");
  });
});
