import { currentEngineSessionId } from "../engine/context.js";
import { withSandboxNotice, wrapWithSandbox } from "../sandbox/policy.js";
import { jobManager } from "../services/JobManager.js";
import { emitBashToolEnded, emitBashToolStarted } from "../utils/cli.js";
import { rewriteCommandWithRtk } from "../utils/rtk.js";
import { workspaceRoot } from "../utils/workspaceScope.js";

import { presentBashOutput } from "./bashOutput.js";
import { LiveToolOutput } from "./liveOutput.js";
import { reportShellOutcome } from "./runOutcome.js";
import { getShellCommand, resolveBashTimeoutMs } from "./shellCommand.js";
import { getShellSession } from "./shellSession.js";
import type { ToolRunContext } from "./types.js";

export async function runInPersistentShell(
  command: string,
  options: {
    timeout?: number;
    signal?: AbortSignal;
    context?: ToolRunContext;
    maxChars: number;
    maxLines: number;
    parallelCount: number;
  },
): Promise<string> {
  emitBashToolStarted();
  const liveOutput = new LiveToolOutput(options.context);
  try {
    const session = getShellSession();
    const result = await session.run(command, {
      timeoutMs: resolveBashTimeoutMs(options.timeout),
      signal: options.signal,
      onData: (chunk) => liveOutput.append(chunk),
    });
    let output = presentBashOutput(result.output, {
      maxChars: options.maxChars,
      maxLines: options.maxLines,
      parallelCount: options.parallelCount,
    });
    if (
      result.exitCode !== undefined &&
      result.exitCode !== null &&
      result.exitCode !== 0
    ) {
      output = `Exit code ${result.exitCode}\n${output}`;
    }
    // The shell resolves with the text of a run that never finished, and
    // that text reads like a result: say how it ended instead of leaving
    // the caller to guess from the output.
    reportShellOutcome(options.context, result);
    return withSandboxNotice(session.sandboxNotice, output);
  } finally {
    liveOutput.flush();
    liveOutput.dispose();
    emitBashToolEnded();
  }
}

export async function runCommandInBackground(
  rawCommand: string,
  sessionId: string = currentEngineSessionId(),
): Promise<{
  success: boolean;
  jobId?: string;
  error?: string;
  notice?: string;
}> {
  const command = (await rewriteCommandWithRtk(rawCommand)) ?? rawCommand;
  const job = jobManager.createJob(command, "shell", sessionId);
  if (!job) {
    return {
      success: false,
      error: "Cannot create background job: limit of 5 concurrent jobs reached",
    };
  }

  const { shell, args } = getShellCommand(command);
  const sandbox = wrapWithSandbox(shell, args);
  const child = jobManager.startJob(
    job.id,
    sandbox.command,
    sandbox.args,
    workspaceRoot(),
  );

  if (!child) {
    return {
      success: false,
      error: `Failed to start background job ${job.id}`,
    };
  }

  return {
    success: true,
    jobId: job.id,
    notice: sandbox.notice,
  };
}
