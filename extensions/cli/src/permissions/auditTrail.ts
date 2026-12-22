import {
  recordPermissionDecision,
  type PermissionAuditDecision,
  type PermissionAuditSource,
} from "core/permissions/auditLog.js";

import * as sessionModule from "../session/index.js";

function currentSessionId(): string {
  try {
    const getter = sessionModule.getCurrentSessionId;
    return typeof getter === "function" ? getter() : "default";
  } catch {
    return "default";
  }
}

/**
 * Record a decision that no human answered: the auto-mode classifier, an
 * excluded policy or a headless refusal. Uses the same session lookup as the
 * manual prompt path so one session's trail stays in one filter.
 */
export function recordAutomaticPermissionDecision(input: {
  toolName: string;
  toolArgs?: unknown;
  decision: PermissionAuditDecision;
  source: PermissionAuditSource;
  mode?: string;
  reason?: string;
}): void {
  recordPermissionDecision({
    sessionId: currentSessionId(),
    toolName: input.toolName,
    decision: input.decision,
    source: input.source,
    ...(input.mode ? { mode: input.mode } : {}),
    ...(input.reason ? { reason: input.reason } : {}),
    ...(input.toolArgs === undefined ? {} : { toolArgs: input.toolArgs }),
  });
}
