import { describe, expect, it } from "vitest";

import type { MemoryEntry, MemoryHeader } from "./memoryTypes.js";
import {
  MAX_INDEX_CHARS,
  MAX_RECALL_BODY_CHARS,
  recallTextEntry,
  renderMemoryIndex,
  renderMemoryRecallEntry,
} from "./render.js";

const TODAY = "2026-12-24";

function header(
  overrides: Partial<MemoryHeader> & { slug: string },
): MemoryHeader {
  return {
    filePath: `/memory/${overrides.slug}.md`,
    scope: "global",
    type: "project",
    description: `${overrides.slug} description`,
    tags: [],
    updated: TODAY,
    supersedes: [],
    mtimeMs: 0,
    bytes: 0,
    ...overrides,
  };
}

function entry(
  overrides: Partial<MemoryEntry> & { slug: string },
): MemoryEntry {
  return {
    ...header(overrides),
    body: "A rule.",
    ...overrides,
  };
}

describe("the memory index block", () => {
  it("is empty when there is nothing to list", () => {
    expect(renderMemoryIndex([], TODAY)).toBe("");
  });

  it("gives one line per memory with its type, age and description", () => {
    const text = renderMemoryIndex(
      [
        header({
          slug: "vitest-pool",
          type: "feedback",
          updated: "2026-12-21",
          tags: ["ci"],
        }),
        header({ slug: "release", description: "Tag before the changelog" }),
      ],
      TODAY,
    );

    expect(text).toContain('<context name="memory-index">');
    expect(text).toContain(
      "vitest-pool | feedback | 3 days ago | vitest-pool description",
    );
    expect(text).toContain(
      "release | project | today | Tag before the changelog",
    );
    expect(text.trimEnd().endsWith("</context>")).toBe(true);
  });

  it("stays inside its character budget and says how many it left out", () => {
    const many = Array.from({ length: 200 }, (_, index) =>
      header({
        slug: `memory-${String(index).padStart(3, "0")}`,
        description: "x".repeat(110),
      }),
    );

    const text = renderMemoryIndex(many, TODAY);
    expect(text.length).toBeLessThanOrEqual(MAX_INDEX_CHARS);
    expect(text).toMatch(/\[\d+ more memories are not listed here/);
  });

  it("truncates one long description instead of one long line", () => {
    const text = renderMemoryIndex(
      [
        header({
          slug: "long",
          description: `${"word ".repeat(80)}end-marker`,
        }),
      ],
      TODAY,
    );
    expect(text).not.toContain("end-marker");
    expect(text.split("\n").every((line) => line.length <= 200)).toBe(true);
  });
});

describe("a recalled memory block", () => {
  it("names the age and the file, and warns when the memory is a snapshot", () => {
    const text = renderMemoryRecallEntry(
      recallTextEntry(
        entry({
          slug: "flaky",
          description: "Flaky CI test",
          updated: "2026-12-01",
          tags: ["ci"],
        }),
        23,
      ),
      TODAY,
    );

    expect(text).toContain('<context name="memory-recall" source="flaky">');
    expect(text).toContain("## flaky (updated 23 days ago)");
    expect(text).toContain("tags: ci");
    expect(text).toContain("snapshot from when the memory was written");
    expect(text).toContain("file: /memory/flaky.md");
    expect(text.trimEnd().endsWith("</context>")).toBe(true);
  });

  it("does not call today's memory a snapshot", () => {
    const text = renderMemoryRecallEntry(
      recallTextEntry(entry({ slug: "now" }), 0),
      TODAY,
    );
    expect(text).not.toContain("snapshot");
    expect(text).toContain("(updated today)");
  });

  it("truncates a long body and says where the rest is", () => {
    const body = "y".repeat(MAX_RECALL_BODY_CHARS + 500);
    const text = renderMemoryRecallEntry(
      recallTextEntry(entry({ slug: "long", body }), 0),
      TODAY,
    );

    expect(text).toContain("Body truncated: 500 characters");
    expect(text.length).toBeLessThan(MAX_RECALL_BODY_CHARS + 700);
  });

  it("keeps the block well under the recall budget", () => {
    const text = renderMemoryRecallEntry(
      recallTextEntry(entry({ slug: "big", body: "z".repeat(20_000) }), 0),
      TODAY,
    );
    expect(text.length).toBeLessThan(2_000);
  });
});
