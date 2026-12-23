import os from "os";

import {
  isProjectTrusted as coreIsProjectTrusted,
  projectConfigFiles as coreProjectConfigFiles,
  projectConfigHash as coreProjectConfigHash,
  trustedProjectsPath as coreTrustedProjectsPath,
  trustProject as coreTrustProject,
} from "core/settings/trust.js";
import { globalDir } from "core/util/globalDir.js";

/**
 * Project trust gate. The implementation lives in core's settings module
 * so the CLI and the VS Code host apply the exact same grant; this file
 * only binds it to the CLI's global directory. Project-level configuration
 * can run hooks, start MCP servers and widen permissions, so cloning a
 * repository must not be enough to do any of that: the first load asks
 * for trust and records the content hash it was granted for, and changing
 * any of these files revokes the grant.
 */
export function trustedProjectsPath(home: string = os.homedir()): string {
  return coreTrustedProjectsPath(globalDir(home));
}

export function projectConfigFiles(cwd: string = process.cwd()): string[] {
  return coreProjectConfigFiles(cwd);
}

/** Hash of every project config file that exists; null when there are none. */
export function projectConfigHash(cwd: string = process.cwd()): string | null {
  return coreProjectConfigHash(cwd);
}

/** True when there is nothing to trust, or the current contents were trusted. */
export function isProjectTrusted(cwd: string = process.cwd()): boolean {
  return coreIsProjectTrusted(cwd, globalDir());
}

/** Records trust for the current project contents. */
export function trustProject(cwd: string = process.cwd()): void {
  coreTrustProject(cwd, globalDir());
}
