import { resolveCachePolicy } from "@tnt/openai-adapters";
import {
  inlineToolResultMaxChars,
  spillToolOutput,
} from "core/tools/toolOutput.js";
import { Tool } from "core/tools/types.js";
import { truncateOutputFromStart } from "core/util/truncateOutput.js";

import { currentEngineSessionId, engineServices } from "../engine/context.js";
import {
  backgroundJobService,
  type BackgroundJob,
} from "../services/BackgroundJobService.js";

const POLL_INTERVAL_MS = 250;
const MAX_BLOCK_MS = 120_000;

function blockedFor(raw: unknown): number {
  const value = typeof raw === "number" ? Math.floor(raw) : 0;
  return Math.max(0, Math.min(MAX_BLOCK_MS, value));
}

function delay(ms: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

function describeTtl(ms: number): string {
  const minutes = Math.round(ms / 60_000);
  return minutes >= 120
    ? `${Math.round(minutes / 60)} hours`
    : `${minutes} minute${minutes === 1 ? "" : "s"}`;
}

export const checkBackgroundJobTool: Tool = {
  name: "CheckBackgroundJob",
  displayName: "Check Background Job",
  description: `Check the status and output of a background job.
Returns the current status, exit code (if finished), and all available output.
If the job is still running, returns partial output with "running" status.
Pass block_until_ms to wait for the job to finish before returning.
Leave job_id out to list the jobs this session started, with their status.`,
  parameters: {
    type: "object",
    properties: {
      job_id: {
        type: "string",
        description:
          "The ID of the background job to check (e.g., bg-1-1234567890); omit to list the jobs this session started",
      },
      block_until_ms: {
        type: "number",
        description:
          "Wait up to this many milliseconds for a running job to finish before returning. Capped at 120000.",
      },
    },
  },
  readonly: true,
  isBuiltIn: true,
  interruptible: "self",
  run: async ({
    job_id,
    block_until_ms,
  }: {
    job_id?: string;
    block_until_ms?: number;
  }): Promise<string> => {
    // Jobs belong to the session that started them. This tool is
    // readonly (no approval), and in the IDE several sessions share one
    // extension host, so every lookup is scoped to the calling session:
    // another session's job is indistinguishable from a mistyped id.
    const sessionId = currentEngineSessionId();
    // The listing is the same entry point doing the same job: a model that lost
    // the id - or never had one, because a turn was compacted - should not have
    // to guess one to find out what is running.
    if (!job_id) {
      return JSON.stringify({
        jobs: backgroundJobService
          .getJobsForSession(sessionId)
          .map((j: BackgroundJob) => ({
            id: j.id,
            status: j.status,
            command:
              j.command.substring(0, 50) + (j.command.length > 50 ? "..." : ""),
            started_at: j.startTime.toISOString(),
            ...(j.exitCode === null ? {} : { exit_code: j.exitCode }),
          })),
      });
    }

    // A job owned by the editor's terminal has no local process, so its output
    // and status only change when this check asks the client.
    let job = await backgroundJobService.refreshJob(job_id, sessionId);

    if (!job) {
      return JSON.stringify({
        error: `Error: job ${job_id} not found`,
        why: "no background job with that ID exists in this session; it may belong to an earlier session or have been mistyped",
        next_step:
          "use one of the available_jobs IDs below, or omit job_id to list this session's jobs",
        available_jobs: backgroundJobService
          .getJobsForSession(sessionId)
          .map((j: BackgroundJob) => ({
            id: j.id,
            status: j.status,
            command:
              j.command.substring(0, 50) + (j.command.length > 50 ? "..." : ""),
          })),
      });
    }

    const blockMs = blockedFor(block_until_ms);
    const waitStarted = Date.now();
    let waited = 0;
    while (
      blockMs > 0 &&
      (job.status === "running" || job.status === "pending")
    ) {
      const remaining = blockMs - (Date.now() - waitStarted);
      if (remaining <= 0) {
        break;
      }
      await delay(Math.min(POLL_INTERVAL_MS, remaining));
      const refreshed = await backgroundJobService.refreshJob(
        job_id,
        sessionId,
      );
      if (!refreshed) {
        break;
      }
      job = refreshed;
      waited = Date.now() - waitStarted;
    }

    // The job service caps output by lines, not characters, so one long
    // line (a minified bundle, a progress bar) could still return far past
    // the session's inline budget and be head-previewed by the stream
    // layer. Keep the tail inline - the end is where a job's outcome is -
    // and spill the whole output, naming the path in the result.
    const inlineBudget = Math.max(500, inlineToolResultMaxChars() - 1000);
    const truncation = truncateOutputFromStart(job.output, {
      maxChars: inlineBudget,
      maxLines: Number.MAX_SAFE_INTEGER,
    });
    const result: Record<string, unknown> = {
      job_id: job.id,
      status: job.status,
      command: job.command,
      output: truncation.output,
      started_at: job.startTime.toISOString(),
    };
    if (truncation.wasTruncated) {
      result.output_truncated = true;
      result.output_characters = job.output.length;
      const spillPath = spillToolOutput("CheckBackgroundJob", job.output);
      if (spillPath) {
        result.full_output_path = spillPath;
      }
    }

    if (job.endTime) {
      result.ended_at = job.endTime.toISOString();
      result.duration_seconds = Math.round(
        (job.endTime.getTime() - job.startTime.getTime()) / 1000,
      );
    }

    if (job.exitCode !== null) {
      result.exit_code = job.exitCode;
    }

    if (job.error) {
      result.error = job.error;
    }

    if (waited > 0) {
      result.waited_ms = waited;
    }

    // Only a job that outlasted the wait invites another one, and that is the
    // decision the provider's cache lifetime should inform: past it, the next
    // request re-writes the whole prefix instead of reading it.
    if (waited > 0 && (job.status === "running" || job.status === "pending")) {
      const modelState = engineServices().model.getState();
      const current = modelState.model as {
        provider?: string;
        model?: string;
      } | null;
      const policy = resolveCachePolicy(current?.provider, current?.model);
      if (policy.ttlMs > 0) {
        result.prompt_cache_ttl_seconds = Math.round(policy.ttlMs / 1000);
        result.cache_hint = `This provider's prompt cache lasts about ${describeTtl(
          policy.ttlMs,
        )}; waiting longer than that means the next request re-writes the prefix.`;
      }
    }

    return JSON.stringify(result, null, 2);
  },
};
