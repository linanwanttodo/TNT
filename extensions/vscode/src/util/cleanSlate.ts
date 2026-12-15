import fs from "fs";

import { getTntGlobalPath } from "core/util/paths";
import { ExtensionContext } from "vscode";

/**
 * Clear all TNT-related artifacts to simulate a brand new user
 */
export function cleanSlate(context: ExtensionContext) {
  // Commented just to be safe
  // // Remove ~/.tnt
  // const tntPath = getTntGlobalPath();
  // if (fs.existsSync(tntPath)) {
  //   fs.rmSync(tntPath, { recursive: true, force: true });
  // }
  // // Clear extension's globalState
  // context.globalState.keys().forEach((key) => {
  //   context.globalState.update(key, undefined);
  // });
}
