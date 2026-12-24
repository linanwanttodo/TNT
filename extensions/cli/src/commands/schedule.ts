import { spawn } from "child_process";

import { t } from "core/i18n/index.js";
import {
  RunRecord,
  ScheduledStore,
  ScheduledTask,
  Scheduler,
} from "core/scheduled/index.js";

import { startAutonomousGoalHost } from "../autonomous/host.js";

/**
 * Local scheduled tasks. Execution spawns this same CLI headless
 * (`tnt -p <prompt>`) in the task workspace, so a scheduled run is a
 * normal agent session with the task's model and permission mode.
 * The prompt is a user instruction: permission mode defaults to
 * "auto", never bypass unless the user explicitly chose it at
 * creation time.
 */
export function executeScheduledTask(
  task: ScheduledTask,
): Promise<{ exitCode: number; outputTail?: string }> {
  return new Promise((resolve, reject) => {
    // Built CLI: argv[1] is the JS bundle. Dev (tsx): argv[1] is a .ts
    // entry, which needs the tsx loader to run under plain node.
    const entry = process.argv[1];
    const args = entry.endsWith(".ts")
      ? ["--import", "tsx", entry, "-p", task.prompt]
      : [entry, "-p", task.prompt];
    if (task.model) args.push("--model", task.model);
    args.push("--permission-mode", task.permissionMode);
    const child = spawn(process.execPath, args, {
      cwd: task.workspace,
      env: { ...process.env, TNT_SCHEDULED_TASK_ID: task.id },
      stdio: ["ignore", "pipe", "pipe"],
    });
    let tail = "";
    const collect = (chunk: Buffer) => {
      tail = (tail + chunk.toString()).slice(-4000);
    };
    child.stdout.on("data", collect);
    child.stderr.on("data", collect);
    child.on("error", reject);
    child.on("close", (code) =>
      resolve({ exitCode: code ?? 1, outputTail: tail }),
    );
  });
}

function formatTrigger(task: ScheduledTask): string {
  return task.cron
    ? t("schedule.triggerCron", { cron: task.cron, timeZone: task.timeZone })
    : t("schedule.triggerEvery", { minutes: task.intervalMinutes ?? 0 });
}

function formatTask(task: ScheduledTask): string {
  return [
    t("schedule.taskLine", {
      marker: task.enabled ? "●" : "○",
      name: task.name,
      id: task.id,
    }),
    t("schedule.taskDetails", {
      trigger: formatTrigger(task),
      missedPolicy: task.missedPolicy,
      permissionMode: task.permissionMode,
      model: task.model ? t("schedule.taskModel", { model: task.model }) : "",
    }),
    t("schedule.taskWorkspace", { workspace: task.workspace }),
    t("schedule.taskTimes", {
      next: task.nextRunAt ?? "-",
      last: task.lastRunAt ?? "-",
    }),
    t("schedule.taskPrompt", { prompt: task.prompt.slice(0, 120) }),
  ].join("\n");
}

function reportMissingTask(id: string | undefined): void {
  console.error(t("schedule.notFound", { id: id ?? "(missing)" }));
  process.exitCode = 1;
}

function findTask(
  store: ScheduledStore,
  id: string | undefined,
): ScheduledTask | undefined {
  const task = store.list().find((entry) => entry.id === id);
  if (!task) {
    reportMissingTask(id);
  }
  return task;
}

function runList(store: ScheduledStore, json: boolean): void {
  const tasks = store.list();
  if (json) {
    console.log(JSON.stringify(tasks, null, 2));
  } else if (tasks.length === 0) {
    console.log(t("schedule.empty"));
  } else {
    console.log(tasks.map(formatTask).join("\n\n"));
  }
}

function runAdd(
  store: ScheduledStore,
  options: Record<string, string | boolean | undefined>,
): void {
  const task = store.upsert({
    name: String(options.name ?? ""),
    prompt: String(options.taskPrompt ?? ""),
    workspace: String(options.workspace ?? process.cwd()),
    model: options.model ? String(options.model) : undefined,
    permissionMode: (options.mode as ScheduledTask["permissionMode"]) ?? "auto",
    cron: options.cron ? String(options.cron) : undefined,
    intervalMinutes: options.every ? Number(options.every) : undefined,
    timeZone: options.tz ? String(options.tz) : undefined,
    missedPolicy: options.missed === "run-once" ? "run-once" : "skip",
    enabled: !options.disabled,
  });
  console.log(t("schedule.created", { mode: task.permissionMode }));
  console.log(formatTask(task));
  console.log(t("schedule.hostNote"));
}

function runToggle(
  store: ScheduledStore,
  id: string | undefined,
  enabled: boolean,
): void {
  const task = findTask(store, id);
  if (!task) return;
  const updated = store.upsert({ ...task, enabled });
  console.log(formatTask(updated));
}

function formatRunRecord(record: RunRecord): string {
  const duration = record.finishedAt
    ? String(
        Math.round(
          (Date.parse(record.finishedAt) - Date.parse(record.startedAt)) / 1000,
        ),
      )
    : "?";
  const key = record.finishedAt
    ? "schedule.runSummary"
    : "schedule.runSummaryUnknown";
  return t(key, {
    status: record.status,
    exitCode: record.exitCode ?? "-",
    duration,
  });
}

async function runTaskNow(
  store: ScheduledStore,
  id: string | undefined,
): Promise<void> {
  const task = findTask(store, id);
  if (!task) return;
  const scheduler = new Scheduler({
    store,
    owner: "cli-manual",
    execute: executeScheduledTask,
  });
  const record = await scheduler.runTask(task, "manual");
  console.log(formatRunRecord(record));
  if (record.outputTail) console.log(record.outputTail);
  if (record.status !== "succeeded") process.exitCode = 1;
}

function runHistory(
  store: ScheduledStore,
  taskId: string | undefined,
  json: boolean,
): void {
  const records = store.history(50, taskId);
  if (json) {
    console.log(JSON.stringify(records, null, 2));
    return;
  }
  if (records.length === 0) console.log(t("schedule.noRuns"));
  for (const record of records) {
    console.log(
      t("schedule.runLine", {
        startedAt: record.startedAt,
        taskName: record.taskName,
        status: record.status,
        trigger: record.trigger,
        error: record.error
          ? t("schedule.runError", { error: record.error })
          : "",
      }),
    );
  }
}

async function runDaemon(store: ScheduledStore): Promise<void> {
  const scheduler = new Scheduler({
    store,
    owner: "cli-daemon",
    execute: executeScheduledTask,
    onRunFinished: (record: RunRecord) =>
      console.log(
        t("schedule.daemonRun", {
          finishedAt: record.finishedAt ?? "-",
          taskName: record.taskName,
          status: record.status,
        }),
      ),
  });
  if (!scheduler.start()) {
    console.error(t("schedule.lockHeld"));
    process.exitCode = 1;
    return;
  }
  console.log(t("schedule.daemonStarted"));
  const goalHost = startAutonomousGoalHost("cli-schedule-daemon");
  if (goalHost) {
    console.log(t("goals.hostStarted"));
  }
  await new Promise<void>((resolve) => {
    const shutdown = () => {
      scheduler.stop();
      goalHost?.stop();
      resolve();
    };
    process.on("SIGINT", shutdown);
    process.on("SIGTERM", shutdown);
  });
}

export async function scheduleCommand(
  action: string,
  args: string[],
  options: Record<string, string | boolean | undefined>,
): Promise<void> {
  const store = new ScheduledStore();
  switch (action) {
    case "list":
      runList(store, Boolean(options.json));
      return;
    case "add":
      runAdd(store, options);
      return;
    case "remove":
      if (args[0] && store.remove(args[0])) {
        console.log(t("schedule.removed", { id: args[0] }));
        return;
      }
      reportMissingTask(args[0]);
      return;
    case "enable":
    case "disable":
      runToggle(store, args[0], action === "enable");
      return;
    case "run":
      await runTaskNow(store, args[0]);
      return;
    case "history":
      runHistory(store, args[0], Boolean(options.json));
      return;
    case "daemon":
      await runDaemon(store);
      return;
    default:
      console.error(t("schedule.usage"));
      process.exitCode = 1;
  }
}
