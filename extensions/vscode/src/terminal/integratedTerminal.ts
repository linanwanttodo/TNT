import { spawn as spawnChildProcess } from "node:child_process";

import type {
  TerminalRunOptions,
  TerminalRunResult,
  TerminalRunner,
} from "core/terminal/runner";

export const DEFAULT_OUTPUT_LIMIT = 200_000;
export const DEFAULT_SESSION_KEY = "default";
/** Upper bound on live session terminals in one extension host. */
export const MAX_TERMINAL_SESSIONS = 8;

export interface PseudoTerminalLike {
  onDidWrite: (listener: (data: string) => void) => { dispose(): void };
  open(): void;
  close(): void;
  handleInput(data: string): void;
}

export interface TerminalLike {
  show(preserveFocus?: boolean): void;
  dispose(): void;
}

export interface TerminalUi {
  createTerminal(options: {
    name: string;
    pty: PseudoTerminalLike;
  }): TerminalLike;
}

export interface ProcessExit {
  exitCode: number | null;
  signal: string | null;
}

export interface TerminalProcess {
  onData(listener: (data: string) => void): void;
  onExit(listener: (event: ProcessExit) => void): void;
  write(data: string): void;
  kill(): void;
}

export interface ProcessOptions {
  command: string;
  args: string[];
  cwd: string;
  env: NodeJS.ProcessEnv;
}

export type StartProcess = (options: ProcessOptions) => TerminalProcess;

class DataEmitter {
  private readonly listeners = new Set<(data: string) => void>();

  readonly event = (listener: (data: string) => void): { dispose(): void } => {
    this.listeners.add(listener);
    return { dispose: () => this.listeners.delete(listener) };
  };

  fire(data: string): void {
    for (const listener of this.listeners) {
      listener(data);
    }
  }
}

function signalGroup(pid: number, signal: NodeJS.Signals): void {
  try {
    process.kill(-pid, signal);
  } catch {
    try {
      process.kill(pid, signal);
    } catch {
      // The process already exited.
    }
  }
}

/** Kills a Windows process and its children; the shell alone would orphan them. */
export function killWindowsProcessTree(pid: number): void {
  try {
    const killer = spawnChildProcess(
      "taskkill",
      ["/pid", String(pid), "/T", "/F"],
      { stdio: "ignore", windowsHide: true },
    );
    killer.on("error", () => undefined);
  } catch {
    // taskkill missing: the caller still kills the shell directly.
  }
}

export function killChildProcess(
  child: {
    pid?: number;
    exitCode: number | null;
    signalCode: NodeJS.Signals | null;
    kill(): boolean;
  },
  platform: NodeJS.Platform = process.platform,
  killTree: (pid: number) => void = killWindowsProcessTree,
): void {
  if (child.exitCode !== null || child.signalCode !== null) {
    return;
  }
  if (child.pid === undefined) {
    child.kill();
    return;
  }
  if (platform === "win32") {
    killTree(child.pid);
    child.kill();
    return;
  }
  signalGroup(child.pid, "SIGTERM");
  const killTimer = setTimeout(() => {
    if (typeof child.pid === "number") {
      signalGroup(child.pid, "SIGKILL");
    }
  }, 5_000);
  killTimer.unref();
}

export const spawnTerminalProcess: StartProcess = ({
  command,
  args,
  cwd,
  env,
}) => {
  const child = spawnChildProcess(command, args, {
    cwd,
    env,
    stdio: "pipe",
    detached: process.platform !== "win32",
    windowsHide: true,
  });
  const dataListeners: ((data: string) => void)[] = [];
  const exitListeners: ((event: ProcessExit) => void)[] = [];
  let exitEvent: ProcessExit | null = null;

  const emitData = (data: string): void => {
    for (const listener of dataListeners) {
      listener(data);
    }
  };
  const emitExit = (event: ProcessExit): void => {
    if (exitEvent) {
      return;
    }
    exitEvent = event;
    for (const listener of exitListeners) {
      listener(event);
    }
  };

  child.stdout?.on("data", (chunk: Buffer) => emitData(chunk.toString()));
  child.stderr?.on("data", (chunk: Buffer) => emitData(chunk.toString()));
  child.on("error", (error) => {
    emitData(`${error.message}\n`);
    emitExit({ exitCode: 127, signal: null });
  });
  child.on("exit", (code, signal) => emitExit({ exitCode: code, signal }));

  return {
    onData(listener) {
      dataListeners.push(listener);
    },
    onExit(listener) {
      if (exitEvent) {
        listener(exitEvent);
      } else {
        exitListeners.push(listener);
      }
    },
    write(data) {
      if (child.exitCode !== null || child.signalCode !== null) {
        return;
      }
      try {
        child.stdin?.write(data);
      } catch {
        // The child closed its input; typing has nowhere to go.
      }
    },
    kill() {
      killChildProcess(child);
    },
  };
};

/** The command line shown in the terminal before a run starts. */
export function describeCommand(options: TerminalRunOptions): string {
  for (const flag of ["-c", "-Command"]) {
    const index = options.args.indexOf(flag);
    if (index >= 0 && index + 1 < options.args.length) {
      return options.args[index + 1];
    }
  }
  return [options.shell, ...options.args].join(" ");
}

export interface IntegratedTerminalOptions {
  ui: TerminalUi;
  /** Workspace directory for a session terminal not yet bound to a run. */
  cwd: string | (() => string);
  startProcess?: StartProcess;
  outputLimit?: number;
}

interface PendingRun {
  options: TerminalRunOptions;
  signal?: AbortSignal;
  resolve: (result: TerminalRunResult) => void;
  reject: (error: Error) => void;
}

class TerminalSession {
  private readonly writeEmitter = new DataEmitter();
  private readonly terminal: TerminalLike;
  private readonly queue: PendingRun[] = [];
  private running = false;
  private process: TerminalProcess | null = null;
  private buffer = "";
  private closed = false;
  private active = false;

  constructor(
    readonly key: string,
    readonly name: string,
    private readonly options: IntegratedTerminalOptions,
    private readonly onClosed: (session: TerminalSession) => void,
  ) {
    this.terminal = options.ui.createTerminal({
      name,
      pty: {
        onDidWrite: this.writeEmitter.event,
        open: () => {},
        close: () => this.handleTerminalClosed(),
        handleInput: (data) => this.handleInput(data),
      },
    });
  }

  isClosed(): boolean {
    return this.closed;
  }

  isActive(): boolean {
    return this.active;
  }

  run(
    options: TerminalRunOptions,
    signal?: AbortSignal,
  ): Promise<TerminalRunResult> {
    return new Promise<TerminalRunResult>((resolve, reject) => {
      this.queue.push({ options, signal, resolve, reject });
      if (!this.running) {
        void this.drain();
      }
    });
  }

  private async drain(): Promise<void> {
    this.running = true;
    while (this.queue.length > 0) {
      const next = this.queue.shift()!;
      if (this.closed) {
        next.reject(new Error("the terminal was closed"));
        continue;
      }
      try {
        next.resolve(await this.execute(next.options, next.signal));
      } catch (error) {
        next.reject(error instanceof Error ? error : new Error(String(error)));
      }
    }
    this.active = false;
    this.running = false;
  }

  private execute(
    options: TerminalRunOptions,
    signal?: AbortSignal,
  ): Promise<TerminalRunResult> {
    this.active = true;
    this.terminal.show(true);
    this.append(`\r\n$ ${describeCommand(options)}\r\n`);

    if (signal?.aborted) {
      this.append("^C\r\n");
      return Promise.resolve({
        output: "",
        exitCode: null,
        signal: "SIGTERM",
        timedOut: false,
      });
    }

    const startProcess = this.options.startProcess ?? spawnTerminalProcess;
    return new Promise<TerminalRunResult>((resolve) => {
      const chunks: string[] = [];
      let settled = false;
      let timedOut = false;
      let aborted = false;
      let timeoutTimer: NodeJS.Timeout | undefined;
      let child: TerminalProcess | null = null;

      const finish = (result: TerminalRunResult): void => {
        if (settled) {
          return;
        }
        settled = true;
        this.active = false;
        if (timeoutTimer) {
          clearTimeout(timeoutTimer);
        }
        signal?.removeEventListener("abort", onAbort);
        if (this.process === child) {
          this.process = null;
        }
        resolve(result);
      };

      const onAbort = (): void => {
        aborted = true;
        child?.kill();
      };

      const armTimeout = (): void => {
        if (timeoutTimer) {
          clearTimeout(timeoutTimer);
        }
        if (!Number.isFinite(options.timeoutMs) || options.timeoutMs <= 0) {
          return;
        }
        timeoutTimer = setTimeout(() => {
          timedOut = true;
          child?.kill();
        }, options.timeoutMs);
        timeoutTimer.unref?.();
      };

      try {
        child = startProcess({
          command: options.shell,
          args: options.args,
          cwd: options.cwd,
          env: process.env,
        });
      } catch (error) {
        const message = error instanceof Error ? error.message : String(error);
        this.append(`${message}\n`);
        resolve({
          output: `${message}\n`,
          exitCode: 127,
          signal: null,
          timedOut: false,
        });
        return;
      }

      this.process = child;
      if (signal) {
        signal.addEventListener("abort", onAbort, { once: true });
      }

      child.onData((data) => {
        chunks.push(data);
        this.append(data);
        armTimeout();
      });
      child.onExit((event) => {
        const output = chunks.join("");
        if (!output.endsWith("\n") && output.length > 0) {
          this.append("\r\n");
        }
        finish({
          output,
          exitCode: event.exitCode,
          signal: aborted ? (event.signal ?? "SIGTERM") : event.signal,
          timedOut,
        });
      });
      armTimeout();
    });
  }

  private handleInput(data: string): void {
    if (this.process) {
      this.process.write(data);
    }
  }

  private handleTerminalClosed(): void {
    if (this.closed) {
      return;
    }
    this.closed = true;
    this.process?.kill();
    for (const pending of this.queue.splice(0)) {
      pending.reject(new Error("the terminal was closed"));
    }
    this.onClosed(this);
  }

  private append(data: string): void {
    if (data.length === 0) {
      return;
    }
    const text = data.replace(/\r?\n/g, "\r\n");
    this.writeEmitter.fire(text);
    this.buffer += text;
    const limit = this.options.outputLimit ?? DEFAULT_OUTPUT_LIMIT;
    if (this.buffer.length > limit) {
      this.buffer = this.buffer.slice(this.buffer.length - limit);
    }
  }

  read(): string {
    return this.buffer.replace(/\r\n/g, "\n");
  }

  sendText(text: string): boolean {
    if (!this.process) {
      return false;
    }
    const line = text.endsWith("\n") ? text : `${text}\n`;
    this.process.write(line);
    this.append(line);
    return true;
  }

  dispose(): void {
    this.closed = true;
    this.process?.kill();
    this.terminal.dispose();
  }
}

export class IntegratedTerminalRunner implements TerminalRunner {
  private readonly sessions = new Map<string, TerminalSession>();
  private lastActiveKey: string | null = null;
  private anonymousCounter = 0;

  constructor(private readonly options: IntegratedTerminalOptions) {}

  run(
    options: TerminalRunOptions,
    signal?: AbortSignal,
  ): Promise<TerminalRunResult> {
    // A run without a session id cannot be attributed to a conversation, so
    // it must not land in the shared "default" terminal of another one: give
    // every unattributed run its own terminal.
    const key =
      options.sessionId && options.sessionId.length > 0
        ? options.sessionId
        : `${DEFAULT_SESSION_KEY}-${++this.anonymousCounter}`;
    let session = this.sessions.get(key);
    if (!session || session.isClosed()) {
      session = this.createSession(key);
    }
    // Re-inserting keeps the map ordered least-recently-used first.
    this.sessions.delete(key);
    this.sessions.set(key, session);
    this.lastActiveKey = key;
    const pending = session.run(options, signal);
    pending.then(
      () => {},
      () => {},
    );
    return pending;
  }

  /** Buffered output of one session terminal, or the most recent one. */
  readOutput(sessionId?: string): string {
    const session = this.findSession(sessionId);
    return session?.read() ?? "";
  }

  /** Buffered output of every session terminal, oldest running first. */
  readAllOutput(): string {
    return [...this.sessions.values()]
      .map((session) => `$ # ${session.name}\n${session.read()}`)
      .join("\n");
  }

  /** Write into the running command of a session terminal, like typing. */
  sendText(sessionId: string | undefined, text: string): boolean {
    const session = this.findSession(sessionId);
    return session?.sendText(text) ?? false;
  }

  sessionNames(): string[] {
    return [...this.sessions.values()].map((session) => session.name);
  }

  closeSession(sessionId: string): void {
    const session = this.sessions.get(sessionId);
    if (!session) {
      return;
    }
    this.sessions.delete(sessionId);
    if (this.lastActiveKey === sessionId) {
      this.lastActiveKey = null;
    }
    session.dispose();
  }

  async dispose(): Promise<void> {
    for (const session of [...this.sessions.values()]) {
      session.dispose();
    }
    this.sessions.clear();
    this.lastActiveKey = null;
  }

  private findSession(sessionId?: string): TerminalSession | null {
    if (sessionId) {
      return this.sessions.get(sessionId) ?? null;
    }
    if (this.lastActiveKey) {
      const session = this.sessions.get(this.lastActiveKey);
      if (session) {
        return session;
      }
    }
    const all = [...this.sessions.values()];
    return all.length === 0 ? null : all[all.length - 1];
  }

  private createSession(key: string): TerminalSession {
    this.evictOldSessions();
    const cwd =
      typeof this.options.cwd === "function"
        ? this.options.cwd()
        : this.options.cwd;
    const name =
      key === DEFAULT_SESSION_KEY || key.startsWith(`${DEFAULT_SESSION_KEY}-`)
        ? "TNT"
        : `TNT (${key.length > 8 ? key.slice(0, 8) : key})`;
    const session = new TerminalSession(
      key,
      name,
      { ...this.options, cwd },
      (closed) => {
        if (this.sessions.get(closed.key) === closed) {
          this.sessions.delete(closed.key);
        }
        if (this.lastActiveKey === closed.key) {
          this.lastActiveKey = null;
        }
      },
    );
    this.sessions.set(key, session);
    return session;
  }

  private evictOldSessions(): void {
    while (this.sessions.size >= MAX_TERMINAL_SESSIONS) {
      const oldest = [...this.sessions.values()].find(
        (session) => !session.isActive(),
      );
      if (!oldest) {
        return;
      }
      this.sessions.delete(oldest.key);
      if (this.lastActiveKey === oldest.key) {
        this.lastActiveKey = null;
      }
      oldest.dispose();
    }
  }
}

let activeRunner: IntegratedTerminalRunner | null = null;

export function setActiveIntegratedTerminalRunner(
  runner: IntegratedTerminalRunner | null,
): void {
  activeRunner = runner;
}

export function getActiveIntegratedTerminalRunner(): IntegratedTerminalRunner | null {
  return activeRunner;
}
