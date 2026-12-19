import { spawn } from "child_process";

import {
  RunRecord,
  ScheduledStore,
  ScheduledTask,
  Scheduler,
} from "core/scheduled/index.js";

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

function formatTask(task: ScheduledTask): string {
  const trigger = task.cron
    ? `cron "${task.cron}" (${task.timeZone})`
    : `every ${task.intervalMinutes}m`;
  return [
    `${task.enabled ? "●" : "○"} ${task.name}  [${task.id}]`,
    `    ${trigger} · missed: ${task.missedPolicy} · mode: ${task.permissionMode}${task.model ? ` · model: ${task.model}` : ""}`,
    `    workspace: ${task.workspace}`,
    `    next: ${task.nextRunAt ?? "-"}  last: ${task.lastRunAt ?? "-"}`,
    `    prompt: ${task.prompt.slice(0, 120)}`,
  ].join("\n");
}

export async function scheduleCommand(
  action: string,
  args: string[],
  options: Record<string, string | boolean | undefined>,
): Promise<void> {
  const store = new ScheduledStore();
  switch (action) {
    case "list": {
      const tasks = store.list();
      if (options.json) {
        console.log(JSON.stringify(tasks, null, 2));
      } else if (tasks.length === 0) {
        console.log(
          'No scheduled tasks. Add one: tnt schedule add --name daily --cron "0 9 * * *" --task-prompt "..."',
        );
      } else {
        console.log(tasks.map(formatTask).join("\n\n"));
      }
      return;
    }
    case "add": {
      const task = store.upsert({
        name: String(options.name ?? ""),
        prompt: String(options.taskPrompt ?? ""),
        workspace: String(options.workspace ?? process.cwd()),
        model: options.model ? String(options.model) : undefined,
        permissionMode:
          (options.mode as ScheduledTask["permissionMode"]) ?? "auto",
        cron: options.cron ? String(options.cron) : undefined,
        intervalMinutes: options.every ? Number(options.every) : undefined,
        timeZone: options.tz ? String(options.tz) : undefined,
        missedPolicy: options.missed === "run-once" ? "run-once" : "skip",
        enabled: !options.disabled,
      });
      console.log(
        `Created scheduled task (permission mode: ${task.permissionMode}):`,
      );
      console.log(formatTask(task));
      console.log(
        "\nNote: tasks only fire while a host is running (VS Code extension, " +
          "or `tnt schedule daemon`). There is no cloud scheduler.",
      );
      return;
    }
    case "remove": {
      const id = args[0];
      if (!id || !store.remove(id)) {
        console.error(`No scheduled task with id ${id ?? "(missing)"}`);
        process.exitCode = 1;
        return;
      }
      console.log(`Removed ${id}`);
      return;
    }
    case "enable":
    case "disable": {
      const task = store.list().find((t) => t.id === args[0]);
      if (!task) {
        console.error(`No scheduled task with id ${args[0] ?? "(missing)"}`);
        process.exitCode = 1;
        return;
      }
      const updated = store.upsert({ ...task, enabled: action === "enable" });
      console.log(formatTask(updated));
      return;
    }
    case "run": {
      const task = store.list().find((t) => t.id === args[0]);
      if (!task) {
        console.error(`No scheduled task with id ${args[0] ?? "(missing)"}`);
        process.exitCode = 1;
        return;
      }
      const scheduler = new Scheduler({
        store,
        owner: "cli-manual",
        execute: executeScheduledTask,
      });
      const record = await scheduler.runTask(task, "manual");
      console.log(
        `${record.status} (exit ${record.exitCode ?? "-"}) in ${
          record.finishedAt
            ? Math.round(
                (Date.parse(record.finishedAt) - Date.parse(record.startedAt)) /
                  1000,
              )
            : "?"
        }s`,
      );
      if (record.outputTail) console.log(record.outputTail);
      if (record.status !== "succeeded") process.exitCode = 1;
      return;
    }
    case "history": {
      const records = store.history(50, args[0]);
      if (options.json) {
        console.log(JSON.stringify(records, null, 2));
        return;
      }
      if (records.length === 0) console.log("No runs yet.");
      for (const r of records) {
        console.log(
          `${r.startedAt}  ${r.taskName}  ${r.status}  (${r.trigger})${r.error ? `  ${r.error}` : ""}`,
        );
      }
      return;
    }
    case "daemon": {
      const scheduler = new Scheduler({
        store,
        owner: "cli-daemon",
        execute: executeScheduledTask,
        onRunFinished: (record: RunRecord) =>
          console.log(
            `[${record.finishedAt}] ${record.taskName}: ${record.status}`,
          ),
      });
      if (!scheduler.start()) {
        console.error(
          "Another scheduler host already holds the lock (VS Code or another daemon). Exiting.",
        );
        process.exitCode = 1;
        return;
      }
      console.log(
        "tnt schedule daemon running. Tasks fire only while this process (or VS Code) is alive. Ctrl+C to stop.",
      );
      await new Promise<void>((resolve) => {
        const shutdown = () => {
          scheduler.stop();
          resolve();
        };
        process.on("SIGINT", shutdown);
        process.on("SIGTERM", shutdown);
      });
      return;
    }
    default:
      console.error(
        "Usage: tnt schedule <list|add|remove|enable|disable|run|history|daemon>",
      );
      process.exitCode = 1;
  }
}
