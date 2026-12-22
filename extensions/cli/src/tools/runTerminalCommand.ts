import { ChildProcess, spawn } from "child_process";
import fs from "fs";

import {
  evaluateTerminalCommandSecurity,
  type ToolPolicy,
} from "@tnt/terminal-security";

import { currentEngineSessionId, engineServices } from "../engine/context.js";
import { t } from "../i18n/index.js";
import { wrapWithSandbox } from "../sandbox/policy.js";
import { jobManager } from "../services/JobManager.js";
import { telemetryService } from "../telemetry/telemetryService.js";
import {
  isGitCommitCommand,
  isPullRequestCommand,
} from "../telemetry/utils.js";
import { backgroundSignalManager } from "../utils/backgroundSignalManager.js";
import { emitBashToolEnded, emitBashToolStarted } from "../utils/cli.js";
import { rewriteCommandWithRtk } from "../utils/rtk.js";
import { workspaceRoot } from "../utils/workspaceScope.js";

import {
  getBashMaxChars,
  getBashMaxLines,
  presentBashOutput,
} from "./bashOutput.js";
import { reportOutcome, reportShellOutcome } from "./runOutcome.js";
import { getShellSession, shouldUseShellSession } from "./shellSession.js";
import { getTerminalRunner } from "./terminalRunner.js";
import { formatToolError } from "./toolOutput.js";
import { Tool, ToolRunContext } from "./types.js";

export { presentBashOutput };

/**
 * When running on Windows, but inside WSL, shell commands need to run using the WSL environment.
 */
export function isRunningInWsl(): boolean {
  // WSL only applies when platform reports as Linux
  if (process.platform !== "linux") {
    return false;
  }

  if (process.env.WSL_DISTRO_NAME) {
    return true;
  }

  // Check /proc/version for Microsoft/WSL indicators
  try {
    const procVersion = fs.readFileSync("/proc/version", "utf8").toLowerCase();
    return procVersion.includes("microsoft") || procVersion.includes("wsl");
  } catch {
    return false;
  }
}

export function resolveBashTimeoutMs(timeout?: number): number {
  // The spec's shell-mode timeout: 180 seconds of no output by default,
  // capped at ten minutes when the call supplies one. The floor matters as
  // much as the cap: a zero or negative timeout used to arm a timer that had
  // already expired, killing the command before it produced anything and
  // reporting that as a timeout the caller asked for.
  let TIMEOUT_MS = 180000;
  if (timeout !== undefined && Number.isFinite(timeout)) {
    const cappedTimeout = Math.max(1, Math.min(timeout, 600));
    TIMEOUT_MS = cappedTimeout * 1000;
  } else if (
    process.env.NODE_ENV === "test" &&
    process.env.TEST_TERMINAL_TIMEOUT
  ) {
    TIMEOUT_MS = parseInt(process.env.TEST_TERMINAL_TIMEOUT, 10);
  }
  return TIMEOUT_MS;
}

async function runInPersistentShell(
  command: string,
  options: {
    timeout?: number;
    context?: ToolRunContext;
    maxChars: number;
    maxLines: number;
    parallelCount: number;
  },
): Promise<string> {
  emitBashToolStarted();
  try {
    const result = await getShellSession().run(command, {
      timeoutMs: resolveBashTimeoutMs(options.timeout),
      signal: options.context?.signal,
    });
    let output = presentBashOutput(result.output, {
      maxChars: options.maxChars,
      maxLines: options.maxLines,
      parallelCount: options.parallelCount,
    });
    if (result.exitCode) {
      output = `Exit code ${result.exitCode}\n${output}`;
    }
    // The shell resolves with the text of a run that never finished, and
    // that text reads like a result: say how it ended instead of leaving
    // the caller to guess from the output.
    reportShellOutcome(options.context, result);
    return output;
  } finally {
    emitBashToolEnded();
  }
}

/**
 * Windows PowerShell reports a failed native program as exit code 1 instead
 * of the program's own code. Carry `$LASTEXITCODE` out on a new line (so a
 * trailing `# comment` on the command cannot swallow the statement) after the
 * command finishes normally; `exit` inside the command still wins.
 */
export function windowsCommandWithExitCode(command: string): string {
  return `${command}\nif ($null -ne $LASTEXITCODE) { exit $LASTEXITCODE }`;
}

// Helper function to use login shell on Unix/macOS and PowerShell on Windows and available shell in WSL
// Trust model: `command` is the model/user terminal tool call, which the CLI
// is explicitly asked to execute - running it through a shell IS the product.
// The spawn is array-form around a fixed shell binary with the command as a
// single argument, so the shell sees exactly the one command and nothing else
// is concatenated around it. Windows appends one exit-code propagation line
// after that command so the shell process reports the program's own code.
function getShellCommand(command: string): { shell: string; args: string[] } {
  if (process.platform === "win32") {
    // Windows: Use PowerShell
    return {
      shell: "powershell.exe",
      args: [
        "-NoLogo",
        "-ExecutionPolicy",
        "Bypass",
        "-Command",
        windowsCommandWithExitCode(command),
      ],
    };
  }

  if (isRunningInWsl()) {
    // in WSL, bash is always available
    const wslShell = process.env.SHELL || "/bin/bash";
    return {
      shell: wslShell,
      args: ["-l", "-c", command],
    };
  }

  // Unix/macOS: Use login shell to source .bashrc/.zshrc etc.
  const userShell = process.env.SHELL || "/bin/bash";
  return { shell: userShell, args: ["-l", "-c", command] };
}

export async function runCommandInBackground(
  rawCommand: string,
  sessionId: string = currentEngineSessionId(),
): Promise<{
  success: boolean;
  jobId?: string;
  error?: string;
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
  const child = jobManager.startJob(job.id, shell, args, workspaceRoot());

  if (!child) {
    return {
      success: false,
      error: `Failed to start background job ${job.id}`,
    };
  }

  return {
    success: true,
    jobId: job.id,
  };
}

export const runTerminalCommandTool: Tool = {
  name: "Bash",
  displayName: "Bash",
  description: `Executes a terminal command and returns the output

Commands are automatically executed from the current working directory, so there's no need to change directories with 'cd' commands.

USE THE DEDICATED TOOL WHEN ONE EXISTS - a shell pipeline loses the guard, the diff and the indexing that the tool gives you:
- Read a file with Read, not cat, head, tail or sed. A large file is read in sections with start_line/end_line, not with 'sed -n'.
- Change a file with Edit, MultiEdit or Write, not sed, awk or 'echo >'.
- Look for code with Search or CodebaseSearch, and list files with List, rather than grep, rg or find.
- Put text meant for the user in your reply, not in echo or printf.

HOW TO SHAPE A COMMAND:
- Prefer absolute paths and quote any path that can contain spaces. Avoid 'cd': the working directory is already the project, and a chain of commands shares one shell.
- Join commands that depend on each other with '&&', so a failure stops the chain. Use ';' only when the later commands may run regardless of it. Never separate commands with a newline.
- git: create a new commit rather than '--amend'. When a pre-commit hook fails, no commit happened, and amending would rewrite the previous one - fix the cause and commit again. Do not use 'git status -uall'; on a large tree it can exhaust memory. Commit, push or open a pull request only when the user asks for it.

WHAT COMES BACK:
- The output returns to you, not reliably to the user, so anything that matters has to be repeated in your answer.
- There is no terminal to answer a prompt: an interactive command ('git rebase -i', 'git add -i', an editor) waits forever. Pass flags that make it non-interactive, or leave it to the user.
- A command expected to run for minutes (a build, a test suite, a server) belongs in the background: pass run_in_background=true and poll it with CheckBackgroundJob instead of blocking the turn on it. Output longer than the inline limit is truncated to its tail, with the full output saved to a file whose path the result names.
`,
  parameters: {
    type: "object",
    required: ["command"],
    properties: {
      command: {
        type: "string",
        description: "The command to execute in the terminal.",
      },
      timeout: {
        type: "number",
        description:
          "Optional timeout in seconds of no output (default 180, max 600). Use this parameter for commands that take longer than the default timeout.",
      },
      fresh: {
        type: "boolean",
        description:
          "Run in a one-shot shell instead of the conversation's persistent shell. The persistent shell keeps cwd and exported variables between commands; use this only when a command must not affect that state.",
      },
      run_in_background: {
        type: "boolean",
        description:
          "Run the command as a background job and return its job ID immediately; check on it with CheckBackgroundJob. Use for long builds, test suites and servers.",
      },
    },
  },
  readonly: false,
  isBuiltIn: true,
  interruptible: "signal",
  evaluateToolCallPolicy: (
    basePolicy: ToolPolicy,
    parsedArgs: Record<string, unknown>,
  ): ToolPolicy => {
    return evaluateTerminalCommandSecurity(
      basePolicy,
      parsedArgs.command as string,
    );
  },
  preprocess: async (args) => {
    const command = args.command;
    if (!command || typeof command !== "string") {
      throw new Error(
        formatToolError({
          what: t("tools.commandArgRequired"),
          why: "there is no command to run",
          nextStep: "pass the shell command as the command argument",
        }),
      );
    }
    const truncatedCmd =
      command.length > 60 ? command.substring(0, 60) + "..." : command;
    return {
      args,
      preview: [
        {
          type: "text",
          content: `Will run: ${truncatedCmd}`,
        },
      ],
    };
  },
  run: async (
    args: {
      command: string;
      timeout?: number;
      fresh?: boolean;
      run_in_background?: boolean;
    },
    context?: ToolRunContext,
  ): Promise<string> => {
    const { command: rawCommand, timeout, fresh, run_in_background } = args;
    if (context?.signal?.aborted) {
      reportOutcome(context, "aborted");
      return "[Command not started: the run reached its time limit.]";
    }
    // Capture the owning session now: moveToBackground can fire from a
    // UI event whose async context no longer names this turn's session,
    // and the job must belong to the session that started the command.
    const ownerSessionId = currentEngineSessionId();
    // A background start is the model's own decision, not only the user's
    // keystroke mid-run: without this parameter the job service and
    // CheckBackgroundJob existed but nothing the model could call reached
    // them, so a long build either blocked the turn or timed out.
    if (run_in_background) {
      const started = await runCommandInBackground(rawCommand, ownerSessionId);
      if (!started.success || !started.jobId) {
        throw new Error(
          formatToolError({
            what: "the command was not started in the background",
            why: started.error ?? "the background job could not be created",
            nextStep:
              "list the running jobs with CheckBackgroundJob (no job_id), wait for one to finish, or run the command in the foreground",
          }),
        );
      }
      reportOutcome(context, "background");
      return `Command started in background. Job ID: ${started.jobId}\nUse CheckBackgroundJob("${started.jobId}") to check its status and output.`;
    }

    // Route through RTK when installed and it knows a compact equivalent;
    // unchanged on machines without it. Permission evaluation already ran
    // on the original command, and the rewrite only prefixes the same
    // command with the output filter.
    const command = (await rewriteCommandWithRtk(rawCommand)) ?? rawCommand;
    // Divide limits by parallel tool call count to avoid context overflow
    const parallelCount = context?.parallelToolCallCount ?? 1;
    const baseMaxChars = getBashMaxChars(context?.contextWindow);
    const baseMaxLines = getBashMaxLines();
    const maxChars = Math.floor(baseMaxChars / parallelCount);
    const maxLines = Math.floor(baseMaxLines / parallelCount);

    // The editor terminal runner owns the process; the turn signal is
    // forwarded so a stop can kill it instead of waiting out the timeout.
    const runner = getTerminalRunner();
    if (runner) {
      const { shell, args } = getShellCommand(command);
      const timeoutMs = resolveBashTimeoutMs(timeout);
      emitBashToolStarted();
      try {
        const result = await runner.run(
          {
            shell,
            args,
            cwd: workspaceRoot(),
            timeoutMs,
          },
          context?.signal,
        );
        let output = presentBashOutput(result.output, {
          maxChars,
          maxLines,
          parallelCount,
        });
        if (result.backgroundJobId) {
          reportOutcome(context, "background");
          return `Command moved to background. Job ID: ${result.backgroundJobId}\nOutput so far:\n${output}\nUse CheckBackgroundJob("${result.backgroundJobId}") to check status. The editor terminal stays open, so answer any prompt there.`;
        }
        if (result.signal) {
          output += `\n\nTerminated by signal ${result.signal}.`;
          reportOutcome(context, "terminated");
        } else if (
          result.exitCode !== undefined &&
          result.exitCode !== null &&
          result.exitCode !== 0
        ) {
          output = `Exit code ${result.exitCode}\n${output}`;
        }
        if (result.timedOut) {
          output += `\n\n[Command timed out after ${Math.round(
            timeoutMs / 1000,
          )} seconds of no output. Next step: re-run with a larger timeout (max 600), or with run_in_background=true and poll CheckBackgroundJob.]`;
          reportOutcome(context, "timeout");
        }
        return output;
      } finally {
        emitBashToolEnded();
      }
    }

    // The conversation's shell keeps cwd and exported variables between calls.
    // `fresh` and Windows keep the one-shot path below.
    if (!fresh && shouldUseShellSession()) {
      return runInPersistentShell(command, {
        timeout,
        context,
        maxChars,
        maxLines,
        parallelCount,
      });
    }

    emitBashToolStarted();

    const terminalOutput: string = await new Promise((resolve, reject) => {
      // Use same shell logic as core implementation
      const { shell, args } = getShellCommand(command);
      // The sandbox wraps the shell so its children inherit the mounts.
      const sandbox = wrapWithSandbox(shell, args);
      // Its own process group so stopping the command stops what it started.
      const child = spawn(sandbox.command, sandbox.args, {
        cwd: workspaceRoot(),
        detached: process.platform !== "win32",
      });
      let stdout = "";
      let stderr = "";
      let timeoutId: NodeJS.Timeout;
      let killTimer: NodeJS.Timeout | undefined;
      let isResolved = false;

      const signalGroup = (signal: NodeJS.Signals) => {
        if (child.pid !== undefined && process.platform !== "win32") {
          try {
            process.kill(-child.pid, signal);
            return;
          } catch {
            // The group is already gone; the direct kill is then a no-op.
          }
        }
        child.kill(signal);
      };

      /**
       * SIGTERM lets the shell and its children clean up. A command that
       * traps TERM would outlive the tool call, so SIGKILL follows five
       * seconds later.
       */
      const terminate = () => {
        signalGroup("SIGTERM");
        killTimer = setTimeout(() => signalGroup("SIGKILL"), 5_000);
        killTimer.unref();
      };

      // Determine timeout: use provided timeout (capped at 600s), test env variable, or default 180s
      const TIMEOUT_MS = resolveBashTimeoutMs(timeout);

      const moveToBackground = () => {
        if (isResolved) return;
        isResolved = true;

        clearTimeout(timeoutId);
        backgroundSignalManager.off("backgroundRequested", moveToBackground);

        // Detach stdout/stderr listeners so they don't accumulate in local
        // buffers or trigger chat history updates after the tool call resolves.
        // BackgroundJobService.createJobWithProcess attaches its own listeners.
        child.stdout.removeListener("data", onStdout);
        child.stderr.removeListener("data", onStderr);

        const job = jobManager.createJobWithProcess(
          command,
          child as ChildProcess,
          stdout,
          "shell",
          ownerSessionId,
        );

        if (job) {
          const outputSoFar = presentBashOutput(stdout, {
            maxChars,
            maxLines,
            parallelCount,
          });
          reportOutcome(context, "background");
          resolve(
            `Command moved to background. Job ID: ${job.id}\nOutput so far:\n${outputSoFar}\nUse CheckBackgroundJob("${job.id}") to check status.`,
          );
        } else {
          reportOutcome(context, "background");
          resolve(
            `Failed to move to background (job limit reached). Command continues in foreground.\nOutput so far: ${presentBashOutput(
              stdout,
              { maxChars, maxLines, parallelCount },
            )}`,
          );
        }
      };

      backgroundSignalManager.on("backgroundRequested", moveToBackground);

      const resetTimeout = () => {
        clearTimeout(timeoutId);
        timeoutId = setTimeout(() => {
          if (isResolved) return;
          isResolved = true;
          terminate();
          let output = stdout + (stderr ? `\nStderr: ${stderr}` : "");
          output += `\n\n[Command timed out after ${TIMEOUT_MS / 1000} seconds of no output. Next step: re-run with a larger timeout (max 600), or with run_in_background=true and poll CheckBackgroundJob.]`;
          reportOutcome(context, "timeout");

          resolve(
            presentBashOutput(output, { maxChars, maxLines, parallelCount }),
          );
        }, TIMEOUT_MS);
      };

      const showCurrentOutput = () => {
        if (!context?.toolCallId) return;
        try {
          const currentOutput = stdout + (stderr ? `\nStderr: ${stderr}` : "");
          engineServices().chatHistory.addToolResult(
            context.toolCallId,
            currentOutput,
            "calling",
          );
        } catch {
          // Ignore errors during streaming updates
        }
      };

      // The run's deadline reaches the command through the abort signal. Without
      // this the shell keeps running to TIMEOUT_MS after the loop has already
      // given up, and nothing reads the result; stopping here also frees the
      // child before the tool returns, so the turn can end promptly.
      const stopOnAbort = () => {
        if (isResolved) return;
        isResolved = true;
        clearTimeout(timeoutId);
        backgroundSignalManager.off("backgroundRequested", moveToBackground);
        terminate();
        let output = stdout + (stderr ? `\nStderr: ${stderr}` : "");
        output += "\n\n[Command stopped: the run reached its time limit.]";
        reportOutcome(context, "aborted");
        resolve(
          presentBashOutput(output, { maxChars, maxLines, parallelCount }),
        );
      };
      if (context?.signal?.aborted) {
        stopOnAbort();
      } else {
        context?.signal?.addEventListener("abort", stopOnAbort, { once: true });
      }

      // Start the initial timeout
      resetTimeout();

      // Decoding per stream, not per chunk: a multibyte character split across
      // two reads survives only when its bytes are carried between them.
      child.stdout?.setEncoding("utf8");
      child.stderr?.setEncoding("utf8");

      const onStdout = (data: string) => {
        if (isResolved) return;
        stdout += data;
        resetTimeout();
        showCurrentOutput();
      };

      const onStderr = (data: string) => {
        if (isResolved) return;
        stderr += data;
        resetTimeout();
        showCurrentOutput();
      };

      child.stdout.on("data", onStdout);
      child.stderr.on("data", onStderr);

      child.on("close", (code) => {
        // The group id can be reused once the shell is gone, so a pending
        // escalation must not aim at whatever owns it then. This runs before
        // the resolution guard because the abort and timeout paths have
        // already resolved, and they are exactly the paths that armed it.
        if (killTimer) {
          clearTimeout(killTimer);
        }
        if (isResolved) return;
        isResolved = true;

        clearTimeout(timeoutId);

        backgroundSignalManager.removeListener(
          "backgroundRequested",
          moveToBackground,
        );

        // Only reject on non-zero exit code if there's also stderr. The
        // rejection carries stdout too: a failing test run prints its
        // failures to stdout and a summary to stderr, and dropping the
        // former left the model with the summary and no cause.
        if (code !== 0 && stderr) {
          const combined = stdout + `\nStderr: ${stderr}`;
          reject(
            `Error (exit code ${code}): the command failed.\n${presentBashOutput(
              combined,
              { maxChars, maxLines, parallelCount },
            )}\nNext step: fix the cause named in the output above, then re-run the command.`,
          );
          return;
        }

        // Track specific git operations only after successful execution
        if (code === 0) {
          if (isGitCommitCommand(command)) {
            telemetryService.recordCommitCreated();
          } else if (isPullRequestCommand(command)) {
            telemetryService.recordPullRequestCreated();
          }
        }

        let output = stdout;
        if (stderr) {
          output = `${output}\nStderr: ${stderr}`;
        }
        const presented = presentBashOutput(output, {
          maxChars,
          maxLines,
          parallelCount,
        });
        // Prefix after truncation so the exit status survives a long output.
        resolve(
          code === 0 ? presented : `Exit code ${code ?? 1}\n${presented}`,
        );
      });

      child.on("error", (error) => {
        if (killTimer) {
          clearTimeout(killTimer);
        }
        if (isResolved) return;
        isResolved = true;

        clearTimeout(timeoutId);
        backgroundSignalManager.off("backgroundRequested", moveToBackground);
        reject(
          formatToolError({
            what: "the command could not be started",
            why: error.message,
            nextStep: "check that the shell and the command exist, then retry",
          }),
        );
      });
    });

    emitBashToolEnded();

    return terminalOutput;
  },
};
