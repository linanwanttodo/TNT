import { stopAllBackgroundSubagents } from "core/subagent/backgroundRuns.js";

import { messageQueue, type QueuedMessage } from "../stream/messageQueue.js";
import { logger } from "../utils/logger.js";

export type RunTurn = (
  message: QueuedMessage,
  signal: AbortSignal,
) => Promise<void>;

interface TurnRunnerOptions {
  pollIntervalMs: number;
  idleTimeoutMs: number;
}

const DEFAULT_OPTIONS: TurnRunnerOptions = {
  pollIntervalMs: 150,
  idleTimeoutMs: 10_000,
};

/**
 * Process-wide arbitration over who runs the agent turn loop.
 *
 * Any surface (TUI, serve, a future web UI) enqueues onto messageQueue and
 * calls startDraining; exactly one drain loop consumes it, so two surfaces
 * can never drive the engine at the same time. The loop wakes on the queue's
 * "messageQueued" event and falls back to polling, and exits after a stretch
 * of idleness so an idle process holds no live loop.
 */
export class TurnRunnerService {
  private options: TurnRunnerOptions;
  private draining = false;
  private currentAbortController: AbortController | null = null;
  private stopListeners = new Set<() => void>();
  private defaultRunTurn: RunTurn | null = null;

  constructor(options: Partial<TurnRunnerOptions> = {}) {
    this.options = { ...DEFAULT_OPTIONS, ...options };
  }

  /**
   * Registers the turn pipeline that outlives any single drain request. The
   * TUI's hook sets it once on mount, so a message enqueued from another
   * surface while the engine is idle can start a loop that runs turns
   * through the TUI's own pipeline instead of sitting in the queue.
   */
  setDefaultRunTurn(runTurn: RunTurn): void {
    this.defaultRunTurn = runTurn;
  }

  /** Starts the drain loop unless one is already running (idempotent). */
  startDraining(runTurn?: RunTurn): void {
    if (this.draining) {
      logger.debug("TurnRunner: drain loop already running");
      return;
    }
    const pipeline = runTurn ?? this.defaultRunTurn;
    if (!pipeline) {
      return;
    }

    this.draining = true;
    void this.drainLoop(pipeline);
  }

  /**
   * Registers a callback for stop requests from other surfaces, so a surface
   * whose interrupt lives outside this controller (the TUI) can truncate its
   * in-flight turn too. Returns an unsubscribe function.
   */
  onStopRequest(listener: () => void): () => void {
    this.stopListeners.add(listener);
    return () => {
      this.stopListeners.delete(listener);
    };
  }

  /**
   * Aborts the turn in flight, drops queued messages, stops the session's
   * background subagent runs and notifies stop listeners. Clearing the
   * queue matters: without it the drain loop picks up the next queued
   * message with a fresh controller and the agent starts a new turn moments
   * after the user stopped it.
   *
   * Background runs are stopped explicitly here rather than through the
   * turn's signal: they are registered under their parent session precisely
   * so this reaches runs dispatched in earlier turns, whose dispatching
   * signal no longer exists, without a turn ending (or being stopped for
   * the foreground's sake alone through some other path) silently taking
   * them with it. A host serving several sessions passes the session it is
   * stopping; without one, every registered run stops, which is the
   * single-session process case. Surfaces whose interrupt lives outside
   * this runner (the TUI) call stopAllBackgroundSubagents directly instead
   * of requestStop, whose listeners would call them back.
   */
  requestStop(sessionId?: string): void {
    messageQueue.clearMessages();
    this.currentAbortController?.abort();
    stopAllBackgroundSubagents(sessionId);
    for (const listener of this.stopListeners) {
      listener();
    }
  }

  isRunning(): boolean {
    return this.draining;
  }

  private async drainLoop(runTurn: RunTurn): Promise<void> {
    try {
      while (this.draining) {
        const message = await this.waitForMessage();
        if (!message) {
          break;
        }

        const abortController = new AbortController();
        this.currentAbortController = abortController;
        try {
          await runTurn(message, abortController.signal);
        } catch (error) {
          // An abort is Stop reaching a live turn, not a failure; anything
          // else is logged and the queue moves on.
          if (!abortController.signal.aborted) {
            logger.error("TurnRunner: runTurn failed", error);
          }
        } finally {
          this.currentAbortController = null;
        }
      }
    } finally {
      this.draining = false;
      this.currentAbortController = null;
    }
  }

  private waitForMessage(): Promise<QueuedMessage | undefined> {
    const immediate = messageQueue.getNextMessage();
    if (immediate) {
      return Promise.resolve(immediate);
    }

    return new Promise((resolve) => {
      const settle = (message: QueuedMessage | undefined) => {
        messageQueue.removeListener("messageQueued", onQueued);
        clearInterval(pollTimer);
        clearTimeout(idleTimer);
        resolve(message);
      };

      const onQueued = () => {
        const next = messageQueue.getNextMessage();
        if (next) {
          settle(next);
        }
      };

      messageQueue.on("messageQueued", onQueued);
      const pollTimer: ReturnType<typeof setInterval> = setInterval(() => {
        const next = messageQueue.getNextMessage();
        if (next) {
          settle(next);
        }
      }, this.options.pollIntervalMs);
      const idleTimer: ReturnType<typeof setTimeout> = setTimeout(
        () => settle(undefined),
        this.options.idleTimeoutMs,
      );
    });
  }
}

export const turnRunnerService = new TurnRunnerService();
