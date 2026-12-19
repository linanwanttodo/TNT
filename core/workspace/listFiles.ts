import * as fs from "fs";
import * as path from "path";

/**
 * One directory level of the workspace for the Agent window Files tab.
 * Lightweight viewer only: listing + open-in-editor, not an editor.
 *
 * Containment is checked on real paths, not just lexically: a
 * symlinked directory inside the workspace must not let the panel list
 * file names outside it. Links whose target stays inside the workspace
 * remain browsable; links pointing out are shown as plain entries
 * (their name is a workspace entry) but are never descended into.
 */

export interface WorkspaceFileEntry {
  name: string;
  /** Workspace-relative path using forward slashes. */
  path: string;
  isDirectory: boolean;
}

const HIDDEN = new Set([".git", "node_modules"]);

function isInside(root: string, target: string): boolean {
  return target === root || target.startsWith(root + path.sep);
}

export function listWorkspaceFiles(
  root: string,
  dir = "",
): { root: string | null; entries: WorkspaceFileEntry[]; error?: string } {
  if (!root || !fs.existsSync(root)) {
    return { root: null, entries: [], error: "No workspace folder is open." };
  }
  let resolvedRoot: string;
  try {
    resolvedRoot = fs.realpathSync(root);
  } catch {
    return { root: null, entries: [], error: "No workspace folder is open." };
  }
  const target = path.resolve(resolvedRoot, dir);
  if (!isInside(resolvedRoot, target)) {
    return {
      root: resolvedRoot,
      entries: [],
      error: "Path escapes the workspace.",
    };
  }
  // Hidden directories are not listed as entries, and naming one
  // directly must not bypass that (.git contents in particular).
  const relative = path.relative(resolvedRoot, target);
  if (
    relative
      .split(path.sep)
      .some((segment) => HIDDEN.has(segment.toLowerCase()))
  ) {
    return {
      root: resolvedRoot,
      entries: [],
      error: "Path escapes the workspace.",
    };
  }
  // The directory being listed may itself be (or sit under) a symbolic
  // link; its real location decides containment.
  let realTarget: string;
  try {
    realTarget = fs.realpathSync(target);
  } catch (e) {
    return {
      root: resolvedRoot,
      entries: [],
      error: e instanceof Error ? e.message : String(e),
    };
  }
  if (!isInside(resolvedRoot, realTarget)) {
    return {
      root: resolvedRoot,
      entries: [],
      error: "Path escapes the workspace.",
    };
  }
  // A link must not smuggle the listing into a hidden directory either
  // (link -> .git), so the real path's segments are checked as well.
  if (
    path
      .relative(resolvedRoot, realTarget)
      .split(path.sep)
      .some((segment) => HIDDEN.has(segment.toLowerCase()))
  ) {
    return {
      root: resolvedRoot,
      entries: [],
      error: "Path escapes the workspace.",
    };
  }
  let dirents: fs.Dirent[];
  try {
    dirents = fs.readdirSync(realTarget, { withFileTypes: true });
  } catch (e) {
    return {
      root: resolvedRoot,
      entries: [],
      error: e instanceof Error ? e.message : String(e),
    };
  }
  const entries = dirents
    .filter((d) => !HIDDEN.has(d.name))
    .map((d) => {
      let isDirectory = d.isDirectory();
      if (d.isSymbolicLink()) {
        // A link to a directory inside the workspace is browsable; a
        // link pointing out (or dangling) is shown as a plain entry
        // and never descended into.
        try {
          const real = fs.realpathSync(path.join(realTarget, d.name));
          isDirectory =
            isInside(resolvedRoot, real) && fs.statSync(real).isDirectory();
        } catch {
          isDirectory = false;
        }
      }
      return {
        name: d.name,
        path: path
          .relative(resolvedRoot, path.join(target, d.name))
          .split(path.sep)
          .join("/"),
        isDirectory,
      };
    })
    .sort((a, b) =>
      a.isDirectory === b.isDirectory
        ? a.name.localeCompare(b.name)
        : a.isDirectory
          ? -1
          : 1,
    );
  return { root: resolvedRoot, entries };
}
