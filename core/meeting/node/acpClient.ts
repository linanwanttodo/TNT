/**
 * Minimal client for the Agent Client Protocol: newline-delimited
 * JSON-RPC 2.0 over an external agent process's stdio.
 *
 * Capabilities are declared honestly: text-file read/write are served by
 * the host (scope-gated by the caller), terminals are not offered.
 * The host environment is not handed over wholesale; only variables an
 * agent legitimately needs plus the kernel's own configured env pass.
 */

import { spawn, type ChildProcessWithoutNullStreams } from "child_process";

export class AcpRpcError extends Error {
  constructor(
    message: string,
    readonly code: number,
    readonly data?: unknown,
  ) {
    super(message);
    this.name = "AcpRpcError";
  }
}

export const JSON_RPC_METHOD_NOT_FOUND = -32601;
export const JSON_RPC_INVALID_PARAMS = -32602;
export const JSON_RPC_PERMISSION_DENIED = -32000;

const ENV_ALLOWLIST = new Set(
  [
    "PATH",
    "HOME",
    "USERPROFILE",
    "APPDATA",
    "LOCALAPPDATA",
    "PROGRAMDATA",
    "SYSTEMROOT",
    "WINDIR",
    "COMSPEC",
    "PATHEXT",
    "TEMP",
    "TMP",
    "TMPDIR",
    "LANG",
    "LC_ALL",
    "LC_CTYPE",
    "TERM",
    "SHELL",
    "USER",
    "LOGNAME",
    "USERNAME",
    "HOSTNAME",
    "TZ",
    "XDG_CONFIG_HOME",
    "XDG_DATA_HOME",
    "XDG_CACHE_HOME",
    "XDG_STATE_HOME",
    "NODE_EXTRA_CA_CERTS",
    "SSL_CERT_FILE",
    "SSL_CERT_DIR",
    "HTTP_PROXY",
    "HTTPS_PROXY",
    "NO_PROXY",
  ].map((name) => name.toUpperCase()),
);

export function buildAgentEnv(
  source: NodeJS.ProcessEnv,
  explicit: Record<string, string> | undefined,
): Record<string, string> {
  const env: Record<string, string> = {};
  for (const [key, value] of Object.entries(source)) {
    if (value !== undefined && ENV_ALLOWLIST.has(key.toUpperCase())) {
      env[key] = value;
    }
  }
  // The kernel's own configured env is explicit user intent and wins.
  for (const [key, value] of Object.entries(explicit ?? {})) env[key] = value;
  return env;
}

export interface AcpClientOptions {
  command: string;
  args?: string[];
  env?: Record<string, string>;
  cwd: string;
  onNotification: (method: string, params: unknown) => void;
  /** Agent -> client requests. Throw AcpRpcError to reply with that error. */
  onRequest: (method: string, params: unknown) => Promise<unknown>;
  initializeTimeoutMs?: number;
  requestTimeoutMs?: number;
}

interface Pending {
  resolve: (value: unknown) => void;
  reject: (error: Error) => void;
  timer?: NodeJS.Timeout;
  method: string;
}

const MAX_STDOUT_BUFFER = 8 * 1024 * 1024;

export class AcpClient {
  private child: ChildProcessWithoutNullStreams | undefined;
  private nextId = 1;
  private readonly pending = new Map<number, Pending>();
  private buffer = "";
  private stderrTail = "";
  private exited:
    { code: number | null; signal: NodeJS.Signals | null } | undefined;
  private spawnError: Error | undefined;

  constructor(private readonly options: AcpClientOptions) {}

  get isRunning(): boolean {
    return !!this.child && !this.exited && !this.spawnError;
  }

  /** Start the agent process and run the initialize handshake. */
  async connect(): Promise<Record<string, unknown>> {
    if (this.child) throw new Error("ACP client already connected.");
    const { command, args = [], cwd } = this.options;
    if (process.platform === "win32" && /\.(cmd|bat)$/i.test(command)) {
      // Spawning batch shims safely needs cmd.exe quoting rules this
      // client does not implement; fail loudly instead of risking
      // argument injection through a shell.
      throw new Error(
        `Kernel command "${command}" is a Windows batch shim, which meeting members do not launch. Point the kernel at the real executable.`,
      );
    }
    const child = spawn(command, args, {
      cwd,
      env: buildAgentEnv(process.env, this.options.env),
      stdio: ["pipe", "pipe", "pipe"],
    });
    this.child = child;
    child.on("error", (error) => {
      this.spawnError = error;
      this.failAllPending(new Error(this.describeExit()));
    });
    child.on("exit", (code, signal) => {
      this.exited = { code, signal };
      this.failAllPending(new Error(this.describeExit()));
    });
    child.stderr.on("data", (chunk: Buffer) => {
      this.stderrTail = (this.stderrTail + chunk.toString()).slice(-4096);
    });
    child.stdout.on("data", (chunk: Buffer) => this.onStdout(chunk));
    child.stdin.on("error", () => {
      // Broken pipe surfaces through exit/error; swallow here.
    });

    const result = await this.request(
      "initialize",
      {
        protocolVersion: 1,
        clientInfo: { name: "tnt-meeting", version: "1" },
        clientCapabilities: {
          fs: { readTextFile: true, writeTextFile: true },
          terminal: false,
        },
      },
      this.options.initializeTimeoutMs ?? 120_000,
    );
    return (result ?? {}) as Record<string, unknown>;
  }

  private describeExit(): string {
    const { command } = this.options;
    if (this.spawnError) {
      return `Agent kernel "${command}" could not start: ${this.spawnError.message}`;
    }
    const tail = this.stderrTail.trim();
    return (
      `Agent kernel "${command}" exited (code ${this.exited?.code ?? "?"}` +
      `${this.exited?.signal ? `, signal ${this.exited.signal}` : ""})` +
      (tail ? `: ${tail.split("\n").slice(-3).join(" | ")}` : ".")
    );
  }

  private onStdout(chunk: Buffer): void {
    this.buffer += chunk.toString();
    if (this.buffer.length > MAX_STDOUT_BUFFER) {
      this.failAllPending(
        new Error(
          "Agent kernel sent an oversized message without a newline; closing.",
        ),
      );
      this.dispose();
      return;
    }
    let newline: number;
    while ((newline = this.buffer.indexOf("\n")) >= 0) {
      const line = this.buffer.slice(0, newline).trim();
      this.buffer = this.buffer.slice(newline + 1);
      if (line) this.onLine(line);
    }
  }

  private onLine(line: string): void {
    let message: Record<string, unknown>;
    try {
      message = JSON.parse(line) as Record<string, unknown>;
    } catch {
      // Non-JSON on stdout is agent noise, not protocol; ignore the line.
      return;
    }
    const { id, method, params, result, error } = message as {
      id?: number | string;
      method?: string;
      params?: unknown;
      result?: unknown;
      error?: { code?: number; message?: string; data?: unknown };
    };
    if (method && id !== undefined) {
      void this.options
        .onRequest(method, params)
        .then((value) =>
          this.send({ jsonrpc: "2.0", id, result: value ?? null }),
        )
        .catch((requestError: unknown) => {
          const rpc =
            requestError instanceof AcpRpcError
              ? requestError
              : new AcpRpcError(
                  requestError instanceof Error
                    ? requestError.message
                    : String(requestError),
                  -32603,
                );
          this.send({
            jsonrpc: "2.0",
            id,
            error: { code: rpc.code, message: rpc.message, data: rpc.data },
          });
        });
      return;
    }
    if (method) {
      this.options.onNotification(method, params);
      return;
    }
    if (typeof id === "number") {
      const pending = this.pending.get(id);
      if (!pending) return;
      this.pending.delete(id);
      if (pending.timer) clearTimeout(pending.timer);
      if (error) {
        pending.reject(
          new AcpRpcError(
            error.message ?? "Agent returned an error.",
            error.code ?? -32603,
            error.data,
          ),
        );
      } else {
        pending.resolve(result);
      }
    }
  }

  private send(message: Record<string, unknown>): void {
    if (!this.child || this.exited) return;
    this.child.stdin.write(`${JSON.stringify(message)}\n`);
  }

  request(
    method: string,
    params: unknown,
    timeoutMs?: number,
  ): Promise<unknown> {
    if (!this.child)
      return Promise.reject(new Error("ACP client is not connected."));
    if (this.exited || this.spawnError) {
      return Promise.reject(new Error(this.describeExit()));
    }
    const id = this.nextId++;
    const timeout = timeoutMs ?? this.options.requestTimeoutMs ?? 60_000;
    return new Promise((resolve, reject) => {
      const timer =
        timeout > 0
          ? setTimeout(() => {
              this.pending.delete(id);
              reject(
                new Error(
                  `Agent kernel did not answer ${method} within ${timeout}ms.`,
                ),
              );
            }, timeout)
          : undefined;
      this.pending.set(id, { resolve, reject, timer, method });
      this.send({ jsonrpc: "2.0", id, method, params });
    });
  }

  notify(method: string, params: unknown): void {
    this.send({ jsonrpc: "2.0", method, params });
  }

  private failAllPending(error: Error): void {
    for (const pending of this.pending.values()) {
      if (pending.timer) clearTimeout(pending.timer);
      pending.reject(error);
    }
    this.pending.clear();
  }

  /** Terminate the agent process (SIGTERM, then SIGKILL after a grace). */
  dispose(): void {
    const child = this.child;
    if (!child || this.exited) return;
    child.kill("SIGTERM");
    const killer = setTimeout(() => {
      if (!this.exited) child.kill("SIGKILL");
    }, 3000);
    killer.unref?.();
    this.failAllPending(new Error("Agent kernel connection closed."));
  }
}
