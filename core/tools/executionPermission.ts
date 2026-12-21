import type { PermissionMode } from "../permissions/types";
import { BuiltInToolNames } from "./builtIn";

/** The mode union lives in core/permissions/types; this is an alias. */
export type ExecutionPermissionMode = PermissionMode;

export interface PermissionCheckedTool {
  readonly: boolean;
  function: { name: string };
}

/**
 * Hard denials enforced where the tool actually runs, not only where the user
 * interface decided to offer it. A webview cannot be the last word on whether
 * a mode may modify the workspace.
 */
export function deniedByPermissionMode(
  tool: PermissionCheckedTool,
  mode: ExecutionPermissionMode | undefined,
): string | undefined {
  if (!mode) {
    return undefined;
  }

  const name = tool.function.name;
  const isEdit = name === BuiltInToolNames.EditExistingFile;
  const isCreate = name === BuiltInToolNames.CreateNewFile;

  if (mode === "plan" && (isEdit || isCreate || !tool.readonly)) {
    return `Plan mode does not allow ${name}; switch to Accept edits or Auto to modify files.`;
  }

  // dontAsk matches the CLI policy table: anything that would prompt in
  // the default mode is unavailable instead of asking. Read-only tools
  // are allowed by default there, so they run; every other tool (edits,
  // terminal, MCP, …) is refused here as the last word.
  if (mode === "dontAsk" && !tool.readonly) {
    return `Don't ask mode does not allow ${name} without approval, and it never prompts; switch modes to run it.`;
  }

  return undefined;
}
