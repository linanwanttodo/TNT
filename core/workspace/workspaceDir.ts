import * as fs from "fs";
import * as path from "path";

/**
 * Validates a workspace directory named by the webview against the
 * folders the IDE actually has open.
 *
 * The Changes/Files panels send `workspaceDirectory` with every git/fs
 * request. Trusting that value as-is would let any webview content
 * (including injected markup) point stage/revert/checkout/listFiles at
 * an arbitrary repository on disk. The only directories served are the
 * IDE's open workspace folders themselves: a supplied value must match
 * one of them (by real path, so symlinked aliases of an open folder
 * still work), and the canonical folder path is what gets used.
 */

/** Normalizes a `file://` URI or plain path to a filesystem path. */
export function workspaceDirToPath(value: string): string {
  let result = value.trim();
  if (/^file:\/\//i.test(result)) {
    result = result.replace(/^file:\/\//i, "");
    // file:///abs/path -> /abs/path. A non-local host is a UNC share:
    // file://server/share -> //server/share.
    if (result && !result.startsWith("/") && !/^localhost\//i.test(result)) {
      result = `//${result}`;
    } else {
      result = result.replace(/^localhost(?=\/)/i, "");
    }
    try {
      result = decodeURIComponent(result);
    } catch {
      // Malformed percent-encoding: keep the raw text; it will not
      // match an open folder and the request is refused below.
    }
    // Windows drive URIs arrive as /C:/...; the leading slash is not
    // part of the path there.
    if (/^\/[A-Za-z]:[\\/]/.test(result)) {
      result = result.slice(1);
    }
  }
  return result;
}

function canonical(value: string): string {
  const asPath = workspaceDirToPath(value);
  try {
    return fs.realpathSync(asPath);
  } catch {
    return path.resolve(asPath);
  }
}

function sameDir(a: string, b: string): boolean {
  const left = canonical(a);
  const right = canonical(b);
  return process.platform === "win32"
    ? left.toLowerCase() === right.toLowerCase()
    : left === right;
}

/**
 * Resolves the directory a git/fs panel request may operate on.
 * `given` is the webview-supplied value (may be empty); `openDirs` is
 * the IDE's workspace folder list (URIs or paths). Returns the
 * canonical open-folder path, "" when no folder is open and none was
 * named, and throws when a named directory is not an open folder.
 */
export function resolveAllowedWorkspaceDir(
  given: string | undefined,
  openDirs: string[],
): string {
  const open = openDirs.filter((dir) => dir && dir.trim());
  if (!given || !given.trim()) {
    return open.length > 0 ? canonical(open[0]) : "";
  }
  for (const dir of open) {
    if (sameDir(given, dir)) {
      return canonical(dir);
    }
  }
  throw new Error(
    `Refusing to operate on "${given}": it is not one of the open ` +
      `workspace folders.`,
  );
}
