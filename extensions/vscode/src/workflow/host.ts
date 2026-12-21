import { randomUUID } from "node:crypto";
import * as path from "node:path";

// Relative core imports (not the bare "core" specifier the rest of the
// extension uses): the workflow host's unit tests run without the
// extension's node_modules, where the bare specifier does not resolve.
import type {
  SavedWorkflowInfo,
  WorkflowEventPush,
  WorkflowListResponse,
  WorkflowRunSummary,
  WorkflowSavedManageRequest,
  WorkflowSavedManageResponse,
  WorkflowStartRequest,
} from "../../../../core/protocol/workflow";
import {
  createJsonlLedger,
  deleteSavedWorkflow,
  listAllSavedWorkflows,
  moveSavedWorkflow,
  parseWorkflowMeta,
  readSavedWorkflow,
  readSavedWorkflowInScope,
  runWorkflow,
  saveWorkflow,
  type SavedWorkflow,
  type SavedWorkflowDirs,
  type WorkflowDispatch,
  type WorkflowEvent,
  type WorkflowLimits,
  type WorkflowRunResult,
} from "../../../../core/workflow/index";

/**
 * IDE host for dynamic workflows: owns the run registry behind the
 * `workflow/*` webview protocol, gates every run on an explicit
 * confirmation from the GUI, pushes the runtime timeline back as
 * `workflow/event`, and persists the JSONL ledger beside the saved
 * scripts (the same directory the CLI writes, so both surfaces see one
 * history).
 *
 * Dispatch itself is injected: the messenger wires the engine-backed
 * subagent turn (see engineDispatch.ts), tests wire a fake. The host
 * never starts a run the user has not confirmed — rejection and stop
 * both settle with zero dispatches, which the core runtime guarantees
 * once `confirm` resolves false / the signal aborts before approval.
 */
export interface VsCodeWorkflowHostDeps {
  dispatch: WorkflowDispatch;
  /** Saved-script roots; re-read per call so workspace switches apply. */
  dirs: () => SavedWorkflowDirs;
  /** Ledger directory (`<globalDir>/workflows/runs`). */
  runsDir: () => string;
  push: (push: WorkflowEventPush) => void;
  limits?: WorkflowLimits;
  now?: () => number;
}

interface RunRecord {
  summary: WorkflowRunSummary;
  abortController: AbortController;
  /** Resolves the pending confirm gate; undefined once answered. */
  answerConfirm?: (approved: boolean) => void;
  promise: Promise<WorkflowRunResult>;
}

const MAX_REMEMBERED_RUNS = 20;
const RESULT_PREVIEW_LIMIT = 2000;

function toSavedInfo(workflow: SavedWorkflow): SavedWorkflowInfo {
  return {
    name: workflow.name,
    scope: workflow.scope,
    filePath: workflow.filePath,
    ...(workflow.meta?.description
      ? { description: workflow.meta.description }
      : {}),
    ...(workflow.meta?.phases?.length ? { phases: workflow.meta.phases } : {}),
  };
}

function resultPreview(result: unknown): string | undefined {
  if (result === undefined) {
    return undefined;
  }
  const text = typeof result === "string" ? result : JSON.stringify(result);
  if (text === undefined) {
    return undefined;
  }
  return text.length > RESULT_PREVIEW_LIMIT
    ? `${text.slice(0, RESULT_PREVIEW_LIMIT)}…[truncated]`
    : text;
}

export class VsCodeWorkflowHost {
  private readonly records = new Map<string, RunRecord>();
  private readonly now: () => number;

  constructor(private readonly deps: VsCodeWorkflowHostDeps) {
    this.now = deps.now ?? Date.now;
  }

  list(): WorkflowListResponse {
    return {
      runs: [...this.records.values()]
        .map((record) => this.snapshot(record))
        .sort((a, b) => b.startedAt - a.startedAt),
      saved: listAllSavedWorkflows(this.deps.dirs()).map(toSavedInfo),
    };
  }

  /**
   * Start a run in the background and return its id immediately. The run
   * waits at the confirm gate (`confirm_requested` push) until
   * `confirmResponse` answers; nothing dispatches before approval.
   */
  start(request: WorkflowStartRequest): { runId: string } {
    const { script, name } = this.resolveScript(request);
    const runId = `wf-${randomUUID().slice(0, 8)}`;
    const meta = parseWorkflowMeta(script);
    const abortController = new AbortController();

    const record: RunRecord = {
      summary: {
        runId,
        name: name ?? meta?.name,
        status: "awaiting_confirmation",
        startedAt: this.now(),
        agentsStarted: 0,
        phases: [],
        usage: { promptTokens: 0, completionTokens: 0, costUsd: 0 },
      },
      abortController,
      // Replaced below, once the record exists for callbacks to close over.
      promise: Promise.resolve(undefined as never),
    };
    this.records.set(runId, record);
    this.pruneFinished();

    const ledger = createJsonlLedger(
      path.join(this.deps.runsDir(), `${runId}.jsonl`),
    );

    record.promise = runWorkflow({
      script,
      args: request.args,
      meta: record.summary.name ? { ...meta, name: record.summary.name } : meta,
      limits: this.deps.limits,
      signal: abortController.signal,
      dispatch: this.deps.dispatch,
      ledger,
      runId,
      confirm: (plan) =>
        new Promise<boolean>((resolve) => {
          record.answerConfirm = (approved) => {
            record.answerConfirm = undefined;
            if (approved && record.summary.status === "awaiting_confirmation") {
              record.summary.status = "running";
              this.pushSummary(record);
            }
            resolve(approved);
          };
          this.pushSummary(record);
          this.deps.push({
            runId,
            event: { type: "confirm_requested", plan: { ...plan, script } },
          });
        }),
      onEvent: (event) => this.onRunEvent(record, event),
    }).then(
      (result) => {
        this.settle(record, result);
        return result;
      },
      (error: unknown) => {
        // runWorkflow reports script failures in its result; a rejection
        // here is a host bug, still surfaced as a failed summary.
        this.settle(record, {
          runId,
          status: "failed",
          error: error instanceof Error ? error.message : String(error),
          agentsStarted: record.summary.agentsStarted,
          usage: { ...record.summary.usage },
          phases: [...record.summary.phases],
          logs: [],
        });
        throw error;
      },
    );
    // Background runs may have no awaiter; keep an unhandled rejection
    // from taking the extension host down.
    record.promise.catch(() => {});

    return { runId };
  }

  confirmResponse(runId: string, approved: boolean): void {
    this.records.get(runId)?.answerConfirm?.(approved);
  }

  stop(runId: string): void {
    const record = this.records.get(runId);
    if (!record) {
      return;
    }
    // Answer a pending confirm gate first so its promise settles, then
    // abort: the runtime races the two and reports "cancelled" either
    // way, with zero dispatches when approval never happened.
    record.answerConfirm?.(false);
    record.abortController.abort();
  }

  savedManage(
    request: WorkflowSavedManageRequest,
  ): WorkflowSavedManageResponse {
    const dirs = this.deps.dirs();
    let script: string | undefined;
    switch (request.action) {
      case "save": {
        if (typeof request.script !== "string" || !request.script.trim()) {
          throw new Error(
            `Cannot save workflow "${request.name}": no script provided.`,
          );
        }
        saveWorkflow(request.name, request.script, request.scope, dirs, {
          overwrite: request.overwrite === true,
        });
        break;
      }
      case "read":
        script = readSavedWorkflowInScope(
          request.name,
          request.scope,
          dirs,
        ).script;
        break;
      case "delete":
        deleteSavedWorkflow(request.name, request.scope, dirs);
        break;
      case "promote":
        if (request.scope !== "project") {
          throw new Error(
            `Cannot promote "${request.name}": it is not in project scope.`,
          );
        }
        moveSavedWorkflow(request.name, "project", "global", dirs);
        break;
      case "moveToProject":
        if (request.scope !== "global") {
          throw new Error(
            `Cannot move "${request.name}" to the project: it is not in global scope.`,
          );
        }
        moveSavedWorkflow(request.name, "global", "project", dirs);
        break;
      default:
        throw new Error(
          `Unknown workflow savedManage action: ${String(request.action)}`,
        );
    }
    return {
      saved: listAllSavedWorkflows(dirs).map(toSavedInfo),
      ...(script !== undefined ? { script } : {}),
    };
  }

  private resolveScript(request: WorkflowStartRequest): {
    script: string;
    name?: string;
  } {
    if (typeof request.script === "string" && request.script.trim()) {
      return { script: request.script };
    }
    if (request.savedName) {
      // An explicit scope (the panel row clicked) runs that exact file;
      // without one, project shadows global as documented.
      const saved = request.savedScope
        ? readSavedWorkflowInScope(
            request.savedName,
            request.savedScope,
            this.deps.dirs(),
          )
        : readSavedWorkflow(request.savedName, this.deps.dirs());
      if (!saved) {
        throw new Error(
          `No saved workflow named "${request.savedName}" in project or global scope.`,
        );
      }
      return { script: saved.script, name: saved.name };
    }
    if (request.task) {
      // No planner in the IDE host yet: say so instead of pretending a
      // natural-language task became a script.
      throw new Error(
        "Starting a workflow from a natural-language task is not supported in the IDE yet (no planner). Provide a script or a saved workflow name.",
      );
    }
    throw new Error(
      "workflow/start requires a script or a saved workflow name.",
    );
  }

  private onRunEvent(record: RunRecord, event: WorkflowEvent): void {
    const { summary } = record;
    switch (event.type) {
      case "phase":
        if (!summary.phases.includes(event.title)) {
          summary.phases.push(event.title);
        }
        break;
      case "agent_started":
        summary.agentsStarted += 1;
        break;
      case "agent_finished":
      case "agent_failed":
        summary.usage.promptTokens += event.usage?.promptTokens ?? 0;
        summary.usage.completionTokens += event.usage?.completionTokens ?? 0;
        summary.usage.costUsd += event.usage?.costUsd ?? 0;
        break;
      default:
        break;
    }
    this.deps.push({ runId: summary.runId, event });
  }

  private settle(record: RunRecord, result: WorkflowRunResult): void {
    const { summary } = record;
    summary.status = result.status;
    summary.finishedAt = this.now();
    summary.agentsStarted = result.agentsStarted;
    summary.phases = [...result.phases];
    summary.usage = { ...result.usage };
    summary.resultPreview = resultPreview(result.result);
    summary.error = result.error;
    record.answerConfirm = undefined;
    // Final summary push: the GUI re-injects a finished background run
    // into the conversation from this.
    this.pushSummary(record);
    this.pruneFinished();
  }

  private snapshot(record: RunRecord): WorkflowRunSummary {
    const { summary } = record;
    return {
      ...summary,
      phases: [...summary.phases],
      usage: { ...summary.usage },
    };
  }

  private pushSummary(record: RunRecord): void {
    this.deps.push({
      runId: record.summary.runId,
      event: { type: "run_summary", summary: this.snapshot(record) },
    });
  }

  private pruneFinished(): void {
    const finished = [...this.records.values()].filter(
      (record) =>
        record.summary.status !== "running" &&
        record.summary.status !== "awaiting_confirmation",
    );
    for (const stale of finished.slice(
      0,
      Math.max(0, finished.length - MAX_REMEMBERED_RUNS),
    )) {
      this.records.delete(stale.summary.runId);
    }
  }
}
