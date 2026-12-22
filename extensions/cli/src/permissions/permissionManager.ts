/**
 * Moved to core/permissions (Phase 3). This shim keeps CLI import
 * paths working; new code imports from core directly.
 */
import { toolPermissionManager } from "core/permissions/permissionManager.js";

import * as sessionModule from "../session/index.js";

export * from "core/permissions/permissionManager.js";

/**
 * Resolve the session id lazily and tolerate test doubles that mock the
 * session module without this export. The audit trail uses the same lookup
 * as session approvals, so a decision and its approval scope agree.
 */
function resolveSessionId(): string {
  try {
    return sessionModule.currentSessionId();
  } catch {
    return "default";
  }
}

toolPermissionManager.setSessionIdProvider(resolveSessionId);
