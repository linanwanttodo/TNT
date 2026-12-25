import { EventEmitter } from "events";

import { logger } from "core/util/log.js";
import type { InputHistory } from "core/utils/inputHistory.js";

export interface QueuedMessage {
  /** Stable identity for display updates; the text is not unique. */
  id: string;
  message: string;
  imageMap?: Map<string, Buffer>;
  timestamp: number;
  history?: InputHistory;
  /**
   * Who queued this entry. Stopping the current turn drops what the reader
   * typed while it ran, but a scheduled run that fired into the queue is not
   * the reader's to cancel by interrupting an unrelated turn: it survives
   * the interrupt and runs next. Only `/loop off` stops a schedule.
   */
  origin?: "user" | "scheduled";
  /** The schedule that fired this entry, when origin is "scheduled". */
  automationId?: string;
}

export interface MessageProcessor {
  (message: string, imageMap?: Map<string, Buffer>): Promise<void>;
}

/**
 * Messages waiting for the current turn to finish.
 *
 * The queue is the authority for ordering and identity. Views subscribe to the
 * change events and redraw from `getAllMessages()` instead of keeping their
 * own copy, so removing or editing one entry cannot leave a stale row behind.
 */
class MessageQueue extends EventEmitter {
  private queue: QueuedMessage[] = [];
  private nextId = 1;

  constructor() {
    super();
  }

  async enqueueMessage(
    message: string,
    imageMap?: Map<string, Buffer>,
    history?: InputHistory,
    options: { origin?: QueuedMessage["origin"]; automationId?: string } = {},
  ): Promise<boolean> {
    const queuedMessage: QueuedMessage = {
      id: `queued-${this.nextId++}`,
      message,
      imageMap,
      timestamp: Date.now(),
      history,
      origin: options.origin ?? "user",
      automationId: options.automationId,
    };

    this.queue.push(queuedMessage);
    logger.debug("MessageQueue: Message queued", {
      queueLength: this.queue.length,
    });

    this.emit("messageQueued", queuedMessage);

    return true;
  }

  /**
   * The oldest waiting entry, without removing it. A caller that must decide
   * whether it can take the message yet (a slash command waits for the turn
   * boundary) peeks first and only then dequeues.
   */
  public peekNextMessage(): QueuedMessage | undefined {
    return this.queue[0];
  }

  /**
   * Dequeues and returns the next message to be processed (FIFO - oldest
   * first). Emits the dequeue so a view removes that row rather than guessing
   * that the whole queue was consumed.
   */
  public getNextMessage(): QueuedMessage | undefined {
    const next = this.queue.shift();
    if (next) {
      this.emit("messageDequeued", next);
    }
    return next;
  }

  /** Removes one entry by id, for the view's remove action. */
  public removeMessage(id: string): QueuedMessage | undefined {
    const index = this.queue.findIndex((entry) => entry.id === id);
    if (index === -1) {
      return undefined;
    }

    const [removed] = this.queue.splice(index, 1);
    this.emit("messageRemoved", removed);
    return removed;
  }

  /** Replaces the text of one entry, for the view's edit action. */
  public updateMessage(id: string, message: string): boolean {
    const entry = this.queue.find((candidate) => candidate.id === id);
    if (!entry || entry.message === message) {
      return false;
    }

    entry.message = message;
    this.emit("messageUpdated", entry);
    return true;
  }

  /**
   * Drops waiting entries. A reset drops all of them; an interrupt passes
   * `preserveScheduled` so stopping the current turn does not silently
   * cancel a scheduled run that fired into the queue behind it. Returns how
   * many entries remain.
   */
  public clearMessages(options: { preserveScheduled?: boolean } = {}): number {
    if (this.queue.length === 0) {
      return 0;
    }
    const removed = options.preserveScheduled
      ? this.queue.filter((entry) => entry.origin !== "scheduled")
      : [...this.queue];
    this.queue = options.preserveScheduled
      ? this.queue.filter((entry) => entry.origin === "scheduled")
      : [];
    // A cleared event resets the view; when scheduled entries survive, report
    // the removals one by one so those rows stay on screen.
    if (this.queue.length === 0) {
      this.emit("messageCleared");
    } else {
      for (const entry of removed) {
        this.emit("messageRemoved", entry);
      }
    }
    return this.queue.length;
  }

  /** A snapshot for a view that just mounted or needs to resync. */
  public getAllMessages(): readonly QueuedMessage[] {
    return [...this.queue];
  }

  getQueueLength(): number {
    return this.queue.length;
  }
}

export const messageQueue = new MessageQueue();
