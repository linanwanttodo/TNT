import { describe, expect, it } from "vitest";

import { buildMemoryIndex, normalizeTokens, stemToken } from "./memoryIndex.js";
import type { MemoryHeader } from "./memoryTypes.js";

function header(
  overrides: Partial<MemoryHeader> & { slug: string },
): MemoryHeader {
  return {
    filePath: `/memory/${overrides.slug}.md`,
    scope: "global",
    type: "project",
    description: "",
    tags: [],
    updated: "2026-12-01",
    supersedes: [],
    mtimeMs: 0,
    bytes: 0,
    ...overrides,
  };
}

/**
 * The stemmer's job is to make one stored memory findable by the tense or the
 * plural a session happens to use, and nothing more. Every case below is a pair
 * that must meet or must not, because a stemmer that is merely "close" silently
 * merges unrelated memories.
 */
const VARIANT_TABLE: [string, string, boolean][] = [
  ["backup", "backups", true],
  ["test", "tests", true],
  ["cache", "caching", true],
  ["cache", "cached", true],
  ["commit", "commits", true],
  ["retry", "retries", true],
  ["retry", "retried", true],
  ["password", "pass", false],
  ["1Password", "pass", false],
  ["pool", "poll", false],
  ["code", "cookie", false],
  ["install", "installed", true],
];

describe("memory token normalisation", () => {
  it.each(VARIANT_TABLE)(
    "stems %s and %s as the same token: %s",
    (left, right, same) => {
      const [leftToken] = normalizeTokens(left);
      const [rightToken] = normalizeTokens(right);
      expect(leftToken).toBeDefined();
      expect(rightToken).toBeDefined();
      expect(leftToken === rightToken).toBe(same);
    },
  );

  it("splits camel case, underscores, hyphens and digit runs into words", () => {
    expect(normalizeTokens("vitest4Forks_pool-usage")).toEqual([
      "vitest4",
      "fork",
      "pool",
      "usag",
    ]);
  });

  it("keeps a digit run as a token and drops single digits", () => {
    expect(normalizeTokens("node20 v2 1")).toEqual(["node20", "v2"]);
  });

  it("drops stopwords so an incidental word cannot match a memory", () => {
    expect(normalizeTokens("the test for this is and it was")).toEqual([
      "test",
    ]);
  });

  it("de-duplicates and bounds the token list", () => {
    const tokens = normalizeTokens(
      `${Array(80).fill("deploy").join(" ")} rollback`,
    );
    expect(tokens).toEqual(["deploy", "rollback"]);
  });

  it("returns no tokens for empty or punctuation-only text", () => {
    expect(normalizeTokens("")).toEqual([]);
    expect(normalizeTokens("--- ,, !!!")).toEqual([]);
  });

  it("never grows a token while stemming", () => {
    for (const word of ["es", "ment", "ings", "e", "s"]) {
      expect(stemToken(word).length).toBeLessThanOrEqual(word.length);
    }
  });
});

describe("memory inverted index", () => {
  it("indexes the name, description and tags but not the body", () => {
    const index = buildMemoryIndex([
      header({
        slug: "vitest-forks-pool",
        description: "Integration tests use the forks pool",
        tags: ["ci"],
      }),
    ]);

    expect([...index.postings.keys()].sort()).toEqual([
      "ci",
      "fork",
      "integration",
      "pool",
      "test",
      "use",
      "vitest",
    ]);
    expect(index.postings.get("ci")).toEqual(["vitest-forks-pool"]);
  });

  it("orders headers newest first and breaks a tie on the slug", () => {
    const index = buildMemoryIndex([
      header({ slug: "b", updated: "2026-12-01" }),
      header({ slug: "a", updated: "2026-12-01" }),
      header({ slug: "c", updated: "2026-12-20" }),
    ]);
    expect(index.headers.map((entry) => entry.slug)).toEqual(["c", "a", "b"]);
  });
});
