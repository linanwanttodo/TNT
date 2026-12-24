import type { ChatHistoryItem } from "core/index.js";
import { describe, expect, it, vi } from "vitest";

import {
  AsyncCompactionManager,
  historyExtendsSnapshot,
  mergePreparedCompaction,
} from "core/compaction/asyncCompaction.js";

import type { CompactionResult } from "core/compaction/index.js";

function item(role: string, content: string): ChatHistoryItem {
  return { message: { role, content } as never, contextItems: [] };
}

function result(history: ChatHistoryItem[]): CompactionResult {
  return {
    compactedHistory: history,
    compactionIndex: 1,
    compactionContent: "summary",
  };
}

const tick = () => new Promise((resolve) => setTimeout(resolve, 0));

describe("AsyncCompactionManager", () => {
  it("prepares in the background and merges later items verbatim", async () => {
    const manager = new AsyncCompactionManager();
    const session = {};
    const snapshot = [item("system", "s"), item("user", "a")];
    const summary = item("assistant", "summary");
    const prepared = manager.maybePrepare(session, snapshot, async () =>
      result([snapshot[0], summary]),
    );
    expect(manager.status(session).status).toBe("preparing");
    await prepared!.promise;
    expect(manager.status(session).status).toBe("ready");

    const tail = [item("user", "b"), item("assistant", "c")];
    const merged = mergePreparedCompaction(prepared!, [...snapshot, ...tail]);
    expect(merged).toEqual([snapshot[0], summary, ...tail]);
  });

  it("does not start a second preparation while one is ready", async () => {
    const manager = new AsyncCompactionManager();
    const session = {};
    const run = vi.fn(async () => result([]));
    manager.maybePrepare(session, [item("user", "a")], run);
    await tick();
    manager.maybePrepare(session, [item("user", "a"), item("user", "b")], run);
    expect(run).toHaveBeenCalledTimes(1);
  });

  it("discards a preparation whose snapshot no longer prefixes history", async () => {
    const manager = new AsyncCompactionManager();
    const session = {};
    const snapshot = [item("user", "a")];
    const prepared = manager.maybePrepare(session, snapshot, async () =>
      result([item("assistant", "summary")]),
    );
    await prepared!.promise;
    expect(
      mergePreparedCompaction(prepared!, [item("user", "edited")]),
    ).toBeUndefined();
    expect(historyExtendsSnapshot(snapshot, [])).toBe(false);
  });

  it("failure is recorded and not retried until history grows", async () => {
    const manager = new AsyncCompactionManager();
    const session = {};
    const run = vi.fn(async () => {
      throw new Error("summarizer down");
    });
    const first = manager.maybePrepare(session, [item("user", "a")], run);
    await first!.promise;
    expect(manager.status(session).status).toBe("failed");
    manager.maybePrepare(session, [item("user", "a")], run);
    expect(run).toHaveBeenCalledTimes(1);
    manager.maybePrepare(session, [item("user", "a"), item("user", "b")], run);
    expect(run).toHaveBeenCalledTimes(2);
  });

  it("a declined run is blocked, not failed", async () => {
    const manager = new AsyncCompactionManager();
    const session = {};
    const prepared = manager.maybePrepare(
      session,
      [item("user", "a")],
      async () => undefined,
    );
    await prepared!.promise;
    expect(manager.status(session).status).toBe("blocked");
  });

  it("cancel aborts the background run", async () => {
    const manager = new AsyncCompactionManager();
    const session = {};
    let aborted = false;
    const prepared = manager.maybePrepare(
      session,
      [item("user", "a")],
      (signal) =>
        new Promise<CompactionResult | undefined>((resolve) => {
          signal.addEventListener("abort", () => {
            aborted = true;
            resolve(undefined);
          });
        }),
    );
    expect(manager.cancel(session)).toBe(true);
    await prepared!.promise;
    expect(aborted).toBe(true);
    expect(manager.status(session).status).toBe("idle");
  });

  it("timeout aborts a hung summarizer", async () => {
    const manager = new AsyncCompactionManager();
    const session = {};
    const prepared = manager.maybePrepare(
      session,
      [item("user", "a")],
      (signal) =>
        new Promise<CompactionResult | undefined>((resolve) => {
          signal.addEventListener("abort", () => resolve(undefined));
        }),
      { timeoutMs: 10 },
    );
    await prepared!.promise;
    expect(manager.status(session).status).toBe("failed");
  });

  it("an abandoned summary never merges", async () => {
    const manager = new AsyncCompactionManager();
    const session = {};
    const snapshot = [item("user", "a")];
    const prepared = manager.maybePrepare(session, snapshot, async () => ({
      ...result(snapshot),
      abandoned: true,
    }));
    await prepared!.promise;
    expect(mergePreparedCompaction(prepared!, snapshot)).toBeUndefined();
  });
});
