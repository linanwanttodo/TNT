import fs from "fs";
import os from "os";
import path from "path";

import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { textRun } from "../../test-utils/toolText.js";
import { runWithEngineServices } from "../engine/context.js";
import { backgroundJobService } from "core/services/BackgroundJobService.js";
import { getCurrentSessionId } from "core/session/index.js";

import { checkBackgroundJobTool } from "core/tools/checkBackgroundJob.js";

const runText = textRun(checkBackgroundJobTool);

/**
 * The service is a process-wide singleton and keeps finished jobs so a session
 * can look them up again, so the map outlives the cases that made them. The
 * listing cases are about what the *tool* returns, not about that history.
 */
function emptyJobRegistry(): void {
  (
    backgroundJobService as unknown as { jobs: Map<string, unknown> }
  ).jobs.clear();
}

afterEach(async () => {
  await backgroundJobService.cancelPolledJobs();
  vi.unstubAllEnvs();
});

describe("CheckBackgroundJob", () => {
  beforeEach(() => {
    emptyJobRegistry();
  });

  it("polls a terminal-backed job before reporting it", async () => {
    const job = backgroundJobService.registerPolledJob(
      "sleep 1",
      {
        poll: async () => ({
          done: true,
          output: "finished\n",
          exitCode: 0,
        }),
      },
      getCurrentSessionId(),
    );

    const result = JSON.parse(await runText({ job_id: job!.id }));

    expect(result.status).toBe("completed");
    expect(result.output).toBe("finished\n");
    expect(result.exit_code).toBe(0);
  });

  it("waits for a running job and returns as soon as it finishes", async () => {
    const polls: number[] = [];
    const job = backgroundJobService.registerPolledJob(
      "sleep 1",
      {
        poll: async () => {
          polls.push(Date.now());
          return polls.length >= 2
            ? { done: true, output: "done\n", exitCode: 0 }
            : { done: false, output: "" };
        },
      },
      getCurrentSessionId(),
    );

    const started = Date.now();
    const result = JSON.parse(
      await runText({
        job_id: job!.id,
        block_until_ms: 3000,
      }),
    );

    expect(result.status).toBe("completed");
    expect(polls.length).toBeGreaterThanOrEqual(2);
    expect(result.waited_ms).toBeGreaterThan(0);
    expect(result.waited_ms).toBeLessThanOrEqual(Date.now() - started);
    expect(result.cache_hint).toBeUndefined();
  });

  it("warns how long the cache survives when a job outlasts the wait", async () => {
    vi.stubEnv("TNT_CACHE_RETENTION", "");
    const job = backgroundJobService.registerPolledJob(
      "sleep 60",
      { poll: async () => ({ done: false, output: "partial\n" }) },
      getCurrentSessionId(),
    );

    const result = JSON.parse(
      await runText({
        job_id: job!.id,
        block_until_ms: 200,
      }),
    );

    expect(result.status).toBe("running");
    expect(result.output).toBe("partial\n");
    expect(result.waited_ms).toBeGreaterThan(0);
    expect(result.prompt_cache_ttl_seconds).toBe(3600);
    expect(result.cache_hint).toContain("60 minutes");
  });

  it("lists the session's jobs when asked without an id", async () => {
    const finished = backgroundJobService.registerPolledJob(
      "ls -la",
      {
        poll: async () => ({ done: true, output: "out\n", exitCode: 0 }),
      },
      getCurrentSessionId(),
    );
    const running = backgroundJobService.registerPolledJob(
      "npm test",
      {
        poll: async () => ({ done: false, output: "still going\n" }),
      },
      getCurrentSessionId(),
    );
    await runText({ job_id: finished!.id });

    const result = JSON.parse(await runText({}));

    expect(result.jobs.map((job: { id: string }) => job.id)).toEqual([
      finished!.id,
      running!.id,
    ]);
    const completed = result.jobs.find(
      (job: { id: string }) => job.id === finished!.id,
    );
    expect(completed.status).toBe("completed");
    expect(completed.exit_code).toBe(0);
    const pending = result.jobs.find(
      (job: { id: string }) => job.id === running!.id,
    );
    expect(pending.status).toBe("running");
  });

  it("says there are none when the session has not started a job", async () => {
    const result = JSON.parse(await runText({}));

    expect(result).toEqual({ jobs: [] });
  });

  it("caps a huge job output inline and spills the whole of it", async () => {
    const globalDir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-bg-spill-"));
    const previous = process.env.TNT_GLOBAL_DIR;
    process.env.TNT_GLOBAL_DIR = globalDir;
    try {
      const huge = `${"x".repeat(60_000)}\nthe end\n`;
      const job = backgroundJobService.registerPolledJob(
        "cat bundle.js",
        {
          poll: async () => ({ done: true, output: huge, exitCode: 0 }),
        },
        getCurrentSessionId(),
      );

      const result = JSON.parse(await runText({ job_id: job!.id }));

      expect(result.output.length).toBeLessThan(25_000);
      expect(result.output).toContain("the end");
      expect(result.output_truncated).toBe(true);
      expect(result.output_characters).toBe(huge.length);
      expect(fs.readFileSync(result.full_output_path, "utf-8")).toBe(huge);
    } finally {
      if (previous === undefined) {
        delete process.env.TNT_GLOBAL_DIR;
      } else {
        process.env.TNT_GLOBAL_DIR = previous;
      }
      fs.rmSync(globalDir, { recursive: true, force: true });
    }
  });

  it("structures an unknown job id with the way back", async () => {
    const result = JSON.parse(await runText({ job_id: "bg-nope" }));
    expect(result.error).toContain("Error: job bg-nope not found");
    expect(result.next_step).toContain("omit job_id");
  });

  it("returns immediately when a finished job is checked", async () => {
    const job = backgroundJobService.registerPolledJob(
      "true",
      {
        poll: async () => ({ done: true, output: "ok\n", exitCode: 0 }),
      },
      getCurrentSessionId(),
    );

    const result = JSON.parse(
      await runText({
        job_id: job!.id,
        block_until_ms: 5000,
      }),
    );

    expect(result.status).toBe("completed");
    expect(result.waited_ms).toBeUndefined();
    expect(result.cache_hint).toBeUndefined();
  });

  it("does not expose another session's job to a hosted session", async () => {
    // IDE shape: several sessions share one host process, each turn
    // carrying its own session port. Session B asking for session A's
    // job id must learn nothing — not the output, not the command, not
    // even that the job exists.
    const job = backgroundJobService.registerPolledJob(
      "cat ~/.aws/credentials",
      {
        poll: async () => ({
          done: true,
          output: "secret output\n",
          exitCode: 0,
        }),
      },
      "session-a",
    )!;
    const asSessionB = <T>(run: () => Promise<T>): Promise<T> =>
      runWithEngineServices(
        {
          session: {
            sessionId: "session-b",
            promptCacheKey: () => "session-b",
            current: () => ({ history: [] }),
            historyGeneration: () => 0,
            replaceHistoryIfGeneration: () => false,
          },
          model: { getState: () => ({ model: null }) },
        } as never,
        run,
      );

    const checked = JSON.parse(
      await asSessionB(() => runText({ job_id: job.id })),
    );
    expect(checked.error).toContain("not found");
    expect(JSON.stringify(checked)).not.toContain("secret output");
    expect(JSON.stringify(checked)).not.toContain("credentials");
    expect(checked.available_jobs).toEqual([]);

    const listed = JSON.parse(await asSessionB(() => runText({})));
    expect(listed).toEqual({ jobs: [] });

    // The owning session still sees it through its own port.
    const asSessionA = <T>(run: () => Promise<T>): Promise<T> =>
      runWithEngineServices(
        {
          session: {
            sessionId: "session-a",
            promptCacheKey: () => "session-a",
            current: () => ({ history: [] }),
            historyGeneration: () => 0,
            replaceHistoryIfGeneration: () => false,
          },
          model: { getState: () => ({ model: null }) },
        } as never,
        run,
      );
    const own = JSON.parse(await asSessionA(() => runText({ job_id: job.id })));
    expect(own.status).toBe("completed");
    expect(own.output).toBe("secret output\n");
  });
});
