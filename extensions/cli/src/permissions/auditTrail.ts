import {
  recordPermissionDecision,
  type PermissionAuditDecision,
  type PermissionAuditSource,
} from "core/permissions/auditLog.js";

import * as sessionModule from "../session/index.js";

/**
 * The session the decision belongs to. A host can serve several
 * conversations in one process, so the session is the one the running turn
 * names, not the CLI's process-wide current session.
 */
function resolveSessionId(): string {
  try {
    return sessionModule.currentSessionId();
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
    sessionId: resolveSessionId(),
    toolName: input.toolName,
    decision: input.decision,
    source: input.source,
    ...(input.mode ? { mode: input.mode } : {}),
    ...(input.reason ? { reason: input.reason } : {}),
    ...(input.toolArgs === undefined ? {} : { toolArgs: input.toolArgs }),
  });
}
