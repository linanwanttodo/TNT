import { execFile } from "child_process";
import { createHash, randomUUID } from "crypto";
import fs from "fs";
import path from "path";
import { promisify } from "util";

import { writeFileAtomically } from "../util/atomicWrite.js";
import { logger } from "../util/log.js";

import { ensureSessionRoot, getSessionRoot } from "./paths.js";

/**
 * Git-backed workspace checkpoints.
 *
 * Every turn records the whole non-ignored working tree as one git tree
 * object. The snapshot is built through a scratch index kept in the state
 * directory (`~/.tnt/sessions/<id>/checkpoints`), never through the user's
 * `.git/index`, and the resulting commit is kept alive by a private ref
 * under `refs/tnt/checkpoints`. The user's branches, HEAD, stash list and
 * staging area are never read or written beyond what plain git commands
 * need to inspect.
 *
 * Untracked files are part of the snapshot because the scratch index starts
 * from HEAD and `git add -A` adds them; git-ignored files stay out. Reusing
 * one scratch index across turns lets git's stat cache skip unchanged files.
 */

export interface WorkspaceCheckpoint {
  id: string;
  turnIndex: number;
  label?: string;
  createdAt: string;
  /** Git tree of the working tree at the checkpoint. */
  tree: string;
  /** Commit object that keeps the tree reachable through `ref`. */
  commit: string;
  /** Private ref the commit is anchored to. */
  ref: string;
  /** Absolute path of the repository worktree the checkpoint covers. */
  repoRoot: string;
  /** HEAD at the time of the snapshot, when the repository had one. */
  head?: string;
}

interface WorkspaceCheckpointManifest {
  version: 1;
  sessionId: string;
  checkpoints: WorkspaceCheckpoint[];
}

export interface CreateWorkspaceCheckpointOptions {
  sessionId: string;
  workspaceDir: string;
  turnIndex: number;
  label?: string;
}

export interface RestoreWorkspaceCheckpointOptions {
  sessionId: string;
  workspaceDir: string;
  /** Checkpoint id (`cp-3`) or the numeric turn index (`3`). */
  checkpointId: string;
  /**
   * Test seam called after the target tree was written and before the
   * result is verified. Throwing here exercises the rollback path.
   */
  onApplied?: () => void | Promise<void>;
}

export interface RestoreWorkspaceCheckpointResult {
  checkpoint: WorkspaceCheckpoint;
  /** Paths deleted because the checkpoint predates them. */
  deleted: string[];
  /** Paths written from the checkpoint. */
  restored: string[];
  /** New workspace tree after the restore; equals `checkpoint.tree`. */
  tree: string;
}

const MAX_CHECKPOINTS = 100;
const MAX_GIT_BUFFER = 64 * 1024 * 1024;
const SCRATCH_CONFIG = [
  "-c",
  "core.ignorestat=false",
  "-c",
  "core.splitIndex=false",
];

const COMMIT_ENV = {
  GIT_AUTHOR_NAME: "TNT",
  GIT_AUTHOR_EMAIL: "tnt@localhost",
  GIT_COMMITTER_NAME: "TNT",
  GIT_COMMITTER_EMAIL: "tnt@localhost",
};

const execFileAsync = promisify(execFile);

interface GitOptions {
  indexFile?: string;
  env?: Record<string, string>;
}

interface GitOutput {
  stdout: string;
  stderr: string;
}

class GitError extends Error {
  constructor(
    readonly args: readonly string[],
    readonly code: number | string | undefined,
    readonly stderr: string,
  ) {
    super(
      `git ${args.join(" ")} failed${code === undefined ? "" : ` (${code})`}${stderr ? `: ${stderr.trim()}` : ""}`,
    );
    this.name = "GitError";
  }
}

async function git(
  cwd: string,
  args: string[],
  options: GitOptions = {},
): Promise<GitOutput> {
  const withIndex = options.indexFile
    ? ["-C", cwd, ...SCRATCH_CONFIG, ...args]
    : ["-C", cwd, ...args];
  try {
    const result = await execFileAsync("git", withIndex, {
      windowsHide: true,
      maxBuffer: MAX_GIT_BUFFER,
      env: {
        ...process.env,
        ...(options.indexFile ? { GIT_INDEX_FILE: options.indexFile } : {}),
        ...options.env,
      },
    });
    return { stdout: result.stdout, stderr: result.stderr };
  } catch (error) {
    const failure = error as {
      code?: number | string;
      stderr?: string;
      message?: string;
    };
    throw new GitError(
      args,
      failure.code,
      failure.stderr ?? failure.message ?? "",
    );
  }
}

function checkpointDir(sessionId: string): string {
  const dir = path.join(ensureSessionRoot(sessionId), "checkpoints");
  fs.mkdirSync(dir, { recursive: true, mode: 0o700 });
  return dir;
}

function manifestPath(sessionId: string): string {
  return path.join(checkpointDir(sessionId), "workspace-checkpoints.json");
}

function scratchIndexPath(sessionId: string, repoRoot: string): string {
  const digest = createHash("sha1").update(repoRoot).digest("hex").slice(0, 12);
  return path.join(checkpointDir(sessionId), `index-${digest}`);
}

function namespaceFor(sessionId: string): string {
  return createHash("sha1").update(sessionId).digest("hex").slice(0, 16);
}

function readManifest(sessionId: string): WorkspaceCheckpointManifest {
  try {
    const parsed = JSON.parse(
      fs.readFileSync(manifestPath(sessionId), "utf-8"),
    ) as WorkspaceCheckpointManifest;
    if (parsed?.version === 1 && Array.isArray(parsed.checkpoints)) {
      return {
        version: 1,
        sessionId,
        checkpoints: parsed.checkpoints.filter(
          (entry): entry is WorkspaceCheckpoint =>
            typeof entry?.id === "string" &&
            typeof entry?.tree === "string" &&
            typeof entry?.commit === "string" &&
            typeof entry?.ref === "string" &&
            typeof entry?.repoRoot === "string" &&
            Number.isInteger(entry?.turnIndex) &&
            typeof entry?.createdAt === "string",
        ),
      };
    }
  } catch {
    // A missing or torn manifest means no checkpoints, not a failed turn.
  }
  return { version: 1, sessionId, checkpoints: [] };
}

function writeManifest(manifest: WorkspaceCheckpointManifest): void {
  writeFileAtomically(
    manifestPath(manifest.sessionId),
    JSON.stringify(manifest),
  );
}

async function resolveWorkspaceRoot(
  workspaceDir: string,
): Promise<string | undefined> {
  try {
    const { stdout } = await git(workspaceDir, [
      "rev-parse",
      "--show-toplevel",
    ]);
    const root = stdout.trim();
    if (!root) return undefined;
    return fs.realpathSync(root);
  } catch {
    return undefined;
  }
}

async function ensureScratchIndex(
  root: string,
  indexFile: string,
): Promise<void> {
  if (fs.existsSync(indexFile)) return;
  let hasHead = false;
  try {
    await git(root, ["rev-parse", "--verify", "--quiet", "HEAD"]);
    hasHead = true;
  } catch {
    hasHead = false;
  }
  if (hasHead) {
    await git(root, ["read-tree", "HEAD"], { indexFile });
  }
}

async function buildTreeFromWorktree(
  root: string,
  indexFile: string,
): Promise<string> {
  await ensureScratchIndex(root, indexFile);
  try {
    await git(root, ["add", "-A"], { indexFile });
  } catch {
    // A scratch index left corrupt or locked by a killed process would fail
    // every later snapshot; rebuild it once at the cost of a full re-hash.
    fs.rmSync(indexFile, { force: true });
    fs.rmSync(`${indexFile}.lock`, { force: true });
    await ensureScratchIndex(root, indexFile);
    await git(root, ["add", "-A"], { indexFile });
  }
  const tree = (await git(root, ["write-tree"], { indexFile })).stdout.trim();
  if (!tree) throw new Error("git write-tree returned no tree");
  return tree;
}

async function commitTree(
  root: string,
  tree: string,
  message: string,
): Promise<string> {
  const commit = (
    await git(root, ["commit-tree", tree, "-m", message], { env: COMMIT_ENV })
  ).stdout.trim();
  if (!commit) throw new Error("git commit-tree returned no commit");
  return commit;
}

async function updateRef(root: string, ref: string, commit: string) {
  await git(root, ["update-ref", ref, commit]);
}

async function deleteRef(root: string, ref: string): Promise<void> {
  try {
    await git(root, ["update-ref", "-d", ref]);
  } catch {
    // Already gone or the repository moved on; nothing to clean.
  }
}

async function currentHead(root: string): Promise<string | undefined> {
  try {
    return (
      await git(root, ["rev-parse", "--verify", "--quiet", "HEAD"])
    ).stdout.trim();
  } catch {
    return undefined;
  }
}

/**
 * Whether the host should record a checkpoint before each turn. Unit tests
 * skip it so a test run never writes private refs into the checkout it runs
 * from, and the env switch lets an operator turn the snapshots off.
 */
export function shouldAutoCheckpoint(): boolean {
  return (
    process.env.VITEST === undefined &&
    process.env.TNT_DISABLE_WORKSPACE_CHECKPOINTS !== "1"
  );
}

/**
 * Record the current working tree as a checkpoint for this session.
 *
 * Returns `undefined` and logs a warning when the workspace is not a git
 * checkout or git is unavailable, so a turn never fails because of it.
 */
export async function createWorkspaceCheckpoint(
  options: CreateWorkspaceCheckpointOptions,
): Promise<WorkspaceCheckpoint | undefined> {
  const { sessionId, workspaceDir, turnIndex } = options;
  try {
    const root = await resolveWorkspaceRoot(workspaceDir);
    if (!root) return undefined;
    const indexFile = scratchIndexPath(sessionId, root);
    const tree = await buildTreeFromWorktree(root, indexFile);
    const id = `cp-${turnIndex}`;
    const namespace = namespaceFor(sessionId);
    const ref = `refs/tnt/checkpoints/${namespace}/${id}`;
    const commit = await commitTree(
      root,
      tree,
      `TNT checkpoint: turn ${turnIndex} (session ${namespace})`,
    );
    await updateRef(root, ref, commit);
    const head = await currentHead(root);

    const manifest = readManifest(sessionId);
    // Starting a retried turn replaces its earlier pre-turn snapshot.
    manifest.checkpoints = manifest.checkpoints.filter(
      (entry) => entry.id !== id,
    );
    manifest.checkpoints.push({
      id,
      turnIndex,
      ...(options.label ? { label: options.label } : {}),
      createdAt: new Date().toISOString(),
      tree,
      commit,
      ref,
      repoRoot: root,
      ...(head ? { head } : {}),
    });
    const pruned = manifest.checkpoints.splice(
      0,
      Math.max(0, manifest.checkpoints.length - MAX_CHECKPOINTS),
    );
    writeManifest(manifest);
    for (const entry of pruned) {
      if (entry.ref !== ref) await deleteRef(root, entry.ref);
    }
    return manifest.checkpoints.find((entry) => entry.id === id);
  } catch (error) {
    logger.warn("Could not create a workspace checkpoint", {
      error,
      workspaceDir,
    });
    return undefined;
  }
}

export async function listWorkspaceCheckpoints(
  sessionId: string,
): Promise<WorkspaceCheckpoint[]> {
  return readManifest(sessionId).checkpoints;
}

export function findWorkspaceCheckpoint(
  sessionId: string,
  query: string,
): WorkspaceCheckpoint | undefined {
  const wanted = query.trim();
  if (!wanted) return undefined;
  const checkpoints = readManifest(sessionId).checkpoints;
  const byId = checkpoints.find((entry) => entry.id === wanted);
  if (byId) return byId;
  if (/^\d+$/.test(wanted)) {
    return [...checkpoints]
      .reverse()
      .find((entry) => entry.turnIndex === Number(wanted));
  }
  return undefined;
}

function resolveInside(root: string, relative: string): string {
  const resolved = path.resolve(root, relative);
  const prefix = root.endsWith(path.sep) ? root : `${root}${path.sep}`;
  if (resolved !== root && !resolved.startsWith(prefix)) {
    throw new Error(
      `Refusing to touch a path outside the workspace: ${relative}`,
    );
  }
  const top = path.relative(root, resolved).split(path.sep)[0];
  if (top === ".git") {
    throw new Error(`Refusing to touch git metadata: ${relative}`);
  }
  return resolved;
}

function pruneEmptyParents(root: string, filePath: string): void {
  let dir = path.dirname(filePath);
  const stop = path.resolve(root);
  while (dir !== stop && dir.startsWith(stop + path.sep)) {
    try {
      if (fs.readdirSync(dir).length > 0) return;
      fs.rmdirSync(dir);
    } catch {
      return;
    }
    dir = path.dirname(dir);
  }
}

async function deletedPaths(
  root: string,
  fromTree: string,
  toTree: string,
): Promise<string[]> {
  if (fromTree === toTree) return [];
  const { stdout } = await git(root, [
    "diff-tree",
    "-r",
    "-z",
    "--diff-filter=D",
    "--name-only",
    fromTree,
    toTree,
  ]);
  return stdout.split("\0").filter(Boolean);
}

/**
 * Write `tree` into the working tree without touching the user's index or
 * HEAD. Files present in `fromTree` but absent in `tree` are deleted first,
 * then every path of `tree` is checked out through a throwaway index.
 */
async function applyTree(
  root: string,
  fromTree: string,
  tree: string,
  txIndex: string,
): Promise<string[]> {
  const removed = await deletedPaths(root, fromTree, tree);
  for (const relative of removed) {
    const absolute = resolveInside(root, relative);
    fs.rmSync(absolute, { force: true, recursive: true });
    pruneEmptyParents(root, absolute);
  }
  await git(root, ["read-tree", tree], { indexFile: txIndex });
  await git(root, ["checkout-index", "-a", "-f"], { indexFile: txIndex });
  return removed;
}

async function verifyAgainstScratch(
  root: string,
  tree: string,
  scratchIndex: string,
): Promise<void> {
  await git(root, ["read-tree", tree], { indexFile: scratchIndex });
  await git(root, ["add", "-A"], { indexFile: scratchIndex });
  const actual = (
    await git(root, ["write-tree"], { indexFile: scratchIndex })
  ).stdout.trim();
  if (actual !== tree) {
    throw new Error(
      `Workspace does not match checkpoint tree ${tree} after restore (got ${actual})`,
    );
  }
}

/**
 * Restore the working tree to a checkpoint. The current state is snapshotted
 * first; if any step fails, that snapshot is written back so the workspace is
 * either at the checkpoint or exactly where it was.
 */
export async function restoreWorkspaceCheckpoint(
  options: RestoreWorkspaceCheckpointOptions,
): Promise<RestoreWorkspaceCheckpointResult> {
  const { sessionId, workspaceDir, checkpointId } = options;
  const entry = findWorkspaceCheckpoint(sessionId, checkpointId);
  if (!entry) {
    throw new Error(`Unknown checkpoint: ${checkpointId}`);
  }
  const root = fs.existsSync(entry.repoRoot)
    ? entry.repoRoot
    : await resolveWorkspaceRoot(workspaceDir);
  if (!root) {
    throw new Error(`${workspaceDir} is not inside a git repository`);
  }
  const txDir = checkpointDir(sessionId);
  const scratchIndex = scratchIndexPath(sessionId, root);
  const namespace = namespaceFor(sessionId);
  const txRef = `refs/tnt/checkpoints/${namespace}/tx-${randomUUID()}`;
  const txIndex = path.join(txDir, `tx-${randomUUID()}.index`);

  // Snapshot the current state before touching anything.
  const safetyTree = await buildTreeFromWorktree(root, scratchIndex);
  if (safetyTree === entry.tree) {
    return {
      checkpoint: entry,
      deleted: [],
      restored: [],
      tree: entry.tree,
    };
  }
  const safetyCommit = await commitTree(
    root,
    safetyTree,
    `TNT restore transaction (session ${namespace})`,
  );
  await updateRef(root, txRef, safetyCommit);

  let applyStarted = false;
  try {
    applyStarted = true;
    const removed = await applyTree(root, safetyTree, entry.tree, txIndex);
    await options.onApplied?.();
    await verifyAgainstScratch(root, entry.tree, scratchIndex);
    const changed = await git(root, [
      "diff-tree",
      "-r",
      "-z",
      "--diff-filter=ACMRT",
      "--name-only",
      safetyTree,
      entry.tree,
    ]);
    return {
      checkpoint: entry,
      deleted: removed,
      restored: changed.stdout.split("\0").filter(Boolean),
      tree: entry.tree,
    };
  } catch (error) {
    if (applyStarted) {
      try {
        // The scratch index still describes the pre-restore snapshot, so
        // re-derive the tree of whatever partial state is on disk now.
        const currentTree = await buildTreeFromWorktree(root, scratchIndex);
        const rollbackIndex = path.join(
          txDir,
          `rollback-${randomUUID()}.index`,
        );
        await applyTree(root, currentTree, safetyTree, rollbackIndex);
        fs.rmSync(rollbackIndex, { force: true });
        await verifyAgainstScratch(root, safetyTree, scratchIndex);
      } catch (rollbackError) {
        await deleteRef(root, txRef);
        throw new AggregateError(
          [error, rollbackError],
          "Workspace restore failed and could not be rolled back",
        );
      }
    } else {
      await verifyAgainstScratch(root, safetyTree, scratchIndex).catch(
        () => undefined,
      );
    }
    throw error;
  } finally {
    await deleteRef(root, txRef);
    fs.rmSync(txIndex, { force: true });
  }
}
