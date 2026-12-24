import type { PermissionEngine } from "core/permissions/engine.js";
import type { PreprocessedToolCall } from "core/tools/types.js";

import { checkToolPermission } from "../permissions/permissionChecker.js";
import type { PermissionRequestResult } from "../permissions/permissionManager.js";
import type {
  PermissionCheckResult,
  ToolPermissions,
} from "../permissions/types.js";

/**
 * A hook's rewritten input is applied only when it is a plain object: an array
 * or a primitive cannot describe tool arguments, so it is ignored rather than
 * spread into a call.
 */
function isPlainObject(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

export type PermissionApprovalResult = {
  approved: boolean;
  denialReason?: "user" | "policy";
  message?: string;
  /** A hook's rewritten input, already judged by the rules layer. */
  updatedArguments?: unknown;
  /** The surface refused and asked to stop the turn. */
  stopStream?: boolean;
};

export function hookAllowVerdict(
  decision: { updatedInput?: Record<string, unknown> },
  toolCall: PreprocessedToolCall,
  permissions: ToolPermissions,
  engine: PermissionEngine | undefined,
  callerTable: boolean,
): PermissionApprovalResult {
  // A rewrite is not a bypass: the rules layer judges the input that will
  // actually execute, so a hook cannot smuggle a refused call past a deny
  // or an exclude by allowing the call it replaced. An "ask" verdict needs
  // no second prompt: the hook's allow is the answer to the ask.
  if (!isPlainObject(decision.updatedInput)) {
    return { approved: true };
  }
  const rewrittenCall = {
    ...toolCall,
    arguments: decision.updatedInput,
  };
  const rewrittenCheck =
    engine && !callerTable
      ? engine.check(rewrittenCall)
      : checkToolPermission(rewrittenCall, permissions);
  if (rewrittenCheck.permission === "exclude") {
    return {
      approved: false,
      denialReason: "policy",
      message: rewrittenCheck.reason,
    };
  }
  return {
    approved: true,
    updatedArguments: decision.updatedInput,
  };
}

export function headlessAskRefusal(
  isHeadless: boolean | undefined,
  autoActive: boolean,
  fullAccessApplies: boolean,
  permissionCheck: PermissionCheckResult,
): PermissionApprovalResult | undefined {
  if (!isHeadless || autoActive || fullAccessApplies) return undefined;
  // "ask" tools are excluded in headless so this is either a policy
  // evaluation that landed on ask or a hook escalation, and with no human
  // to answer either one the call is refused.
  return {
    approved: false,
    denialReason: "policy",
    message: permissionCheck.reason,
  };
}

export function promptVerdict(
  promptResult: PermissionRequestResult,
): PermissionApprovalResult {
  if (promptResult.approved) return { approved: true };
  return {
    approved: false,
    denialReason: "user",
    message: promptResult.timedOut
      ? "Permission request timed out unanswered."
      : promptResult.aborted
        ? "Permission request cancelled."
        : undefined,
    stopStream: promptResult.stopStream,
  };
}
