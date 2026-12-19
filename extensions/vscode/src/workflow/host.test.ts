import * as fs from "fs";
import * as os from "os";
import * as path from "path";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import type {
  WorkflowEventPush,
  WorkflowRunSummary,
} from "../../../../core/protocol/workflow";
import {
  saveWorkflow,
  type SavedWorkflowDirs,
  type WorkflowDispatch,
} from "../../../../core/workflow/index";
import { VsCodeWorkflowHost } from "./host";

let root: string;
let dirs: SavedWorkflowDirs;
let pushes: WorkflowEventPush[];

function makeHost(dispatch: WorkflowDispatch): VsCodeWorkflowHost {
  return new VsCodeWorkflowHost({
    dispatch,
    dirs: () => dirs,
    runsDir: () => path.join(root, "runs"),
    push: (push) => pushes.push(push),
  });
}

async function until(condition: () => boolean): Promise<void> {
  await vi.waitFor(() => expect(condition()).toBe(true), {
    timeout: 2000,
    interval: 5,
  });
}

function summaries(): WorkflowRunSummary[] {
  return pushes
    .filter((push) => push.event.type === "run_summary")
    .map((push) =>
      push.event.type === "run_summary" ? push.event.summary : undefined,
    )
    .filter((summary) => summary !== undefined);
}

beforeEach(() => {
  root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-vscode-workflow-"));
  dirs = {
    projectDir: path.join(root, "project"),
    globalDirPath: path.join(root, "global"),
  };
  pushes = [];
});

afterEach(() => {
  fs.rmSync(root, { recursive: true, force: true });
});

const SCRIPT = `
export const meta = { name: "audit", description: "Audit things", phases: ["Scan"] };
phase("Scan");
const answer = await agent("look around", { label: "scout" });
return { answer };
`;

describe("VsCodeWorkflowHost", () => {
  it("rejecting at the confirm gate dispatches zero agents", async () => {
    const dispatch = vi.fn<WorkflowDispatch>(async () => ({ text: "done" }));
    const host = makeHost(dispatch);

    const { runId } = host.start({ script: SCRIPT });
    await until(() =>
      pushes.some((push) => push.event.type === "confirm_requested"),
    );
    const confirm = pushes.find(
      (push) => push.event.type === "confirm_requested",
    );
    expect(confirm?.runId).toBe(runId);
    if (confirm?.event.type === "confirm_requested") {
      expect(confirm.event.plan.script).toBe(SCRIPT);
      expect(confirm.event.plan.meta?.name).toBe("audit");
      expect(confirm.event.plan.limits.maxAgents).toBeGreaterThan(0);
    }
    expect(dispatch).not.toHaveBeenCalled();

    host.confirmResponse(runId, false);
    await until(() => summaries().at(-1)?.status === "rejected");
    expect(dispatch).not.toHaveBeenCalled();
    expect(host.list().runs[0]).toMatchObject({
      runId,
      status: "rejected",
      agentsStarted: 0,
    });
  });

  it("approved run streams events, summary, and a ledger file", async () => {
    const dispatch = vi.fn<WorkflowDispatch>(async () => ({
      text: "all clear",
      usage: { promptTokens: 10, completionTokens: 5, costUsd: 0.01 },
    }));
    const host = makeHost(dispatch);

    const { runId } = host.start({ script: SCRIPT });
    await until(() =>
      pushes.some((push) => push.event.type === "confirm_requested"),
    );
    host.confirmResponse(runId, true);
    await until(() => summaries().at(-1)?.status === "completed");

    expect(dispatch).toHaveBeenCalledTimes(1);
    const eventTypes = pushes.map((push) => push.event.type);
    expect(eventTypes).toContain("run_started");
    expect(eventTypes).toContain("phase");
    expect(eventTypes).toContain("agent_started");
    expect(eventTypes).toContain("agent_finished");
    expect(eventTypes).toContain("run_finished");
    expect(pushes.every((push) => push.runId === runId)).toBe(true);

    const final = summaries().at(-1)!;
    expect(final.agentsStarted).toBe(1);
    expect(final.phases).toEqual(["Scan"]);
    expect(final.usage.promptTokens).toBe(10);
    expect(final.usage.costUsd).toBeCloseTo(0.01);
    expect(final.resultPreview).toContain("all clear");
    expect(final.finishedAt).toBeGreaterThan(0);

    const ledger = fs.readFileSync(
      path.join(root, "runs", `${runId}.jsonl`),
      "utf8",
    );
    expect(ledger).toContain('"type":"run_finished"');
    expect(ledger).toContain(`"runId":"${runId}"`);
  });

  it("stop during a run aborts the in-flight dispatch", async () => {
    let dispatchSignal: AbortSignal | undefined;
    const dispatch = vi.fn<WorkflowDispatch>(
      (_req: never, signal: AbortSignal) =>
        new Promise((_resolve, reject) => {
          dispatchSignal = signal;
          signal.addEventListener("abort", () => reject(new Error("aborted")));
        }),
    );
    const host = makeHost(dispatch);

    const { runId } = host.start({ script: SCRIPT });
    await until(() =>
      pushes.some((push) => push.event.type === "confirm_requested"),
    );
    host.confirmResponse(runId, true);
    await until(() => dispatch.mock.calls.length === 1);

    host.stop(runId);
    await until(() => summaries().at(-1)?.status === "cancelled");
    expect(dispatchSignal?.aborted).toBe(true);
  });

  it("stop while awaiting confirmation dispatches zero agents", async () => {
    const dispatch = vi.fn<WorkflowDispatch>(async () => ({ text: "done" }));
    const host = makeHost(dispatch);

    const { runId } = host.start({ script: SCRIPT });
    await until(() =>
      pushes.some((push) => push.event.type === "confirm_requested"),
    );
    host.stop(runId);
    await until(() => summaries().at(-1)?.status === "cancelled");
    expect(dispatch).not.toHaveBeenCalled();
  });

  it("refuses a task-only start instead of pretending to plan", () => {
    const host = makeHost(async () => ({ text: "done" }));
    expect(() => host.start({ task: "audit the repo" })).toThrow(/no planner/);
    expect(() => host.start({})).toThrow(/requires a script/);
    expect(() => host.start({ savedName: "missing" })).toThrow(
      /No saved workflow named "missing"/,
    );
  });

  it("starts a saved workflow by name", async () => {
    saveWorkflow("audit", SCRIPT, "global", dirs);
    const host = makeHost(async () => ({ text: "ok" }));
    const { runId } = host.start({ savedName: "audit" });
    await until(() =>
      pushes.some((push) => push.event.type === "confirm_requested"),
    );
    host.confirmResponse(runId, true);
    await until(() => summaries().at(-1)?.status === "completed");
    expect(host.list().runs[0].name).toBe("audit");
  });

  it("savedManage does real file operations with conflict errors", () => {
    saveWorkflow("audit", SCRIPT, "project", dirs);
    const host = makeHost(async () => ({ text: "ok" }));

    expect(host.list().saved).toEqual([
      expect.objectContaining({
        name: "audit",
        scope: "project",
        description: "Audit things",
        phases: ["Scan"],
      }),
    ]);

    const read = host.savedManage({
      action: "read",
      name: "audit",
      scope: "project",
    });
    expect(read.script).toBe(SCRIPT);

    const promoted = host.savedManage({
      action: "promote",
      name: "audit",
      scope: "project",
    });
    expect(promoted.saved).toEqual([
      expect.objectContaining({ name: "audit", scope: "global" }),
    ]);
    expect(fs.existsSync(path.join(dirs.projectDir, "audit.ts"))).toBe(false);

    // Wrong-direction moves are explicit errors, not silent no-ops.
    expect(() =>
      host.savedManage({ action: "promote", name: "audit", scope: "global" }),
    ).toThrow(/not in project scope/);

    host.savedManage({
      action: "moveToProject",
      name: "audit",
      scope: "global",
    });
    saveWorkflow("audit", SCRIPT, "global", dirs);
    expect(() =>
      host.savedManage({ action: "promote", name: "audit", scope: "project" }),
    ).toThrow(/already exists in global scope/);

    const afterDelete = host.savedManage({
      action: "delete",
      name: "audit",
      scope: "project",
    });
    expect(afterDelete.saved).toEqual([
      expect.objectContaining({ name: "audit", scope: "global" }),
    ]);
    expect(() =>
      host.savedManage({ action: "delete", name: "../x", scope: "global" }),
    ).toThrow(/Invalid workflow name/);
  });
});

describe("VsCodeWorkflowHost scope and save wiring", () => {
  it("runs the exact scope requested, ignoring project shadowing", async () => {
    saveWorkflow(
      "audit",
      'export const meta = { name: "audit" };\nreturn "project";',
      "project",
      dirs,
    );
    saveWorkflow(
      "audit",
      'export const meta = { name: "audit" };\nreturn "global";',
      "global",
      dirs,
    );
    const host = makeHost(async () => ({ text: "ok" }));
    host.start({ savedName: "audit", savedScope: "global" });
    await until(() =>
      pushes.some((push) => push.event.type === "confirm_requested"),
    );
    const confirm = pushes.find(
      (push) => push.event.type === "confirm_requested",
    );
    if (confirm?.event.type === "confirm_requested") {
      expect(confirm.event.plan.script).toContain('return "global"');
    } else {
      throw new Error("confirm_requested push missing");
    }
    expect(() =>
      host.start({ savedName: "missing", savedScope: "global" }),
    ).toThrow(/No saved workflow "missing" in global scope/);
  });

  it("savedManage save persists a script and guards overwrite", () => {
    const host = makeHost(async () => ({ text: "ok" }));
    const saved = host.savedManage({
      action: "save",
      name: "audit",
      scope: "project",
      script: SCRIPT,
    });
    expect(saved.saved).toEqual([
      expect.objectContaining({ name: "audit", scope: "project" }),
    ]);
    expect(
      fs.readFileSync(path.join(dirs.projectDir, "audit.ts"), "utf8"),
    ).toBe(SCRIPT);
    expect(() =>
      host.savedManage({
        action: "save",
        name: "audit",
        scope: "project",
        script: "return 2;",
      }),
    ).toThrow(/already exists/);
    host.savedManage({
      action: "save",
      name: "audit",
      scope: "project",
      script: "return 2;",
      overwrite: true,
    });
    expect(
      host.savedManage({ action: "read", name: "audit", scope: "project" })
        .script,
    ).toBe("return 2;");
    expect(() =>
      host.savedManage({ action: "save", name: "x", scope: "global" }),
    ).toThrow(/no script provided/);
  });
});
