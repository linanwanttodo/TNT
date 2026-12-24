/**
 * CLI binding: the shared approval store keyed by the CLI session
 * singleton. Engine instances (GUI) hold their own store with an
 * explicit session id, so approvals cannot leak across GUI sessions.
 */
import { SessionApprovalStore } from "core/permissions/sessionApprovals.js";
import { defaultWorkspaceBoundary } from "core/permissions/workspacePath.js";

import * as sessionModule from "../session/index.js";

export { SessionApprovalStore } from "core/permissions/sessionApprovals.js";

/**
 * Resolve the session id lazily and tolerate test doubles that mock the
 * session module without this export. Importing the binding eagerly made any
 * test that imports the permission flow fail at module load.
 */
function resolveSessionId(): string {
  try {
    return sessionModule.currentSessionId();
  } catch {
    return "default";
  }
}

export const cliSessionApprovalStore = new SessionApprovalStore({
  sessionIdProvider: resolveSessionId,
  boundary: defaultWorkspaceBoundary,
});

export function sessionApprovalKey(
  toolName: string,
  toolArgs: unknown,
): string | undefined {
  return cliSessionApprovalStore.key(toolName, toolArgs);
}

export function rememberSessionApproval(
  toolName: string,
  toolArgs: unknown,
): string | undefined {
  return cliSessionApprovalStore.remember(toolName, toolArgs);
}

export function hasSessionApproval(
  toolName: string,
  toolArgs: unknown,
): boolean {
  return cliSessionApprovalStore.has(toolName, toolArgs);
}

export function sessionApprovalKeys(): string[] {
  return cliSessionApprovalStore.keys();
}

export function grantSessionFullAccess(sessionId?: string): void {
  cliSessionApprovalStore.grantFullAccess(sessionId);
}

export function hasSessionFullAccess(sessionId?: string): boolean {
  return cliSessionApprovalStore.hasFullAccess(sessionId);
}

export function clearSessionFullAccess(sessionId?: string): void {
  cliSessionApprovalStore.clearFullAccess(sessionId);
}

export function clearSessionApprovals(sessionId?: string): void {
  cliSessionApprovalStore.clear(sessionId);
}
