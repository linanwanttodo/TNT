import { afterEach, describe, expect, it } from "vitest";

import {
  clearDeliveredNotes,
  deliveredNotes,
  rememberDeliveredNotes,
} from "./advisorStore.js";
import type { AdvisorNote } from "./advisorPrompt.js";

const note = (text: string): AdvisorNote => ({
  severity: "concern",
  note: text,
});

describe("advisorStore", () => {
  const sessions = ["session-a", "session-b"];

  afterEach(() => {
    for (const session of sessions) clearDeliveredNotes(session);
  });

  it("keeps each session's notes to itself", () => {
    rememberDeliveredNotes("session-a", [note("first")]);

    expect(deliveredNotes("session-a")).toEqual([note("first")]);
    expect(deliveredNotes("session-b")).toEqual([]);
  });

  it("appends later reviews after earlier ones", () => {
    rememberDeliveredNotes("session-a", [note("first")]);
    rememberDeliveredNotes("session-a", [note("second")]);

    expect(deliveredNotes("session-a").map((entry) => entry.note)).toEqual([
      "first",
      "second",
    ]);
  });

  it("ignores an empty review", () => {
    rememberDeliveredNotes("session-a", []);

    expect(deliveredNotes("session-a")).toEqual([]);
  });

  it("caps how many notes a session remembers", () => {
    rememberDeliveredNotes(
      "session-a",
      Array.from({ length: 100 }, (_, index) => note(`note-${index}`)),
    );

    const remembered = deliveredNotes("session-a");
    expect(remembered).toHaveLength(64);
    expect(remembered[0].note).toBe("note-36");
    expect(remembered[remembered.length - 1].note).toBe("note-99");
  });

  it("forgets a session's notes when asked", () => {
    rememberDeliveredNotes("session-a", [note("first")]);
    clearDeliveredNotes("session-a");

    expect(deliveredNotes("session-a")).toEqual([]);
  });
});
