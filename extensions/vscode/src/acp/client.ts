/**
 * Minimal ACP client transport: spawns an external agent process and speaks
 * newline-delimited JSON-RPC 2.0 over its stdio, per the Agent Client
 * Protocol (agentclientprotocol.com).
 *
 * Capabilities are declared honestly in `initialize`: text-file read/write
 * are implemented by the host, terminals are not (`terminal: false`), and
 * boolean config options are supported (`session.configOptions.boolean`).
 */

import { spawn, type ChildProcessWithoutNullStreams } from "child_process";

import type { AcpWireContentBlock } from "core/acp/types";

/** A JSON-RPC error, either received from the agent or sent back to it. */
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
export const JSON_RPC_INTERNAL_ERROR = -32603;

export interface AcpInitializeResult {
  protocolVersion: number;
  agentInfo?: { name: string; title?: string | null; version: string } | null;
  agentCapabilities?: Record<string, unknown>;
  authMethods?: Array<{ id: string; name: string }>;
  [key: string]: unknown;
}

export interface AcpClientOptions {
  command: string;
  args?: string[];
  env?: Record<string, string>;
  cwd?: string;
  /** Agent -> client notifications (e.g. `session/update`). */
  onNotification: (method: string, params: unknown) => void;
  /**
   * Agent -> client requests (e.g. `session/request_permission`,
   * `fs/read_text_file`). Throw `AcpRpcError` to reply with that error;
   * any other throw becomes an internal error.
   */
  onRequest: (method: string, params: unknown) => Promise<unknown>;
  /** Timeout for `initialize` (npx presets may download on first run). */
  initializeTimeoutMs?: number;
  /** Default timeout for requests other than `session/prompt`. */
  requestTimeoutMs?: number;
}

interface PendingRequest {
  resolve: (value: unknown) => void;
  reject: (error: Error) => void;
  timer?: NodeJS.Timeout;
  method: string;
}

const STDERR_TAIL_LIMIT = 4096;

export class AcpClient {
  private readonly child: ChildProcessWithoutNullStreams;
  private readonly pending = new Map<number, PendingRequest>();
  private nextId = 1;
  private stdoutBuffer = "";
  private stderrTail = "";
  private exited: { code: number | null; signal: string | null } | null =
    null;
  private spawnError: Error | null = null;
  private disposed = false;

  constructor(private readonly options: AcpClientOptions) {
    this.child = spawn(options.command, options.args ?? [], {
      cwd: options.cwd,
      env: { ...process.env, ...(options.env ?? {}) },
      stdio: ["pipe", "pipe", "pipe"],
      // npx on Windows is a .cmd shim and needs a shell to launch.
      shell: process.platform === "win32",
    });

    this.child.stdout.setEncoding("utf8");
    this.child.stdout.on("data", (chunk: string) => this.onStdout(chunk));
    this.child.stderr.setEncoding("utf8");
    this.child.stderr.on("data", (chunk: string) => {
      this.stderrTail = (this.stderrTail + chunk).slice(-STDERR_TAIL_LIMIT);
    });
    this.child.on("error", (error) => {
      this.spawnError = error;
      this.failAllPending(
        new Error(
          `Failed to launch ACP agent "${options.command}": ${error.message}` +
            this.stderrSuffix(),
        ),
      );
    });
    this.child.on("exit", (code, signal) => {
      this.exited = { code, signal };
      this.failAllPending(
        new Error(
          `ACP agent "${options.command}" exited (code ${code ?? "null"}` +
            `${signal ? `, signal ${signal}` : ""}).` +
            this.stderrSuffix(),
        ),
      );
    });
    // Writing to a dead process's stdin must not crash the extension host.
    this.child.stdin.on("error", () => undefined);
  }

  get isExited(): boolean {
    return this.exited !== null || this.spawnError !== null;
  }

  private stderrSuffix(): string {
    const tail = this.stderrTail.trim();
    return tail ? `\nAgent stderr (tail):\n${tail}` : "";
  }

  private failAllPending(error: Error): void {
    for (const pending of this.pending.values()) {
      if (pending.timer) {
        clearTimeout(pending.timer);
      }
      pending.reject(error);
    }
    this.pending.clear();
  }

  private onStdout(chunk: string): void {
    this.stdoutBuffer += chunk;
    let newline = this.stdoutBuffer.indexOf("\n");
    while (newline >= 0) {
      const line = this.stdoutBuffer.slice(0, newline).trim();
      this.stdoutBuffer = this.stdoutBuffer.slice(newline + 1);
      if (line) {
        this.onLine(line);
      }
      newline = this.stdoutBuffer.indexOf("\n");
    }
  }

  private onLine(line: string): void {
    let message: Record<string, unknown>;
    try {
      message = JSON.parse(line) as Record<string, unknown>;
    } catch {
      // Some agents log to stdout despite the protocol. Keep the tail for
      // diagnostics instead of treating noise as fatal.
      this.stderrTail = (this.stderrTail + `\n[stdout] ${line}`).slice(
        -STDERR_TAIL_LIMIT,
      );
      return;
    }

    if (typeof message.method === "string") {
      if (message.id === undefined || message.id === null) {
        this.options.onNotification(message.method, message.params);
      } else {
        void this.handleReverseRequest(
          message.id as number | string,
          message.method,
          message.params,
        );
      }
      return;
    }

    if (typeof message.id === "number") {
      const pending = this.pending.get(message.id);
      if (!pending) {
        return;
      }
      this.pending.delete(message.id);
      if (pending.timer) {
        clearTimeout(pending.timer);
      }
      if (message.error && typeof message.error === "object") {
        const error = message.error as {
          code?: number;
          message?: string;
          data?: unknown;
        };
        pending.reject(
          new AcpRpcError(
            `ACP agent returned an error for ${pending.method}: ` +
              `${error.message ?? "unknown error"}` +
              this.stderrSuffix(),
            typeof error.code === "number"
              ? error.code
              : JSON_RPC_INTERNAL_ERROR,
            error.data,
          ),
        );
      } else {
        pending.resolve(message.result);
      }
    }
  }

  private async handleReverseRequest(
    id: number | string,
    method: string,
    params: unknown,
  ): Promise<void> {
    try {
      const result = await this.options.onRequest(method, params);
      this.send({ jsonrpc: "2.0", id, result: result ?? {} });
    } catch (error) {
      const rpcError =
        error instanceof AcpRpcError
          ? error
          : new AcpRpcError(
              error instanceof Error ? error.message : String(error),
              JSON_RPC_INTERNAL_ERROR,
            );
      this.send({
        jsonrpc: "2.0",
        id,
        error: {
          code: rpcError.code,
          message: rpcError.message,
          ...(rpcError.data !== undefined ? { data: rpcError.data } : {}),
        },
      });
    }
  }

  private send(message: Record<string, unknown>): void {
    if (this.disposed || this.isExited) {
      return;
    }
    this.child.stdin.write(`${JSON.stringify(message)}\n`);
  }

  request<T = unknown>(
    method: string,
    params: unknown,
    timeoutMs?: number,
  ): Promise<T> {
    if (this.spawnError) {
      return Promise.reject(
        new Error(
          `Failed to launch ACP agent "${this.options.command}": ` +
            `${this.spawnError.message}` +
            this.stderrSuffix(),
        ),
      );
    }
    if (this.exited) {
      return Promise.reject(
        new Error(
          `ACP agent "${this.options.command}" already exited (code ` +
            `${this.exited.code ?? "null"}); cannot send ${method}.` +
            this.stderrSuffix(),
        ),
      );
    }
    const id = this.nextId++;
    const effectiveTimeout =
      timeoutMs ?? this.options.requestTimeoutMs ?? 30_000;
    return new Promise<T>((resolve, reject) => {
      const timer =
        effectiveTimeout > 0
          ? setTimeout(() => {
              this.pending.delete(id);
              reject(
                new Error(
                  `ACP request ${method} timed out after ` +
                    `${effectiveTimeout}ms.` +
                    this.stderrSuffix(),
                ),
              );
            }, effectiveTimeout)
          : undefined;
      this.pending.set(id, {
        resolve: resolve as (value: unknown) => void,
        reject,
        timer,
        method,
      });
      this.send({ jsonrpc: "2.0", id, method, params });
    });
  }

  notify(method: string, params: unknown): void {
    this.send({ jsonrpc: "2.0", method, params });
  }

  async initialize(): Promise<AcpInitializeResult> {
    const result = await this.request<AcpInitializeResult>(
      "initialize",
      {
        protocolVersion: 1,
        clientCapabilities: {
          fs: { readTextFile: true, writeTextFile: true },
          // Terminals are not implemented; declare that honestly.
          terminal: false,
          session: {
            configOptions: { boolean: {} },
          },
        },
        clientInfo: { name: "tnt-vscode", title: "TNT", version: "0.0.5" },
      },
      this.options.initializeTimeoutMs ?? 120_000,
    );
    if (!result || typeof result.protocolVersion !== "number") {
      throw new Error(
        "ACP agent returned a malformed initialize result." +
          this.stderrSuffix(),
      );
    }
    if (result.protocolVersion !== 1) {
      throw new Error(
        `ACP agent negotiated protocol version ${result.protocolVersion}; ` +
          `TNT speaks version 1.`,
      );
    }
    return result;
  }

  async newSession(cwd: string): Promise<{
    sessionId: string;
    modes?: unknown;
    configOptions?: unknown;
  }> {
    const result = await this.request<{
      sessionId?: unknown;
      modes?: unknown;
      configOptions?: unknown;
    }>("session/new", { cwd, mcpServers: [] });
    if (!result || typeof result.sessionId !== "string") {
      throw new Error(
        "ACP agent returned a malformed session/new result." +
          this.stderrSuffix(),
      );
    }
    return {
      sessionId: result.sessionId,
      modes: result.modes,
      configOptions: result.configOptions,
    };
  }

  /** No timeout: a turn may legitimately run for a long time. */
  prompt(
    sessionId: string,
    prompt: AcpWireContentBlock[],
  ): Promise<{ stopReason: string }> {
    return this.request<{ stopReason: string }>(
      "session/prompt",
      { sessionId, prompt },
      0,
    );
  }

  cancel(sessionId: string): void {
    this.notify("session/cancel", { sessionId });
  }

  setConfigOption(
    sessionId: string,
    configId: string,
    value: string | boolean,
  ): Promise<{ configOptions: unknown }> {
    // Boolean options carry an explicit type tag on the wire.
    const params =
      typeof value === "boolean"
        ? { sessionId, configId, type: "boolean", value }
        : { sessionId, configId, value };
    return this.request("session/set_config_option", params);
  }

  setMode(sessionId: string, modeId: string): Promise<unknown> {
    return this.request("session/set_mode", { sessionId, modeId });
  }

  dispose(): void {
    if (this.disposed) {
      return;
    }
    this.disposed = true;
    this.failAllPending(
      new Error(`ACP agent "${this.options.command}" connection closed.`),
    );
    try {
      this.child.stdin.end();
    } catch {
      // Already closed.
    }
    if (!this.isExited) {
      this.child.kill();
      const forceKill = setTimeout(() => {
        if (!this.exited) {
          this.child.kill("SIGKILL");
        }
      }, 2_000);
      forceKill.unref?.();
    }
  }
}
