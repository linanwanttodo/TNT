import { describe, expect, it } from "vitest";

import {
  ADVISOR_MAX_NOTES_PER_REVIEW,
  filterAdvisorNotes,
  formatAdvisorNotes,
  isNoiseNote,
  normalizeAdvisorNote,
} from "./advisorNotes.js";
import type { AdvisorNote } from "./advisorPrompt.js";

const note = (
  severity: AdvisorNote["severity"],
  text: string,
): AdvisorNote => ({
  severity,
  note: text,
});

describe("isNoiseNote", () => {
  it("treats a content-free phrase as noise however it is punctuated", () => {
    for (const phrase of [
      "Stop.",
      "*Stop*",
      "  stop  ",
      "LGTM!",
      "No issues.",
    ]) {
      expect(isNoiseNote(phrase), phrase).toBe(true);
    }
  });

  it("keeps a phrased finding", () => {
    expect(isNoiseNote("The test you quoted never ran.")).toBe(false);
    expect(isNoiseNote("You marked the item done while its test fails.")).toBe(
      false,
    );
  });

  it("normalizes case, width and punctuation to one key", () => {
    expect(normalizeAdvisorNote("  Stop!!  ")).toBe("stop");
    expect(normalizeAdvisorNote("ＡＢＣ")).toBe("abc");
  });
});

describe("filterAdvisorNotes", () => {
  it("drops noise without spending the review budget on it", () => {
    const notes = [
      note("nit", "Stop."),
      ...Array.from({ length: ADVISOR_MAX_NOTES_PER_REVIEW + 2 }, (_, index) =>
        note("concern", `Finding number ${index}`),
      ),
    ];

    const kept = filterAdvisorNotes(notes);

    expect(kept).toHaveLength(ADVISOR_MAX_NOTES_PER_REVIEW);
    expect(kept.every((entry) => !isNoiseNote(entry.note))).toBe(true);
  });

  it("drops a repeat at the same or a lower severity", () => {
    const delivered = [note("blocker", "The migration drops the index.")];
    const kept = filterAdvisorNotes(
      [
        note("concern", "The migration drops the index."),
        note("blocker", "The migration drops the index."),
      ],
      { delivered },
    );

    expect(kept).toEqual([]);
  });

  it("keeps an escalation of an earlier finding", () => {
    const delivered = [note("nit", "The retry loop has no cap.")];
    const kept = filterAdvisorNotes(
      [note("blocker", "The retry loop has no cap.")],
      { delivered },
    );

    expect(kept).toEqual([note("blocker", "The retry loop has no cap.")]);
  });

  it("keeps the first of two repeats inside one review", () => {
    const kept = filterAdvisorNotes([
      note("concern", "The parser skips the header."),
      note("concern", "The parser skips the header!"),
    ]);

    expect(kept).toEqual([note("concern", "The parser skips the header.")]);
  });

  it("respects a caller-supplied budget", () => {
    const kept = filterAdvisorNotes(
      [note("nit", "One"), note("nit", "Two"), note("nit", "Three")],
      { maxNotes: 2 },
    );

    expect(kept).toHaveLength(2);
  });
});

describe("formatAdvisorNotes", () => {
  it("marks each note with its severity and the guidance to weigh it", () => {
    const text = formatAdvisorNotes([note("blocker", "The test never ran.")]);

    expect(text).toBe(
      '<advisory severity="blocker" guidance="weigh, don\'t blindly obey">\nThe test never ran.\n</advisory>',
    );
  });

  it("separates several notes into their own elements", () => {
    const text = formatAdvisorNotes([
      note("concern", "First."),
      note("nit", "Second."),
    ]);

    expect(text.split("</advisory>")).toHaveLength(3);
  });
});
