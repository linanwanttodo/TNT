import type { PermissionCheckContext } from "core/permissions/permissionChecker.js";
import { defaultWorkspaceBoundary } from "core/permissions/workspacePath.js";

/**
 * The CLI check context, with the tool catalog registered lazily.
 * Importing the built-in tool registry from here would cycle:
 * registry -> services/index -> ToolPermissionService -> this module,
 * and a direct import of the service would see its class uninitialized.
 * The permissionChecker shim (loaded by every flow that checks) fills
 * the catalog in; checks before that simply get no dynamic evaluation.
 */
let catalog: PermissionCheckContext["catalog"];
let patchPaths: PermissionCheckContext["patchPaths"];

export function registerCliToolCatalog(
  nextCatalog: PermissionCheckContext["catalog"],
  nextPatchPaths: PermissionCheckContext["patchPaths"],
): void {
  catalog = nextCatalog;
  patchPaths = nextPatchPaths;
}

export const cliPermissionCheckContext: PermissionCheckContext = {
  catalog: (toolName) => catalog?.(toolName),
  boundary: defaultWorkspaceBoundary,
  patchPaths: (patch) => patchPaths?.(patch) ?? [],
};
