import type { ToolRunContext } from "./types.js";
import { workspaceRoot } from "../util/workspaceScope.js";

import { currentEngineSessionId } from "../engine/context.js";
import { withSandboxNotice, wrapWithSandbox } from "../sandbox/policy.js";
import { jobManager } from "../services/JobManager.js";
import { backgroundSignalManager } from "../utils/backgroundSignalManager.js";
import { emitBashToolEnded, emitBashToolStarted } from "../utils/cli.js";
import { rewriteCommandWithRtk } from "../utils/rtk.js";

import { presentBashOutput } from "./bashOutput.js";
import { requestCommandInput } from "./commandInput.js";
import { LiveToolOutput } from "./liveOutput.js";
import { reportOutcome, reportShellOutcome } from "./runOutcome.js";
import { getShellCommand, resolveBashTimeoutMs } from "./shellCommand.js";
import { getShellSession, type ShellRunResult } from "./shellSession.js";

export async function runInPersistentShell(
  command: string,
  options: {
    timeout?: number;
    signal?: AbortSignal;
    context?: ToolRunContext;
    maxChars: number;
    maxLines: number;
    parallelCount: number;
    /** Standard input fed to the command when it starts. */
    input?: string;
  },
): Promise<string> {
  emitBashToolStarted();
  const liveOutput = new LiveToolOutput(options.context);
  // Only this call may move its own run out of the foreground: the signal is
  // process-wide, and a queued or finished run must not be taken over.
  const runToken = {};
  let movedToBackground = false;
  try {
    const session = getShellSession();
    const ownerSessionId = currentEngineSessionId();
    let backgroundJobId: string | undefined;
    let backgroundOutput = "";
    let moveFailure: string | undefined;

    const moveToBackground = (): void => {
      if (backgroundJobId || moveFailure) return;
      // The signal is process-wide: a call still queued on the shell (or one
      // that already finished) must not take the move as its own.
      if (!session.ownsPending(runToken)) return;
      if (!session.canDetach(runToken)) {
        moveFailure = "the shell has no running command to move";
        return;
      }
      const job = jobManager.createJob(command, "shell", ownerSessionId);
      if (!job) {
        moveFailure = "the limit of 5 concurrent background jobs was reached";
        return;
      }
      let emittedLength = 0;
      const detached = session.detach(
        {
          onOutput: (chunk) => {
            emittedLength += chunk.length;
            jobManager.appendOutput(job.id, chunk);
          },
          onFinish: (result: ShellRunResult) => {
            // A run that ends badly still says why: a closed shell or a stop
            // note is appended to the buffer without arriving as a chunk.
            const tail = result.output.slice(emittedLength);
            if (tail) jobManager.appendOutput(job.id, tail);
            if (result.timedOut) {
              jobManager.failJob(
                job.id,
                "The command timed out before it finished.",
              );
            } else if (result.aborted) {
              jobManager.failJob(
                job.id,
                "The command was stopped before it finished.",
              );
            } else if (result.exitCode === null) {
              jobManager.failJob(
                job.id,
                "The shell session ended before the command finished.",
              );
            } else {
              jobManager.completeJob(job.id, result.exitCode);
            }
          },
        },
        runToken,
      );
      if (!detached) {
        jobManager.failJob(
          job.id,
          "The shell could not detach the running command.",
        );
        moveFailure = "the shell could not detach the running command";
        return;
      }
      emittedLength = detached.outputSoFar.length;
      // Cancelling the job has to reach the command, which runs inside the
      // session rather than in a child this service owns.
      jobManager.registerCancelHook(job.id, () => {
        session.stopDetached(runToken);
      });
      jobManager.markJobRunning(job.id);
      jobManager.appendOutput(job.id, detached.outputSoFar);
      backgroundJobId = job.id;
      backgroundOutput = detached.outputSoFar;
      movedToBackground = true;
      liveOutput.dispose();
    };

    backgroundSignalManager.on("backgroundRequested", moveToBackground);
    let result: ShellRunResult;
    try {
      result = await session.run(command, {
        timeoutMs: resolveBashTimeoutMs(options.timeout),
        signal: options.signal,
        token: runToken,
        onData: (chunk) => liveOutput.append(chunk),
        ...(options.input === undefined ? {} : { stdinData: options.input }),
        onInputRequest: (prompt, signal) =>
          requestCommandInput(prompt, command, signal),
      });
    } finally {
      backgroundSignalManager.off("backgroundRequested", moveToBackground);
    }

    if (backgroundJobId) {
      reportOutcome(options.context, "background");
      const outputSoFar = presentBashOutput(backgroundOutput, {
        maxChars: options.maxChars,
        maxLines: options.maxLines,
        parallelCount: options.parallelCount,
      });
      return withSandboxNotice(
        session.sandboxNotice,
        `Command moved to background. Job ID: ${backgroundJobId}\nOutput so far:\n${outputSoFar}\nUse CheckBackgroundJob("${backgroundJobId}") to check status.`,
      );
    }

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
    if (moveFailure) {
      output = `${output}\n\n[Could not move to background: ${moveFailure}. The command ran to completion in the foreground instead.]`;
    }
    // The shell resolves with the text of a run that never finished, and
    // that text reads like a result: say how it ended instead of leaving
    // the caller to guess from the output.
    reportShellOutcome(options.context, result);
    return withSandboxNotice(session.sandboxNotice, output);
  } finally {
    if (!movedToBackground) liveOutput.flush();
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
