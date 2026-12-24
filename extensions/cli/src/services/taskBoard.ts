import type { ChatHistoryItem, TeamTaskView } from "core/index.js";

import {
  currentSessionId,
  getCurrentTeamRunId,
  listTeamTasks,
} from "core/session/index.js";
import { listSubagentLedger } from "core/subagent/runtime/ledger.js";
import type { SubagentRunStatus } from "core/subagent/runtime/spawner.js";
import { readTodoState, type Todo } from "core/tools/todo.js";

import { backgroundJobService } from "core/services/BackgroundJobService.js";
import type { BackgroundJob } from "core/services/BackgroundJobService.js";

/**
 * One row for every kind of work the agent is tracking.
 *
 * The main agent's todos, background shell jobs, the team's shared tasks and
 * delegated subagent runs lived apart with their own status vocabularies, so a
 * user asking "what is still running?" had to know which one to look at. A
 * board item normalizes all four into the same four states and keeps the
 * source, so the UI can show one list without hiding where an item can be
 * cancelled.
 */
export type BoardSource = "todo" | "job" | "team" | "subagent";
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
  subagents?: Array<{
    runId: string;
    agentType: string;
    status: SubagentRunStatus;
  }>;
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

function subagentStatus(status: SubagentRunStatus): BoardStatus {
  switch (status) {
    case "pending":
    case "waiting_input":
      return "pending";
    case "running":
      return "active";
    case "done":
      return "done";
    case "failed":
    case "cancelled":
      return "failed";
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
  for (const run of input.subagents ?? []) {
    items.push({
      id: `subagent-${run.runId}`,
      source: "subagent",
      title: run.agentType,
      status: subagentStatus(run.status),
      cancelable: false,
    });
  }
  return items;
}

const MAX_SUBAGENT_BOARD_ITEMS = 20;

/**
 * Gather the four live sources for one session.
 *
 * Every source is filtered by the session that owns it: the background job
 * service is a process-wide singleton, the ledger holds every session's
 * delegated runs in one file, and a host can serve several conversations in
 * one process. Without the filter a session's board lists the work of another
 * conversation, and cancelling from it stops a job the reader does not own.
 *
 * `history` is the history the todo list replays from; it belongs to the
 * session the board is for. `sessionId` names that session and defaults to
 * the CLI's current one.
 */
export function buildTaskBoard(
  history?: ChatHistoryItem[],
  sessionId: string = currentSessionId(),
): BoardItem[] {
  let todos: Todo[] = [];
  try {
    todos = readTodoState(history).todos;
  } catch {
    todos = [];
  }

  let tasks: TeamTaskView[] = [];
  try {
    const runId = getCurrentTeamRunId(sessionId);
    if (runId) tasks = listTeamTasks(runId, sessionId);
  } catch {
    tasks = [];
  }

  let subagents: Array<{
    runId: string;
    agentType: string;
    status: SubagentRunStatus;
  }> = [];
  try {
    subagents = listSubagentLedger(sessionId).slice(
      0,
      MAX_SUBAGENT_BOARD_ITEMS,
    );
  } catch {
    subagents = [];
  }

  return projectTaskBoard({
    todos,
    jobs: backgroundJobService.getJobsForSession(sessionId),
    tasks,
    subagents,
  });
}

export function formatTaskBoard(items: BoardItem[]): string {
  if (items.length === 0) return "No tasks or jobs.";
  const width = Math.max(...items.map((item) => item.title.length), 4);
  return items
    .map(
      (item) =>
        `${item.status.padEnd(7)} ${item.source.padEnd(8)}  ${item.title
          .slice(0, Math.min(width, 80))
          .padEnd(Math.min(width, 80))}  ${item.id}`,
    )
    .join("\n");
}
