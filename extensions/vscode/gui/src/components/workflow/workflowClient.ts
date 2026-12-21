import { IIdeMessenger } from "../../context/IdeMessenger";
import {
  SavedWorkflowAction,
  WorkflowListResult,
  WorkflowSavedManageResult,
  WorkflowStartRequest,
} from "./types";

/**
 * Thin request helpers over the agreed workflow protocol.
 *
 * TODO(workflow-protocol): `workflow/*` is not in `core/protocol` yet (the
 * host side lands in parallel), so requests go through a cast. Once the
 * protocol types exist, drop the cast and let the compiler check payloads.
 */
async function workflowRequest<T>(
  ideMessenger: IIdeMessenger,
  messageType: string,
  data: unknown,
): Promise<T> {
  const result = await (ideMessenger.request as any)(messageType, data);
  if (result?.status === "error") {
    throw new Error(result.error ?? `${messageType} failed`);
  }
  return (result?.content ?? result) as T;
}

export function requestWorkflowList(
  ideMessenger: IIdeMessenger,
): Promise<WorkflowListResult> {
  return workflowRequest(ideMessenger, "workflow/list", undefined);
}

export function requestWorkflowStart(
  ideMessenger: IIdeMessenger,
  request: WorkflowStartRequest,
): Promise<{ runId: string }> {
  return workflowRequest(ideMessenger, "workflow/start", request);
}

export function requestWorkflowConfirmResponse(
  ideMessenger: IIdeMessenger,
  runId: string,
  approved: boolean,
): Promise<unknown> {
  return workflowRequest(ideMessenger, "workflow/confirmResponse", {
    runId,
    approved,
  });
}

export function requestWorkflowStop(
  ideMessenger: IIdeMessenger,
  runId: string,
): Promise<unknown> {
  return workflowRequest(ideMessenger, "workflow/stop", { runId });
}

export function requestWorkflowSavedManage(
  ideMessenger: IIdeMessenger,
  action: SavedWorkflowAction,
  name: string,
  scope: "project" | "global",
  extra?: { script?: string; overwrite?: boolean },
): Promise<WorkflowSavedManageResult> {
  return workflowRequest(ideMessenger, "workflow/savedManage", {
    action,
    name,
    scope,
    ...extra,
  });
}
