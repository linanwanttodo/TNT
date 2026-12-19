/**
 * Workflow messages between the webview and the IDE host.
 *
 * Type-only module: the GUI imports these types (erased at build time) and
 * must never pull the Node workflow runtime into its bundle, so the only
 * imports here are `import type` from the dependency-free workflow types.
 */
import type { WorkflowEvent, WorkflowPlan } from "../workflow/types";

export type WorkflowRunSummaryStatus =
  | "awaiting_confirmation"
  | "running"
  | "completed"
  | "cancelled"
  | "failed"
  | "rejected";

export interface WorkflowRunSummary {
  runId: string;
  name?: string;
  status: WorkflowRunSummaryStatus;
  /** Epoch milliseconds. */
  startedAt: number;
  /** Epoch milliseconds, once the run settles. */
  finishedAt?: number;
  agentsStarted: number;
  phases: string[];
  usage: { promptTokens: number; completionTokens: number; costUsd: number };
  /** Truncated JSON of the script result, on "completed". */
  resultPreview?: string;
  error?: string;
}

export interface SavedWorkflowInfo {
  name: string;
  scope: "project" | "global";
  filePath: string;
  description?: string;
  phases?: string[];
}

export interface WorkflowListResponse {
  runs: WorkflowRunSummary[];
  saved: SavedWorkflowInfo[];
}

export interface WorkflowStartRequest {
  /** Inline script source. */
  script?: string;
  /** Name of a saved workflow (project scope shadows global). */
  savedName?: string;
  /** JSON-serializable value exposed to the script as `args`. */
  args?: unknown;
  /**
   * Natural-language task. The IDE host has no planner yet and rejects a
   * task-only start with an explicit error; provide `script`/`savedName`.
   */
  task?: string;
}

export type WorkflowSavedManageAction =
  "delete" | "promote" | "moveToProject" | "read";

export interface WorkflowSavedManageRequest {
  action: WorkflowSavedManageAction;
  name: string;
  /** Scope the named file currently lives in. */
  scope: "project" | "global";
}

export interface WorkflowSavedManageResponse {
  saved: SavedWorkflowInfo[];
  /** Script source; only present for `action: "read"`. */
  script?: string;
}

/**
 * Host-to-webview timeline push. Runtime events pass through unchanged;
 * `confirm_requested` carries the full script (the plan's preview is
 * truncated) so the confirm card can show exactly what will run, and
 * `run_summary` reports status transitions including the final summary a
 * finished background run hands back to the conversation.
 */
export type WorkflowHostEvent =
  | WorkflowEvent
  | {
      type: "confirm_requested";
      plan: WorkflowPlan & { script: string };
    }
  | { type: "run_summary"; summary: WorkflowRunSummary };

export interface WorkflowEventPush {
  runId: string;
  event: WorkflowHostEvent;
}
