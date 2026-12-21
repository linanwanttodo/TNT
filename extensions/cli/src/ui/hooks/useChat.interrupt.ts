import type { ChatHistoryItem } from "core/index.js";

/**
 * What one Esc press does, decided from the real running state - the abort
 * controllers and the turn-running flag - never from display state like
 * `isWaitingForResponse`, which lags a frame and used to be cleared by the
 * interrupt itself, swallowing the second press.
 *
 * - `compaction`: abort the compaction controller (it outranks the turn:
 *   a summary call is what is actually running).
 * - `turn`: abort the turn controller.
 * - `force`: the relevant controller is already aborted but the work has
 *   not unwound yet. Abort again, drop the queue, and reject any pending
 *   permission request so a tool gate cannot hold the turn open.
 * - `pending`: work is running (hooks, formatting, a pre-stream phase) but
 *   no controller exists yet; record the intent for the next checkpoint.
 * - `none`: nothing is running.
 *
 * The interrupt never settles display state. `isWaitingForResponse` and
 * friends are cleared by the turn's own finally block when the engine
 * actually returns; pretending otherwise is a fake stop.
 */
export type InterruptOutcome =
  "compaction" | "turn" | "force" | "pending" | "none";

export interface InterruptInput {
  /** Controller of the running compaction, if any. Presence means running. */
  compactionController: AbortController | null;
  /** Controller of the running turn, if any. Presence means running. */
  turnController: AbortController | null;
  /** A turn (including its pre-stream phases) is in flight. */
  turnRunning: boolean;
  /** A compaction is in flight, including its pre-controller phase. */
  compactionRunning: boolean;
}

export interface InterruptEffects {
  clearQueue: () => void;
  rejectPendingPermission: () => void;
  recordPendingIntent: () => void;
}

export function applyInterrupt(
  input: InterruptInput,
  effects: InterruptEffects,
): InterruptOutcome {
  const { compactionController, turnController } = input;

  if (compactionController) {
    const alreadyAborted = compactionController.signal.aborted;
    compactionController.abort();
    // A turn behind the compaction must not start once it unwinds.
    turnController?.abort();
    effects.clearQueue();
    if (alreadyAborted) {
      effects.rejectPendingPermission();
      return "force";
    }
    return "compaction";
  }

  if (turnController) {
    const alreadyAborted = turnController.signal.aborted;
    turnController.abort();
    effects.clearQueue();
    if (alreadyAborted) {
      effects.rejectPendingPermission();
      return "force";
    }
    return "turn";
  }

  if (input.turnRunning || input.compactionRunning) {
    effects.recordPendingIntent();
    effects.clearQueue();
    return "pending";
  }

  return "none";
}

export interface InterruptedSettlePlan {
  /**
   * The user message to hand back to the composer, when the turn produced
   * nothing worth keeping. The history tail is rolled back with it.
   */
  rollbackText?: string;
  /** Partial output exists and stays in the transcript. */
  keepPartial: boolean;
}

/** Index of the last item the reader can see; hidden harness rows do not count. */
function lastVisibleIndex(
  history: readonly ChatHistoryItem[],
  before = history.length,
): number {
  for (let index = before - 1; index >= 0; index--) {
    if (history[index].hidden !== true) {
      return index;
    }
  }
  return -1;
}

/**
 * How an aborted turn settles, decided once the engine has actually
 * returned - not at Esc time, when the engine may still append to the
 * history being rolled back. A turn with no answer gives the message back
 * for editing; a turn that produced text, reasoning, or tool calls keeps
 * the partial answer. Hidden harness reminders (user-role rows with
 * `hidden: true`) are model-only and never the turn being rolled back.
 */
export function planInterruptedSettle(
  history: readonly ChatHistoryItem[],
  accumulated: { text: string; reasoning: string },
  lastUserText: string | null,
): InterruptedSettlePlan {
  if (accumulated.text || accumulated.reasoning) {
    return { keepPartial: true };
  }

  const lastIndex = lastVisibleIndex(history);
  const last = history[lastIndex];
  if (!last) {
    return { keepPartial: false };
  }
  if (last.message.role === "user") {
    const content =
      typeof last.message.content === "string" ? last.message.content : "";
    return { rollbackText: lastUserText ?? content, keepPartial: false };
  }
  if (
    last.message.role === "assistant" &&
    !last.message.content &&
    !last.toolCallStates?.length
  ) {
    const previousIndex = lastVisibleIndex(history, lastIndex);
    const previous = history[previousIndex];
    if (previous?.message.role === "user") {
      const content =
        typeof previous.message.content === "string"
          ? previous.message.content
          : "";
      return { rollbackText: lastUserText ?? content, keepPartial: false };
    }
    return { keepPartial: false };
  }
  return { keepPartial: true };
}

/**
 * History with the rolled-back tail removed, per the settle plan. Trailing
 * hidden reminders go with the turn they followed.
 */
export function applyRollback(
  history: readonly ChatHistoryItem[],
): ChatHistoryItem[] {
  const lastIndex = lastVisibleIndex(history);
  const last = history[lastIndex];
  if (!last) {
    return [...history];
  }
  if (last.message.role === "user") {
    return history.slice(0, lastIndex);
  }
  if (
    last.message.role === "assistant" &&
    !last.message.content &&
    !last.toolCallStates?.length
  ) {
    const previousIndex = lastVisibleIndex(history, lastIndex);
    if (history[previousIndex]?.message.role === "user") {
      return history.slice(0, previousIndex);
    }
  }
  return [...history];
}
