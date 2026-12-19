import * as fs from "node:fs";
import * as path from "node:path";

import { parseWorkflowMeta } from "./sandbox";
import type { WorkflowMeta } from "./types";

/**
 * Saved workflow scripts: `.tnt/workflows/<name>.ts` in the project and
 * `<globalDir>/workflows/<name>.ts` for the user. A project script shadows
 * a global one of the same name when resolving by name, mirroring team
 * rosters; management listings show both scopes so a shadowed file stays
 * reachable.
 *
 * The file name is authoritative for the workflow's name. `meta.name`
 * inside the script is documentation for the confirm card; when it
 * disagrees with the file name the file name wins on read, and saving
 * refuses the mismatch outright so the two never drift apart on disk.
 *
 * Directory roots are injected: core does not know where a host keeps its
 * global state or what the workspace root is. Errors carry a stable
 * `code` so hosts with i18n (the CLI) can localize the two user-facing
 * validation failures without string matching.
 */
export type SavedWorkflowScope = "project" | "global";

export interface SavedWorkflow {
  name: string;
  scope: SavedWorkflowScope;
  filePath: string;
  meta?: WorkflowMeta;
}

export interface SavedWorkflowDirs {
  projectDir: string;
  globalDirPath: string;
}

export type SavedWorkflowErrorCode =
  | "invalidName"
  | "metaNameMismatch"
  | "notFound"
  | "alreadyExists"
  | "unsafePath";

export class SavedWorkflowError extends Error {
  readonly code: SavedWorkflowErrorCode;
  readonly workflowName: string;
  readonly metaName?: string;

  constructor(
    code: SavedWorkflowErrorCode,
    message: string,
    workflowName: string,
    metaName?: string,
  ) {
    super(message);
    this.name = "SavedWorkflowError";
    this.code = code;
    this.workflowName = workflowName;
    this.metaName = metaName;
  }
}

/** Run ledgers live beside the global saved scripts, one JSONL per run. */
export function workflowRunsDir(globalDirPath: string): string {
  return path.join(globalDirPath, "workflows", "runs");
}

const NAME_PATTERN = /^[A-Za-z0-9][A-Za-z0-9._-]*$/;

export function assertWorkflowName(name: string): string {
  const trimmed = name.trim();
  if (!NAME_PATTERN.test(trimmed) || trimmed.includes("..")) {
    throw new SavedWorkflowError(
      "invalidName",
      `Invalid workflow name "${name}": use letters, digits, ".", "_" or "-", starting with a letter or digit.`,
      name,
    );
  }
  return trimmed;
}

function dirForScope(
  dirs: SavedWorkflowDirs,
  scope: SavedWorkflowScope,
): string {
  return scope === "project" ? dirs.projectDir : dirs.globalDirPath;
}

/**
 * Absolute path of `<dir>/<name>.ts`, anchored inside `dir`. The name
 * pattern already excludes separators; the resolve check is the second
 * lock, so a future pattern change cannot reopen path traversal.
 */
function filePathFor(
  dirs: SavedWorkflowDirs,
  scope: SavedWorkflowScope,
  validName: string,
): string {
  const dir = path.resolve(dirForScope(dirs, scope));
  const filePath = path.resolve(dir, `${validName}.ts`);
  if (!filePath.startsWith(dir + path.sep)) {
    throw new SavedWorkflowError(
      "invalidName",
      `Invalid workflow name "${validName}": use letters, digits, ".", "_" or "-", starting with a letter or digit.`,
      validName,
    );
  }
  return filePath;
}

function readDir(dir: string, scope: SavedWorkflowScope): SavedWorkflow[] {
  // A symlinked workflows directory (e.g. planted in a cloned repo)
  // must not surface scripts from outside the scope's directory.
  for (const candidate of [dir, path.dirname(dir)]) {
    try {
      if (fs.lstatSync(candidate).isSymbolicLink()) {
        return [];
      }
    } catch {
      // Missing directory: readdir below returns the empty listing.
    }
  }
  let entries: string[];
  try {
    entries = fs.readdirSync(dir);
  } catch {
    return [];
  }
  const found: SavedWorkflow[] = [];
  for (const entry of entries.sort()) {
    if (!entry.endsWith(".ts")) {
      continue;
    }
    const name = entry.slice(0, -".ts".length);
    if (!NAME_PATTERN.test(name) || name.includes("..")) {
      continue;
    }
    const filePath = path.join(dir, entry);
    try {
      const stat = fs.lstatSync(filePath);
      if (stat.isSymbolicLink() || !stat.isFile()) {
        continue;
      }
    } catch {
      continue;
    }
    let meta: WorkflowMeta | undefined;
    try {
      meta = parseWorkflowMeta(fs.readFileSync(filePath, "utf8"));
    } catch {
      meta = undefined;
    }
    found.push({
      name,
      scope,
      filePath,
      // The file name wins over meta.name (see module note).
      meta: meta ? { ...meta, name } : undefined,
    });
  }
  return found;
}

/** Every saved workflow, project scope shadowing global by name. */
export function listSavedWorkflows(dirs: SavedWorkflowDirs): SavedWorkflow[] {
  const byName = new Map<string, SavedWorkflow>();
  for (const workflow of readDir(dirs.globalDirPath, "global")) {
    byName.set(workflow.name, workflow);
  }
  for (const workflow of readDir(dirs.projectDir, "project")) {
    byName.set(workflow.name, workflow);
  }
  return [...byName.values()].sort((a, b) => a.name.localeCompare(b.name));
}

/**
 * Every saved workflow in both scopes, unshadowed, for management UIs
 * that must reach a global file hidden behind a project namesake.
 */
export function listAllSavedWorkflows(
  dirs: SavedWorkflowDirs,
): SavedWorkflow[] {
  return [
    ...readDir(dirs.projectDir, "project"),
    ...readDir(dirs.globalDirPath, "global"),
  ].sort(
    (a, b) => a.name.localeCompare(b.name) || a.scope.localeCompare(b.scope),
  );
}

export function readSavedWorkflow(
  name: string,
  dirs: SavedWorkflowDirs,
): (SavedWorkflow & { script: string }) | null {
  const valid = assertWorkflowName(name);
  const found = listSavedWorkflows(dirs).find(
    (workflow) => workflow.name === valid,
  );
  if (!found) {
    return null;
  }
  return { ...found, script: fs.readFileSync(found.filePath, "utf8") };
}

/** Read the file in one exact scope, ignoring shadowing. */
export function readSavedWorkflowInScope(
  name: string,
  scope: SavedWorkflowScope,
  dirs: SavedWorkflowDirs,
): SavedWorkflow & { script: string } {
  const valid = assertWorkflowName(name);
  const filePath = filePathFor(dirs, scope, valid);
  assertNoSymlinkDir(path.dirname(filePath), valid);
  if (!assertRegularFile(filePath, valid)) {
    throw new SavedWorkflowError(
      "notFound",
      `No saved workflow "${valid}" in ${scope} scope.`,
      valid,
    );
  }
  const script = fs.readFileSync(filePath, "utf8");
  const meta = parseWorkflowMeta(script);
  return {
    name: valid,
    scope,
    filePath,
    meta: meta ? { ...meta, name: valid } : undefined,
    script,
  };
}

/**
 * Refuse to write through a symlinked workflows directory (or its
 * parent, e.g. a planted `.tnt` symlink in a cloned repo pointing at
 * `~/.tnt` or elsewhere): saving must land in the directory the scope
 * names, not wherever a link redirects it.
 */
function assertNoSymlinkDir(dir: string, validName: string): void {
  for (const candidate of [dir, path.dirname(dir)]) {
    let stat: fs.Stats;
    try {
      stat = fs.lstatSync(candidate);
    } catch {
      continue;
    }
    if (stat.isSymbolicLink()) {
      throw new SavedWorkflowError(
        "unsafePath",
        `Refusing to access workflow "${validName}": ${candidate} is a symbolic link.`,
        validName,
      );
    }
  }
}

/**
 * Persist a script under `name`. Refuses when the script's `meta.name`
 * disagrees with the file name, so a saved workflow always answers to the
 * name its own meta declares.
 *
 * Overwrite is opt-in: without `overwrite` an existing file is an
 * `alreadyExists` error (the caller confirms with the user first). A
 * symlinked target file is refused even with `overwrite` — writing
 * through it would clobber whatever it points at; the link itself must
 * be removed by hand first.
 */
/** The target itself must be a regular file, never a symlink: reading,
 * deleting or moving through a link would touch whatever it points at
 * outside the workflows directory. */
function assertRegularFile(
  filePath: string,
  validName: string,
): fs.Stats | undefined {
  let stat: fs.Stats;
  try {
    stat = fs.lstatSync(filePath);
  } catch {
    return undefined;
  }
  if (stat.isSymbolicLink() || !stat.isFile()) {
    throw new SavedWorkflowError(
      "unsafePath",
      `Refusing to access workflow "${validName}": ${filePath} is not a regular file.`,
      validName,
    );
  }
  return stat;
}

export function saveWorkflow(
  name: string,
  script: string,
  scope: SavedWorkflowScope,
  dirs: SavedWorkflowDirs,
  options: { overwrite?: boolean } = {},
): SavedWorkflow {
  const valid = assertWorkflowName(name);
  const meta = parseWorkflowMeta(script);
  if (meta && meta.name !== valid) {
    throw new SavedWorkflowError(
      "metaNameMismatch",
      `Workflow meta.name "${meta.name}" does not match the file name "${valid}"; rename one of them.`,
      valid,
      meta.name,
    );
  }
  const filePath = filePathFor(dirs, scope, valid);
  const dir = path.dirname(filePath);
  assertNoSymlinkDir(dir, valid);
  fs.mkdirSync(dir, { recursive: true });
  assertNoSymlinkDir(dir, valid);

  let existing: fs.Stats | undefined;
  try {
    existing = fs.lstatSync(filePath);
  } catch {
    existing = undefined;
  }
  if (existing?.isSymbolicLink()) {
    throw new SavedWorkflowError(
      "unsafePath",
      `Refusing to save workflow "${valid}": ${filePath} is a symbolic link.`,
      valid,
    );
  }
  if (existing && !existing.isFile()) {
    throw new SavedWorkflowError(
      "unsafePath",
      `Refusing to save workflow "${valid}": ${filePath} is not a regular file.`,
      valid,
    );
  }
  if (existing && !options.overwrite) {
    throw new SavedWorkflowError(
      "alreadyExists",
      `A saved workflow "${valid}" already exists in ${scope} scope.`,
      valid,
    );
  }
  if (!existing) {
    // "wx": fail rather than follow a link planted after the lstat.
    fs.writeFileSync(filePath, script, { encoding: "utf8", flag: "wx" });
  } else {
    // Atomic replace via a fresh temp file in the same directory:
    // rename swaps the directory entry, never writes through a link.
    const tempPath = path.join(
      dir,
      `.${valid}.${process.pid}.${Date.now()}.tmp`,
    );
    try {
      fs.writeFileSync(tempPath, script, { encoding: "utf8", flag: "wx" });
      fs.renameSync(tempPath, filePath);
    } catch (error) {
      try {
        fs.unlinkSync(tempPath);
      } catch {
        // Temp never landed; the original error is the one to report.
      }
      throw error;
    }
  }
  return { name: valid, scope, filePath, meta };
}

export function deleteSavedWorkflow(
  name: string,
  scope: SavedWorkflowScope,
  dirs: SavedWorkflowDirs,
): void {
  const valid = assertWorkflowName(name);
  const filePath = filePathFor(dirs, scope, valid);
  assertNoSymlinkDir(path.dirname(filePath), valid);
  if (!assertRegularFile(filePath, valid)) {
    throw new SavedWorkflowError(
      "notFound",
      `No saved workflow "${valid}" in ${scope} scope.`,
      valid,
    );
  }
  fs.unlinkSync(filePath);
}

/**
 * Move a saved workflow between scopes (promote project→global, or bring
 * a global one into the project). Refuses when the destination already
 * has a file of that name; the source is left untouched on any failure.
 */
export function moveSavedWorkflow(
  name: string,
  fromScope: SavedWorkflowScope,
  toScope: SavedWorkflowScope,
  dirs: SavedWorkflowDirs,
): SavedWorkflow {
  const valid = assertWorkflowName(name);
  if (fromScope === toScope) {
    throw new SavedWorkflowError(
      "alreadyExists",
      `Saved workflow "${valid}" is already in ${toScope} scope.`,
      valid,
    );
  }
  const sourcePath = filePathFor(dirs, fromScope, valid);
  const destPath = filePathFor(dirs, toScope, valid);
  // Source side gets the same guards as the destination: a symlinked
  // source directory/file must not let move read or unlink outside the
  // scope's workflows directory.
  assertNoSymlinkDir(path.dirname(sourcePath), valid);
  if (!assertRegularFile(sourcePath, valid)) {
    throw new SavedWorkflowError(
      "notFound",
      `No saved workflow "${valid}" in ${fromScope} scope.`,
      valid,
    );
  }
  const script = fs.readFileSync(sourcePath, "utf8");
  let destExists = false;
  try {
    fs.lstatSync(destPath);
    destExists = true;
  } catch {
    destExists = false;
  }
  if (destExists) {
    throw new SavedWorkflowError(
      "alreadyExists",
      `A saved workflow "${valid}" already exists in ${toScope} scope; delete or rename it first.`,
      valid,
    );
  }
  assertNoSymlinkDir(path.dirname(destPath), valid);
  fs.mkdirSync(path.dirname(destPath), { recursive: true });
  assertNoSymlinkDir(path.dirname(destPath), valid);
  // Copy-then-unlink: project and global dirs may be on different
  // filesystems, where rename would fail with EXDEV.
  fs.writeFileSync(destPath, script, { encoding: "utf8", flag: "wx" });
  fs.unlinkSync(sourcePath);
  const meta = parseWorkflowMeta(script);
  return {
    name: valid,
    scope: toScope,
    filePath: destPath,
    meta: meta ? { ...meta, name: valid } : undefined,
  };
}
