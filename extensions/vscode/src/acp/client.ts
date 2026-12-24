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
import fs from "fs";
import path from "path";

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
/** Server-error range: the user denied an fs approval (or none could be asked). */
export const JSON_RPC_PERMISSION_DENIED = -32000;
/** The file changed on disk while an fs write approval was pending. */
export const JSON_RPC_FILE_CONFLICT = -32002;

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
  /**
   * Extra env-var name prefixes copied from the host environment (e.g.
   * ["ANTHROPIC_"] for one shipped preset). Everything else from the
   * host env is withheld; see buildAgentEnv.
   */
  envAllowlistPrefixes?: string[];
  /** Cap on buffered stdout without a newline (default 8 MiB). */
  maxStdoutBufferBytes?: number;
  /**
   * True for agents bundled with the extension (the built-in TNT kernel):
   * they are the same engine the editor already runs locally, so they keep
   * the host environment (provider keys etc.) instead of the allowlist.
   */
  inheritHostEnv?: boolean;
  /**
   * Whether the client serves `fs/read_text_file` and `fs/write_text_file`.
   * The bundled TNT kernel does its own file I/O (and keeps its own edit
   * approvals), so it is opened without the editor fs capability to avoid a
   * second approval prompt for the same write.
   */
  serveFs?: boolean;
}

interface PendingRequest {
  resolve: (value: unknown) => void;
  reject: (error: Error) => void;
  timer?: NodeJS.Timeout;
  method: string;
}

/**
 * Env vars an external agent legitimately needs from the host: PATH/home
 * resolution, temp dirs, locale, TLS trust and proxy settings. Everything
 * else in the extension host's environment (other providers' API keys,
 * tokens, CI secrets, ...) is withheld from the agent process. A kernel's
 * own configured env and per-kernel allowlist prefixes (its provider's
 * auth vars) are layered on top.
 */
const BASE_ENV_ALLOWLIST = new Set(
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
  allowlistPrefixes: string[] = [],
  inheritHostEnv = false,
): Record<string, string> {
  const prefixes = allowlistPrefixes.map((prefix) => prefix.toUpperCase());
  const env: Record<string, string> = {};
  for (const [key, value] of Object.entries(source)) {
    if (value === undefined) {
      continue;
    }
    const upper = key.toUpperCase();
    if (
      inheritHostEnv ||
      BASE_ENV_ALLOWLIST.has(upper) ||
      prefixes.some((prefix) => upper.startsWith(prefix))
    ) {
      env[key] = value;
    }
  }
  // The kernel's own configured env is explicit user intent and wins.
  for (const [key, value] of Object.entries(explicit ?? {})) {
    env[key] = value;
  }
  return env;
}

/**
 * Quotes one token for a cmd.exe command line. Tokens containing a double
 * quote or newline cannot be represented safely (cmd does not treat
 * backslash as a quote escape, so a quote could break out and let `&`
 * chain a second command); those are rejected instead of escaped badly.
 */
export function quoteWindowsToken(token: string): string {
  if (/["\r\n]/.test(token)) {
    throw new Error(
      `Cannot safely pass ${JSON.stringify(token)} to a Windows .cmd/.bat ` +
        `kernel launcher: quotes and newlines are not supported in kernel ` +
        `command/args on Windows.`,
    );
  }
  if (token !== "" && !/[\s&|<>^();,=]/.test(token)) {
    return token;
  }
  // Double trailing backslashes so the closing quote is not escaped in
  // the receiving program's CRT argument parsing.
  const escaped = token.replace(/(\\+)$/, "$1$1");
  return `"${escaped}"`;
}

export function buildWindowsCommandLine(
  command: string,
  args: string[],
): string {
  return [command, ...args].map(quoteWindowsToken).join(" ");
}

export interface SpawnPlan {
  file: string;
  args: string[];
  windowsVerbatimArguments?: boolean;
}

/**
 * Decides how to launch a kernel. On Windows, .exe/.com binaries spawn
 * directly (no shell, args stay an array); .cmd/.bat shims (npx and similar)
 * need cmd.exe, and then every token is quoted via quoteWindowsToken and
 * passed verbatim so Node does not re-escape (or fail to escape) it.
 * `shell: true` with an args array is never used: Node does not escape
 * args in that mode, so an arg containing `&` would chain commands.
 */
export function planSpawn(
  command: string,
  args: string[],
  platform: NodeJS.Platform = process.platform,
  env: NodeJS.ProcessEnv = process.env,
): SpawnPlan {
  if (platform !== "win32") {
    return { file: command, args };
  }
  const viaCmd = (resolved: string): SpawnPlan => ({
    file: env.ComSpec ?? env.COMSPEC ?? "cmd.exe",
    args: ["/d", "/s", "/c", buildWindowsCommandLine(resolved, args)],
    windowsVerbatimArguments: true,
  });
  if (/\.(exe|com)$/i.test(command)) {
    return { file: command, args };
  }
  if (/\.(cmd|bat)$/i.test(command)) {
    return viaCmd(command);
  }
  const extensions = (env.PATHEXT ?? ".EXE;.CMD;.BAT;.COM")
    .split(";")
    .filter(Boolean);
  const candidates: string[] = [];
  if (command.includes("\\") || command.includes("/")) {
    for (const ext of extensions) {
      candidates.push(command + ext);
    }
  } else {
    for (const dir of (env.PATH ?? env.Path ?? "").split(";").filter(Boolean)) {
      for (const ext of extensions) {
        candidates.push(path.join(dir, command + ext));
      }
    }
  }
  for (const candidate of candidates) {
    let isFile = false;
    try {
      isFile = fs.statSync(candidate).isFile();
    } catch {
      isFile = false;
    }
    if (!isFile) {
      continue;
    }
    return /\.(exe|com)$/i.test(candidate)
      ? { file: candidate, args }
      : viaCmd(candidate);
  }
  // Not found: go through cmd.exe so the failure surfaces as the agent
  // exiting with a recognizable error rather than a spawn ENOENT here.
  return viaCmd(command);
}

export const MAX_STDOUT_BUFFER_BYTES = 8 * 1024 * 1024;

const STDERR_TAIL_LIMIT = 4096;

export class AcpClient {
  private readonly child: ChildProcessWithoutNullStreams;
  private readonly pending = new Map<number, PendingRequest>();
  private nextId = 1;
  private stdoutBuffer = "";
  private stderrTail = "";
  private exited: { code: number | null; signal: string | null } | null = null;
  private spawnError: Error | null = null;
  private fatalError: Error | null = null;
  private disposed = false;

  constructor(private readonly options: AcpClientOptions) {
    const plan = planSpawn(options.command, options.args ?? []);
    this.child = spawn(plan.file, plan.args, {
      cwd: options.cwd,
      env: buildAgentEnv(
        process.env,
        options.env,
        options.envAllowlistPrefixes ?? [],
        options.inheritHostEnv ?? false,
      ),
      stdio: ["pipe", "pipe", "pipe"],
      shell: false,
      windowsVerbatimArguments: plan.windowsVerbatimArguments ?? false,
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
    return (
      this.exited !== null ||
      this.spawnError !== null ||
      this.fatalError !== null
    );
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
    if (this.fatalError) {
      return;
    }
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
    const cap = this.options.maxStdoutBufferBytes ?? MAX_STDOUT_BUFFER_BYTES;
    if (this.stdoutBuffer.length > cap) {
      // An agent that never terminates a line would otherwise grow this
      // buffer until the extension host runs out of memory. Fail the
      // connection and kill the process instead.
      this.stdoutBuffer = "";
      this.fatalError = new Error(
        `ACP agent "${this.options.command}" sent more than ${cap} bytes ` +
          `of stdout without a newline; closing the connection.`,
      );
      this.failAllPending(this.fatalError);
      try {
        this.child.kill("SIGKILL");
      } catch {
        // Already gone.
      }
    }
  }

  private onLine(line: string): void {
    let parsed: unknown;
    try {
      parsed = JSON.parse(line);
    } catch {
      // Some agents log to stdout despite the protocol. Keep the tail for
      // diagnostics instead of treating noise as fatal.
      this.stderrTail = (this.stderrTail + `\n[stdout] ${line}`).slice(
        -STDERR_TAIL_LIMIT,
      );
      return;
    }
    if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) {
      // Valid JSON but not a JSON-RPC object ("null", "42", ...). Reading
      // .method off null used to crash the extension host.
      this.stderrTail = (this.stderrTail + `\n[stdout] ${line}`).slice(
        -STDERR_TAIL_LIMIT,
      );
      return;
    }
    const message = parsed as Record<string, unknown>;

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
        const details =
          error.data &&
          typeof error.data === "object" &&
          typeof (error.data as { details?: unknown }).details === "string"
            ? `: ${(error.data as { details: string }).details}`
            : "";
        pending.reject(
          new AcpRpcError(
            `ACP agent returned an error for ${pending.method}: ` +
              `${error.message ?? "unknown error"}${details}` +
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
    if (this.disposed) {
      return Promise.reject(
        new Error(
          `ACP agent "${this.options.command}" connection closed; cannot send ${method}.`,
        ),
      );
    }
    if (this.fatalError) {
      return Promise.reject(this.fatalError);
    }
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
          fs:
            this.options.serveFs === false
              ? { readTextFile: false, writeTextFile: false }
              : { readTextFile: true, writeTextFile: true },
          // Terminals are not implemented; declare that honestly.
          terminal: false,
          session: {
            configOptions: { boolean: {} },
          },
        },
        clientInfo: { name: "tnt-vscode", title: "TNT", version: "0.0.7" },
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

  async loadSession(
    sessionId: string,
    cwd: string,
  ): Promise<{
    sessionId: string;
    modes?: unknown;
    configOptions?: unknown;
  }> {
    const result = await this.request<{
      modes?: unknown;
      configOptions?: unknown;
    }>("session/load", { sessionId, cwd, mcpServers: [] });
    return {
      sessionId,
      modes: result?.modes,
      configOptions: result?.configOptions,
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
