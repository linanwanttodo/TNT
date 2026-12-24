import { walkFiles, type WalkedFile } from "./walk.js";

export interface NativeGlobOptions {
  root: string;
  workspaceRoot?: string;
  pattern: string;
  excludeGlobs?: string[];
  deniedGlobs?: string[];
  signal?: AbortSignal;
}

function namesHiddenPath(pattern: string): boolean {
  return pattern
    .replace(/\\/g, "/")
    .replace(/^\.\//, "")
    .split("/")
    .some((segment) => segment.startsWith("."));
}

/**
 * Lists files matching a glob without spawning ripgrep. Hidden files are
 * eligible (a glob that names them should find them, as with `rg --glob`),
 * while hidden directories are only entered when the pattern names one.
 */
export function globFiles(options: NativeGlobOptions): WalkedFile[] {
  return walkFiles({
    root: options.root,
    workspaceRoot: options.workspaceRoot,
    includeGlobs: [options.pattern],
    excludeGlobs: options.excludeGlobs,
    deniedGlobs: options.deniedGlobs,
    includeHiddenFiles: true,
    includeHiddenDirs: namesHiddenPath(options.pattern),
    respectIgnoreFiles: true,
    signal: options.signal,
  });
}
