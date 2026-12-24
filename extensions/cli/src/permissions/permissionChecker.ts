/**
 * CLI binding for the core checker: injects the built-in tool catalog
 * (dynamic policy evaluation + readonly marks), ApplyPatch path
 * extraction, and the CLI workspace boundary.
 */
import {
  checkToolPermission as coreCheckToolPermission,
  outsideWorkspaceNotice as coreOutsideWorkspaceNotice,
} from "core/permissions/permissionChecker.js";
import type {
  PermissionCheckResult,
  ToolCallRequest,
  ToolPermissions,
  ToolPolicyVerdict,
} from "core/permissions/types.js";
import { defaultWorkspaceBoundary } from "core/permissions/workspacePath.js";

import { ALL_BUILT_IN_TOOLS } from "../tools/allBuiltIns.js";
import { parseApplyPatch } from "../tools/applyPatch.js";

import {
  cliPermissionCheckContext,
  registerCliToolCatalog,
} from "./cliCheckContext.js";

export { cliPermissionCheckContext };

export {
  DANGEROUS_ALLOW_NOTICE,
  DOCUMENT_ONLY_MODE_DENIAL,
  GIT_ALIAS_ALLOW_NOTICE,
  matchesArguments,
  matchesToolPattern,
  READ_ONLY_MODE_DENIAL,
  TOOL_NARROWED_ALLOW_NOTICE,
} from "core/permissions/permissionChecker.js";
export type {
  PermissionCheckContext,
  PermissionToolInfo,
  ToolPolicyVerdict,
} from "core/permissions/permissionChecker.js";

registerCliToolCatalog(
  (toolName) => {
    const tool = ALL_BUILT_IN_TOOLS.find((t) => t.name === toolName);
    if (!tool) return undefined;
    return {
      readonly: tool.readonly,
      evaluateToolCallPolicy: tool.evaluateToolCallPolicy
        ? (basePolicy: ToolPolicyVerdict, args: Record<string, any>) =>
            tool.evaluateToolCallPolicy!(basePolicy as any, args) as any
        : undefined,
    };
  },
  (patch) => parseApplyPatch(patch).map((file) => file.path),
);

export function checkToolPermission(
  toolCall: ToolCallRequest,
  permissions: ToolPermissions,
): PermissionCheckResult {
  return coreCheckToolPermission(
    toolCall,
    permissions,
    cliPermissionCheckContext,
  );
}

export function outsideWorkspaceNotice(filePath: unknown): string {
  return coreOutsideWorkspaceNotice(filePath, defaultWorkspaceBoundary);
}
