import * as fs from "fs";
import * as path from "path";

import { parseWorkflowMeta, type WorkflowMeta } from "core/workflow/index.js";

import { globalDir } from "../config/globalDir.js";
import { t } from "../i18n/index.js";
import { workspaceRoot } from "../utils/workspaceScope.js";

/**
 * Saved workflow scripts: `.tnt/workflows/<name>.ts` in the project and
 * `<globalDir>/workflows/<name>.ts` for the user (the global directory
 * respects `TNT_GLOBAL_DIR`, like every other TNT state root). A project
 * script shadows a global one of the same name, mirroring team rosters.
 *
 * The file name is authoritative for the workflow's name. `meta.name` inside
 * the script is documentation for the confirm card; when it disagrees with
 * the file name the file name wins on read, and saving refuses the mismatch
 * outright so the two never drift apart on disk.
 */
export interface SavedWorkflow {
  name: string;
  scope: "project" | "global";
  filePath: string;
  meta?: WorkflowMeta;
}

export interface SavedWorkflowDirs {
  projectDir: string;
  globalDirPath: string;
}

export function defaultSavedWorkflowDirs(): SavedWorkflowDirs {
  return {
    projectDir: path.join(workspaceRoot(), ".tnt", "workflows"),
    globalDirPath: path.join(globalDir(), "workflows"),
  };
}

/** Run ledgers live beside the global saved scripts, one JSONL per run. */
export function workflowRunsDir(globalDirPath: string = globalDir()): string {
  return path.join(globalDirPath, "workflows", "runs");
}

const NAME_PATTERN = /^[A-Za-z0-9][A-Za-z0-9._-]*$/;

export function assertWorkflowName(name: string): string {
  const trimmed = name.trim();
  if (!NAME_PATTERN.test(trimmed) || trimmed.includes("..")) {
    throw new Error(t("workflow.invalidName", { name }));
  }
  return trimmed;
}

function readDir(dir: string, scope: SavedWorkflow["scope"]): SavedWorkflow[] {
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
    if (!NAME_PATTERN.test(name)) {
      continue;
    }
    const filePath = path.join(dir, entry);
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
export function listSavedWorkflows(
  dirs: SavedWorkflowDirs = defaultSavedWorkflowDirs(),
): SavedWorkflow[] {
  const byName = new Map<string, SavedWorkflow>();
  for (const workflow of readDir(dirs.globalDirPath, "global")) {
    byName.set(workflow.name, workflow);
  }
  for (const workflow of readDir(dirs.projectDir, "project")) {
    byName.set(workflow.name, workflow);
  }
  return [...byName.values()].sort((a, b) => a.name.localeCompare(b.name));
}

export function readSavedWorkflow(
  name: string,
  dirs: SavedWorkflowDirs = defaultSavedWorkflowDirs(),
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

/**
 * Persist a script under `name`. Refuses when the script's `meta.name`
 * disagrees with the file name, so a saved workflow always answers to the
 * name its own meta declares.
 */
export function saveWorkflow(
  name: string,
  script: string,
  scope: SavedWorkflow["scope"] = "project",
  dirs: SavedWorkflowDirs = defaultSavedWorkflowDirs(),
): SavedWorkflow {
  const valid = assertWorkflowName(name);
  const meta = parseWorkflowMeta(script);
  if (meta && meta.name !== valid) {
    throw new Error(
      t("workflow.metaNameMismatch", { metaName: meta.name, name: valid }),
    );
  }
  const dir = scope === "project" ? dirs.projectDir : dirs.globalDirPath;
  fs.mkdirSync(dir, { recursive: true });
  const filePath = path.join(dir, `${valid}.ts`);
  fs.writeFileSync(filePath, script, "utf8");
  return { name: valid, scope, filePath, meta };
}
