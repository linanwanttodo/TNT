import type { ChatHistoryItem, TeamTaskView } from "core/index.js";

import { backgroundJobService } from "../services/BackgroundJobService.js";
import type { BackgroundJob } from "../services/BackgroundJobService.js";
import { readTodoState, type Todo } from "../tools/todo.js";

import { getCurrentTeamRunId, listTeamTasks } from "./index.js";

/**
 * One row for every kind of work the agent is tracking.
 *
 * The main agent's todos, background shell jobs and the team's shared tasks
 * lived in three places with three status vocabularies, so a user asking "what
 * is still running?" had to know which one to look at. A board item normalizes
 * the three into the same four states and keeps the source, so the UI can show
 * one list without hiding where an item can be cancelled.
 */
export type BoardSource = "todo" | "job" | "team";
export type BoardStatus = "pending" | "active" | "done" | "failed";

export interface BoardItem {
  id: string;
  source: BoardSource;
  title: string;
  status: BoardStatus;
  /** Whether this view can stop the item from the task board. */
  cancelable: boolean;
}

export interface BoardInput {
  todos?: Todo[];
  jobs?: BackgroundJob[];
  tasks?: TeamTaskView[];
}

function todoStatus(todo: Todo): BoardStatus {
  return todo.done ? "done" : "pending";
}

function jobStatus(job: BackgroundJob): BoardStatus {
  switch (job.status) {
    case "pending":
      return "pending";
    case "running":
      return "active";
    case "completed":
      return "done";
    case "failed":
    case "cancelled":
      return "failed";
    default:
      return "pending";
  }
}

function teamStatus(task: TeamTaskView): BoardStatus {
  switch (task.status) {
    case "pending":
      return task.blocked ? "pending" : "pending";
    case "in_progress":
      return "active";
    case "completed":
      return "done";
    default:
      return "pending";
  }
}

export function projectTaskBoard(input: BoardInput): BoardItem[] {
  const items: BoardItem[] = [];
  for (const todo of input.todos ?? []) {
    items.push({
      id: `todo-${todo.id}`,
      source: "todo",
      title: todo.text,
      status: todoStatus(todo),
      cancelable: false,
    });
  }
  for (const job of input.jobs ?? []) {
    items.push({
      id: job.id,
      source: "job",
      title: job.command,
      status: jobStatus(job),
      cancelable: job.status === "running" || job.status === "pending",
    });
  }
  for (const task of input.tasks ?? []) {
    items.push({
      id: `task-${task.taskId}`,
      source: "team",
      title: task.subject,
      status: teamStatus(task),
      cancelable: false,
    });
  }
  return items;
}

/** Gather the three live sources; history is injectable for replay/tests. */
export function buildTaskBoard(history?: ChatHistoryItem[]): BoardItem[] {
  let todos: Todo[] = [];
  try {
    todos = readTodoState(history).todos;
  } catch {
    todos = [];
  }

  let tasks: TeamTaskView[] = [];
  try {
    const runId = getCurrentTeamRunId();
    if (runId) tasks = listTeamTasks(runId);
  } catch {
    tasks = [];
  }

  return projectTaskBoard({
    todos,
    jobs: backgroundJobService.getAllJobs(),
    tasks,
  });
}

export function formatTaskBoard(items: BoardItem[]): string {
  if (items.length === 0) return "No tasks or jobs.";
  const width = Math.max(...items.map((item) => item.title.length), 4);
  return items
    .map(
      (item) =>
        `${item.status.padEnd(7)} ${item.source.padEnd(4)}  ${item.title
          .slice(0, Math.min(width, 80))
          .padEnd(Math.min(width, 80))}  ${item.id}`,
    )
    .join("\n");
}
