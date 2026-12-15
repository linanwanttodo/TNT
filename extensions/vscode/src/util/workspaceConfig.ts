import { workspace } from "vscode";

export const TNT_WORKSPACE_KEY = "tnt";

export function getTntWorkspaceConfig() {
  return workspace.getConfiguration(TNT_WORKSPACE_KEY);
}
