/**
 * CLI binding for core's WorkspaceBoundary: the root follows the CLI's
 * async workspace scope. Engine instances hold their own boundary; this
 * shared one serves legacy call sites.
 */
import {
  WorkspaceBoundary,
  isWithinAttachmentsDir as coreIsWithinAttachmentsDir,
} from "core/permissions/workspacePath.js";
import { workspaceRoot as scopedWorkspaceRoot } from "core/util/workspaceScope.js";

export {
  attachmentsRoot,
  resolveWithin,
} from "core/permissions/workspacePath.js";
export type { WorkspaceBoundary } from "core/permissions/workspacePath.js";

export const cliWorkspaceBoundary = new WorkspaceBoundary(scopedWorkspaceRoot);

export function workspaceRoot(): string {
  return cliWorkspaceBoundary.root();
}

export function setAdditionalWorkspaceDirectories(
  directories: readonly string[],
): void {
  cliWorkspaceBoundary.setAdditionalDirectories(directories);
}

export function additionalWorkspaceDirectories(): string[] {
  return cliWorkspaceBoundary.additionalDirectories();
}

export function isWithinWorkspace(filePath: unknown, root?: string): boolean {
  return cliWorkspaceBoundary.isWithin(filePath, root);
}

export function resolveWithinWorkspace(filePath: string): string | undefined {
  return cliWorkspaceBoundary.resolveWithinWorkspace(filePath);
}

export function isWithinAttachmentsDir(filePath: unknown): boolean {
  return coreIsWithinAttachmentsDir(filePath, cliWorkspaceBoundary);
}
