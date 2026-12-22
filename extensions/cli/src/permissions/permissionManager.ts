/**
 * Moved to core/permissions (Phase 3). This shim keeps CLI import
 * paths working; new code imports from core directly.
 */
import { toolPermissionManager } from "core/permissions/permissionManager.js";

import * as sessionModule from "../session/index.js";

export * from "core/permissions/permissionManager.js";

/**
 * Resolve the CLI session id lazily and tolerate test doubles that mock the
 * session module without this export. The audit trail uses the same lookup
 * as session approvals, so a decision and its approval scope agree.
 */
function currentSessionId(): string {
  try {
    const getter = sessionModule.getCurrentSessionId;
    return typeof getter === "function" ? getter() : "default";
  } catch {
    return "default";
  }
}

toolPermissionManager.setSessionIdProvider(currentSessionId);
