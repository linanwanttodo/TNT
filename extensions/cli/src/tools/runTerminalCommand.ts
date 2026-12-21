import { ChildProcess, spawn } from "child_process";
import fs from "fs";

import {
  evaluateTerminalCommandSecurity,
  type ToolPolicy,
} from "@tnt/terminal-security";

import { currentEngineSessionId, engineServices } from "../engine/context.js";
import { t } from "../i18n/index.js";
import { sandboxPolicyFromEnv, wrapWithSandbox } from "../sandbox/policy.js";
import { backgroundJobService } from "../services/BackgroundJobService.js";
import { telemetryService } from "../telemetry/telemetryService.js";
import {
  isGitCommitCommand,
  isPullRequestCommand,
} from "../telemetry/utils.js";
import { backgroundSignalManager } from "../utils/backgroundSignalManager.js";
import { emitBashToolEnded, emitBashToolStarted } from "../utils/cli.js";
import { rewriteCommandWithRtk } from "../utils/rtk.js";
import {
  envOrScaledOutputChars,
  parseEnvNumber,
  truncateOutputFromStart,
} from "../utils/truncateOutput.js";
import { workspaceRoot } from "../utils/workspaceScope.js";

import { getTerminalRunner } from "./terminalRunner.js";
import {
  formatToolError,
  inlineToolResultMaxChars,
  spillNote,
} from "./toolOutput.js";
import { Tool, ToolRunContext } from "./types.js";

// Output truncation defaults, tuned for a 200k window and scaled to the
// model's window at run time. 30k chars is about 7.5k tokens: every byte
// past this rides in every later request of the session.
const DEFAULT_BASH_MAX_CHARS = 30000;
const DEFAULT_BASH_MAX_LINES = 1000;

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

function getBashMaxChars(contextWindow?: number): number {
  return envOrScaledOutputChars(
    process.env.TNT_BASH_MAX_OUTPUT_CHARS,
    DEFAULT_BASH_MAX_CHARS,
    contextWindow,
  );
}

function getBashMaxLines(): number {
  return parseEnvNumber(
    process.env.TNT_BASH_MAX_OUTPUT_LINES,
    DEFAULT_BASH_MAX_LINES,
  );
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

function parallelLimitNote(
  output: string,
  parallelCount: number,
  baseMaxChars: number,
  baseMaxLines: number,
): string {
  if (parallelCount <= 1) return output;
  return (
    output +
    `\n\n(Note: output limit reduced due to ${parallelCount} parallel tool calls. ` +
    `Single-tool limit: ${baseMaxChars.toLocaleString()} characters or ${baseMaxLines.toLocaleString()} lines.)`
  );
}

/**
 * The output as the model receives it: the tail inside the inline budget,
 * and - when anything was cut - a note saying how much and where the whole
 * output was spilled. Truncating without the spill used to destroy the head
 * of a build log irretrievably; the model then re-ran the command piped
 * through head/tail to recover it, paying for the run twice.
 *
 * The inline budget is the session's 25k tool-result cap (toolOutput.ts),
 * not this tool's own 30k ceiling: past the session cap the stream layer
 * head-previews the result, which would discard exactly the tail kept here.
 * Headroom is reserved for the notes appended after the cut.
 */
export function presentBashOutput(
  output: string,
  limits: { maxChars: number; maxLines: number; parallelCount: number },
): string {
  const { maxLines, parallelCount } = limits;
  const inlineBudget = Math.max(
    500,
    Math.min(limits.maxChars, inlineToolResultMaxChars() - 800),
  );
  const truncation = truncateOutputFromStart(output, {
    maxChars: inlineBudget,
    maxLines,
  });
  if (!truncation.wasTruncated) {
    return truncation.output;
  }
  const omittedChars = Math.max(0, output.length - truncation.output.length);
  const note = spillNote({
    toolName: "Bash",
    fullContent: output,
    omittedDescription: `about ${omittedChars.toLocaleString()} of ${output.length.toLocaleString()} characters were omitted from the start; the end of the output is shown`,
  });
  return parallelLimitNote(
    `${truncation.output}\n\n${note}`,
    parallelCount,
    getBashMaxChars(),
    getBashMaxLines(),
  );
}

// Helper function to use login shell on Unix/macOS and PowerShell on Windows and available shell in WSL
// Trust model: `command` is the model/user terminal tool call, which the CLI
// is explicitly asked to execute - running it through a shell IS the product.
// The spawn is array-form around a fixed shell binary with the command as a
// single argument, so the shell sees exactly the one command and nothing else
// is concatenated around it.
function getShellCommand(command: string): { shell: string; args: string[] } {
  if (process.platform === "win32") {
    // Windows: Use PowerShell
    return {
      shell: "powershell.exe",
      args: ["-NoLogo", "-ExecutionPolicy", "Bypass", "-Command", command],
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
  const job = backgroundJobService.createJob(command, "shell", sessionId);
  if (!job) {
    return {
      success: false,
      error: "Cannot create background job: limit of 5 concurrent jobs reached",
    };
  }

  const { shell, args } = getShellCommand(command);
  const child = backgroundJobService.startJob(
    job.id,
    shell,
    args,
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
      run_in_background: {
        type: "boolean",
        description:
          "Run the command as a background job and return its job ID immediately; check on it with CheckBackgroundJob. Use for long builds, test suites and servers.",
      },
    },
  },
  readonly: false,
  isBuiltIn: true,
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
      run_in_background?: boolean;
    },
    context?: ToolRunContext,
  ): Promise<string> => {
    const { command: rawCommand, timeout, run_in_background } = args;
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
          return `Command moved to background. Job ID: ${result.backgroundJobId}\nOutput so far:\n${output}\nUse CheckBackgroundJob("${result.backgroundJobId}") to check status. The editor terminal stays open, so answer any prompt there.`;
        }
        if (result.signal) {
          output += `\n\nTerminated by signal ${result.signal}.`;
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
        }
        return output;
      } finally {
        emitBashToolEnded();
      }
    }

    emitBashToolStarted();

    const terminalOutput: string = await new Promise((resolve, reject) => {
      // Use same shell logic as core implementation
      const { shell, args } = getShellCommand(command);
      // The sandbox wraps the shell, not the command: everything the shell
      // starts inherits the mounts and namespaces.
      const sandbox = wrapWithSandbox(
        shell,
        args,
        sandboxPolicyFromEnv(),
        workspaceRoot(),
      );
      // Its own process group, so stopping the command stops what the shell
      // started instead of orphaning it. Windows has no process groups.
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

        if (timeoutId) {
          clearTimeout(timeoutId);
        }
        backgroundSignalManager.off("backgroundRequested", moveToBackground);

        // Detach stdout/stderr listeners so they don't accumulate in local
        // buffers or trigger chat history updates after the tool call resolves.
        // BackgroundJobService.createJobWithProcess attaches its own listeners.
        child.stdout.removeListener("data", onStdout);
        child.stderr.removeListener("data", onStderr);

        const job = backgroundJobService.createJobWithProcess(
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
          resolve(
            `Command moved to background. Job ID: ${job.id}\nOutput so far:\n${outputSoFar}\nUse CheckBackgroundJob("${job.id}") to check status.`,
          );
        } else {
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
        if (timeoutId) {
          clearTimeout(timeoutId);
        }
        timeoutId = setTimeout(() => {
          if (isResolved) return;
          isResolved = true;
          terminate();
          let output = stdout + (stderr ? `\nStderr: ${stderr}` : "");
          output += `\n\n[Command timed out after ${TIMEOUT_MS / 1000} seconds of no output. Next step: re-run with a larger timeout (max 600), or with run_in_background=true and poll CheckBackgroundJob.]`;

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
        if (timeoutId) {
          clearTimeout(timeoutId);
        }
        backgroundSignalManager.off("backgroundRequested", moveToBackground);
        terminate();
        let output = stdout + (stderr ? `\nStderr: ${stderr}` : "");
        output += "\n\n[Command stopped: the run reached its time limit.]";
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

        if (timeoutId) {
          clearTimeout(timeoutId);
        }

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
          output = stdout + `\nStderr: ${stderr}`;
        }

        resolve(
          presentBashOutput(output, { maxChars, maxLines, parallelCount }),
        );
      });

      child.on("error", (error) => {
        if (killTimer) {
          clearTimeout(killTimer);
        }
        if (isResolved) return;
        isResolved = true;

        if (timeoutId) {
          clearTimeout(timeoutId);
        }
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
