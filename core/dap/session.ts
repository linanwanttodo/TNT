import * as path from "node:path";

import {
  getAvailableAdapterNames,
  ResolvedDapAdapter,
  selectAttachAdapter,
  selectLaunchAdapter,
} from "./adapters";
import { DapClient } from "./client";
import {
  connectAdapter,
  delay,
  reservePort,
  spawnAdapter,
  type DapTransport,
} from "./transport";
import { workspaceRoot } from "../util/workspaceScope";
import type {
  DapBreakpoint,
  DapCapabilities,
  DapEvaluateResponse,
  DapExitedEventBody,
  DapOutputEventBody,
  DapScope,
  DapStackFrame,
  DapStoppedEventBody,
  DapThread,
  DapVariable,
  DebugBreakpoint,
  DebugRunOutcome,
  DebugLocation,
  DebugSessionStatus,
  DebugSessionSummary,
} from "./types";

const START_TIMEOUT_MS = 30_000;
const CONTINUE_TIMEOUT_MS = 30_000;
const INITIALIZED_EVENT_TIMEOUT_MS = 5_000;
const INITIAL_STOP_GRACE_MS = 300;
const IDLE_TIMEOUT_MS = 10 * 60_000;
const CLEANUP_INTERVAL_MS = 30_000;
const TCP_CONNECT_TIMEOUT_MS = 10_000;
const MAX_OUTPUT_BYTES = 200_000;
const MAX_VARIABLE_CHILDREN = 200;

export interface LaunchOptions {
  program: string;
  args?: string[];
  cwd: string;
  adapter?: string;
  stopOnEntry?: boolean;
  timeoutMs?: number;
  signal?: AbortSignal;
}

export interface AttachOptions {
  cwd: string;
  adapter?: string;
  pid?: number;
  port?: number;
  host?: string;
  timeoutMs?: number;
  signal?: AbortSignal;
}

export interface DebugVariableNode {
  name: string;
  value: string;
  type?: string;
  reference: number;
  children?: DebugVariableNode[];
}

export interface StepRequestOptions {
  timeoutMs?: number;
  signal?: AbortSignal;
}

interface StopWaiter {
  resolve: (outcome: { state: "stopped" | "exited" | "terminated" }) => void;
}

interface DebugSession {
  id: string;
  adapter: ResolvedDapAdapter;
  client: DapClient;
  cwd: string;
  program?: string;
  status: DebugSessionStatus;
  stopReason?: string;
  location?: DebugLocation;
  exitCode?: number;
  threadId: number;
  capabilities: DapCapabilities;
  breakpoints: Map<string, DebugBreakpoint[]>;
  output: string;
  outputTruncated: boolean;
  launchedAt: number;
  lastUsedAt: number;
  waiters: Set<StopWaiter>;
}

function resolveProgram(program: string, cwd: string): string {
  return path.isAbsolute(program) ? program : path.resolve(cwd, program);
}

function appendOutput(session: DebugSession, text: string): void {
  if (!text) return;
  session.output += text;
  const overflow = Buffer.byteLength(session.output, "utf8") - MAX_OUTPUT_BYTES;
  if (overflow > 0) {
    const buffer = Buffer.from(session.output, "utf8");
    session.output = buffer
      .subarray(Math.max(0, buffer.length - MAX_OUTPUT_BYTES))
      .toString("utf8");
    session.outputTruncated = true;
  }
}

function summarize(session: DebugSession): DebugSessionSummary {
  const breakpoints: DebugBreakpoint[] = [];
  for (const entries of session.breakpoints.values()) {
    breakpoints.push(...entries);
  }
  return {
    id: session.id,
    adapter: session.adapter.name,
    status: session.status,
    cwd: session.cwd,
    ...(session.program ? { program: session.program } : {}),
    ...(session.stopReason ? { stopReason: session.stopReason } : {}),
    ...(session.location ? { location: session.location } : {}),
    ...(session.exitCode !== undefined ? { exitCode: session.exitCode } : {}),
    breakpoints: breakpoints.sort((a, b) =>
      a.file === b.file ? a.line - b.line : a.file.localeCompare(b.file),
    ),
    startedAt: session.launchedAt,
    outputBytes: Buffer.byteLength(session.output, "utf8"),
  };
}

/**
 * A tcp-mode client speaks over the socket while the adapter process stays the
 * thing to supervise: stderr, liveness and termination all come from the
 * process, and disposing the client kills the process and the debuggee with
 * it instead of only closing the socket.
 */
function withAdapterProcess(
  socket: DapTransport,
  process: DapTransport,
): DapTransport {
  return {
    readable: socket.readable,
    writable: socket.writable,
    exited: process.exited,
    isAlive: () => socket.isAlive() && process.isAlive(),
    stderrTail: () => process.stderrTail(),
    kill: (signal) => {
      socket.kill(signal);
      process.kill(signal);
    },
    dispose: async () => {
      await socket.dispose();
      await process.dispose();
    },
  };
}

export class DebugSessionManager {
  #sessions = new Map<string, DebugSession>();
  #current: DebugSession | null = null;
  #pendingBreakpoints = new Map<string, DebugBreakpoint[]>();
  #nextId = 0;

  constructor() {
    liveManagers.add(this);
    installShutdownHooks();
  }

  get current(): DebugSessionSummary | null {
    return this.#current && this.#isUsable(this.#current)
      ? summarize(this.#current)
      : null;
  }

  listSessions(): DebugSessionSummary[] {
    return Array.from(this.#sessions.values()).map(summarize);
  }

  async launch(options: LaunchOptions): Promise<DebugSessionSummary> {
    this.#assertNoActiveSession();
    const program = resolveProgram(options.program, options.cwd);
    const selection = selectLaunchAdapter(
      program,
      options.cwd,
      options.adapter,
    );
    if (selection.kind === "unavailable") {
      throw new Error(
        `Debug adapter "${selection.name}" is configured but "${selection.command}" was not found on PATH.`,
      );
    }
    if (selection.kind === "none") {
      throw new Error(
        `No debug adapter is configured for ${path.basename(program)}. Installed adapters: ${this.#availableText(options.cwd)}.`,
      );
    }
    const adapter = selection.adapter;
    const session = await this.#open(adapter, options.cwd, program);
    const launchArguments: Record<string, unknown> = {
      ...adapter.launchDefaults,
      program,
      cwd: options.cwd,
      ...(options.args ? { args: options.args } : {}),
      ...(options.stopOnEntry ? { stopOnEntry: true } : {}),
    };
    try {
      await this.#handshake(
        session,
        "launch",
        launchArguments,
        options.timeoutMs ?? START_TIMEOUT_MS,
        options.signal,
      );
    } catch (error) {
      await this.#dispose(session);
      throw error;
    }
    await delay(INITIAL_STOP_GRACE_MS);
    await this.#settleAfterStart(session);
    return summarize(session);
  }

  async attach(options: AttachOptions): Promise<DebugSessionSummary> {
    this.#assertNoActiveSession();
    if (options.pid === undefined && options.port === undefined) {
      throw new Error("attach requires pid or port");
    }
    const selection = selectAttachAdapter(options.cwd, options.adapter);
    if (selection.kind !== "adapter") {
      throw new Error(
        `No attach-capable debug adapter found. Installed adapters: ${this.#availableText(options.cwd)}.`,
      );
    }
    const adapter = selection.adapter;
    const session = await this.#open(adapter, options.cwd);
    const attachArguments: Record<string, unknown> = {
      ...adapter.attachDefaults,
      cwd: options.cwd,
      ...(options.pid !== undefined
        ? { processId: options.pid, pid: options.pid }
        : {}),
      ...(options.port !== undefined ? { port: options.port } : {}),
      ...(options.host ? { host: options.host } : {}),
    };
    try {
      await this.#handshake(
        session,
        "attach",
        attachArguments,
        options.timeoutMs ?? START_TIMEOUT_MS,
        options.signal,
      );
    } catch (error) {
      await this.#dispose(session);
      throw error;
    }
    await delay(INITIAL_STOP_GRACE_MS);
    await this.#settleAfterStart(session);
    return summarize(session);
  }

  async setBreakpoints(
    file: string,
    lines: number[],
    condition?: string,
  ): Promise<DebugBreakpoint[]> {
    const session = this.#current;
    const absolute = path.resolve(session?.cwd ?? workspaceRoot(), file);
    const next = Array.from(new Set(lines))
      .filter((line) => Number.isInteger(line) && line > 0)
      .sort((a, b) => a - b)
      .map<DebugBreakpoint>((line) => ({
        file: absolute,
        line,
        ...(condition ? { condition } : {}),
        verified: false,
      }));
    this.#pendingBreakpoints.set(absolute, next);
    if (!session || !this.#isUsable(session)) return next;
    session.breakpoints.set(absolute, next);
    this.#touch(session);
    return this.#pushBreakpoints(session, absolute);
  }

  async clearBreakpoints(file?: string): Promise<void> {
    const session = this.#current;
    const targets = file
      ? [path.resolve(session?.cwd ?? process.cwd(), file)]
      : Array.from(this.#pendingBreakpoints.keys());
    for (const target of targets) {
      this.#pendingBreakpoints.delete(target);
      if (session && this.#isUsable(session)) {
        session.breakpoints.delete(target);
        await this.#sendBreakpoints(session, target, []);
      }
    }
  }

  async threads(): Promise<DapThread[]> {
    const session = this.#requireCurrent();
    const body = await session.client.sendRequest<{ threads?: DapThread[] }>(
      "threads",
    );
    return body?.threads ?? [];
  }

  async stackTrace(levels = 20): Promise<DapStackFrame[]> {
    const session = this.#requireCurrent();
    const body = await session.client.sendRequest<{
      stackFrames?: DapStackFrame[];
    }>("stackTrace", {
      threadId: session.threadId,
      startFrame: 0,
      levels,
    });
    return body?.stackFrames ?? [];
  }

  async scopes(frameId?: number): Promise<DapScope[]> {
    const session = this.#requireCurrent();
    const id = frameId ?? (await this.#topFrameId(session));
    if (id === undefined) {
      throw new Error("No stack frame is available; stop the program first.");
    }
    const body = await session.client.sendRequest<{ scopes?: DapScope[] }>(
      "scopes",
      { frameId: id },
    );
    return body?.scopes ?? [];
  }

  async variables(
    variablesReference: number,
    depth = 1,
  ): Promise<DebugVariableNode[]> {
    const session = this.#requireCurrent();
    return this.#readVariables(session, variablesReference, depth);
  }

  async evaluate(
    expression: string,
    frameId?: number,
    context = "repl",
  ): Promise<DapEvaluateResponse> {
    const session = this.#requireCurrent();
    // Adapters evaluate an expression in a frame's context; without a frame
    // they fall back to module scope, where locals of the paused function do
    // not exist. Default to the top frame whenever the program is stopped.
    const resolvedFrame =
      frameId ??
      (session.status === "stopped"
        ? await this.#topFrameId(session)
        : undefined);
    const body = await session.client.sendRequest<DapEvaluateResponse>(
      "evaluate",
      {
        expression,
        context,
        ...(resolvedFrame !== undefined ? { frameId: resolvedFrame } : {}),
      },
    );
    return {
      result: body?.result ?? "",
      ...(body?.type ? { type: body.type } : {}),
    };
  }

  async continue(options: StepRequestOptions = {}): Promise<DebugRunOutcome> {
    const session = this.#requireCurrent();
    this.#touch(session);
    const outcome = this.#awaitStop(session, options);
    await session.client.sendRequest(
      "continue",
      { threadId: session.threadId },
      { timeoutMs: options.timeoutMs, signal: options.signal },
    );
    return this.#finishStop(session, await outcome);
  }

  async step(
    kind: "step_over" | "step_in" | "step_out",
    options: StepRequestOptions = {},
  ): Promise<DebugRunOutcome> {
    const session = this.#requireCurrent();
    this.#touch(session);
    const command =
      kind === "step_over" ? "next" : kind === "step_in" ? "stepIn" : "stepOut";
    const outcome = this.#awaitStop(session, options);
    await session.client.sendRequest(
      command,
      { threadId: session.threadId },
      { timeoutMs: options.timeoutMs, signal: options.signal },
    );
    return this.#finishStop(session, await outcome);
  }

  async pause(options: StepRequestOptions = {}): Promise<DebugSessionSummary> {
    const session = this.#requireCurrent();
    if (session.status !== "running") {
      return summarize(session);
    }
    const outcome = this.#awaitStop(session, options);
    await session.client.sendRequest("pause", { threadId: session.threadId });
    await outcome;
    return summarize(session);
  }

  getOutput(): { summary: DebugSessionSummary; output: string } {
    const session = this.#requireCurrent();
    return { summary: summarize(session), output: session.output };
  }

  async terminate(): Promise<DebugSessionSummary | null> {
    const session = this.#current;
    if (!session) return null;
    const summary = summarize(session);
    session.status = "terminated";
    this.#wake(session, "terminated");
    try {
      if (session.capabilities.supportsTerminateRequest) {
        await session.client
          .sendRequest("terminate", undefined, { timeoutMs: 5_000 })
          .catch(() => undefined);
      }
      await session.client
        .sendRequest(
          "disconnect",
          { terminateDebuggee: true },
          { timeoutMs: 5_000 },
        )
        .catch(() => undefined);
    } finally {
      await this.#dispose(session);
    }
    return summary;
  }

  async disposeAll(): Promise<void> {
    for (const session of Array.from(this.#sessions.values())) {
      await this.#dispose(session);
    }
    this.#current = null;
  }

  resetForTests(): void {
    for (const session of Array.from(this.#sessions.values())) {
      this.#disposeSync(session);
    }
    this.#sessions.clear();
    this.#current = null;
    this.#pendingBreakpoints.clear();
    liveManagers.delete(this);
  }

  /** Drops sessions that went idle or whose adapter died. */
  pruneIdle(): void {
    const now = Date.now();
    for (const session of Array.from(this.#sessions.values())) {
      const stale = now - session.lastUsedAt > IDLE_TIMEOUT_MS;
      if (stale || !session.client.isAlive()) this.#disposeSync(session);
    }
  }

  killAllSync(): void {
    for (const session of this.#sessions.values()) {
      try {
        this.#disposeSync(session);
      } catch {
        /* the process is going away */
      }
    }
  }

  #availableText(cwd: string): string {
    const names = getAvailableAdapterNames(cwd);
    return names.length > 0 ? names.join(", ") : "none";
  }

  #assertNoActiveSession(): void {
    const active = this.#current;
    if (active && this.#isUsable(active)) {
      throw new Error(
        `Debug session ${active.id} is still active. Disconnect it before starting another.`,
      );
    }
  }

  #isUsable(session: DebugSession): boolean {
    return (
      session.status !== "terminated" &&
      session.status !== "exited" &&
      session.client.isAlive()
    );
  }

  #requireCurrent(): DebugSession {
    const session = this.#current;
    if (!session) {
      throw new Error(
        "No active debug session. Use the launch or attach action first.",
      );
    }
    if (!session.client.isAlive()) {
      throw new Error(
        `Debug session ${session.id} is no longer running (last status: ${session.status}).`,
      );
    }
    this.#touch(session);
    return session;
  }

  #touch(session: DebugSession): void {
    session.lastUsedAt = Date.now();
  }

  async #open(
    adapter: ResolvedDapAdapter,
    cwd: string,
    program?: string,
  ): Promise<DebugSession> {
    const client = await this.#connectAdapter(adapter, cwd);
    const session: DebugSession = {
      id: `debug-${++this.#nextId}`,
      adapter,
      client,
      cwd,
      ...(program ? { program } : {}),
      status: "launching",
      threadId: 1,
      capabilities: {},
      breakpoints: new Map(),
      output: "",
      outputTruncated: false,
      launchedAt: Date.now(),
      lastUsedAt: Date.now(),
      waiters: new Set(),
    };
    for (const [file, entries] of this.#pendingBreakpoints) {
      session.breakpoints.set(
        file,
        entries.map((entry) => ({ ...entry })),
      );
    }
    this.#wireEvents(session);
    this.#sessions.set(session.id, session);
    this.#current = session;
    return session;
  }

  async #connectAdapter(
    adapter: ResolvedDapAdapter,
    cwd: string,
  ): Promise<DapClient> {
    if (adapter.connectMode !== "tcp") {
      return DapClient.spawn({
        name: adapter.name,
        command: adapter.resolvedCommand,
        args: adapter.args,
        cwd,
      });
    }
    const port = await reservePort();
    const args = adapter.args.map((arg) =>
      arg.replaceAll("${port}", String(port)),
    );
    const transport = spawnAdapter({
      command: adapter.resolvedCommand,
      args,
      cwd,
    });
    // In tcp mode the protocol flows over the socket; drain stdout so the
    // adapter cannot wedge on a full pipe, but keep the process handle.
    transport.readable.resume();
    const deadline = Date.now() + TCP_CONNECT_TIMEOUT_MS;
    let lastError: Error = new Error("adapter did not open its port");
    while (Date.now() < deadline) {
      if (!transport.isAlive()) {
        throw new Error(
          `DAP adapter ${adapter.name} exited before listening: ${transport.stderrTail()}`,
        );
      }
      try {
        const socket = await connectAdapter({
          host: "127.0.0.1",
          port,
          timeoutMs: 500,
        });
        return await DapClient.connect({
          name: adapter.name,
          cwd,
          host: "127.0.0.1",
          port,
          transport: withAdapterProcess(socket, transport),
        });
      } catch (error) {
        lastError = error instanceof Error ? error : new Error(String(error));
        await delay(100);
      }
    }
    transport.kill("SIGKILL");
    throw new Error(
      `Could not connect to DAP adapter ${adapter.name} on port ${port}: ${lastError.message}`,
    );
  }

  #wireEvents(session: DebugSession): void {
    const client = session.client;
    client.onEvent("stopped", (body) => {
      const stopped = (body ?? {}) as DapStoppedEventBody;
      session.status = "stopped";
      session.stopReason = stopped.reason;
      if (stopped.threadId !== undefined) session.threadId = stopped.threadId;
      this.#touch(session);
      this.#wake(session, "stopped");
    });
    client.onEvent("exited", (body) => {
      const exited = (body ?? {}) as DapExitedEventBody;
      if (exited.exitCode !== undefined) session.exitCode = exited.exitCode;
      session.status = "exited";
      this.#wake(session, "exited");
    });
    client.onEvent("terminated", () => {
      session.status = "terminated";
      this.#wake(session, "terminated");
    });
    client.onEvent("output", (body) => {
      const output = (body ?? {}) as DapOutputEventBody;
      appendOutput(session, output.output ?? "");
    });
    client.onDisconnect(() => {
      if (session.status !== "exited") session.status = "terminated";
      this.#wake(session, "terminated");
    });
  }

  #wake(
    session: DebugSession,
    state: "stopped" | "exited" | "terminated",
  ): void {
    const waiters = Array.from(session.waiters);
    session.waiters.clear();
    for (const waiter of waiters) waiter.resolve({ state });
  }

  async #handshake(
    session: DebugSession,
    command: "launch" | "attach",
    args: Record<string, unknown>,
    timeoutMs: number,
    signal?: AbortSignal,
  ): Promise<void> {
    const client = session.client;
    // Registered before initialize: an adapter may send `initialized` in the
    // same read chunk as the initialize response, before any listener exists.
    const initialized = client
      .waitForEvent("initialized", undefined, {
        timeoutMs: Math.min(timeoutMs, INITIALIZED_EVENT_TIMEOUT_MS),
        signal,
      })
      .catch(() => undefined);
    session.capabilities = await client.initialize(
      {
        clientID: "tnt",
        clientName: "TNT",
        adapterID: session.adapter.name,
        locale: "en-US",
        linesStartAt1: true,
        columnsStartAt1: true,
        pathFormat: "path",
        supportsRunInTerminalRequest: false,
      },
      { timeoutMs, signal },
    );
    const startRequest = client.sendRequest(command, args, {
      timeoutMs,
      signal,
    });
    startRequest.catch(() => {});
    await initialized;
    await this.#applyBreakpoints(session);
    if (session.capabilities.supportsConfigurationDoneRequest !== false) {
      await client.sendRequest("configurationDone", undefined, {
        timeoutMs,
        signal,
      });
    }
    await startRequest;
  }

  async #applyBreakpoints(session: DebugSession): Promise<void> {
    for (const file of session.breakpoints.keys()) {
      await this.#pushBreakpoints(session, file).catch(() => undefined);
    }
  }

  async #pushBreakpoints(
    session: DebugSession,
    file: string,
  ): Promise<DebugBreakpoint[]> {
    const entries = session.breakpoints.get(file) ?? [];
    const response = await this.#sendBreakpoints(session, file, entries);
    const placed = response ?? [];
    const mapped = entries.map<DebugBreakpoint>((entry, index) => {
      const result: DapBreakpoint | undefined = placed[index];
      return result
        ? {
            ...entry,
            line: result.line ?? entry.line,
            verified: result.verified === true,
            ...(result.message ? { message: result.message } : {}),
          }
        : entry;
    });
    session.breakpoints.set(file, mapped);
    this.#pendingBreakpoints.set(
      file,
      mapped.map((entry) => ({ ...entry })),
    );
    return mapped;
  }

  async #sendBreakpoints(
    session: DebugSession,
    file: string,
    entries: DebugBreakpoint[],
  ): Promise<DapBreakpoint[] | undefined> {
    const body = await session.client.sendRequest<{
      breakpoints?: DapBreakpoint[];
    }>("setBreakpoints", {
      source: { path: file, name: path.basename(file) },
      breakpoints: entries.map((entry) => ({
        line: entry.line,
        ...(entry.condition ? { condition: entry.condition } : {}),
      })),
    });
    return body?.breakpoints;
  }

  #awaitStop(
    session: DebugSession,
    options: StepRequestOptions,
  ): Promise<{ state: "stopped" | "exited" | "terminated" } | null> {
    if (session.status === "terminated" || session.status === "exited") {
      return Promise.resolve({ state: session.status });
    }
    const timeoutMs = options.timeoutMs ?? CONTINUE_TIMEOUT_MS;
    return new Promise((resolve) => {
      let settled = false;
      const waiter: StopWaiter = {
        resolve: (outcome) => finish(outcome),
      };
      const finish = (
        outcome: { state: "stopped" | "exited" | "terminated" } | null,
      ) => {
        if (settled) return;
        settled = true;
        clearTimeout(timer);
        options.signal?.removeEventListener("abort", onAbort);
        session.waiters.delete(waiter);
        resolve(outcome);
      };
      const onAbort = () => finish(null);
      const timer = setTimeout(() => finish(null), timeoutMs);
      options.signal?.addEventListener("abort", onAbort, { once: true });
      session.waiters.add(waiter);
    });
  }

  async #finishStop(
    session: DebugSession,
    outcome: { state: "stopped" | "exited" | "terminated" } | null,
  ): Promise<DebugRunOutcome> {
    if (!outcome) {
      return {
        state: "running",
        timedOut: true,
        summary: summarize(session),
      };
    }
    if (outcome.state === "stopped") {
      await this.#refreshLocation(session);
    }
    return {
      state: outcome.state,
      timedOut: false,
      summary: summarize(session),
    };
  }

  async #settleAfterStart(session: DebugSession): Promise<void> {
    if (session.status === "stopped") {
      await this.#refreshLocation(session);
      return;
    }
    if (session.status === "launching") session.status = "running";
  }

  async #refreshLocation(session: DebugSession): Promise<void> {
    const frames = await session.client
      .sendRequest<{ stackFrames?: DapStackFrame[] }>("stackTrace", {
        threadId: session.threadId,
        startFrame: 0,
        levels: 1,
      })
      .catch(() => undefined);
    const frame = frames?.stackFrames?.[0];
    if (frame) session.location = toLocation(frame);
  }

  async #topFrameId(session: DebugSession): Promise<number | undefined> {
    const frames = await session.client
      .sendRequest<{ stackFrames?: DapStackFrame[] }>("stackTrace", {
        threadId: session.threadId,
        startFrame: 0,
        levels: 1,
      })
      .catch(() => undefined);
    const frame = frames?.stackFrames?.[0];
    if (frame) session.location = toLocation(frame);
    return frame?.id;
  }

  async #readVariables(
    session: DebugSession,
    reference: number,
    depth: number,
  ): Promise<DebugVariableNode[]> {
    const body = await session.client.sendRequest<{
      variables?: DapVariable[];
    }>("variables", {
      variablesReference: reference,
      count: MAX_VARIABLE_CHILDREN,
    });
    const variables = body?.variables ?? [];
    const nodes: DebugVariableNode[] = [];
    for (const variable of variables) {
      const node: DebugVariableNode = {
        name: variable.name,
        value: variable.value,
        ...(variable.type ? { type: variable.type } : {}),
        reference: variable.variablesReference ?? 0,
      };
      if (node.reference > 0 && depth > 1) {
        node.children = await this.#readVariables(
          session,
          node.reference,
          depth - 1,
        ).catch(() => []);
      }
      nodes.push(node);
    }
    return nodes;
  }

  async #dispose(session: DebugSession): Promise<void> {
    session.status = "terminated";
    this.#wake(session, "terminated");
    this.#sessions.delete(session.id);
    if (this.#current === session) this.#current = null;
    await session.client.dispose();
  }

  #disposeSync(session: DebugSession): void {
    session.status = "terminated";
    this.#sessions.delete(session.id);
    if (this.#current === session) this.#current = null;
    session.client.dispose().catch(() => undefined);
  }
}

const liveManagers = new Set<DebugSessionManager>();
let shutdownHooksInstalled = false;

/**
 * One timer and one exit hook for every manager in the process. Adapters are
 * detached process-group leaders, so a TNT process that exits without killing
 * them leaves debuggees behind.
 */
function installShutdownHooks(): void {
  if (shutdownHooksInstalled) return;
  shutdownHooksInstalled = true;
  const timer = setInterval(() => {
    for (const manager of liveManagers) manager.pruneIdle();
  }, CLEANUP_INTERVAL_MS);
  timer.unref?.();
  process.once("exit", () => {
    for (const manager of liveManagers) manager.killAllSync();
  });
}

function toLocation(frame: DapStackFrame): DebugLocation {
  return {
    ...(frame.source?.path ? { file: frame.source.path } : {}),
    line: frame.line,
    column: frame.column,
    functionName: frame.name,
  };
}

let singleton: DebugSessionManager | null = null;

export function debugSessions(): DebugSessionManager {
  if (!singleton) singleton = new DebugSessionManager();
  return singleton;
}

export function resetDebugSessionsForTests(): void {
  singleton?.resetForTests();
  singleton = null;
}
