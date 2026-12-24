export type {
  PermissionCheckResult,
  PermissionPolicy,
  ToolCallRequest,
  ToolPermissionPolicy,
  ToolPermissions,
} from "core/permissions/types.js";

export {
  checkToolPermission,
  matchesArguments,
  matchesToolPattern,
} from "core/permissions/toolPermissionChecker.js";
export {
  DESTRUCTIVE_COMMAND_NOTICE,
  isDestructiveCall,
  isDestructiveCommand,
} from "core/permissions/workspaceDestructiveCommands.js";
export {
  toolPermissionManager,
  ToolPermissionManager,
} from "core/permissions/permissionManager.js";
export type { PermissionRequestResult } from "core/permissions/permissionManager.js";
export {
  ensurePermissionsYamlExists,
  loadPermissionsYaml,
  permissionsYamlPath,
  yamlConfigToPolicies,
} from "./permissionsYamlLoader.js";
export type { PermissionsYamlConfig } from "./permissionsYamlLoader.js";
export { resolvePermissionPrecedence } from "./precedenceResolver.js";
export type { PermissionSources } from "./precedenceResolver.js";
