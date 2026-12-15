import { BuiltInToolNames } from "./builtIn";

export type ExecutionPermissionMode =
  "default" | "acceptEdits" | "plan" | "auto" | "bypassPermissions";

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

  return undefined;
}
