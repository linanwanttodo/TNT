import * as fs from "fs";
import * as os from "os";
import * as path from "path";

import { resolveWithin } from "../utils/pathGuard.js";
import { workspaceRoot as currentWorkspaceRoot } from "../utils/workspaceScope.js";

/**
 * The workspace a run belongs to. This is the directory the process was started
 * in, which is what the user sees as the project, and it is resolved once per
 * call so a run that changes directory bounds its writes by the new root.
 */
export function workspaceRoot(): string {
  try {
    return fs.realpathSync(currentWorkspaceRoot());
  } catch {
    // A deleted working directory has no real path; the string is still the
    // best answer about where the run thinks it is.
    return currentWorkspaceRoot();
  }
}

/**
 * ACP can hand a session extra absolute roots. They are workspace for the same
 * run, so the write policy treats them like the primary cwd; the list is
 * process-wide because an ACP worker owns exactly one session.
 */
let additionalRoots: string[] = [];

export function setAdditionalWorkspaceDirectories(
  directories: readonly string[],
): void {
  additionalRoots = directories.map((directory) =>
    resolveExistingPrefix(path.resolve(directory)),
  );
}

export function additionalWorkspaceDirectories(): string[] {
  return [...additionalRoots];
}

/**
 * Resolves a path that may not exist yet, following symlinks as far as the
 * filesystem allows: a link inside the project that points outside it is
 * outside, and a not-yet-created file is measured at its real directory.
 */
function resolveExistingPrefix(target: string): string {
  const missing: string[] = [];
  let cursor = target;
  for (;;) {
    if (fs.existsSync(cursor)) break;
    const parent = path.dirname(cursor);
    if (parent === cursor) break;
    missing.unshift(path.basename(cursor));
    cursor = parent;
  }
  try {
    return path.join(fs.realpathSync(cursor), ...missing);
  } catch {
    return cursor;
  }
}

/**
 * True when the path lands inside the workspace. Anything that is not a usable
 * path is treated as outside, because a write whose destination cannot be named
 * is not a write that can be trusted.
 */
export function isWithinWorkspace(filePath: unknown, root?: string): boolean {
  if (typeof filePath !== "string" || filePath.trim() === "") {
    return false;
  }
  const resolved = resolveExistingPrefix(
    path.resolve(root ?? workspaceRoot(), filePath),
  );
  const roots = root ? [root] : [workspaceRoot(), ...additionalRoots];
  return roots.some(
    (candidate) =>
      resolved === candidate || resolved.startsWith(candidate + path.sep),
  );
}

/**
 * Resolve a model-supplied path against each workspace root with the string
 * guard, so the resolution itself cannot land outside a root. Undefined when
 * the path fits no root. Symlink escaping is not judged here; pair the result
 * with isWithinWorkspace when a write must not traverse a link out.
 */
export function resolveWithinWorkspace(filePath: string): string | undefined {
  for (const root of [workspaceRoot(), ...additionalRoots]) {
    try {
      return resolveWithin(root, filePath);
    } catch {
      // Not under this root; the next one may claim it.
    }
  }
  return undefined;
}

/**
 * The attachment store root, resolved the way core's attachmentStore does:
 * TNT_ATTACHMENTS_DIR wins, then TNT_GLOBAL_DIR/attachments, then
 * ~/.tnt/attachments. Read per call so tests and relocations take effect.
 */
export function attachmentsRoot(): string {
  const override = process.env.TNT_ATTACHMENTS_DIR;
  if (override) {
    return path.isAbsolute(override)
      ? override
      : path.resolve(process.cwd(), override);
  }
  const globalDir = process.env.TNT_GLOBAL_DIR;
  const base = globalDir
    ? path.isAbsolute(globalDir)
      ? globalDir
      : path.resolve(process.cwd(), globalDir)
    : path.join(os.homedir(), ".tnt");
  return path.join(base, "attachments");
}

/**
 * True when the path lands inside the attachment store. Pasted images are
 * materialized for the model as a path under this root and read back with
 * the Read tool, so that one read must not prompt - it is the user's own
 * attachment, named by the system, not a reach outside the workspace the
 * model chose. Symlinks are followed, so a link planted in the store that
 * points out of it does not inherit the allowance.
 */
export function isWithinAttachmentsDir(filePath: unknown): boolean {
  if (typeof filePath !== "string" || filePath.trim() === "") {
    return false;
  }
  const expanded =
    filePath === "~" || filePath.startsWith("~/")
      ? path.join(os.homedir(), filePath.slice(2))
      : filePath;
  const root = resolveExistingPrefix(attachmentsRoot());
  const resolved = resolveExistingPrefix(
    path.resolve(workspaceRoot(), expanded),
  );
  return resolved === root || resolved.startsWith(root + path.sep);
}
