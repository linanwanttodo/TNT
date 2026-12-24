import { t } from "core/i18n/index.js";
import type { ChatHistoryItem } from "core/index.js";
import { logger } from "core/util/log.js";

import { SessionStoreError, sessionStore } from "core/session/store.js";
import { abandonedIds, messageIdOf, parentsOf } from "core/session/tree.js";

import {
  getCurrentSession,
  getSessionHistoryGeneration,
  updateSessionHistory,
} from "core/session/index.js";

/**
 * Moving the conversation to another entry of the session tree.
 *
 * `switch` continues a branch that exists, so whatever the conversation leaves
 * behind is summarized into the new position: those entries stop being sent
 * once the conversation continues elsewhere. `derive` starts a new branch from
 * an earlier entry instead, and there is nothing to carry over - the old future
 * stays on disk as its own branch, and a summary of it would only restate the
 * turns the user is deliberately stepping back over.
 */
export type BranchMove = "switch" | "derive";

export interface MoveToTreeEntryOptions {
  /** The entry to continue from. */
  targetId: string;
  mode?: BranchMove;
  /**
   * Summarizes the branch being left and returns the entry that carries it.
   * The model call stays with the caller, the way compression takes its
   * summarizer as a parameter: this module owns no provider.
   */
  carryBranch?: (items: ChatHistoryItem[]) => Promise<ChatHistoryItem>;
}

export interface MoveToTreeEntryResult {
  history: ChatHistoryItem[];
  /** Where the conversation now continues from. */
  leafId: string | null;
  /** Entries of the branch that was left and is under the summary. */
  summarized: number;
  /** Why the branch could not be summarized; the move still happened. */
  summaryError?: string;
}

export async function moveToTreeEntry(
  options: MoveToTreeEntryOptions,
): Promise<MoveToTreeEntryResult> {
  const session = getCurrentSession();
  const tree = sessionStore.readTree(session.sessionId);
  if (!tree) {
    throw new Error(t("tree.noSession"));
  }
  if (!tree.nodes.some((node) => node.id === options.targetId)) {
    throw new Error(t("tree.unknownEntry", { id: options.targetId }));
  }

  const fromLeafId = tree.leafId;
  const leaving = abandonedIds(parentsOf(tree), fromLeafId, options.targetId);
  const generation = getSessionHistoryGeneration();

  let summaryItem: ChatHistoryItem | undefined;
  let summaryError: string | undefined;
  if ((options.mode ?? "switch") === "switch" && leaving.length > 0) {
    const attempt = await carryLeftBranch(
      session.sessionId,
      fromLeafId,
      leaving,
      options.carryBranch,
    );
    summaryItem = attempt.item;
    summaryError = attempt.error;
  }

  // A turn that landed while the summary was being written would be lost by the
  // checkout below, which installs a history computed before it started.
  if (getSessionHistoryGeneration() !== generation) {
    throw new Error(t("tree.changedDuringSummary"));
  }

  let checkedOut;
  try {
    checkedOut = sessionStore.checkout(session, {
      leafId: options.targetId,
      summaryItem,
      summaryOf: summaryItem
        ? { fromLeafId, entries: leaving.length }
        : undefined,
    });
  } catch (error) {
    throw new Error(checkoutRefusal(error));
  }
  updateSessionHistory(checkedOut.history);

  const result: MoveToTreeEntryResult = {
    history: checkedOut.history,
    leafId: checkedOut.leafId,
    summarized: summaryItem ? leaving.length : 0,
  };
  if (summaryError !== undefined) result.summaryError = summaryError;
  return result;
}

async function carryLeftBranch(
  sessionId: string,
  fromLeafId: string | null,
  leaving: readonly string[],
  carryBranch: MoveToTreeEntryOptions["carryBranch"],
): Promise<{ item?: ChatHistoryItem; error?: string }> {
  if (!carryBranch) {
    return { error: t("tree.noSummarizer") };
  }

  const chain = sessionStore.pathTo(sessionId, fromLeafId);
  if (!chain) return { error: t("tree.noSession") };
  const wanted = new Set(leaving);
  const items = chain.filter((item) => {
    const id = messageIdOf(item);
    return id !== undefined && wanted.has(id);
  });
  if (items.length === 0) return {};

  try {
    return { item: await carryBranch(items) };
  } catch (error) {
    logger.warn("Could not summarize the branch being left", {
      sessionId,
      entries: items.length,
      error: error instanceof Error ? error.message : String(error),
    });
    return { error: error instanceof Error ? error.message : String(error) };
  }
}

/**
 * The store's refusals are diagnostics; a reader of the picker gets the same
 * reason in their own language. Anything else passes through unchanged.
 */
function checkoutRefusal(error: unknown): string {
  if (error instanceof SessionStoreError) {
    if (error.code === "CONFLICT") return t("tree.changedOnDisk");
    if (error.code === "NOT_FOUND") return t("tree.missingEntry");
    if (error.code === "LEASED") return t("tree.leased");
  }
  return error instanceof Error ? error.message : String(error);
}
