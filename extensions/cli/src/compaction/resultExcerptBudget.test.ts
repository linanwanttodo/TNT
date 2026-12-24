import { DEFAULT_TOOL_RESULT_EXCERPT_CHARS } from "core/util/toolResultCompaction.js";
import { describe, expect, it } from "vitest";

import { compactedResultExcerptCharsForTool } from "core/compaction/resultExcerptBudget.js";

describe("compactedResultExcerptCharsForTool", () => {
  it("keeps the existing ceiling on a wide window", () => {
    expect(compactedResultExcerptCharsForTool("Read", 200_000)).toBe(
      DEFAULT_TOOL_RESULT_EXCERPT_CHARS,
    );
    expect(compactedResultExcerptCharsForTool("Search", 200_000)).toBe(
      DEFAULT_TOOL_RESULT_EXCERPT_CHARS,
    );
    expect(compactedResultExcerptCharsForTool("Bash", 200_000)).toBe(
      DEFAULT_TOOL_RESULT_EXCERPT_CHARS,
    );
  });

  it("trims old excerpts by class on a small window", () => {
    const read = compactedResultExcerptCharsForTool("Read", 8_000);
    const bash = compactedResultExcerptCharsForTool("Bash", 8_000);
    const search = compactedResultExcerptCharsForTool("Search", 8_000);
    const other = compactedResultExcerptCharsForTool("Todo", 8_000);

    expect(read).toBe(1_600);
    expect(bash).toBe(960);
    expect(search).toBe(800);
    expect(other).toBe(640);
    expect(read!).toBeGreaterThan(bash!);
    expect(bash!).toBeGreaterThan(search!);
  });

  it("leaves the core default in charge without a usable window", () => {
    expect(
      compactedResultExcerptCharsForTool("Read", undefined),
    ).toBeUndefined();
    expect(compactedResultExcerptCharsForTool("Read", 0)).toBeUndefined();
    expect(compactedResultExcerptCharsForTool("Read", -1)).toBeUndefined();
    expect(
      compactedResultExcerptCharsForTool("Read", Number.NaN),
    ).toBeUndefined();
  });

  it("never returns a zero budget for a tiny window", () => {
    expect(compactedResultExcerptCharsForTool("Read", 1)).toBe(1);
  });
});
