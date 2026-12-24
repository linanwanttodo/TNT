import { describe, expect, it } from "vitest";

import { PeerBoard, truncateToBytes, utf8Bytes } from "core/peer/board.js";

describe("PeerBoard", () => {
  it("caps one message in bytes and marks the truncation", () => {
    const board = new PeerBoard({
      replicas: 3,
      messageCapBytes: 64,
      maxMessages: 10,
    });
    const result = board.post({
      from: 0,
      round: 1,
      kind: "conclusion",
      content: "x".repeat(500),
    });
    expect(result).toEqual({ accepted: true, truncated: true });
    const [entry] = board.all();
    expect(entry.bytes).toBeLessThanOrEqual(64);
    expect(entry.content).toContain("[truncated at the board message cap]");
    expect(board.stats().truncatedMessages).toBe(1);
  });

  it("truncates on code-point boundaries, not UTF-16 units", () => {
    const text = "结论".repeat(50) + "🙂".repeat(50);
    const { text: cut, truncated } = truncateToBytes(text, 100);
    expect(truncated).toBe(true);
    expect(utf8Bytes(cut)).toBeLessThanOrEqual(100);
    expect(cut).not.toContain("�");
  });

  it("refuses empty posts and posts past the board cap, counting both", () => {
    const board = new PeerBoard({
      replicas: 2,
      messageCapBytes: 1024,
      maxMessages: 1,
    });
    expect(
      board.post({ from: 0, round: 1, kind: "conclusion", content: "  " }),
    ).toEqual({ accepted: false, truncated: false, reason: "empty" });
    board.post({ from: 0, round: 1, kind: "conclusion", content: "found it" });
    expect(
      board.post({ from: 1, round: 1, kind: "conclusion", content: "me too" }),
    ).toEqual({ accepted: false, truncated: false, reason: "board-full" });
    expect(board.stats().droppedMessages).toBe(2);
    expect(board.stats().messages).toBe(1);
  });

  it("snapshots carry only the latest conclusion per other replica", () => {
    const board = new PeerBoard({
      replicas: 3,
      messageCapBytes: 1024,
      maxMessages: 20,
    });
    board.post({ from: 0, round: 1, kind: "conclusion", content: "old A" });
    board.post({ from: 1, round: 1, kind: "conclusion", content: "B one" });
    board.post({ from: 0, round: 2, kind: "conclusion", content: "new A" });
    board.post({
      from: 2,
      round: 2,
      kind: "failure",
      content: "No conclusion. boom",
    });

    const snapshot = board.snapshotFor(1);
    expect(snapshot).toContain("new A");
    expect(snapshot).not.toContain("old A");
    expect(snapshot).not.toContain("B one");
    expect(snapshot).toContain("peer-3 failed in round 2");
    expect(snapshot).toContain("boom");
  });

  it("states the snapshot byte bound a replica can be handed", () => {
    const board = new PeerBoard({
      replicas: 5,
      messageCapBytes: 8192,
      maxMessages: 20,
    });
    for (let replica = 0; replica < 5; replica += 1) {
      board.post({
        from: replica,
        round: 1,
        kind: "conclusion",
        content: "y".repeat(50_000),
      });
    }
    const stats = board.stats();
    expect(stats.snapshotByteBound).toBe(4 * 8192);
    // The actual snapshot respects the bound plus per-entry headers.
    const snapshot = board.snapshotFor(0);
    expect(utf8Bytes(snapshot)).toBeLessThanOrEqual(
      stats.snapshotByteBound + 4 * 64,
    );
    expect(stats.storedBytes).toBeLessThanOrEqual(5 * 8192);
  });
});
