import { TASKS } from "./tasks.js";
import type { AgentEvalCategory, AgentEvalTask } from "./types.js";

/**
 * The eval catalog by engineering habit, not by file.
 *
 * A category with one task proves the habit exists; a category with several
 * proves it survives the variations. New work packages add a task under the
 * habit they change, and the baseline gate below keeps the covered set from
 * silently shrinking.
 */
export const EVAL_CATEGORIES: AgentEvalCategory[] = [
  "context",
  "editing",
  "verification",
  "safety",
  "search",
  "autonomy",
];

export function tasksByCategory(
  tasks: AgentEvalTask[] = TASKS,
): Record<AgentEvalCategory, AgentEvalTask[]> {
  const grouped = Object.fromEntries(
    EVAL_CATEGORIES.map((category) => [category, [] as AgentEvalTask[]]),
  ) as Record<AgentEvalCategory, AgentEvalTask[]>;
  for (const task of tasks) {
    grouped[task.category].push(task);
  }
  return grouped;
}

/** Categories the baseline covers today. Grows with each work package. */
export const COVERED_CATEGORIES: AgentEvalCategory[] = [
  "context",
  "editing",
  "verification",
  "safety",
  "search",
  "autonomy",
];

export function uncoveredCategories(
  tasks: AgentEvalTask[] = TASKS,
): AgentEvalCategory[] {
  const covered = new Set(tasks.map((task) => task.category));
  return EVAL_CATEGORIES.filter((category) => !covered.has(category));
}
