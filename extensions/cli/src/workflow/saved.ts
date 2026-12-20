import * as path from "path";

import {
  assertWorkflowName as assertWorkflowNameCore,
  listSavedWorkflows as listSavedWorkflowsCore,
  readSavedWorkflow as readSavedWorkflowCore,
  saveWorkflow as saveWorkflowCore,
  SavedWorkflowError,
  workflowRunsDir as workflowRunsDirCore,
  type SavedWorkflow,
  type SavedWorkflowDirs,
} from "core/workflow/index.js";

import { globalDir } from "../config/globalDir.js";
import { t } from "../i18n/index.js";
import { workspaceRoot } from "../utils/workspaceScope.js";

/**
 * CLI binding for the core saved-workflow store (`core/workflow/saved.ts`,
 * shared with the IDE host): supplies the CLI's directory roots — project
 * `.tnt/workflows/`, global `<globalDir>/workflows/` (respecting
 * `TNT_GLOBAL_DIR`) — and localizes the validation errors core reports by
 * code. All file behavior lives in core; this module must not grow a
 * second implementation.
 */
export type { SavedWorkflow, SavedWorkflowDirs };

export function defaultSavedWorkflowDirs(): SavedWorkflowDirs {
  return {
    projectDir: path.join(workspaceRoot(), ".tnt", "workflows"),
    globalDirPath: path.join(globalDir(), "workflows"),
  };
}

/** Run ledgers live beside the global saved scripts, one JSONL per run. */
export function workflowRunsDir(globalDirPath: string = globalDir()): string {
  return workflowRunsDirCore(globalDirPath);
}

/** Rethrow core validation errors in the CLI's locale. */
function localize<T>(run: () => T): T {
  try {
    return run();
  } catch (error) {
    if (error instanceof SavedWorkflowError) {
      const failure = error as {
        code?: string;
        workflowName?: string;
        metaName?: string;
      };
      if (failure.code === "invalidName") {
        throw new Error(
          t("workflow.invalidName", { name: failure.workflowName ?? "" }),
        );
      }
      if (failure.code === "metaNameMismatch") {
        throw new Error(
          t("workflow.metaNameMismatch", {
            metaName: failure.metaName ?? "",
            name: failure.workflowName ?? "",
          }),
        );
      }
    }
    throw error;
  }
}

export function assertWorkflowName(name: string): string {
  return localize(() => assertWorkflowNameCore(name));
}

/** Every saved workflow, project scope shadowing global by name. */
export function listSavedWorkflows(
  dirs: SavedWorkflowDirs = defaultSavedWorkflowDirs(),
): SavedWorkflow[] {
  return listSavedWorkflowsCore(dirs);
}

export function readSavedWorkflow(
  name: string,
  dirs: SavedWorkflowDirs = defaultSavedWorkflowDirs(),
): (SavedWorkflow & { script: string }) | null {
  return localize(() => readSavedWorkflowCore(name, dirs));
}

export function saveWorkflow(
  name: string,
  script: string,
  scope: SavedWorkflow["scope"] = "project",
  dirs: SavedWorkflowDirs = defaultSavedWorkflowDirs(),
  options: { overwrite?: boolean } = {},
): SavedWorkflow {
  return localize(() => saveWorkflowCore(name, script, scope, dirs, options));
}
