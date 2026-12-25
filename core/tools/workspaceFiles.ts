import * as fs from "fs";
import * as path from "path";

import { writeFileAtomically } from "../util/atomicWrite.js";
import { workspaceRoot } from "../util/workspaceScope.js";

/**
 * A file operation the ACP editor owns. When one is installed, reads see the
 * editor's unsaved buffer and writes update it, instead of the last saved copy
 * on disk. The local implementation is the fallback for every other surface.
 */
export interface WorkspaceFileService {
  /** When true, failures are surfaced instead of falling back to local disk. */
  readonly authoritative?: boolean;
  readTextFile(absolutePath: string): Promise<string>;
  writeTextFile(absolutePath: string, content: string): Promise<void>;
}

let active: WorkspaceFileService | null = null;

export function setWorkspaceFileService(
  service: WorkspaceFileService | null,
): void {
  active = service;
}

export function isWorkspaceFileServiceActive(): boolean {
  return active !== null;
}

export interface WorkspaceRead {
  content: string;
  realPath: string;
  client: boolean;
}

export async function readWorkspaceTextFile(
  filePath: string,
): Promise<WorkspaceRead> {
  const absolute = path.resolve(workspaceRoot(), filePath);
  if (active) {
    try {
      return {
        content: await active.readTextFile(absolute),
        realPath: absolute,
        client: true,
      };
    } catch (error) {
      // The client may not have the file open or may have refused the read;
      // the saved copy is still a valid answer when the path exists locally.
      if (active.authoritative) throw error;
    }
  }

  if (!fs.existsSync(absolute)) {
    throw new Error(`File does not exist: ${filePath}`);
  }
  let realPath = absolute;
  try {
    realPath = fs.realpathSync(absolute);
  } catch {
    // A mocked or client-only path need not resolve; the read below is the
    // authoritative check.
  }
  return {
    content: fs.readFileSync(realPath, "utf-8"),
    realPath,
    client: false,
  };
}

export async function readWorkspaceTextFileIfExists(
  filePath: string,
): Promise<WorkspaceRead | null> {
  try {
    return await readWorkspaceTextFile(filePath);
  } catch {
    return null;
  }
}

/**
 * A symlink inside the workspace can point anywhere. Writing through it would
 * edit a file the user never opened, so the resolved target has to stay inside
 * the resolved workspace root. New files are checked through their parent.
 */
function isOutside(relative: string): boolean {
  // `path.relative` returns ".." and "../x" for a parent, but a sibling name
  // such as "..env" is a real file inside the workspace: only a bare ".." or
  // a "..+separator" prefix means the path left it.
  return (
    relative === ".." ||
    relative.startsWith(`..${path.sep}`) ||
    path.isAbsolute(relative)
  );
}

function assertWriteStaysInWorkspace(absolute: string): void {
  const lexicalRoot = path.resolve(workspaceRoot());
  const lexicalRelative = path.relative(lexicalRoot, absolute);
  // An absolute path the caller named outside the workspace is their choice;
  // what this guard rejects is a path that looks local and resolves elsewhere.
  if (isOutside(lexicalRelative)) {
    return;
  }
  let root: string;
  try {
    root = fs.realpathSync(lexicalRoot);
  } catch {
    return;
  }
  let target: string;
  try {
    target = fs.realpathSync(absolute);
  } catch {
    try {
      target = path.join(
        fs.realpathSync(path.dirname(absolute)),
        path.basename(absolute),
      );
    } catch {
      return;
    }
  }
  const relative = path.relative(root, target);
  if (isOutside(relative)) {
    throw new Error(
      `Refusing to write ${absolute}: it resolves outside the workspace through a symlink.`,
    );
  }
}

export interface WorkspaceWrite {
  realPath: string;
  client: boolean;
}

export async function writeWorkspaceTextFile(
  filePath: string,
  content: string,
  options: { createParent?: boolean } = {},
): Promise<WorkspaceWrite> {
  const absolute = path.resolve(workspaceRoot(), filePath);
  if (active) {
    try {
      await active.writeTextFile(absolute, content);
      return { realPath: absolute, client: true };
    } catch (error) {
      // Fall through to the local writer; the editor's request failed, so the
      // change must not silently disappear.
      if (active.authoritative) throw error;
    }
  }

  if (options.createParent) {
    fs.mkdirSync(path.dirname(absolute), { recursive: true });
  }
  assertWriteStaysInWorkspace(absolute);
  writeFileAtomically(absolute, content);
  return { realPath: absolute, client: false };
}
