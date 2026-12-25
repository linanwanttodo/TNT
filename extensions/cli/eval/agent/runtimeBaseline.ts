import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

import type { TaskOutcome } from "./types.js";

/**
 * The recorded outcome of a baseline run.
 *
 * The task list says what the engine must do; this file says what it
 * actually did - how many model turns each task cost and which tools it
 * drove. A drift between the two is invisible in a report nobody reads but
 * is exactly what a reviewer wants to see in a diff.
 */
export interface RuntimeBaselineTask {
  id: string;
  passed: boolean;
  mainRequests: number;
  tools: string[];
}

export interface RuntimeBaseline {
  tasks: RuntimeBaselineTask[];
}

export function runtimeBaselinePath(): string {
  return path.join(
    path.dirname(fileURLToPath(import.meta.url)),
    "runtime-baseline.json",
  );
}

export function runtimeBaselineFromOutcomes(
  outcomes: TaskOutcome[],
): RuntimeBaseline {
  return {
    tasks: outcomes.map((outcome) => ({
      id: outcome.id,
      passed: outcome.passed,
      mainRequests: outcome.mainRequests,
      tools: outcome.toolCalls,
    })),
  };
}

export function loadRuntimeBaseline(
  file = runtimeBaselinePath(),
): RuntimeBaseline {
  const raw = JSON.parse(fs.readFileSync(file, "utf8")) as RuntimeBaseline;
  if (!raw || !Array.isArray(raw.tasks)) {
    throw new Error(`${file} is not a runtime baseline`);
  }
  return raw;
}

export interface RuntimeDifference {
  id: string;
  kind: "added" | "removed" | "changed" | "regressed";
  detail: string;
}

/** What moved between the recorded runtime baseline and a fresh run. */
export function compareRuntimeBaseline(
  baseline: RuntimeBaseline,
  outcomes: TaskOutcome[],
): RuntimeDifference[] {
  const current = runtimeBaselineFromOutcomes(outcomes);
  const differences: RuntimeDifference[] = [];
  const baselineById = new Map(baseline.tasks.map((task) => [task.id, task]));

  for (const task of current.tasks) {
    const recorded = baselineById.get(task.id);
    if (!recorded) {
      differences.push({
        id: task.id,
        kind: "added",
        detail: "task is not in the recorded runtime baseline",
      });
      continue;
    }
    baselineById.delete(task.id);
    if (recorded.passed && !task.passed) {
      differences.push({
        id: task.id,
        kind: "regressed",
        detail: "the task passed in the recorded baseline and fails now",
      });
    }
    if (recorded.mainRequests !== task.mainRequests) {
      differences.push({
        id: task.id,
        kind: "changed",
        detail: `cost ${task.mainRequests} model turns, baseline says ${recorded.mainRequests}`,
      });
    }
    const sameTools =
      recorded.tools.length === task.tools.length &&
      recorded.tools.every((tool, index) => tool === task.tools[index]);
    if (!sameTools) {
      differences.push({
        id: task.id,
        kind: "changed",
        detail: `drove [${task.tools.join(", ")}], baseline says [${recorded.tools.join(", ")}]`,
      });
    }
  }
  for (const id of baselineById.keys()) {
    differences.push({
      id,
      kind: "removed",
      detail: "the recorded baseline has a task this run does not",
    });
  }
  return differences;
}

export function formatRuntimeDiff(differences: RuntimeDifference[]): string {
  if (differences.length === 0) return "the run matches the runtime baseline";
  return differences
    .map(
      (difference) =>
        `${difference.kind}: ${difference.id}: ${difference.detail}`,
    )
    .join("\n");
}
