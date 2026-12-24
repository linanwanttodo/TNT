import { ChildProcess, spawn } from "node:child_process";
import net from "node:net";
import type { Readable, Writable } from "node:stream";

/**
 * The byte pipe to one debug adapter. A stdio adapter is a child process; a
 * tcp adapter listens on a loopback port it was told to use. Both expose the
 * same readable/writable pair so the client does not care which kind it is.
 */
export interface DapTransport {
  readable: Readable;
  writable: Writable;
  /** Resolves with the exit code once the adapter is gone. */
  exited: Promise<number | null>;
  isAlive(): boolean;
  stderrTail(): string;
  kill(signal?: NodeJS.Signals): void;
  dispose(): Promise<void>;
}

const STDERR_TAIL_BYTES = 2000;
const TERM_GRACE_MS = 2000;
const KILL_GRACE_MS = 1000;

function trimTail(text: string): string {
  return text.length <= STDERR_TAIL_BYTES
    ? text
    : text.slice(text.length - STDERR_TAIL_BYTES);
}

/**
 * Signals the whole process group so a debuggee started by the adapter dies
 * with it. The adapter is spawned detached, which makes it a group leader on
 * POSIX; Windows has no group signal, so taskkill walks the tree instead.
 */
export function killProcessTree(pid: number, signal: NodeJS.Signals): void {
  if (process.platform === "win32") {
    try {
      spawn("taskkill", ["/PID", String(pid), "/T", "/F"], {
        stdio: "ignore",
      });
    } catch {
      /* the process may already be gone */
    }
    return;
  }
  try {
    process.kill(-pid, signal);
  } catch {
    try {
      process.kill(pid, signal);
    } catch {
      /* the process may already be gone */
    }
  }
}

export interface SpawnAdapterOptions {
  command: string;
  args: string[];
  cwd: string;
  env?: NodeJS.ProcessEnv;
}

export function spawnAdapter(options: SpawnAdapterOptions): DapTransport {
  const env: NodeJS.ProcessEnv = {
    ...process.env,
    ...options.env,
    // A debuggee that inherits these would suspend itself on any terminal read.
    TERM: "dumb",
    NO_COLOR: "1",
  };
  const child: ChildProcess = spawn(options.command, options.args, {
    cwd: options.cwd,
    env,
    stdio: ["pipe", "pipe", "pipe"],
    detached: process.platform !== "win32",
    windowsHide: true,
  });

  let stderr = "";
  let alive = true;
  child.stderr?.on("data", (chunk: Buffer) => {
    stderr = trimTail(stderr + chunk.toString("utf8"));
  });

  const exited = new Promise<number | null>((resolve) => {
    let settled = false;
    const finish = (code: number | null) => {
      if (settled) return;
      settled = true;
      alive = false;
      resolve(code);
    };
    child.once("exit", (code) => finish(code));
    child.once("error", (error) => {
      stderr = trimTail(stderr + String(error));
      finish(null);
    });
  });

  return {
    readable: child.stdout!,
    writable: child.stdin!,
    exited,
    isAlive: () => alive && child.exitCode === null,
    stderrTail: () => stderr.trim(),
    kill: (signal = "SIGKILL") => {
      if (child.pid !== undefined) {
        killProcessTree(child.pid, signal);
      }
    },
    dispose: async () => {
      if (alive) {
        if (child.pid !== undefined) killProcessTree(child.pid, "SIGTERM");
        const graceful = await Promise.race([
          exited.then(() => true),
          delay(TERM_GRACE_MS).then(() => false),
        ]);
        if (!graceful && child.pid !== undefined) {
          killProcessTree(child.pid, "SIGKILL");
          await Promise.race([exited, delay(KILL_GRACE_MS)]);
        }
      }
      child.stdin?.destroy();
      child.stdout?.destroy();
      child.stderr?.destroy();
    },
  };
}

export interface ConnectAdapterOptions {
  host: string;
  port: number;
  timeoutMs: number;
}

export function connectAdapter(
  options: ConnectAdapterOptions,
): Promise<DapTransport> {
  return new Promise((resolve, reject) => {
    const socket = net.createConnection({
      host: options.host,
      port: options.port,
    });
    let stderr = "";
    let alive = true;
    let settled = false;

    const timer = setTimeout(() => {
      if (settled) return;
      settled = true;
      socket.destroy();
      reject(
        new Error(
          `Timed out connecting to DAP adapter at ${options.host}:${options.port} after ${options.timeoutMs}ms`,
        ),
      );
    }, options.timeoutMs);

    const exited = new Promise<number | null>((res) => {
      const finish = () => {
        alive = false;
        res(null);
      };
      socket.once("close", finish);
      socket.once("error", (error) => {
        stderr = trimTail(stderr + String(error));
        finish();
      });
    });

    socket.once("connect", () => {
      if (settled) return;
      settled = true;
      clearTimeout(timer);
      resolve({
        readable: socket,
        writable: socket,
        exited,
        isAlive: () => alive,
        stderrTail: () => stderr,
        kill: () => socket.destroy(),
        dispose: async () => {
          socket.destroy();
          await Promise.race([exited, delay(KILL_GRACE_MS)]);
        },
      });
    });

    socket.once("error", (error) => {
      if (settled) return;
      settled = true;
      clearTimeout(timer);
      reject(error);
    });
  });
}

export function delay(ms: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

/** Asks the OS for a loopback port nobody is listening on right now. */
export function reservePort(): Promise<number> {
  return new Promise((resolve, reject) => {
    const server = net.createServer();
    server.once("error", reject);
    server.listen(0, "127.0.0.1", () => {
      const address = server.address();
      const port = typeof address === "object" && address ? address.port : 0;
      server.close(() =>
        port ? resolve(port) : reject(new Error("no free port")),
      );
    });
  });
}
