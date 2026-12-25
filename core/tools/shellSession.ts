/* eslint-disable max-lines */
import {
  execFileSync,
  spawn,
  type ChildProcessWithoutNullStreams,
} from "child_process";
import { randomBytes } from "crypto";
import fs from "fs";
import path from "path";

import {
  detectInteractivePrompt,
  PROMPT_DEBOUNCE_MS,
  type InteractivePrompt,
} from "./interactivePrompt.js";
import { logger } from "../util/log.js";
import { workspaceRoot } from "../util/workspaceScope.js";

import { engineServices } from "../engine/context.js";
import { sandboxPolicyFromEnv, wrapWithSandbox } from "../sandbox/policy.js";
import type { ShellTransport } from "../ssh/shellTransport.js";

import type { CommandInputOutcome } from "./commandInput.js";

const ALLOWED_SHELLS = new Set(["bash", "zsh", "sh"]);

/** How long a detached run may hold the serial chain before it gets its own shell. */
const DETACH_GRACE_MS = 1000;

export interface ShellRunOptions {
  cwd?: string;
  timeoutMs: number;
  signal?: AbortSignal;
  /** Called with the output so far when the command finishes a chunk. */
  onData?: (chunk: string) => void;
  /** Identifies this run, so only its own caller can move it to the background. */
  token?: object;
  /** Standard input fed to the command when it starts. */
  stdinData?: string;
  /**
   * Called when the running command stops at a prompt. The session writes an
   * answered value to stdin, stops the command when cancelled, and reports
   * the prompt as a result when no surface can answer it.
   */
  onInputRequest?: (
    prompt: InteractivePrompt,
    signal: AbortSignal,
  ) => Promise<CommandInputOutcome>;
}

export interface ShellRunResult {
  output: string;
  exitCode: number | null;
  cwd: string;
  timedOut: boolean;
  aborted: boolean;
  /** True when the caller's promise resolved early because the run detached. */
  detached?: boolean;
  /** True when the transport died before the command reported its status. */
  connectionLost?: boolean;
}

/**
 * Where a detached run's output and outcome go. The caller that moved the run
 * to the background owns them from then on; the shell keeps its serial chain
 * held until the command actually finishes, so the next command still waits.
 */
export interface ShellSessionConfiguration {
  initialCwd: string;
  transport: ShellTransport;
}

type ShellSessionProvider = () => ShellSessionConfiguration | undefined;

let shellSessionProvider: ShellSessionProvider | undefined;

/**
 * A host that runs its shells elsewhere (tnt ssh) installs a provider so the
 * shared session factory knows which transport to build. Unset means the local
 * shell, as before.
 */
export function setShellSessionProvider(
  provider: ShellSessionProvider | undefined,
): void {
  shellSessionProvider = provider;
}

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
  /** Debounces the prompt check after the latest output chunk. */
  promptTimer?: NodeJS.Timeout;
  /** True while a prompt answer is requested from the surface. */
  inputPending: boolean;
  /** Length of the output at the last prompt already handed to the surface. */
  promptCheckedLength: number;
  /** Cancels the surface request when the run ends for another reason. */
  inputAbort?: AbortController;
  /** Pauses and restarts the inactivity timer around a prompt request. */
  restartTimer: () => void;
  onInputRequest?: (
    prompt: InteractivePrompt,
    signal: AbortSignal,
  ) => Promise<CommandInputOutcome>;
  /** The FIFO the running command reads its stdin from. */
  stdinFd?: number;
  /** The shell that still runs a detached command after the session moved on. */
  detachedChild?: ChildProcessWithoutNullStreams;
  /** The output a detached command has accumulated since it left the session. */
  detachedBuffer?: string;
  detachedFinished?: boolean;
  /** How long a detached run may hold the serial chain before it moves to its own shell. */
  detachTimer?: NodeJS.Timeout;
}

interface StdinPipe {
  fd: number;
  path: string;
  dir: string;
}

/**
 * The shell reads its own script from its stdin, so a command that reads
 * stdin would swallow the status lines that follow it. Each command gets a
 * FIFO instead: it keeps the session's input protocol intact, and an answer
 * typed at a prompt can be written to the waiting command whenever it comes.
 */
function stdinPipeBase(root: string): string {
  try {
    const gitPath = path.join(root, ".git");
    const stat = fs.statSync(gitPath);
    if (stat.isDirectory()) return gitPath;
    if (stat.isFile()) {
      const match = /^gitdir:\s*(.+)$/m.exec(fs.readFileSync(gitPath, "utf8"));
      if (match?.[1]) {
        const dir = path.resolve(root, match[1].trim());
        if (fs.statSync(dir).isDirectory()) return dir;
      }
    }
  } catch {
    // Not a git checkout; the workspace itself works as the base.
  }
  return root;
}

function createStdinPipe(root: string): StdinPipe | undefined {
  let dir: string | undefined;
  try {
    // The FIFO lives inside the workspace (under .git when there is one): a
    // sandboxed shell mounts the workspace with its own private /tmp, so a
    // FIFO in the system temp directory is invisible to the command. Keeping
    // it under .git also keeps it out of the files the command lists.
    dir = fs.mkdtempSync(path.join(stdinPipeBase(root), "tnt-stdin-"));
    const fifo = path.join(dir, "stdin");
    execFileSync("mkfifo", [fifo], { stdio: "ignore" });
    // O_RDWR keeps the read end from waiting for a writer, so opening the
    // FIFO here and in the shell never blocks either side.
    const fd = fs.openSync(fifo, fs.constants.O_RDWR | fs.constants.O_NONBLOCK);
    return { fd, path: fifo, dir };
  } catch {
    if (dir) {
      try {
        fs.rmSync(dir, { recursive: true, force: true });
      } catch {
        // Best effort cleanup of the temporary directory.
      }
    }
    return undefined;
  }
}

function sleepSync(ms: number): void {
  Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0, ms);
}

function writePendingInput(pending: ShellPending, text: string): boolean {
  const fd = pending.stdinFd;
  if (fd === undefined) return false;
  const data = Buffer.from(text, "utf8");
  let offset = 0;
  let stalledMs = 0;
  while (offset < data.length) {
    try {
      const written = fs.writeSync(fd, data, offset, data.length - offset);
      if (written > 0) {
        offset += written;
        stalledMs = 0;
        continue;
      }
    } catch (error) {
      const code = (error as NodeJS.ErrnoException).code;
      if (code !== "EAGAIN" && code !== "EWOULDBLOCK") return false;
    }
    if (stalledMs >= 5000) return false;
    sleepSync(10);
    stalledMs += 10;
  }
  return true;
}

function quotePosix(value: string): string {
  return `'${value.replace(/'/g, `'\\''`)}'`;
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
  private readonly detached = new Set<ShellPending>();
  private cwd: string;
  private tail: Promise<void> = Promise.resolve();
  private disposed = false;
  private notice: string | undefined;
  private readonly transport?: ShellTransport;
  private everSpawned = false;
  private needsRestartNotice = false;
  readonly shell: string;

  constructor(initialCwd: string, transport?: ShellTransport) {
    this.cwd = initialCwd;
    this.transport = transport;
    this.shell = resolveShell();
    if (!transport) this.ensureChild();
  }

  get pid(): number | undefined {
    return this.child?.pid;
  }

  get alive(): boolean {
    return this.child !== null && !this.child.killed;
  }

  /** The directory the shell last reported, remote or local. */
  get currentCwd(): string {
    return this.cwd;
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
    let command: string;
    let args: string[];
    let cwd: string;
    let env: NodeJS.ProcessEnv = process.env;
    let detached = process.platform !== "win32";
    if (this.transport) {
      const spec = this.transport.spawn(this.cwd);
      command = spec.command;
      args = spec.args;
      cwd = spec.cwd;
      env = spec.env ?? process.env;
      detached = spec.detached ?? detached;
      this.notice = undefined;
    } else {
      const sandbox = wrapWithSandbox(
        this.shell,
        shellArguments(this.shell),
        sandboxPolicyFromEnv(),
        this.cwd,
      );
      this.notice = sandbox.notice;
      command = sandbox.command;
      args = sandbox.args;
      cwd = this.cwd;
    }
    if (this.everSpawned && this.transport?.kind === "ssh") {
      this.needsRestartNotice = true;
    }
    this.everSpawned = true;
    const child = spawn(command, args, {
      cwd,
      env,
      detached,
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
      // Output already written by the shell can still be queued on the pipes
      // when the exit event arrives; settle once they end, or after a short
      // grace period if something else still holds a stream open.
      const finish = (): void => {
        if (this.pending && this.child === null) {
          this.failPending(
            "The shell session exited before the command finished.",
          );
        }
      };
      const streams = [child.stdout, child.stderr].filter(
        (stream) => stream && !stream.readableEnded,
      );
      if (streams.length === 0) {
        finish();
        return;
      }
      const grace = setTimeout(finish, 50);
      grace.unref?.();
      let remaining = streams.length;
      for (const stream of streams) {
        stream.once("end", () => {
          remaining -= 1;
          if (remaining === 0) {
            clearTimeout(grace);
            finish();
          }
        });
      }
    });
    child.on("error", (error: Error) => {
      if (this.child !== child) return;
      this.child = null;
      this.failPending(error.message);
    });
    setChildRef(child, false);
    return child;
  }

  private stdinPipe?: StdinPipe;

  private ensureStdinPipe(): StdinPipe | undefined {
    this.stdinPipe ??= createStdinPipe(workspaceRoot());
    return this.stdinPipe;
  }

  private drainStdinPipe(): void {
    const fd = this.stdinPipe?.fd;
    if (fd === undefined) return;
    try {
      const scratch = Buffer.alloc(1024);
      for (;;) {
        try {
          if (fs.readSync(fd, scratch, 0, scratch.length, null) === 0) break;
        } catch (error) {
          const code = (error as NodeJS.ErrnoException).code;
          if (code === "EAGAIN" || code === "EWOULDBLOCK") break;
          break;
        }
      }
    } catch {
      // A pipe that cannot be drained is still usable for the next command.
    }
  }

  private disposeStdinPipe(): void {
    const pipe = this.stdinPipe;
    this.stdinPipe = undefined;
    if (!pipe) return;
    try {
      fs.closeSync(pipe.fd);
    } catch {
      // Already closed.
    }
    try {
      fs.rmSync(pipe.dir, { recursive: true, force: true });
    } catch {
      // Already removed.
    }
  }

  private onChunk(child: ChildProcessWithoutNullStreams, chunk: string): void {
    if (this.child !== child) return;
    const pending = this.pending;
    if (!pending) return;
    // A detached run is no longer watched for inactivity: it belongs to a
    // background job now, which keeps running until the command ends.
    if (!pending.detached && !pending.inputPending) pending.timer.refresh();
    this.buffer += chunk;
    const markerIndex = this.buffer.indexOf(`\n${pending.marker}`);
    if (markerIndex === -1) {
      this.emitOutput(
        pending,
        this.buffer.length - partialMarkerLength(this.buffer, pending.marker),
      );
      if (!pending.detached && !pending.inputPending) {
        this.schedulePromptCheck(pending);
      }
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
    let rawOutput = this.buffer.slice(0, markerIndex);
    this.buffer = "";
    const [cwd, exitCode] = meta.split("\u001f");
    if (this.needsRestartNotice && this.transport?.restartNotice) {
      rawOutput = `${this.transport.restartNotice(this.cwd)}\n${rawOutput}`;
      this.needsRestartNotice = false;
    }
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
    // A command parked on a prompt needs the surface that is answering it;
    // moving it to a background job would leave the prompt with no answer.
    if (pending.inputPending) return false;
    if (token !== undefined && pending.token !== token) return false;
    return !this.buffer.includes(`\n${pending.marker}`);
  }

  /** Whether this token's command is the one the session is running now. */
  ownsPending(token?: object): boolean {
    const pending = this.pending;
    if (!pending) return false;
    return token === undefined || pending.token === token;
  }

  /**
   * Move the pending run out of the foreground: the caller's promise resolves
   * at once with a detached result, while the command keeps running and its
   * output and real completion go to the handlers. The detached command keeps
   * the shell it started in, and the session spawns a fresh shell for the next
   * command, so a long-running background command never blocks later calls.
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
    this.clearPendingInput(pending);
    const outputSoFar = this.buffer;
    pending.detached = true;
    pending.detachedAppended = outputSoFar.length;
    pending.onDetachedOutput = handlers.onOutput;
    pending.onDetachedFinish = handlers.onFinish;
    clearTimeout(pending.timer);
    pending.cleanup();
    pending.detachTimer = setTimeout(
      () => this.evictDetached(pending),
      DETACH_GRACE_MS,
    );
    pending.detachTimer.unref?.();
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
   * Move a detached run that outlived its grace onto the shell it started in
   * and let the session start over, so a command that never ends cannot hold
   * the serial chain forever.
   */
  private evictDetached(pending: ShellPending): void {
    pending.detachTimer = undefined;
    if (pending.detachedFinished || this.pending !== pending) return;
    const child = this.child;
    const buffer = this.buffer;
    this.pending = undefined;
    this.buffer = "";
    this.child = null;
    if (child) setChildRef(child, false);
    pending.detachedChild = child ?? undefined;
    pending.detachedBuffer = buffer;
    this.detached.add(pending);
    pending.release();
    if (child) this.watchDetached(child, pending);
    else
      this.finishDetached(pending, {
        output: buffer,
        cwd: this.cwd,
        exitCode: null,
        timedOut: false,
        aborted: false,
      });
  }

  /** Keep feeding a detached run's output and finish it from its own shell. */
  private watchDetached(
    child: ChildProcessWithoutNullStreams,
    pending: ShellPending,
  ): void {
    let buffer = pending.detachedBuffer ?? "";
    const onData = (chunk: string): void => {
      if (pending.detachedFinished) return;
      buffer += chunk;
      const markerIndex = buffer.indexOf(`\n${pending.marker}`);
      if (markerIndex === -1) {
        const withhold = partialMarkerLength(buffer, pending.marker);
        this.emitDetachedOutput(pending, buffer, buffer.length - withhold);
        pending.detachedBuffer = buffer;
        return;
      }
      this.emitDetachedOutput(pending, buffer, markerIndex);
      const after = buffer.slice(markerIndex + 1 + pending.marker.length);
      const newline = after.indexOf("\n");
      if (newline === -1) {
        pending.detachedBuffer = buffer;
        return;
      }
      const meta = after
        .slice(0, newline)
        .replace(/^\u001f/, "")
        .trim();
      const rawOutput = buffer.slice(0, markerIndex);
      buffer = "";
      pending.detachedBuffer = "";
      const [, exitCode] = meta.split("\u001f");
      this.finishDetached(pending, {
        output: rawOutput,
        cwd: this.cwd,
        exitCode:
          exitCode !== undefined && exitCode !== "" ? Number(exitCode) : null,
        timedOut: false,
        aborted: false,
      });
      this.killChild(child);
    };
    child.stdout.on("data", onData);
    child.stderr.on("data", onData);
    const onExit = (): void => {
      if (pending.detachedFinished) return;
      const output = buffer;
      buffer = "";
      pending.detachedBuffer = "";
      this.finishDetached(pending, {
        output: `${output}\n[Shell session exited before the background command finished.]`,
        cwd: this.cwd,
        exitCode: null,
        timedOut: false,
        aborted: false,
      });
    };
    child.once("exit", onExit);
    child.once("error", onExit);
  }

  private emitDetachedOutput(
    pending: ShellPending,
    buffer: string,
    length: number,
  ): void {
    if (pending.detachedFinished) return;
    if (length <= pending.detachedAppended) return;
    const text = buffer.slice(pending.detachedAppended, length);
    pending.detachedAppended = length;
    pending.onDetachedOutput?.(text);
  }

  private finishDetached(pending: ShellPending, result: ShellRunResult): void {
    if (pending.detachedFinished) return;
    pending.detachedFinished = true;
    this.detached.delete(pending);
    pending.onDetachedFinish?.(result);
  }

  /**
   * Stop the detached run, if this token still owns it. The command is killed
   * in its own shell; the outcome reaches the handlers like any other stopped
   * command.
   */
  stopDetached(token: object): boolean {
    const pending =
      this.pending?.token === token
        ? this.pending
        : [...this.detached].find((run) => run.token === token);
    if (!pending || !pending.detached) return false;
    pending.aborted = true;
    if (pending.detachTimer) {
      clearTimeout(pending.detachTimer);
      pending.detachTimer = undefined;
    }
    if (this.pending === pending) {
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
    const output = pending.detachedBuffer ?? "";
    this.emitDetachedOutput(pending, output, output.length);
    pending.detachedBuffer = "";
    const child = pending.detachedChild;
    if (child) this.killChild(child);
    this.finishDetached(pending, {
      output: `${output}\n\n[Command stopped: the background job was cancelled.]`,
      cwd: this.cwd,
      exitCode: null,
      timedOut: false,
      aborted: true,
    });
    return true;
  }

  private schedulePromptCheck(pending: ShellPending): void {
    if (!pending.onInputRequest) return;
    if (pending.promptTimer) clearTimeout(pending.promptTimer);
    pending.promptTimer = setTimeout(() => {
      pending.promptTimer = undefined;
      void this.handlePrompt(pending);
    }, PROMPT_DEBOUNCE_MS);
    pending.promptTimer.unref?.();
  }

  /**
   * Drop whatever the run has outstanding with the surface: a debounced check
   * and a pending answer request. Shutting the prompt's AbortController tells
   * the service to clear its state and the UI to put the composer back.
   */
  private clearPendingInput(pending: ShellPending): void {
    if (pending.promptTimer) {
      clearTimeout(pending.promptTimer);
      pending.promptTimer = undefined;
    }
    const controller = pending.inputAbort;
    pending.inputAbort = undefined;
    pending.inputPending = false;
    controller?.abort();
  }

  private async handlePrompt(pending: ShellPending): Promise<void> {
    if (
      this.pending !== pending ||
      pending.detached ||
      pending.inputPending ||
      !pending.onInputRequest
    ) {
      return;
    }
    if (this.buffer.includes(`\n${pending.marker}`)) return;
    if (this.buffer.length <= pending.promptCheckedLength) return;

    const prompt = detectInteractivePrompt(this.buffer);
    if (!prompt) return;
    pending.promptCheckedLength = this.buffer.length;
    pending.inputPending = true;
    // Waiting for a person is not the command going idle.
    clearTimeout(pending.timer);
    const controller = new AbortController();
    pending.inputAbort = controller;

    let outcome: CommandInputOutcome;
    try {
      outcome = await pending.onInputRequest(prompt, controller.signal);
    } catch {
      outcome = { status: "cancelled" };
    }

    if (this.pending !== pending || pending.detached) return;
    pending.inputPending = false;
    pending.inputAbort = undefined;

    if (outcome.status === "answered") {
      // The answer goes straight to the command's stdin: never echoed into
      // the output, the session history or a log.
      if (!this.buffer.includes(`\n${pending.marker}`)) {
        if (!writePendingInput(pending, `${outcome.value}\n`)) {
          this.write(`${outcome.value}\n`);
        }
      }
      if (this.pending !== pending) return;
      pending.restartTimer();
      // Output that arrived while the person was typing may hold a new prompt.
      if (this.buffer.length > pending.promptCheckedLength) {
        this.schedulePromptCheck(pending);
      }
      return;
    }

    const output = this.buffer;
    this.emitOutput(pending, output.length);
    this.buffer = "";
    this.kill();
    if (outcome.status === "cancelled") {
      this.settle({
        output: `${output}\n\n[Input cancelled: the command was stopped.]`,
        cwd: this.cwd,
        exitCode: null,
        timedOut: false,
        aborted: true,
      });
      return;
    }
    this.settle({
      output: `${output}\n\n[Command is waiting for input at "${prompt.prompt}", but no interactive surface can answer it. Re-run with a non-interactive flag or pass the answer in the input parameter.]`,
      cwd: this.cwd,
      exitCode: null,
      timedOut: false,
      aborted: true,
    });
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
    const lost = this.transport?.kind === "ssh";
    if (lost) this.needsRestartNotice = true;
    this.settle({
      output: lost
        ? `${output}\n[${this.transport?.lostMessage() ?? message}]`
        : `${output}\n[Shell session ended: ${message}]`,
      cwd: this.cwd,
      exitCode: null,
      timedOut: pending.timedOut,
      aborted: pending.aborted,
      connectionLost: lost || undefined,
    });
  }

  private settle(result: ShellRunResult): void {
    const pending = this.pending;
    if (!pending) return;
    this.pending = undefined;
    clearTimeout(pending.timer);
    if (pending.detachTimer) {
      clearTimeout(pending.detachTimer);
      pending.detachTimer = undefined;
    }
    this.clearPendingInput(pending);
    this.drainStdinPipe();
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
      if (this.transport?.prepare) {
        try {
          await this.transport.prepare();
        } catch (error) {
          this.kill();
          releaseTail();
          return {
            output: `[${error instanceof Error ? error.message : String(error)}]`,
            exitCode: null,
            cwd: this.cwd,
            timedOut: false,
            aborted: false,
            connectionLost: true,
          };
        }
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
    const stdinPipe = this.ensureStdinPipe();
    const wrapped = [
      `{ ${command}`,
      `} 2>&1${stdinPipe ? ` < ${quotePosix(stdinPipe.path)}` : ""}`,
      `__tnt_status=$?`,
      `printf '\\n${marker}%s\\037%s\\n' "$PWD" "$__tnt_status"`,
      "",
    ].join("\n");

    const result = await new Promise<ShellRunResult>((resolve) => {
      let timer = setTimeout(() => undefined, 0);
      clearTimeout(timer);

      const onTimeout = (): void => {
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
      };

      const restartTimer = (): void => {
        clearTimeout(timer);
        timer = setTimeout(onTimeout, options.timeoutMs);
        timer.unref();
        if (this.pending) this.pending.timer = timer;
      };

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
        inputPending: false,
        promptCheckedLength: 0,
        restartTimer,
        onInputRequest: options.onInputRequest,
        ...(stdinPipe ? { stdinFd: stdinPipe.fd } : {}),
      };
      if (stdinPipe && options.stdinData !== undefined) {
        const data = options.stdinData.endsWith("\n")
          ? options.stdinData
          : `${options.stdinData}\n`;
        writePendingInput(this.pending, data);
      }
      restartTimer();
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

  private killChild(child: ChildProcessWithoutNullStreams | null): void {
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

  kill(): void {
    const child = this.child;
    this.child = null;
    this.buffer = "";
    this.killChild(child);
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
    for (const run of [...this.detached]) {
      const detachedOutput = run.detachedBuffer ?? "";
      this.emitDetachedOutput(run, detachedOutput, detachedOutput.length);
      run.detachedBuffer = "";
      if (run.detachedChild) this.killChild(run.detachedChild);
      this.finishDetached(run, {
        output: `${detachedOutput}\n\n[Shell session closed.]`,
        cwd: this.cwd,
        exitCode: null,
        timedOut: false,
        aborted: false,
      });
    }
    this.disposeStdinPipe();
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
    const configured = shellSessionProvider?.();
    if (configured) {
      session = new ShellSession(configured.initialCwd, configured.transport);
    } else {
      session = new ShellSession(workspaceRoot());
    }
    sessions.set(key, session);
  }
  return session;
}

/** The conversation's shell session if one has been created, without creating it. */
export function peekShellSession(): ShellSession | undefined {
  return sessions.get(sessionKey());
}

export function shouldUseShellSession(): boolean {
  if (process.env.TNT_PERSISTENT_SHELL === "0") return false;
  if (shellSessionProvider?.()) return true;
  return process.platform !== "win32";
}

export function disposeShellSessions(): void {
  for (const session of sessions.values()) session.dispose();
  sessions.clear();
}

export function resetShellSessionsForTests(): void {
  disposeShellSessions();
}
