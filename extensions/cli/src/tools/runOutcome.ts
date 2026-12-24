import type { ToolRunContext, ToolRunStatus } from "core/tools/types.js";

/** Why each way of not finishing is reported. */
const REASONS: Record<ToolRunStatus, string> = {
  timeout: "the command timed out before it reported a result",
  aborted: "the command was stopped before it reported a result",
  terminated: "the command was terminated by a signal",
  background:
    "the command was started in the background and has not reported a result yet",
};

/**
 * Say how a run that did not finish ended.
 *
 * A timed out or stopped command still resolves, with text that reads like a
 * result, so the report is what tells a caller that nothing was verified.
 */
export function reportOutcome(
  context: ToolRunContext | undefined,
  status: ToolRunStatus,
): void {
  context?.reportOutcome?.({ status, reason: REASONS[status] });
}

/** Say how a run of the persistent shell ended. */
export function reportShellOutcome(
  context: ToolRunContext | undefined,
  result: { timedOut: boolean; aborted: boolean },
): void {
  if (result.timedOut) reportOutcome(context, "timeout");
  else if (result.aborted) reportOutcome(context, "aborted");
}
