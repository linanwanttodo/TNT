import { EventEmitter } from "events";

/**
 * A command waiting on its standard input. The request travels to the
 * surface so the person can type the answer in the composer; the answer is
 * handed straight back to the command's stdin and is never stored in the
 * request, in an event or in the conversation history.
 */
export interface CommandInputRequest {
  requestId: string;
  /** The command's own prompt text, from the tail of its output. */
  prompt: string;
  /** True for passwords and other secrets: the surface masks the input. */
  masked: boolean;
  /** The command line being answered, for context in the surface. */
  command?: string;
}

export interface CommandInputRequestedEvent extends CommandInputRequest {}

export interface CommandInputSettledEvent {
  requestId: string;
}

export interface CommandInputServiceState {
  pendingInput: CommandInputRequest | null;
}

/**
 * A host supplies its own port when it answers prompts on another surface
 * (the same split as `QuizPort`). Unset keeps the CLI's singleton, which the
 * TUI listens to and a headless run does not.
 */
export interface CommandInputPort {
  requestInput(
    request: { prompt: string; masked: boolean; command?: string },
    signal?: AbortSignal,
  ): Promise<string>;
}

/** No surface is attached to answer, so the caller must not wait. */
export class CommandInputUnavailableError extends Error {
  constructor() {
    super("No interactive surface is available to answer a command prompt.");
    this.name = "CommandInputUnavailableError";
  }
}

/** The person cancelled the prompt, or the turn that asked was stopped. */
export class CommandInputCancelledError extends Error {
  constructor(reason?: string) {
    super(reason ?? "The command prompt was cancelled.");
    this.name = "CommandInputCancelledError";
  }
}

interface PendingInput {
  request: CommandInputRequest;
  resolve: (value: string) => void;
  reject: (error: Error) => void;
  cleanup: () => void;
}

export class CommandInputService
  extends EventEmitter
  implements CommandInputPort
{
  private pending = new Map<string, PendingInput>();
  /** Request ids waiting behind the one the surface is showing. */
  private queue: string[] = [];
  private currentState: CommandInputServiceState = { pendingInput: null };
  private requestSequence = 0;

  /**
   * Ask the attached surface for one line of input. Rejects immediately when
   * no surface is listening, so a headless or unattended run reports the
   * prompt to the model instead of waiting for the inactivity timeout.
   */
  requestInput(
    request: { prompt: string; masked: boolean; command?: string },
    signal?: AbortSignal,
  ): Promise<string> {
    if (signal?.aborted) {
      return Promise.reject(new CommandInputCancelledError());
    }
    if (this.listenerCount("inputRequested") === 0) {
      return Promise.reject(new CommandInputUnavailableError());
    }

    this.requestSequence += 1;
    const requestId = `input-${Date.now()}-${this.requestSequence}`;
    const pendingRequest: CommandInputRequest = {
      requestId,
      prompt: request.prompt,
      masked: request.masked,
      ...(request.command === undefined ? {} : { command: request.command }),
    };

    return new Promise<string>((resolve, reject) => {
      const onAbort = () => {
        this.cancelInput(requestId);
      };
      signal?.addEventListener("abort", onAbort, { once: true });

      this.pending.set(requestId, {
        request: pendingRequest,
        resolve,
        reject,
        cleanup: () => signal?.removeEventListener("abort", onAbort),
      });

      if (this.currentState.pendingInput === null) {
        this.raise(requestId);
      } else {
        this.queue.push(requestId);
      }
    });
  }

  /**
   * Deliver the typed answer to the waiting caller. The value is not included
   * in the emitted event, so listeners (and logs built from them) never see a
   * password. Returns false when the request already settled or is queued.
   */
  answerInput(requestId: string, value: string): boolean {
    const pending = this.pending.get(requestId);
    if (!pending || this.currentState.pendingInput?.requestId !== requestId) {
      return false;
    }
    this.pending.delete(requestId);
    pending.cleanup();
    this.clearCurrent(requestId);
    this.emitSettled("inputAnswered", requestId);
    pending.resolve(value);
    this.raiseNext();
    return true;
  }

  /** Reject the waiting caller because the person cancelled the prompt. */
  cancelInput(requestId: string, reason?: string): boolean {
    const pending = this.pending.get(requestId);
    if (!pending) {
      return false;
    }
    this.pending.delete(requestId);
    pending.cleanup();
    const wasCurrent = this.currentState.pendingInput?.requestId === requestId;
    if (wasCurrent) {
      this.clearCurrent(requestId);
    } else {
      this.queue = this.queue.filter((queued) => queued !== requestId);
    }
    this.emitSettled("inputCancelled", requestId);
    pending.reject(new CommandInputCancelledError(reason));
    if (wasCurrent) {
      this.raiseNext();
    }
    return true;
  }

  /** Reject every pending prompt, e.g. when the turn is interrupted. */
  cancelAll(reason?: string): void {
    for (const requestId of [...this.pending.keys()]) {
      this.cancelInput(requestId, reason);
    }
  }

  getState(): CommandInputServiceState {
    return this.currentState;
  }

  private raise(requestId: string): void {
    const pending = this.pending.get(requestId);
    if (!pending) return;
    this.currentState.pendingInput = pending.request;
    const event: CommandInputRequestedEvent = pending.request;
    this.emit("inputRequested", event);
  }

  private raiseNext(): void {
    if (this.currentState.pendingInput !== null) return;
    const next = this.queue.shift();
    if (next) {
      this.raise(next);
    }
  }

  private clearCurrent(requestId: string): void {
    if (this.currentState.pendingInput?.requestId === requestId) {
      this.currentState.pendingInput = null;
    }
  }

  private emitSettled(
    event: "inputAnswered" | "inputCancelled",
    requestId: string,
  ): void {
    const settled: CommandInputSettledEvent = { requestId };
    this.emit(event, settled);
  }
}

export const commandInputService = new CommandInputService();
