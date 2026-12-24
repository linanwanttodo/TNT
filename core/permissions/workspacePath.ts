import * as fs from "fs";
import * as os from "os";
import * as path from "path";

import { workspaceRoot as scopedWorkspaceRoot } from "../util/workspaceScope.js";

/**
 * Resolve `candidate` against `root` and refuse anything that lands outside
 * it. Pure string judgment on the resolved path; it does not follow
 * symbolic links, so pair it with {@link WorkspaceBoundary.isWithin} when a
 * write must not traverse a link out of the workspace.
 */
export function resolveWithin(root: string, candidate: string): string {
  const resolvedRoot = path.resolve(root);
  const resolved = path.resolve(resolvedRoot, candidate);
  const relative = path.relative(resolvedRoot, resolved);
  if (relative.startsWith("..") || path.isAbsolute(relative)) {
    throw new Error(
      `Path ${resolved} is outside the allowed root ${resolvedRoot}`,
    );
  }
  return resolved;
}

/**
 * Resolves a path that may not exist yet, following symlinks as far as the
 * filesystem allows: a link inside the project that points outside it is
 * outside, and a not-yet-created file is measured at its real directory.
 * A dangling symlink counts as a link, not as a missing file:
 * `existsSync` reports it absent and would measure the write at the
 * link's parent, inside the workspace, while the write itself follows
 * the link out. `lstat` sees the link either way.
 */
function resolveExistingPrefix(target: string, depth = 0): string {
  const missing: string[] = [];
  let cursor = target;
  for (;;) {
    let stat: fs.Stats | undefined;
    try {
      stat = fs.lstatSync(cursor);
    } catch {
      stat = undefined;
    }
    if (stat) {
      if (stat.isSymbolicLink() && depth < 40) {
        try {
          const linkTarget = fs.readlinkSync(cursor);
          return resolveExistingPrefix(
            path.join(
              path.resolve(path.dirname(cursor), linkTarget),
              ...missing,
            ),
            depth + 1,
          );
        } catch {
          return cursor;
        }
      }
      try {
        return path.join(fs.realpathSync(cursor), ...missing);
      } catch {
        return path.join(cursor, ...missing);
      }
    }
    const parent = path.dirname(cursor);
    if (parent === cursor) return path.join(cursor, ...missing);
    missing.unshift(path.basename(cursor));
    cursor = parent;
  }
}

/**
 * The workspace a run belongs to, as an instance so concurrent sessions
 * (GUI tabs, ACP workers) never share roots through module state. The
 * root may be a provider so a host that tracks cwd per async context
 * (the CLI's workspace scope) stays authoritative.
 */
export class WorkspaceBoundary {
  private additionalRoots: string[] = [];

  constructor(
    private readonly rootProvider: string | (() => string) = () =>
      process.cwd(),
  ) {}

  root(): string {
    const raw =
      typeof this.rootProvider === "function"
        ? this.rootProvider()
        : this.rootProvider;
    try {
      return fs.realpathSync(raw);
    } catch {
      // A deleted working directory has no real path; the string is still
      // the best answer about where the run thinks it is.
      return raw;
    }
  }

  /**
   * Extra absolute roots a host hands this session (ACP). They are
   * workspace for the same run, so the write policy treats them like the
   * primary cwd.
   */
  setAdditionalDirectories(directories: readonly string[]): void {
    this.additionalRoots = directories.map((directory) =>
      resolveExistingPrefix(path.resolve(directory)),
    );
  }

  additionalDirectories(): string[] {
    return [...this.additionalRoots];
  }

  roots(): string[] {
    return [this.root(), ...this.additionalRoots];
  }

  /**
   * True when the path lands inside the workspace. Anything that is not a
   * usable path is treated as outside, because a write whose destination
   * cannot be named is not a write that can be trusted.
   */
  isWithin(filePath: unknown, root?: string): boolean {
    if (typeof filePath !== "string" || filePath.trim() === "") {
      return false;
    }
    const resolved = resolveExistingPrefix(
      path.resolve(root ?? this.root(), filePath),
    );
    const roots = root ? [root] : this.roots();
    return roots.some(
      (candidate) =>
        resolved === candidate || resolved.startsWith(candidate + path.sep),
    );
  }

  /**
   * The real location a path names: relative paths resolve against
   * the primary root, `..` segments collapse, and symlinks are
   * followed as far as the filesystem allows (a not-yet-created file
   * is measured at its real directory). Rule matching judges this
   * location, never the raw argument string, so `src/../outside`
   * and a symlinked `src/link/evil` cannot wear an inside path.
   */
  resolvePath(filePath: string): string {
    return resolveExistingPrefix(path.resolve(this.root(), filePath));
  }

  /**
   * POSIX relative forms of the resolved path, one per root. A form
   * starting with `../` names a location outside that root; the
   * shortest form (fewest `..`) is the one a relative rule would
   * have been written against.
   */
  relativePaths(filePath: string): string[] {
    const resolved = this.resolvePath(filePath);
    return this.roots()
      .map((root) => path.relative(root, resolved).split(path.sep).join("/"))
      .sort((a, b) => a.length - b.length);
  }

  /**
   * Resolve a model-supplied path against each workspace root with the
   * string guard, so the resolution itself cannot land outside a root.
   * Undefined when the path fits no root.
   */
  resolveWithinWorkspace(filePath: string): string | undefined {
    for (const root of this.roots()) {
      try {
        return resolveWithin(root, filePath);
      } catch {
        // Not under this root; the next one may claim it.
      }
    }
    return undefined;
  }
}

/**
 * Process-wide boundary for hosts that run one session per process and
 * have not adopted an engine instance yet. New code should hold its own
 * {@link WorkspaceBoundary} (the permission engine does).
 *
 * The root follows the async workspace scope, so a subagent running in its
 * own worktree resolves tool paths there rather than in the process cwd.
 */
export const defaultWorkspaceBoundary = new WorkspaceBoundary(
  scopedWorkspaceRoot,
);

export function workspaceRoot(): string {
  return defaultWorkspaceBoundary.root();
}

export function setAdditionalWorkspaceDirectories(
  directories: readonly string[],
): void {
  defaultWorkspaceBoundary.setAdditionalDirectories(directories);
}

export function additionalWorkspaceDirectories(): string[] {
  return defaultWorkspaceBoundary.additionalDirectories();
}

export function isWithinWorkspace(filePath: unknown, root?: string): boolean {
  return defaultWorkspaceBoundary.isWithin(filePath, root);
}

export function resolveWithinWorkspace(filePath: string): string | undefined {
  return defaultWorkspaceBoundary.resolveWithinWorkspace(filePath);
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
export function isWithinAttachmentsDir(
  filePath: unknown,
  boundary: WorkspaceBoundary = defaultWorkspaceBoundary,
): boolean {
  if (typeof filePath !== "string" || filePath.trim() === "") {
    return false;
  }
  const expanded =
    filePath === "~" || filePath.startsWith("~/")
      ? path.join(os.homedir(), filePath.slice(2))
      : filePath;
  const root = resolveExistingPrefix(attachmentsRoot());
  const resolved = resolveExistingPrefix(
    path.resolve(boundary.root(), expanded),
  );
  return resolved === root || resolved.startsWith(root + path.sep);
}
