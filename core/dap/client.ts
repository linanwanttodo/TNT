import { DapFramer, encodeDapMessage } from "./framing";
import {
  connectAdapter,
  delay,
  DapTransport,
  spawnAdapter,
  SpawnAdapterOptions,
} from "./transport";
import type {
  DapCapabilities,
  DapEventMessage,
  DapIncomingMessage,
  DapRequestMessage,
  DapResponseMessage,
} from "./types";

export const DEFAULT_REQUEST_TIMEOUT_MS = 30_000;
const WRITE_TIMEOUT_MS = 10_000;

export class DapRequestError extends Error {
  readonly command: string;
  constructor(command: string, message: string) {
    super(message);
    this.name = "DapRequestError";
    this.command = command;
  }
}

interface PendingRequest {
  command: string;
  resolve: (body: unknown) => void;
  reject: (error: Error) => void;
}

type ErrorListener = (error: Error) => void;
type EventHandler = (body: unknown) => void;
type ReverseRequestHandler = (args: unknown) => unknown | Promise<unknown>;

export interface DapClientOptions {
  name: string;
  cwd: string;
  transport: DapTransport;
}

export interface DapRequestOptions {
  timeoutMs?: number;
  signal?: AbortSignal;
}

export class DapClient {
  readonly name: string;
  readonly cwd: string;
  #transport: DapTransport;
  #seq = 0;
  #pending = new Map<number, PendingRequest>();
  #eventHandlers = new Map<string, Set<EventHandler>>();
  #reverseHandlers = new Map<string, ReverseRequestHandler>();
  #connectionErrorListeners = new Set<ErrorListener>();
  #disconnectListeners = new Set<ErrorListener>();
  #connectionError: Error | null = null;
  #disposed = false;
  #lastActivity = Date.now();
  #capabilities: DapCapabilities = {};

  constructor(options: DapClientOptions) {
    this.name = options.name;
    this.cwd = options.cwd;
    this.#transport = options.transport;
    // A write racing the adapter's death surfaces as EPIPE on the stream
    // itself; route it through the same failure path as any other close.
    this.#transport.writable.on("error", (error: Error) => {
      this.#failConnection(
        new Error(`DAP adapter ${options.name} write failed: ${error.message}`),
      );
    });
    this.#startReading();
    this.#transport.exited.then(
      (code) => this.#onExit(code),
      () => this.#onExit(null),
    );
  }

  static async spawn(
    options: SpawnAdapterOptions & { name: string },
  ): Promise<DapClient> {
    const transport = spawnAdapter(options);
    return new DapClient({
      name: options.name,
      cwd: options.cwd,
      transport,
    });
  }

  static async connect(options: {
    name: string;
    cwd: string;
    host: string;
    port: number;
    timeoutMs?: number;
    transport?: DapTransport;
  }): Promise<DapClient> {
    const transport =
      options.transport ??
      (await connectAdapter({
        host: options.host,
        port: options.port,
        timeoutMs: options.timeoutMs ?? 10_000,
      }));
    return new DapClient({
      name: options.name,
      cwd: options.cwd,
      transport,
    });
  }

  get capabilities(): DapCapabilities {
    return this.#capabilities;
  }

  get lastActivity(): number {
    return this.#lastActivity;
  }

  get connectionError(): Error | null {
    return this.#connectionError;
  }

  isAlive(): boolean {
    return !this.#disposed && this.#transport.isAlive();
  }

  async initialize(
    args: Record<string, unknown>,
    options: DapRequestOptions = {},
  ): Promise<DapCapabilities> {
    const body = await this.sendRequest<DapCapabilities>(
      "initialize",
      args,
      options,
    );
    this.#capabilities = body ?? {};
    return this.#capabilities;
  }

  onEvent(event: string, handler: EventHandler): () => void {
    const handlers = this.#eventHandlers.get(event) ?? new Set<EventHandler>();
    handlers.add(handler);
    this.#eventHandlers.set(event, handlers);
    return () => {
      handlers.delete(handler);
      if (handlers.size === 0) this.#eventHandlers.delete(event);
    };
  }

  onReverseRequest(command: string, handler: ReverseRequestHandler): void {
    this.#reverseHandlers.set(command, handler);
  }

  /** Fires once when the adapter goes away, whatever the cause. */
  onDisconnect(handler: ErrorListener): () => void {
    if (this.#connectionError) {
      handler(this.#connectionError);
      return () => {};
    }
    this.#disconnectListeners.add(handler);
    return () => this.#disconnectListeners.delete(handler);
  }

  sendRequest<T = unknown>(
    command: string,
    args?: unknown,
    options: DapRequestOptions = {},
  ): Promise<T> {
    if (this.#disposed) {
      return Promise.reject(
        new Error(`DAP adapter ${this.name} is not running`),
      );
    }
    const seq = ++this.#seq;
    const message: DapRequestMessage = {
      seq,
      type: "request",
      command,
      ...(args === undefined ? {} : { arguments: args }),
    };
    const timeoutMs = options.timeoutMs ?? DEFAULT_REQUEST_TIMEOUT_MS;

    return new Promise<T>((resolve, reject) => {
      let settled = false;
      const finish = (error: Error | null, body?: unknown) => {
        if (settled) return;
        settled = true;
        clearTimeout(timer);
        options.signal?.removeEventListener("abort", onAbort);
        this.#pending.delete(seq);
        if (error) reject(error);
        else resolve(body as T);
      };
      const onAbort = () =>
        finish(abortError(options.signal, `DAP request ${command} aborted`));
      const timer = setTimeout(
        () =>
          finish(
            new DapRequestError(
              command,
              `DAP request ${command} timed out after ${timeoutMs}ms`,
            ),
          ),
        timeoutMs,
      );
      if (options.signal?.aborted) {
        onAbort();
        return;
      }
      options.signal?.addEventListener("abort", onAbort, { once: true });

      this.#pending.set(seq, {
        command,
        resolve: (body) => finish(null, body),
        reject: (error) => finish(error),
      });
      this.#lastActivity = Date.now();
      this.#write(message).catch((error: Error) =>
        finish(
          error instanceof DapRequestError
            ? error
            : new DapRequestError(command, error.message),
        ),
      );
    });
  }

  /** Resolves with the next matching event body, or rejects on timeout/close. */
  waitForEvent<T = unknown>(
    event: string,
    predicate?: (body: T) => boolean,
    options: DapRequestOptions = {},
  ): Promise<T> {
    const timeoutMs = options.timeoutMs ?? DEFAULT_REQUEST_TIMEOUT_MS;
    return new Promise<T>((resolve, reject) => {
      let settled = false;
      const finish = (error: Error | null, body?: T) => {
        if (settled) return;
        settled = true;
        clearTimeout(timer);
        unsubscribe();
        this.#connectionErrorListeners.delete(onClose);
        options.signal?.removeEventListener("abort", onAbort);
        if (error) reject(error);
        else resolve(body as T);
      };
      const onAbort = () =>
        finish(abortError(options.signal, `DAP event ${event} aborted`));
      const onClose = (error: Error) => finish(error);
      const unsubscribe = this.onEvent(event, (body) => {
        const typed = body as T;
        if (predicate && !predicate(typed)) return;
        finish(null, typed);
      });
      const timer = setTimeout(
        () =>
          finish(
            new DapRequestError(
              event,
              `DAP event ${event} timed out after ${timeoutMs}ms`,
            ),
          ),
        timeoutMs,
      );
      if (this.#connectionError) {
        finish(this.#connectionError);
        return;
      }
      this.#connectionErrorListeners.add(onClose);
      if (options.signal?.aborted) {
        onAbort();
        return;
      }
      options.signal?.addEventListener("abort", onAbort, { once: true });
    });
  }

  async dispose(): Promise<void> {
    if (this.#disposed) return;
    this.#disposed = true;
    this.#failConnection(new Error(`DAP adapter ${this.name} disposed`));
    await this.#transport.dispose();
  }

  #write(message: DapRequestMessage | DapResponseMessage): Promise<void> {
    const frame = encodeDapMessage(message);
    const writable = this.#transport.writable;
    return new Promise<void>((resolve, reject) => {
      if (writable.destroyed) {
        reject(new Error(`DAP adapter ${this.name} is not accepting input`));
        return;
      }
      let done = false;
      const timer = setTimeout(() => {
        if (done) return;
        done = true;
        reject(
          new Error(
            `DAP adapter ${this.name} write timed out after ${WRITE_TIMEOUT_MS}ms`,
          ),
        );
      }, WRITE_TIMEOUT_MS);
      writable.write(frame, (error?: Error | null) => {
        if (done) return;
        done = true;
        clearTimeout(timer);
        if (error) reject(error);
        else resolve();
      });
    });
  }

  #startReading(): void {
    const framer = new DapFramer();
    const readable = this.#transport.readable;
    readable.on("data", (chunk: Buffer) => {
      this.#lastActivity = Date.now();
      framer.push(chunk);
      for (;;) {
        const text = framer.next();
        if (text === undefined) break;
        this.#handleMessage(text);
      }
    });
    const onEnd = () => {
      const stderr = this.#transport.stderrTail();
      this.#failConnection(
        new Error(
          stderr
            ? `DAP adapter ${this.name} closed (${stderr})`
            : `DAP adapter ${this.name} closed its output`,
        ),
      );
    };
    readable.once("end", onEnd);
    readable.once("close", onEnd);
    readable.once("error", (error: Error) => {
      this.#failConnection(
        new Error(
          `DAP adapter ${this.name} connection error: ${error.message}`,
        ),
      );
    });
    readable.resume();
  }

  #handleMessage(text: string): void {
    let message: DapIncomingMessage;
    try {
      message = JSON.parse(text) as DapIncomingMessage;
    } catch {
      return;
    }
    if (message.type === "response") {
      this.#handleResponse(message);
    } else if (message.type === "event") {
      this.#dispatchEvent(message);
    } else if (message.type === "request") {
      this.#handleReverseRequest(message).catch(() => {});
    }
  }

  #handleResponse(message: DapResponseMessage): void {
    const pending = this.#pending.get(message.request_seq);
    if (!pending) return;
    if (message.success) {
      pending.resolve(message.body);
    } else {
      pending.reject(
        new DapRequestError(
          pending.command,
          message.message ?? `DAP request ${pending.command} failed`,
        ),
      );
    }
  }

  #dispatchEvent(message: DapEventMessage): void {
    const handlers = Array.from(this.#eventHandlers.get(message.event) ?? []);
    for (const handler of handlers) {
      try {
        handler(message.body);
      } catch {
        /* a broken listener must not stop the reader */
      }
    }
  }

  async #handleReverseRequest(message: DapRequestMessage): Promise<void> {
    const handler = this.#reverseHandlers.get(message.command);
    let body: unknown;
    let success = true;
    let errorMessage: string | undefined;
    if (!handler) {
      success = false;
      errorMessage = `Unsupported DAP request: ${message.command}`;
    } else {
      try {
        body = await handler(message.arguments);
      } catch (error) {
        success = false;
        errorMessage = error instanceof Error ? error.message : String(error);
      }
    }
    const response: DapResponseMessage = {
      seq: ++this.#seq,
      type: "response",
      request_seq: message.seq,
      success,
      command: message.command,
      ...(errorMessage ? { message: errorMessage } : {}),
      ...(body === undefined ? {} : { body }),
    };
    await this.#write(response).catch(() => {});
  }

  #onExit(code: number | null): void {
    if (this.#connectionError) return;
    const stderr = this.#transport.stderrTail();
    const detail = stderr ? `: ${stderr}` : "";
    const exitText = code === null ? "exited" : `exited (code ${code})`;
    this.#failConnection(
      new Error(`DAP adapter ${this.name} ${exitText}${detail}`),
    );
  }

  #failConnection(error: Error): void {
    if (!this.#connectionError) this.#connectionError = error;
    const pending = Array.from(this.#pending.values());
    this.#pending.clear();
    for (const request of pending) {
      request.reject(
        new DapRequestError(request.command, this.#connectionError.message),
      );
    }
    const listeners = Array.from(this.#connectionErrorListeners);
    this.#connectionErrorListeners.clear();
    for (const listener of listeners) {
      listener(this.#connectionError);
    }
    const disconnects = Array.from(this.#disconnectListeners);
    this.#disconnectListeners.clear();
    for (const listener of disconnects) {
      listener(this.#connectionError);
    }
  }
}

function abortError(signal: AbortSignal | undefined, fallback: string): Error {
  const reason: unknown = signal?.reason;
  if (reason instanceof Error) return reason;
  return new Error(typeof reason === "string" ? reason : fallback);
}

export { delay };
