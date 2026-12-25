/**
 * Write-scope gate for isolated meeting members.
 *
 * A member with a worktree may only touch paths inside it. The checks are
 * deliberately paranoid because the path comes from an external agent:
 * `..` escapes, absolute paths elsewhere, symlinked ancestors pointing
 * out, dangling symlinks (whose target does not exist yet, so a naive
 * realpath check passes), and `.git` internals are all refused.
 */

import fs from "fs";
import path from "path";

export class ScopeViolation extends Error {
  constructor(message: string) {
    super(message);
    this.name = "ScopeViolation";
  }
}

function isInside(root: string, candidate: string): boolean {
  const relative = path.relative(root, candidate);
  return (
    relative === "" ||
    (!relative.startsWith("..") && !path.isAbsolute(relative))
  );
}

/**
 * Resolve `target` (absolute, or relative to `root`) and return the
 * absolute path to use, or throw ScopeViolation. For writes the parent
 * chain is checked component by component so a symlinked directory
 * cannot smuggle the write outside.
 */
export function assertPathInScope(
  root: string,
  target: string,
  options: { write: boolean },
): string {
  if (!target || target.includes("\0")) {
    throw new ScopeViolation("Empty or invalid path.");
  }
  const realRoot = fs.realpathSync(root);
  const absolute = path.isAbsolute(target)
    ? path.normalize(target)
    : path.normalize(path.join(realRoot, target));

  const relative = path.relative(realRoot, absolute);
  if (relative.startsWith("..") || path.isAbsolute(relative)) {
    throw new ScopeViolation(
      `Path ${target} is outside the member worktree ${realRoot}.`,
    );
  }
  const segments = relative.split(path.sep).filter(Boolean);
  if (segments.some((segment) => segment.toLowerCase() === ".git")) {
    throw new ScopeViolation(`Path ${target} touches .git internals.`);
  }

  // Walk the existing prefix. Every symlink on the way must resolve back
  // inside the worktree; a dangling symlink is refused outright because
  // creating its target would land wherever it points.
  let current = realRoot;
  for (let index = 0; index < segments.length; index++) {
    const segment = segments[index];
    current = path.join(current, segment);
    let stat: fs.Stats;
    try {
      stat = fs.lstatSync(current);
    } catch {
      break; // Does not exist yet; the rest is plain new path below a checked ancestor.
    }
    if (stat.isSymbolicLink()) {
      let resolved: string;
      try {
        resolved = fs.realpathSync(current);
      } catch {
        throw new ScopeViolation(
          `Path ${target} goes through a dangling symlink at ${current}.`,
        );
      }
      if (!isInside(realRoot, resolved)) {
        throw new ScopeViolation(
          `Path ${target} escapes the member worktree through symlink ${current} -> ${resolved}.`,
        );
      }
      if (options.write && index === segments.length - 1) {
        // Writing through a final-component symlink would modify its
        // target under a different name; refuse so diffs stay truthful.
        throw new ScopeViolation(
          `Refusing to write through symlink ${current}.`,
        );
      }
      current = resolved;
    }
  }
  return absolute;
}
