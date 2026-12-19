import * as fs from "fs";
import * as path from "path";

/**
 * One directory level of the workspace for the Agent window Files tab.
 * Lightweight viewer only: listing + open-in-editor, not an editor.
 */

export interface WorkspaceFileEntry {
  name: string;
  /** Workspace-relative path using forward slashes. */
  path: string;
  isDirectory: boolean;
}

const HIDDEN = new Set([".git", "node_modules"]);

export function listWorkspaceFiles(
  root: string,
  dir = "",
): { root: string | null; entries: WorkspaceFileEntry[]; error?: string } {
  if (!root || !fs.existsSync(root)) {
    return { root: null, entries: [], error: "No workspace folder is open." };
  }
  const resolvedRoot = path.resolve(root);
  const target = path.resolve(resolvedRoot, dir);
  if (target !== resolvedRoot && !target.startsWith(resolvedRoot + path.sep)) {
    return { root: resolvedRoot, entries: [], error: "Path escapes the workspace." };
  }
  let dirents: fs.Dirent[];
  try {
    dirents = fs.readdirSync(target, { withFileTypes: true });
  } catch (e) {
    return {
      root: resolvedRoot,
      entries: [],
      error: e instanceof Error ? e.message : String(e),
    };
  }
  const entries = dirents
    .filter((d) => !HIDDEN.has(d.name))
    .map((d) => ({
      name: d.name,
      path: path
        .relative(resolvedRoot, path.join(target, d.name))
        .split(path.sep)
        .join("/"),
      isDirectory: d.isDirectory(),
    }))
    .sort((a, b) =>
      a.isDirectory === b.isDirectory
        ? a.name.localeCompare(b.name)
        : a.isDirectory
          ? -1
          : 1,
    );
  return { root: resolvedRoot, entries };
}
