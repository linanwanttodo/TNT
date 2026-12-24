import { randomUUID } from "crypto";
import * as fs from "fs";
import * as path from "path";

import {
  isWithinWorkspace,
  workspaceRoot,
} from "../permissions/workspacePath.js";
import { formatToolError } from "./toolOutput.js";
import { Tool } from "./types.js";
import { TntError, TntErrorReason } from "../util/errors.js";
import { globalDir } from "../util/globalDir.js";

import { snapshotBeforeWrite } from "../session/checkpoints.js";
import { resolveWithin } from "../utils/pathGuard.js";

/**
 * A deletion this CLI performs is recoverable: the path is moved into the
 * global trash first, and the result names where it went. Deleting the
 * workspace root or `.git` is refused outright, because no trash entry makes
 * either of those a reasonable single call.
 */
export interface DeletablePath {
  absolute: string;
  isDirectory: boolean;
  isSymlink: boolean;
}

export function assertDeletablePath(
  filepath: unknown,
  root: string = workspaceRoot(),
): DeletablePath {
  if (typeof filepath !== "string" || filepath.trim() === "") {
    throw new TntError(
      TntErrorReason.Unspecified,
      formatToolError({
        what: "Delete needs a filepath",
        why: "the path names the file or directory to delete",
        nextStep: "pass filepath as a string relative to the workspace root",
      }),
    );
  }

  const resolvedRoot = path.resolve(root);
  // The resolution itself is anchored to the given root, so a path can only be
  // named inside it; the checks below keep the symlink and existence rules.
  let absolute: string;
  try {
    absolute = resolveWithin(resolvedRoot, filepath);
  } catch {
    throw new TntError(
      TntErrorReason.Unspecified,
      formatToolError({
        what: `Delete only removes paths inside the workspace: ${filepath}`,
        why: "a path outside the workspace cannot be moved to the workspace trash",
        nextStep:
          "pass a path inside the workspace, or remove a file elsewhere with Bash",
      }),
    );
  }
  if (absolute === resolvedRoot) {
    throw new TntError(
      TntErrorReason.Unspecified,
      formatToolError({
        what: "Refusing to delete the workspace root.",
        why: "deleting the whole workspace is never a single-file operation",
        nextStep: "name a file or a subdirectory inside the workspace instead",
      }),
    );
  }

  // Decide containment before touching the path, so a path outside the
  // workspace is refused as such even when it does not exist.
  if (!isWithinWorkspace(path.dirname(absolute), resolvedRoot)) {
    throw new TntError(
      TntErrorReason.Unspecified,
      formatToolError({
        what: `Delete only removes paths inside the workspace: ${filepath}`,
        why: "a path outside the workspace cannot be moved to the workspace trash",
        nextStep:
          "pass a path inside the workspace, or remove a file elsewhere with Bash",
      }),
    );
  }

  let stat: fs.Stats;
  try {
    stat = fs.lstatSync(absolute);
  } catch {
    throw new TntError(
      TntErrorReason.Unspecified,
      formatToolError({
        what: `No such file or directory: ${filepath}`,
        why: "Delete removes a path that exists; there is nothing at that path",
        nextStep:
          "confirm the path with Glob or List, then retry Delete with an existing path",
      }),
    );
  }

  // Deleting a symlink removes the link, not what it points at, so containment
  // is decided by the link's directory. A regular path must be inside itself.
  const container = stat.isSymbolicLink() ? path.dirname(absolute) : absolute;
  if (!isWithinWorkspace(container, resolvedRoot)) {
    throw new TntError(
      TntErrorReason.Unspecified,
      formatToolError({
        what: `Delete only removes paths inside the workspace: ${filepath}`,
        why: "a path outside the workspace cannot be moved to the workspace trash",
        nextStep:
          "pass a path inside the workspace, or remove a file elsewhere with Bash",
      }),
    );
  }

  const relative = path.relative(resolvedRoot, absolute);
  if (relative.split(path.sep)[0] === ".git") {
    throw new TntError(
      TntErrorReason.Unspecified,
      formatToolError({
        what: "Refusing to delete .git: version history is not recoverable from the trash.",
        why: "the .git directory holds the repository history",
        nextStep:
          "choose a project file or directory inside the workspace instead",
      }),
    );
  }

  return {
    absolute,
    isDirectory: stat.isDirectory(),
    isSymlink: stat.isSymbolicLink(),
  };
}

function trashDestination(absolute: string): string {
  const relative = path.relative(workspaceRoot(), absolute);
  const safeRelative = relative.startsWith("..")
    ? path.basename(absolute)
    : relative;
  const stamp = `${new Date()
    .toISOString()
    .replace(/[:.]/g, "-")}-${randomUUID().slice(0, 8)}`;
  return path.join(globalDir(), "trash", stamp, safeRelative);
}

function moveToTrash(absolute: string, destination: string): void {
  fs.mkdirSync(path.dirname(destination), { recursive: true, mode: 0o700 });
  try {
    fs.renameSync(absolute, destination);
  } catch (error) {
    if ((error as NodeJS.ErrnoException).code !== "EXDEV") {
      throw error;
    }
    fs.cpSync(absolute, destination, {
      recursive: true,
      preserveTimestamps: true,
    });
    snapshotBeforeWrite(absolute);
    fs.rmSync(absolute, { recursive: true, force: true });
  }
}

export const deleteFileTool: Tool = {
  name: "Delete",
  displayName: "Delete",
  description: `Delete a file or directory from the workspace. The path is moved into the CLI's trash first, and the result names where it went, so a mistaken deletion can be restored by moving it back. Use Bash's rm only when the workspace trash is explicitly not wanted.
Directories need recursive: true; deleting one without it is refused rather than guessed. The workspace root and .git are never deleted.`,
  parameters: {
    type: "object",
    required: ["filepath"],
    properties: {
      filepath: {
        type: "string",
        description: "The path to delete",
      },
      recursive: {
        type: "boolean",
        description: "Required for a directory; ignored for a file",
      },
    },
  },
  readonly: false,
  isBuiltIn: true,
  interruptible: "never",
  preprocess: async (args) => {
    const filepath = args?.filepath;
    if (typeof filepath !== "string") {
      throw new Error(
        formatToolError({
          what: "Delete needs a filepath",
          why: "the path names the file or directory to delete",
          nextStep: "pass filepath as a string relative to the workspace root",
        }),
      );
    }
    return {
      args,
      preview: [
        {
          type: "text",
          content: `Will delete ${filepath} (recoverable from the trash)`,
        },
      ],
    };
  },
  run: async (args: { filepath: string; recursive?: boolean }) => {
    const target = assertDeletablePath(args.filepath);
    if (target.isDirectory && args.recursive !== true) {
      throw new TntError(
        TntErrorReason.Unspecified,
        formatToolError({
          what: `${args.filepath} is a directory. Pass recursive: true to delete it.`,
          why: "directory deletion is never guessed from a file-shaped call",
          nextStep:
            "retry with recursive: true to move the whole directory to the trash, or delete the files inside it one by one",
        }),
      );
    }

    const destination = trashDestination(target.absolute);
    moveToTrash(target.absolute, destination);
    const relative =
      path.relative(workspaceRoot(), target.absolute) || target.absolute;
    return `Deleted ${relative}. It is recoverable at ${destination}; move it back to restore it.`;
  },
};
