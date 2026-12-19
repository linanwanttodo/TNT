/**
 * Workflow protocol types for the GUI.
 *
 * The canonical contract lives in `core/protocol/workflow.ts` (requests
 * `workflow/list`, `workflow/start`, `workflow/confirmResponse`,
 * `workflow/stop`, `workflow/savedManage`; push `workflow/event`) and
 * `core/workflow/types.ts` (runtime events / plan). This module re-exports
 * those under GUI-friendly names and adds only GUI-side extensions.
 *
 * TODO(workflow-protocol): if the host protocol types move or rename,
 * update the re-exports here — the rest of the GUI imports from this file.
 */
import type {
  SavedWorkflowInfo,
  WorkflowEventPush as CoreWorkflowEventPush,
  WorkflowHostEvent,
  WorkflowListResponse,
  WorkflowRunSummary,
  WorkflowRunSummaryStatus,
  WorkflowSavedManageAction,
  WorkflowSavedManageResponse,
  WorkflowStartRequest,
} from "core/protocol/workflow";
import type {
  WorkflowLimits,
  WorkflowMeta,
  WorkflowPlan as CoreWorkflowPlan,
} from "core/workflow/types";

export type {
  SavedWorkflowInfo,
  WorkflowLimits,
  WorkflowListResponse,
  WorkflowMeta,
  WorkflowRunSummary,
  WorkflowSavedManageResponse,
  WorkflowStartRequest,
};

export type WorkflowRunStatus = WorkflowRunSummaryStatus;
export type WorkflowListResult = WorkflowListResponse;
export type SavedWorkflowAction = WorkflowSavedManageAction;
export type WorkflowSavedManageResult = WorkflowSavedManageResponse;

/** Confirm plan; the host includes the full script alongside the preview. */
export type WorkflowPlan = CoreWorkflowPlan & { script?: string };

/**
 * Timeline event as consumed by the GUI. Identical to the host event,
 * except agent events may carry an optional `sessionId` if the host
 * enriches them; when present the GUI can open the subagent session,
 * otherwise it shows a detail popover (never a fake session).
 */
export type WorkflowEvent =
  | Exclude<
      WorkflowHostEvent,
      { type: "agent_started" | "agent_finished" | "agent_failed" }
    >
  | (Extract<WorkflowHostEvent, { type: "agent_started" }> & {
      sessionId?: string;
    })
  | (Extract<WorkflowHostEvent, { type: "agent_finished" }> & {
      sessionId?: string;
    })
  | (Extract<WorkflowHostEvent, { type: "agent_failed" }> & {
      sessionId?: string;
    })
  | { type: "confirm_requested"; plan: WorkflowPlan };

export interface WorkflowEventPush {
  runId: CoreWorkflowEventPush["runId"];
  event: WorkflowEvent;
}

export const TERMINAL_RUN_STATUSES: WorkflowRunStatus[] = [
  "completed",
  "cancelled",
  "failed",
  "rejected",
];

export function isTerminalRunStatus(status: WorkflowRunStatus): boolean {
  return TERMINAL_RUN_STATUSES.includes(status);
}
