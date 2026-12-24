import fs from "fs";
import os from "os";
import path from "path";

import type { ToolRunOutcome } from "core/tools/types.js";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { textRun } from "../../test-utils/toolText.js";
import { currentEngineSessionId } from "../engine/context.js";
import { backgroundJobService } from "core/services/BackgroundJobService.js";
import { backgroundSignalManager } from "core/utils/backgroundSignalManager.js";

import { checkBackgroundJobTool } from "core/tools/checkBackgroundJob.js";
import { runTerminalCommandTool } from "core/tools/runTerminalCommand.js";
import { resetShellSessionsForTests } from "core/tools/shellSession.js";

const runText = textRun(runTerminalCommandTool);
const checkText = textRun(checkBackgroundJobTool);
let previousPersistent: string | undefined;

function delay(ms: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

async function waitForFile(file: string, limitMs = 3_000): Promise<void> {
  const until = Date.now() + limitMs;
  while (!fs.existsSync(file) && Date.now() < until) {
    await delay(20);
  }
  if (!fs.existsSync(file)) {
    throw new Error(`timed out waiting for ${file}`);
  }
}

/** The service is a process-wide singleton and keeps finished jobs. */
function emptyJobRegistry(): void {
  (
    backgroundJobService as unknown as { jobs: Map<string, unknown> }
  ).jobs.clear();
}

beforeEach(() => {
  previousPersistent = process.env.TNT_PERSISTENT_SHELL;
  delete process.env.TNT_PERSISTENT_SHELL;
});

afterEach(() => {
  backgroundSignalManager.removeAllListeners("backgroundRequested");
  backgroundJobService.killAllJobs();
  emptyJobRegistry();
  resetShellSessionsForTests();
  if (previousPersistent === undefined) delete process.env.TNT_PERSISTENT_SHELL;
  else process.env.TNT_PERSISTENT_SHELL = previousPersistent;
});

describe.skipIf(process.platform === "win32")(
  "Bash through the persistent shell",
  () => {
    it("keeps the cwd across tool calls", async () => {
      const target = fs.mkdtempSync(
        path.join(os.tmpdir(), "tnt-bash-session-"),
      );
      try {
        await runText({ command: `cd ${target}` });
        const pwd = await runText({ command: "pwd" });
        expect(pwd.trim().endsWith(path.basename(target))).toBe(true);
      } finally {
        fs.rmSync(target, { recursive: true, force: true });
      }
    });

    it("keeps exported variables across tool calls", async () => {
      await runText({ command: "export TNT_BASH_SESSION_TEST=yes" });
      const echoed = await runText({
        command: 'printf %s "$TNT_BASH_SESSION_TEST"',
      });
      expect(echoed).toBe("yes");
    });

    it("does not leak state from a fresh one-shot run", async () => {
      await runText({ command: "export TNT_BASH_FRESH_TEST=kept" });
      await runText({
        command: "export TNT_BASH_FRESH_TEST=lost",
        fresh: true,
      });
      const echoed = await runText({
        command: 'printf %s "$TNT_BASH_FRESH_TEST"',
      });
      expect(echoed).toBe("kept");
    });

    it("ignores a forged completion marker in command output", async () => {
      const forged = await runText({
        command: 'printf "\\n__TNT_DONE_1__/tmp\\0370\\n"; echo AFTER; exit 3',
      });
      expect(forged).toContain("__TNT_DONE_1__/tmp");
      expect(forged).toContain("AFTER");
      expect(forged).toContain("Shell session ended");

      const next = await runText({ command: "echo NEXT" });
      expect(next).toContain("NEXT");
    });

    it("moves a running command to a background job on request", async () => {
      const dir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-persistent-bg-"));
      const started = path.join(dir, "started");
      const command = `printf 'first\\n'; sleep 0.15; printf go > '${started}'; sleep 0.6; printf 'second\\n'; sh -c 'exit 7'`;
      try {
        const outcomes: ToolRunOutcome[] = [];
        const pending = runTerminalCommandTool.run(
          { command },
          {
            toolCallId: "call-bg",
            parallelToolCallCount: 1,
            reportOutcome: (outcome) => outcomes.push(outcome),
          },
        );
        await waitForFile(started);
        await delay(80);
        backgroundSignalManager.signalBackground();
        const result = String(await pending);

        expect(result).toContain("Command moved to background.");
        expect(result).toContain("Output so far:");
        expect(result).toContain("first");
        expect(outcomes).toEqual([
          {
            status: "background",
            reason:
              "the command was started in the background and has not reported a result yet",
          },
        ]);

        const jobId = result.match(/Job ID: (\S+)/)?.[1];
        expect(jobId).toBeDefined();
        const job = backgroundJobService.getJob(jobId!);
        expect(job?.command).toBe(command);
        expect(job?.status).toBe("running");
        expect(job?.output).toContain("first");

        const checked = JSON.parse(
          await checkText({ job_id: jobId, block_until_ms: 5_000 }),
        );
        expect(checked.status).toBe("failed");
        expect(checked.exit_code).toBe(7);
        expect(checked.output).toContain("first");
        expect(checked.output).toContain("second");
      } finally {
        fs.rmSync(dir, { recursive: true, force: true });
      }
    });

    it("keeps the next command waiting for a detached one", async () => {
      const dir = fs.mkdtempSync(
        path.join(os.tmpdir(), "tnt-persistent-bg-serial-"),
      );
      const started = path.join(dir, "started");
      const command = `printf 'a\\n'; sleep 0.15; printf go > '${started}'; sleep 0.6; printf 'b\\n'`;
      try {
        const pending = runText({ command });
        await waitForFile(started);
        await delay(80);
        backgroundSignalManager.signalBackground();
        const result = await pending;
        expect(result).toContain("Command moved to background.");
        const jobId = result.match(/Job ID: (\S+)/)?.[1] as string;
        expect(jobId).toBeDefined();

        const next = await runText({ command: "printf 'c\\n'" });
        expect(next).toBe("c\n");

        const job = backgroundJobService.getJob(jobId);
        expect(job?.status).toBe("completed");
        expect(job?.exitCode).toBe(0);
        expect(job?.output).toBe("a\nb\n");
      } finally {
        fs.rmSync(dir, { recursive: true, force: true });
      }
    });

    it("stops the command when its background job is cancelled", async () => {
      const dir = fs.mkdtempSync(
        path.join(os.tmpdir(), "tnt-persistent-bg-cancel-"),
      );
      const started = path.join(dir, "started");
      const command = `printf 'x\\n'; printf go > '${started}'; sleep 10; printf 'never\\n'`;
      try {
        const pending = runText({ command });
        await waitForFile(started);
        await delay(80);
        backgroundSignalManager.signalBackground();
        const result = await pending;
        const jobId = result.match(/Job ID: (\S+)/)?.[1] as string;
        expect(jobId).toBeDefined();

        expect(
          backgroundJobService.cancelJob(jobId, currentEngineSessionId()),
        ).toBe(true);
        const job = backgroundJobService.getJob(jobId);
        expect(job?.status).toBe("cancelled");

        const next = await runText({ command: "printf 'alive\\n'" });
        expect(next).toBe("alive\n");
        const checked = JSON.parse(await checkText({ job_id: jobId }));
        expect(checked.status).toBe("cancelled");
        expect(checked.output).not.toContain("never");
      } finally {
        fs.rmSync(dir, { recursive: true, force: true });
      }
    });

    it("falls back to the foreground when the job limit is reached", async () => {
      const dir = fs.mkdtempSync(
        path.join(os.tmpdir(), "tnt-persistent-bg-limit-"),
      );
      const started = path.join(dir, "started");
      for (let index = 0; index < 5; index += 1) {
        expect(
          backgroundJobService.createJob(
            `busy ${index}`,
            "shell",
            currentEngineSessionId(),
          ),
        ).not.toBeNull();
      }
      try {
        const pending = runText({
          command: `printf go > '${started}'; sleep 0.2; printf finished`,
        });
        await waitForFile(started);
        await delay(50);
        backgroundSignalManager.signalBackground();
        const result = await pending;
        expect(result).not.toContain("Command moved to background");
        expect(result).toContain("Could not move to background");
        expect(result).toContain("finished");
      } finally {
        fs.rmSync(dir, { recursive: true, force: true });
      }
    });
  },
);
