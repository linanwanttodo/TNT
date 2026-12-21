/**
 * CLI binding: the shared approval store keyed by the CLI session
 * singleton. Engine instances (GUI) hold their own store with an
 * explicit session id, so approvals cannot leak across GUI sessions.
 */
import { SessionApprovalStore } from "core/permissions/sessionApprovals.js";

import * as sessionModule from "../session/index.js";

import { cliWorkspaceBoundary } from "./workspacePath.js";

export { SessionApprovalStore } from "core/permissions/sessionApprovals.js";

/**
 * Resolve the CLI session id lazily and tolerate test doubles that mock the
 * session module without this export. Importing the binding eagerly made any
 * test that imports the permission flow fail at module load.
 */
function currentSessionId(): string {
  try {
    const getter = sessionModule.getCurrentSessionId;
    return typeof getter === "function" ? getter() : "default";
  } catch {
    return "default";
  }
}

export const cliSessionApprovalStore = new SessionApprovalStore({
  sessionIdProvider: currentSessionId,
  boundary: cliWorkspaceBoundary,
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
