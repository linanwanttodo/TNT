import { describe, expect, it } from "vitest";

import {
  isStaleHistoryPrefix,
  isStaleTurnHistory,
} from "./sessionSaveGuard";

const item = (role: string, content: string) => ({
  message: { role, content },
});

describe("isStaleHistoryPrefix", () => {
  const authoritative = [
    item("user", "hi"),
    item("assistant", "working"),
    item("assistant", "done"),
  ];

  it("flags a shorter exact prefix as stale", () => {
    expect(isStaleHistoryPrefix(authoritative.slice(0, 2), authoritative)).toBe(
      true,
    );
    expect(isStaleHistoryPrefix([], authoritative)).toBe(true);
  });

  it("does not flag equal, longer, or merely different histories", () => {
    expect(isStaleHistoryPrefix(authoritative, authoritative)).toBe(false);
    expect(
      isStaleHistoryPrefix(
        [...authoritative, item("user", "next")],
        authoritative,
      ),
    ).toBe(false);
    // The GUI's own post-turn copy may differ in representation; a
    // differing item means it is not the pre-turn snapshot.
    expect(
      isStaleHistoryPrefix(
        [item("user", "hi"), item("assistant", "edited")],
        authoritative,
      ),
    ).toBe(false);
    expect(isStaleHistoryPrefix("nope", authoritative)).toBe(false);
    expect(isStaleHistoryPrefix(authoritative.slice(0, 1), null)).toBe(false);
  });
});

describe("isStaleTurnHistory", () => {
  const disk = [item("user", "hi"), item("assistant", "done")];

  it("allows the normal flow: GUI copy equals disk plus the new message", () => {
    expect(isStaleTurnHistory([...disk, item("user", "next")], disk)).toBe(
      false,
    );
    expect(isStaleTurnHistory([item("user", "first")], [])).toBe(false);
  });

  it("flags a turn started from a copy missing the disk tail", () => {
    expect(
      isStaleTurnHistory([item("user", "hi"), item("user", "next")], disk),
    ).toBe(true);
  });

  it("does not flag a diverged copy it cannot prove stale", () => {
    expect(
      isStaleTurnHistory(
        [item("user", "different"), item("user", "next")],
        disk,
      ),
    ).toBe(false);
    expect(isStaleTurnHistory([], disk)).toBe(false);
  });
});
