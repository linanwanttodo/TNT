import { spawn, type ChildProcessWithoutNullStreams } from "child_process";
import { randomBytes } from "crypto";
import fs from "fs";
import path from "path";

import { workspaceRoot } from "core/util/workspaceScope.js";

import { engineServices } from "../engine/context.js";
import { sandboxPolicyFromEnv, wrapWithSandbox } from "../sandbox/policy.js";
import { logger } from "../utils/logger.js";

const ALLOWED_SHELLS = new Set(["bash", "zsh", "sh"]);

export interface ShellRunOptions {
  cwd?: string;
  timeoutMs: number;
  signal?: AbortSignal;
  /** Called with the output so far when the command finishes a chunk. */
  onData?: (chunk: string) => void;
  /** Identifies this run, so only its own caller can move it to the background. */
  token?: object;
}

export interface ShellRunResult {
  output: string;
  exitCode: number | null;
  cwd: string;
  timedOut: boolean;
  aborted: boolean;
  /** True when the caller's promise resolved early because the run detached. */
  detached?: boolean;
}

/**
 * Where a detached run's output and outcome go. The caller that moved the run
 * to the background owns them from then on; the shell keeps its serial chain
 * held until the command actually finishes, so the next command still waits.
 */
export interface ShellDetachHandlers {
  /** Receives the command's output as it arrives after the detach. */
  onOutput?: (chunk: string) => void;
  /** Called once, when the detached command's marker arrives or the shell dies. */
  onFinish: (result: ShellRunResult) => void;
}

export interface ShellDetachment {
  /** The output the command had produced before it was detached. */
  outputSoFar: string;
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

interface RefCountable {
  ref?: () => void;
  unref?: () => void;
}

/**
 * A shell must not hold the process open while idle, but an in-flight command
 * must keep it alive until its result is read. The child and its pipes are
 * ref'd only while a command is pending.
 */
function setChildRef(
  child: ChildProcessWithoutNullStreams,
  ref: boolean,
): void {
  const handles = [
    child,
    child.stdin,
    child.stdout,
    child.stderr,
  ] as Array<RefCountable | null>;
  for (const handle of handles) {
    if (!handle) continue;
    if (ref) handle.ref?.();
    else handle.unref?.();
  }
}

interface ShellPending {
  marker: string;
  resolve: (result: ShellRunResult) => void;
  onData?: (chunk: string) => void;
  /** How much of the buffer has already been handed to the caller. */
  emitted: number;
  timedOut: boolean;
  aborted: boolean;
  timer: NodeJS.Timeout;
  cleanup: () => void;
  /** The caller's handle on this run; only that caller may detach it. */
  token?: object;
  /** Releases the serial chain; it runs when the command really finished. */
  release: () => void;
  detached: boolean;
  /** How much of the buffer the detached handlers have already received. */
  detachedAppended: number;
  onDetachedOutput?: (chunk: string) => void;
  onDetachedFinish?: (result: ShellRunResult) => void;
}

/**
 * The bytes at the end of the buffer that could still grow into the
 * completion marker. A chunk boundary can split the marker, so those bytes
 * are withheld until the next chunk settles the question.
 */
function partialMarkerLength(buffer: string, marker: string): number {
  const full = `\n${marker}`;
  const max = Math.min(buffer.length, full.length - 1);
  for (let length = max; length > 0; length--) {
    if (buffer.endsWith(full.slice(0, length))) return length;
  }
  return 0;
}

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
  private pending: ShellPending | undefined;
  private cwd: string;
  private tail: Promise<void> = Promise.resolve();
  private disposed = false;
  private notice: string | undefined;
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

  /**
   * Why the shell is not running under the requested sandbox, when it is not.
   * Kept apart from the child's streams: the command protocol reads its
   * result markers from stdout, so a notice written there would corrupt them.
   */
  get sandboxNotice(): string | undefined {
    return this.notice;
  }

  private ensureChild(): ChildProcessWithoutNullStreams {
    if (this.child && this.alive) return this.child;
    const sandbox = wrapWithSandbox(
      this.shell,
      shellArguments(this.shell),
      sandboxPolicyFromEnv(),
      this.cwd,
    );
    this.notice = sandbox.notice;
    const child = spawn(sandbox.command, sandbox.args, {
      cwd: this.cwd,
      env: process.env,
      detached: process.platform !== "win32",
    });
    this.child = child;
    child.stdout.setEncoding("utf8");
    child.stderr.setEncoding("utf8");
    child.stdin.on("error", (error: NodeJS.ErrnoException) => {
      if (this.child !== child) return;
      logger.warn("Could not write to the shell session", { error });
      this.failPending("Could not write to the shell session.");
      this.kill();
    });
    child.stdout.on("data", (chunk: string) => this.onChunk(child, chunk));
    child.stderr.on("data", (chunk: string) => this.onChunk(child, chunk));
    child.on("exit", () => {
      if (this.child !== child) return;
      this.child = null;
      this.failPending("The shell session exited before the command finished.");
    });
    child.on("error", (error: Error) => {
      if (this.child !== child) return;
      this.child = null;
      this.failPending(error.message);
    });
    setChildRef(child, false);
    return child;
  }

  private onChunk(child: ChildProcessWithoutNullStreams, chunk: string): void {
    if (this.child !== child) return;
    const pending = this.pending;
    if (!pending) return;
    // A detached run is no longer watched for inactivity: it belongs to a
    // background job now, which keeps running until the command ends.
    if (!pending.detached) pending.timer.refresh();
    this.buffer += chunk;
    const markerIndex = this.buffer.indexOf(`\n${pending.marker}`);
    if (markerIndex === -1) {
      this.emitOutput(
        pending,
        this.buffer.length - partialMarkerLength(this.buffer, pending.marker),
      );
      return;
    }
    this.emitOutput(pending, markerIndex);
    const after = this.buffer.slice(markerIndex + 1 + pending.marker.length);
    const newline = after.indexOf("\n");
    if (newline === -1) return;
    const meta = after
      .slice(0, newline)
      .replace(/^\u001f/, "")
      .trim();
    const rawOutput = this.buffer.slice(0, markerIndex);
    this.buffer = "";
    const [cwd, exitCode] = meta.split("\u001f");
    if (cwd) this.cwd = cwd;
    this.settle({
      output: rawOutput,
      cwd: this.cwd,
      exitCode:
        exitCode !== undefined && exitCode !== "" ? Number(exitCode) : null,
      timedOut: pending.timedOut,
      aborted: pending.aborted,
    });
  }

  /**
   * Hands the command's output to whoever is watching it.
   *
   * The completion marker is protocol rather than output, so it never
   * reaches the caller; a marker split across two chunks is held back until
   * the next chunk shows whether it was the real one. A detached run's output
   * goes to the handlers that took the run over instead.
   */
  private emitOutput(pending: ShellPending, length: number): void {
    const emitted = pending.detached
      ? pending.detachedAppended
      : pending.emitted;
    if (length <= emitted) return;
    const text = this.buffer.slice(emitted, length);
    if (pending.detached) {
      pending.detachedAppended = length;
      pending.onDetachedOutput?.(text);
      return;
    }
    pending.emitted = length;
    pending.onData?.(text);
  }

  /**
   * Whether this run can be moved out of the foreground. A run whose marker
   * has already arrived is about to settle, so moving it now would file
   * protocol bytes as its own output.
   */
  canDetach(token?: object): boolean {
    const pending = this.pending;
    if (!pending || this.disposed || pending.detached) return false;
    if (token !== undefined && pending.token !== token) return false;
    return !this.buffer.includes(`\n${pending.marker}`);
  }

  /**
   * Move the pending run out of the foreground: the caller's promise resolves
   * at once with a detached result, while the command keeps running and its
   * output and real completion go to the handlers. The serial chain stays held
   * until the marker actually arrives, so a later command cannot interleave.
   *
   * The inactivity timer and the turn's abort signal are dropped, as they are
   * on the one-shot path: the command belongs to a background job now, and the
   * end of the turn is no longer a reason to stop it.
   */
  detach(
    handlers: ShellDetachHandlers,
    token?: object,
  ): ShellDetachment | undefined {
    if (!this.canDetach(token)) return undefined;
    const pending = this.pending!;
    const outputSoFar = this.buffer;
    pending.detached = true;
    pending.detachedAppended = outputSoFar.length;
    pending.onDetachedOutput = handlers.onOutput;
    pending.onDetachedFinish = handlers.onFinish;
    clearTimeout(pending.timer);
    pending.cleanup();
    pending.resolve({
      output: outputSoFar,
      exitCode: null,
      cwd: this.cwd,
      timedOut: false,
      aborted: false,
      detached: true,
    });
    return { outputSoFar };
  }

  /**
   * Stop the detached run, if this token still owns it. The command is killed
   * with the rest of the shell and the session's next command starts a fresh
   * one; the outcome reaches the handlers like any other stopped command.
   */
  stopDetached(token: object): boolean {
    const pending = this.pending;
    if (!pending || !pending.detached || pending.token !== token) return false;
    pending.aborted = true;
    const output = this.buffer;
    this.emitOutput(pending, output.length);
    this.buffer = "";
    this.kill();
    this.settle({
      output: `${output}\n\n[Command stopped: the background job was cancelled.]`,
      cwd: this.cwd,
      exitCode: null,
      timedOut: false,
      aborted: true,
    });
    return true;
  }

  private failPending(message: string): void {
    const pending = this.pending;
    if (!pending) {
      this.buffer = "";
      return;
    }
    const output = this.buffer;
    this.emitOutput(pending, output.length);
    this.buffer = "";
    this.settle({
      output: `${output}\n[Shell session ended: ${message}]`,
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
    if (this.child) setChildRef(this.child, false);
    if (pending.detached) {
      pending.onDetachedFinish?.(result);
    } else {
      pending.resolve(result);
    }
    pending.release();
  }

  async run(
    command: string,
    options: ShellRunOptions,
  ): Promise<ShellRunResult> {
    if (options.signal?.aborted) {
      return this.abortedResult();
    }
    const previous = this.tail;
    let release!: () => void;
    this.tail = new Promise<void>((resolve) => {
      release = resolve;
    });
    let released = false;
    const releaseTail = (): void => {
      if (released) return;
      released = true;
      release();
    };
    try {
      await previous;
      if (this.disposed) {
        releaseTail();
        return this.closedResult();
      }
      if (options.signal?.aborted) {
        releaseTail();
        return this.abortedResult();
      }
      return await this.runNow(command, options, releaseTail);
    } catch (error) {
      releaseTail();
      throw error;
    }
  }

  private abortedResult(): ShellRunResult {
    return {
      output: "[Command not started: the run reached its time limit.]",
      exitCode: null,
      cwd: this.cwd,
      timedOut: false,
      aborted: true,
    };
  }

  private closedResult(): ShellRunResult {
    return {
      output: "[Shell session closed.]",
      exitCode: null,
      cwd: this.cwd,
      timedOut: false,
      aborted: false,
    };
  }

  private async runNow(
    command: string,
    options: ShellRunOptions,
    releaseTail: () => void,
  ): Promise<ShellRunResult> {
    const child = this.ensureChild();
    setChildRef(child, true);
    const marker = `__TNT_DONE_${randomBytes(12).toString("hex")}__`;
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
        const output = this.buffer;
        this.emitOutput(pending, output.length);
        this.buffer = "";
        this.kill();
        this.settle({
          output: `${output}\n\n[Command timed out after ${Math.round(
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
        const output = this.buffer;
        this.emitOutput(pending, output.length);
        this.buffer = "";
        this.kill();
        this.settle({
          output: `${output}\n\n[Command stopped: the run reached its time limit.]`,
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
        emitted: 0,
        timedOut: false,
        aborted: false,
        timer,
        cleanup: () => options.signal?.removeEventListener("abort", onAbort),
        token: options.token,
        release: releaseTail,
        detached: false,
        detachedAppended: 0,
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
      this.failPending("Could not write to the shell session.");
      this.kill();
    }
  }

  kill(): void {
    const child = this.child;
    this.child = null;
    this.buffer = "";
    if (!child) return;
    setChildRef(child, false);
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
    this.disposed = true;
    const pending = this.pending;
    const output = this.buffer;
    if (pending) this.emitOutput(pending, output.length);
    this.buffer = "";
    this.kill();
    if (pending) {
      this.settle({
        output: `${output}\n\n[Shell session closed.]`,
        cwd: this.cwd,
        exitCode: null,
        timedOut: pending.timedOut,
        aborted: pending.aborted,
      });
    }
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
