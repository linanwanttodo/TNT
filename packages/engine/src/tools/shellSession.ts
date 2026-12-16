import { spawn, type ChildProcessWithoutNullStreams } from "child_process";
import fs from "fs";
import path from "path";

import { engineServices } from "../engine/context.js";
import { sandboxPolicyFromEnv, wrapWithSandbox } from "../sandbox/policy.js";
import { workspaceRoot } from "../utils/workspaceScope.js";

import { logger } from "../utils/logger.js";

const ALLOWED_SHELLS = new Set(["bash", "zsh", "sh"]);

export interface ShellRunOptions {
  cwd?: string;
  timeoutMs: number;
  signal?: AbortSignal;
  /** Called with the output so far when the command finishes a chunk. */
  onData?: (chunk: string) => void;
}

export interface ShellRunResult {
  output: string;
  exitCode: number | null;
  cwd: string;
  timedOut: boolean;
  aborted: boolean;
}

function resolveShell(): string {
  const configured = process.env.SHELL;
  if (configured && ALLOWED_SHELLS.has(path.basename(configured))) {
    return configured;
  }
  for (const candidate of ["/bin/bash", "/bin/zsh", "/bin/sh"]) {
    if (fs.existsSync(candidate)) return candidate;
  }
  return "/bin/sh";
}

let counter = 0;

/**
 * One long-lived POSIX shell per conversation.
 *
 * A fresh `sh -lc` per command threw away `cd` and `export` between calls, so
 * the model had to repeat `cd` in every command and could not set up an
 * environment. The session keeps both, and reports its final directory with
 * the status line that ends each command.
 *
 * Windows has no equivalent shell, so callers keep the one-shot path there.
 */
export class ShellSession {
  private child: ChildProcessWithoutNullStreams | null = null;
  private buffer = "";
  private pending:
    | {
        marker: string;
        resolve: (result: ShellRunResult) => void;
        onData?: (chunk: string) => void;
        timedOut: boolean;
        aborted: boolean;
        timer: NodeJS.Timeout;
        cleanup: () => void;
      }
    | undefined;
  private cwd: string;
  readonly shell: string;

  constructor(initialCwd: string) {
    this.cwd = initialCwd;
    this.shell = resolveShell();
    this.ensureChild();
  }

  get pid(): number | undefined {
    return this.child?.pid;
  }

  get alive(): boolean {
    return this.child !== null && !this.child.killed;
  }

  private ensureChild(): ChildProcessWithoutNullStreams {
    if (this.child && this.alive) return this.child;
    const sandbox = wrapWithSandbox(
      this.shell,
      shellArguments(this.shell),
      sandboxPolicyFromEnv(),
      this.cwd,
    );
    this.child = spawn(sandbox.command, sandbox.args, {
      cwd: this.cwd,
      env: process.env,
      detached: process.platform !== "win32",
    });
    this.child.stdout.setEncoding("utf8");
    this.child.stderr.setEncoding("utf8");
    this.child.stdout.on("data", (chunk: string) => this.onChunk(chunk));
    this.child.stderr.on("data", (chunk: string) => this.onChunk(chunk));
    this.child.on("exit", () => {
      this.child = null;
      this.failPending("The shell session exited before the command finished.");
    });
    this.child.on("error", (error: Error) => {
      this.child = null;
      this.failPending(error.message);
    });
    // A shell must never keep the CLI alive on its own.
    this.child.unref();
    return this.child;
  }

  private onChunk(chunk: string): void {
    const pending = this.pending;
    if (!pending) return;
    pending.timer.refresh();
    this.buffer += chunk;
    pending.onData?.(chunk);
    const markerIndex = this.buffer.indexOf(pending.marker);
    if (markerIndex === -1) return;
    const after = this.buffer.slice(markerIndex + pending.marker.length);
    const newline = after.indexOf("\n");
    if (newline === -1) return;
    const meta = after.slice(0, newline).trim();
    const rawOutput = this.buffer.slice(0, markerIndex);
    // The protocol prints a newline before the marker; that one belongs to the
    // frame, not to the command.
    const output = rawOutput.endsWith("\n")
      ? rawOutput.slice(0, -1)
      : rawOutput;
    this.buffer = "";
    const [cwd, exitCode] = meta.split("\u001f");
    if (cwd) this.cwd = cwd;
    this.settle({
      output,
      cwd: this.cwd,
      exitCode:
        exitCode !== undefined && exitCode !== "" ? Number(exitCode) : null,
      timedOut: pending.timedOut,
      aborted: pending.aborted,
    });
  }

  private failPending(message: string): void {
    const pending = this.pending;
    if (!pending) return;
    this.settle({
      output: `${this.buffer}\n[Shell session ended: ${message}]`,
      cwd: this.cwd,
      exitCode: null,
      timedOut: pending.timedOut,
      aborted: pending.aborted,
    });
  }

  private settle(result: ShellRunResult): void {
    const pending = this.pending;
    if (!pending) return;
    this.pending = undefined;
    clearTimeout(pending.timer);
    pending.cleanup();
    pending.resolve(result);
  }

  async run(
    command: string,
    options: ShellRunOptions,
  ): Promise<ShellRunResult> {
    if (options.signal?.aborted) {
      return {
        output: "[Command not started: the run reached its time limit.]",
        exitCode: null,
        cwd: this.cwd,
        timedOut: false,
        aborted: true,
      };
    }
    if (this.pending) {
      throw new Error("Shell session is already running a command");
    }

    const child = this.ensureChild();
    const id = ++counter;
    const marker = `__TNT_DONE_${id}__`;
    const wrapped = [
      `{ ${command}`,
      `} 2>&1`,
      `__tnt_status=$?`,
      `printf '\\n${marker}%s\\037%s\\n' "$PWD" "$__tnt_status"`,
      "",
    ].join("\n");

    const result = await new Promise<ShellRunResult>((resolve) => {
      const timer = setTimeout(() => {
        const pending = this.pending;
        if (!pending) return;
        pending.timedOut = true;
        this.kill();
        this.settle({
          output: `${this.buffer}\n\n[Command timed out after ${Math.round(
            options.timeoutMs / 1000,
          )} seconds of no output]`,
          cwd: this.cwd,
          exitCode: null,
          timedOut: true,
          aborted: false,
        });
      }, options.timeoutMs);
      timer.unref();

      const onAbort = (): void => {
        const pending = this.pending;
        if (!pending) return;
        pending.aborted = true;
        this.kill();
        this.settle({
          output: `${this.buffer}\n\n[Command stopped: the run reached its time limit.]`,
          cwd: this.cwd,
          exitCode: null,
          timedOut: false,
          aborted: true,
        });
      };
      options.signal?.addEventListener("abort", onAbort, { once: true });

      this.pending = {
        marker,
        resolve,
        onData: options.onData,
        timedOut: false,
        aborted: false,
        timer,
        cleanup: () => options.signal?.removeEventListener("abort", onAbort),
      };
      this.write(wrapped);
    });

    return result;
  }

  private write(text: string): void {
    try {
      this.child?.stdin.write(text);
    } catch (error) {
      logger.warn("Could not write to the shell session", { error });
      this.kill();
    }
  }

  kill(): void {
    const child = this.child;
    this.child = null;
    if (!child) return;
    try {
      if (child.pid !== undefined && process.platform !== "win32") {
        process.kill(-child.pid, "SIGKILL");
        return;
      }
    } catch {
      // Fall through to the direct kill.
    }
    try {
      child.kill("SIGKILL");
    } catch {
      // Already gone.
    }
  }

  dispose(): void {
    this.kill();
    this.pending = undefined;
    this.buffer = "";
  }
}

function shellArguments(shell: string): string[] {
  switch (path.basename(shell)) {
    case "bash":
      return ["--noprofile", "--norc"];
    case "zsh":
      return ["-f"];
    default:
      return [];
  }
}

const sessions = new Map<string, ShellSession>();
let exitHookInstalled = false;

function sessionKey(): string {
  try {
    return engineServices().session?.promptCacheKey() ?? workspaceRoot();
  } catch {
    return workspaceRoot();
  }
}

/** The conversation's shell session, created on first use. */
export function getShellSession(): ShellSession {
  if (!exitHookInstalled) {
    exitHookInstalled = true;
    process.once("exit", () => disposeShellSessions());
  }
  const key = sessionKey();
  let session = sessions.get(key);
  if (!session) {
    session = new ShellSession(workspaceRoot());
    sessions.set(key, session);
  }
  return session;
}

export function shouldUseShellSession(): boolean {
  return (
    process.platform !== "win32" && process.env.TNT_PERSISTENT_SHELL !== "0"
  );
}

export function disposeShellSessions(): void {
  for (const session of sessions.values()) session.dispose();
  sessions.clear();
}

export function resetShellSessionsForTests(): void {
  disposeShellSessions();
}
