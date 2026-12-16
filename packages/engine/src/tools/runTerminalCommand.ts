import { ChildProcess, spawn } from "child_process";
import fs from "fs";

import {
  evaluateTerminalCommandSecurity,
  type ToolPolicy,
} from "@tnt/terminal-security";

import { engineServices } from "../engine/context.js";
import { t } from "../i18n/index.js";
import { sandboxPolicyFromEnv, wrapWithSandbox } from "../sandbox/policy.js";
import { jobManager } from "../services/JobManager.js";
import { telemetryService } from "../telemetry/telemetryService.js";
import {
  isGitCommitCommand,
  isPullRequestCommand,
} from "../telemetry/utils.js";
import { backgroundSignalManager } from "../utils/backgroundSignalManager.js";
import { emitBashToolEnded, emitBashToolStarted } from "../utils/cli.js";
import {
  parseEnvNumber,
  truncateOutputFromStart,
} from "../utils/truncateOutput.js";
import { workspaceRoot } from "../utils/workspaceScope.js";

import { getShellSession, shouldUseShellSession } from "./shellSession.js";
import { getTerminalRunner } from "./terminalRunner.js";
import { Tool, ToolRunContext } from "./types.js";

// Output truncation defaults. 30k chars ≈ 7.5k tokens: every byte past this
// rides in every later request of the session, so the cap is deliberately
// tighter than the reference clients' bash limit (Claude Code uses 30k too).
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

function getBashMaxChars(): number {
  return parseEnvNumber(
    process.env.TNT_BASH_MAX_OUTPUT_CHARS,
    DEFAULT_BASH_MAX_CHARS,
  );
}

function getBashMaxLines(): number {
  return parseEnvNumber(
    process.env.TNT_BASH_MAX_OUTPUT_LINES,
    DEFAULT_BASH_MAX_LINES,
  );
}

function resolveBashTimeoutMs(timeout?: number): number {
  // The spec's shell-mode timeout: 180 seconds of no output by default,
  // capped at ten minutes when the call supplies one.
  let TIMEOUT_MS = 180000;
  if (timeout !== undefined) {
    const cappedTimeout = Math.min(timeout, 600);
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

export function runCommandInBackground(command: string): {
  success: boolean;
  jobId?: string;
  error?: string;
} {
  const job = jobManager.createJob(command);
  if (!job) {
    return {
      success: false,
      error: "Cannot create background job: limit of 5 concurrent jobs reached",
    };
  }

  const { shell, args } = getShellCommand(command);
  const child = jobManager.startJob(job.id, shell, args);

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
          "Optional timeout in seconds (max 600). Use this parameter for commands that take longer than the default 180 second timeout.",
      },
      fresh: {
        type: "boolean",
        description:
          "Run in a one-shot shell instead of the conversation's persistent shell. The persistent shell keeps cwd and exported variables between commands; use this only when a command must not affect that state.",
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
      throw new Error(t("tools.commandArgRequired"));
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
    {
      command,
      timeout,
      fresh,
    }: {
      command: string;
      timeout?: number;
      fresh?: boolean;
    },
    context?: ToolRunContext,
  ): Promise<string> => {
    // Divide limits by parallel tool call count to avoid context overflow
    const parallelCount = context?.parallelToolCallCount ?? 1;
    const baseMaxChars = getBashMaxChars();
    const baseMaxLines = getBashMaxLines();
    const maxChars = Math.floor(baseMaxChars / parallelCount);
    const maxLines = Math.floor(baseMaxLines / parallelCount);

    if (context?.signal?.aborted) {
      return "[Command not started: the run reached its time limit.]";
    }
    // The editor runner accepts the run's signal; a client that owns the
    // process may ignore it, in which case its own timeout still applies.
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
        const truncation = truncateOutputFromStart(result.output, {
          maxChars,
          maxLines,
        });
        let output = truncation.wasTruncated
          ? parallelLimitNote(
              truncation.output,
              parallelCount,
              baseMaxChars,
              baseMaxLines,
            )
          : truncation.output;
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
          output += `\n\nCommand timed out after ${Math.round(
            timeoutMs / 1000,
          )} seconds.`;
        }
        return output;
      } finally {
        emitBashToolEnded();
      }
    }

    // The conversation's shell keeps cwd and exported variables between calls.
    // `fresh` and Windows keep the one-shot path below.
    if (!fresh && shouldUseShellSession()) {
      emitBashToolStarted();
      try {
        const result = await getShellSession().run(command, {
          timeoutMs: resolveBashTimeoutMs(timeout),
          signal: context?.signal,
        });
        const truncation = truncateOutputFromStart(result.output, {
          maxChars,
          maxLines,
        });
        let output = truncation.wasTruncated
          ? parallelLimitNote(
              truncation.output,
              parallelCount,
              baseMaxChars,
              baseMaxLines,
            )
          : truncation.output;
        if (
          result.exitCode !== undefined &&
          result.exitCode !== null &&
          result.exitCode !== 0
        ) {
          output = `Exit code ${result.exitCode}\n${output}`;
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

      /**
       * Appends a note about reduced limits when parallel tool calls are in effect.
       */
      const appendParallelLimitNote = (output: string): string =>
        parallelLimitNote(output, parallelCount, baseMaxChars, baseMaxLines);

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

        const job = jobManager.createJobWithProcess(
          command,
          child as ChildProcess,
          stdout,
        );

        if (job) {
          const truncationResult = truncateOutputFromStart(stdout, {
            maxChars,
            maxLines,
          });
          const outputSoFar = truncationResult.wasTruncated
            ? appendParallelLimitNote(truncationResult.output)
            : truncationResult.output;
          resolve(
            `Command moved to background. Job ID: ${job.id}\nOutput so far:\n${outputSoFar}\nUse CheckBackgroundJob("${job.id}") to check status.`,
          );
        } else {
          resolve(
            `Failed to move to background (job limit reached). Command continues in foreground.\nOutput so far: ${stdout}`,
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
          output += `\n\n[Command timed out after ${TIMEOUT_MS / 1000} seconds of no output]`;

          const truncationResult = truncateOutputFromStart(output, {
            maxChars,
            maxLines,
          });
          const finalOutput = truncationResult.wasTruncated
            ? appendParallelLimitNote(truncationResult.output)
            : truncationResult.output;
          resolve(finalOutput);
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
        const truncationResult = truncateOutputFromStart(output, {
          maxChars,
          maxLines,
        });
        resolve(
          truncationResult.wasTruncated
            ? appendParallelLimitNote(truncationResult.output)
            : truncationResult.output,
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

        // Only reject on non-zero exit code if there's also stderr
        if (code !== 0 && stderr) {
          reject(`Error (exit code ${code}): ${stderr}`);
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

        const truncationResult = truncateOutputFromStart(output, {
          maxChars,
          maxLines,
        });
        const finalOutput = truncationResult.wasTruncated
          ? appendParallelLimitNote(truncationResult.output)
          : truncationResult.output;
        resolve(finalOutput);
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
        reject(`Error: ${error.message}`);
      });
    });

    emitBashToolEnded();

    return terminalOutput;
  },
};
