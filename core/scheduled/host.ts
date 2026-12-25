import { spawn } from "child_process";

import { Scheduler } from "./scheduler.js";
import { RunRecord, ScheduledStore, ScheduledTask } from "./store.js";

/**
 * Host-side execution: spawn the tnt CLI headless in the task
 * workspace. The binary is resolved from TNT_CLI_PATH, else `tnt`
 * on PATH. If neither exists the run fails with a clear error in
 * history instead of pretending to execute.
 */
export function spawnCliExecutor(task: ScheduledTask) {
  return new Promise<{ exitCode: number; outputTail?: string }>(
    (resolve, reject) => {
      const bin = process.env.TNT_CLI_PATH ?? "tnt";
      const args = ["-p", task.prompt];
      if (task.model) args.push("--model", task.model);
      // Older tasks stored the short names; the CLI only knows the long ones.
      // Bypass also needs the explicit switch, or the run is refused.
      const mode =
        task.permissionMode === "manual"
          ? "default"
          : task.permissionMode === "bypass"
            ? "bypassPermissions"
            : task.permissionMode;
      args.push("--permission-mode", mode);
      if (mode === "bypassPermissions") {
        args.push("--dangerously-skip-permissions");
      }
      const child = spawn(bin, args, {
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
      child.on("error", (e) =>
        reject(
          new Error(
            `cannot start tnt CLI (${bin}): ${e.message}. Install the CLI or set TNT_CLI_PATH.`,
          ),
        ),
      );
      child.on("close", (code) =>
        resolve({ exitCode: code ?? 1, outputTail: tail }),
      );
    },
  );
}

let scheduler: Scheduler | undefined;

/**
 * Start the scheduler inside this host process (editor extension).
 * The single-instance lock makes extra windows followers: they can
 * still list/edit tasks, but only the leader fires them. When the
 * editor closes, firing stops until a host runs again — there is
 * no cloud component. Use `tnt schedule daemon` (optionally under
 * systemd / launchd / Task Scheduler) for editor-independent runs.
 */
export function startScheduledHost(
  owner: string,
  notify?: (record: RunRecord) => void,
): Scheduler {
  if (scheduler) return scheduler;
  scheduler = new Scheduler({
    store: new ScheduledStore(),
    owner,
    execute: spawnCliExecutor,
    onRunFinished: notify,
  });
  scheduler.start();
  return scheduler;
}

export function scheduledStore(): ScheduledStore {
  return new ScheduledStore();
}
