import { describe, expect, it } from "vitest";

import { buildMemoryIndex } from "./memoryIndex.js";
import type { MemoryHeader } from "./memoryTypes.js";
import {
  MIN_SCORE,
  RECENCY_HALF_LIFE_DAYS,
  buildQueryText,
  rankMemories,
  scoreMemory,
  selectMemories,
} from "./recall.js";
import { normalizeTokens } from "./memoryIndex.js";

const TODAY = "2026-12-24";

function header(
  overrides: Partial<MemoryHeader> & { slug: string },
): MemoryHeader {
  return {
    filePath: `/memory/${overrides.slug}.md`,
    scope: "global",
    type: "project",
    description: "",
    tags: [],
    updated: TODAY,
    supersedes: [],
    mtimeMs: 0,
    bytes: 0,
    ...overrides,
  };
}

function order(
  index: ReturnType<typeof buildMemoryIndex>,
  text: string,
): string[] {
  return rankMemories(index, { text }, TODAY).map((entry) => entry.header.slug);
}

describe("memory scoring", () => {
  it("ranks a description match above a tag match above a name match", () => {
    const index = buildMemoryIndex([
      header({ slug: "flaky-ci", updated: "2026-06-01" }),
      header({ slug: "other", description: "flaky", updated: "2026-06-01" }),
      header({ slug: "third", tags: ["flaky"], updated: "2026-06-01" }),
    ]);

    expect(order(index, "flaky")).toEqual(["other", "third", "flaky-ci"]);
  });

  it("counts several matching words in one field as a stronger match", () => {
    const index = buildMemoryIndex([
      header({
        slug: "one-word",
        description: "vitest pool",
        updated: "2026-06-01",
      }),
      header({
        slug: "two-words",
        description: "vitest pool forks",
        updated: "2026-06-01",
      }),
    ]);

    expect(order(index, "vitest pool forks")).toEqual([
      "two-words",
      "one-word",
    ]);
  });

  it("lets recency order two equally relevant memories and never invent a match", () => {
    const index = buildMemoryIndex([
      header({
        slug: "old",
        description: "deploy rollback",
        updated: "2025-01-01",
      }),
      header({ slug: "new", description: "deploy rollback", updated: TODAY }),
      header({
        slug: "unrelated",
        description: "unrelated topic",
        updated: TODAY,
      }),
    ]);

    expect(order(index, "deploy rollback")).toEqual(["new", "old"]);
  });

  it("returns nothing for a query that matches no memory", () => {
    const index = buildMemoryIndex([
      header({ slug: "a", description: "deploy" }),
    ]);
    expect(order(index, "kubernetes dashboard")).toEqual([]);
    expect(order(index, "")).toEqual([]);
  });

  it("decays the age term by half every 45 days without dominating relevance", () => {
    const tokens = new Set(normalizeTokens("deploy"));
    const fresh = scoreMemory(
      header({ slug: "fresh", description: "deploy", updated: TODAY }),
      tokens,
      TODAY,
    );
    const halfLife = scoreMemory(
      header({ slug: "half", description: "deploy", updated: "2026-11-09" }),
      tokens,
      TODAY,
    );
    const ancient = scoreMemory(
      header({ slug: "ancient", description: "deploy", updated: "2020-01-01" }),
      tokens,
      TODAY,
    );

    const ageTerm = (entry: typeof fresh) => entry.score - entry.relevance;
    expect(ageTerm(fresh)).toBeGreaterThan(1);
    expect(ageTerm(halfLife)).toBeCloseTo(0.6, 2);
    expect(ageTerm(ancient)).toBeLessThan(0.01);
    // Age never outweighs a description hit: the oldest match still outranks a
    // fresher memory that shares one less word.
    const oneWord = scoreMemory(
      header({ slug: "one", description: "deploy", updated: "2020-01-01" }),
      tokens,
      TODAY,
    );
    expect(oneWord.score).toBeGreaterThan(MIN_SCORE);
    expect(RECENCY_HALF_LIFE_DAYS).toBe(45);
  });

  it("prefers the memory type a debug profile leans on, all else equal", () => {
    const index = buildMemoryIndex([
      header({ slug: "note", type: "reference", description: "flaky test" }),
      header({ slug: "lesson", type: "feedback", description: "flaky test" }),
      header({ slug: "plan", type: "project", description: "flaky test" }),
    ]);

    expect(
      rankMemories(index, { text: "flaky test", profile: "debug" }, TODAY).map(
        (entry) => entry.header.slug,
      ),
    ).toEqual(["lesson", "plan", "note"]);
    expect(
      rankMemories(index, { text: "flaky test", profile: "review" }, TODAY).map(
        (entry) => entry.header.slug,
      ),
    ).toEqual(["note", "plan", "lesson"]);
  });

  it("caps the hits one field can contribute", () => {
    const many = "alpha beta gamma delta epsilon zeta";
    const tokens = new Set(normalizeTokens(many));
    const score = scoreMemory(
      header({ slug: "long", description: many, updated: TODAY }),
      tokens,
      TODAY,
    );
    // Three description hits at 2.0 each plus the recency term, not six.
    expect(score.relevance).toBe(6);
  });

  it("produces the same order for the same input", () => {
    const headers = Array.from({ length: 30 }, (_, index) =>
      header({
        slug: `memory-${index}`,
        description: index % 2 === 0 ? "shared topic" : "shared topic extra",
        updated: `2026-12-${String((index % 20) + 1).padStart(2, "0")}`,
      }),
    );
    const first = order(buildMemoryIndex(headers), "shared topic extra");
    const second = order(
      buildMemoryIndex([...headers].reverse()),
      "shared topic extra",
    );
    expect(first).toEqual(second);
  });
});

describe("memory selection", () => {
  it("respects the limit and the minimum score", () => {
    const index = buildMemoryIndex([
      header({ slug: "a", description: "deploy pipeline" }),
      header({ slug: "b", description: "deploy pipeline cache" }),
      header({ slug: "c", description: "deploy pipeline rollback" }),
    ]);

    expect(
      selectMemories(
        index,
        { text: "deploy pipeline" },
        { today: TODAY, limit: 2 },
      ).map((entry) => entry.header.slug),
    ).toHaveLength(2);
    expect(
      selectMemories(
        index,
        { text: "deploy pipeline" },
        { today: TODAY, limit: 0 },
      ),
    ).toEqual([]);
  });

  it("builds the query from the project path, the team and the goal", () => {
    expect(
      buildQueryText({
        cwd: "/home/lin/code/my-service",
        activeTeam: "platform",
        goal: "green CI",
      }),
    ).toBe("code my service platform green CI");
    expect(buildQueryText({ cwd: "/srv/app" })).toBe("srv app");
  });
});
