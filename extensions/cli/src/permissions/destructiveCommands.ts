/** CLI binding: destructive checks judged against the CLI workspace. */
import {
  isDestructiveCall as coreIsDestructiveCall,
  isDestructiveCommand as coreIsDestructiveCommand,
} from "core/permissions/destructiveCommands.js";
import { defaultWorkspaceBoundary } from "core/permissions/workspacePath.js";

export { DESTRUCTIVE_COMMAND_NOTICE } from "core/permissions/destructiveCommands.js";

export function isDestructiveCommand(command: unknown): boolean {
  return coreIsDestructiveCommand(command, defaultWorkspaceBoundary);
}

export function isDestructiveCall(
  toolName: string,
  toolArgs: unknown,
): boolean {
  return coreIsDestructiveCall(toolName, toolArgs, defaultWorkspaceBoundary);
}
