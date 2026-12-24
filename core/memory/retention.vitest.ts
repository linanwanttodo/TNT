import { describe, expect, it } from "vitest";

import type { MemoryHeader } from "./memoryTypes.js";
import {
  DEFAULT_MAX_ACTIVE,
  duplicateGroups,
  formatMemoryAge,
  isExpired,
  isSnapshot,
  planRetention,
  supersededSlugs,
} from "./retention.js";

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

describe("memory expiry", () => {
  it("retires a memory on its expiry date, not after it", () => {
    expect(isExpired(header({ slug: "a", expires: TODAY }), TODAY)).toBe(true);
    expect(isExpired(header({ slug: "a", expires: "2026-12-25" }), TODAY)).toBe(
      false,
    );
    expect(isExpired(header({ slug: "a" }), TODAY)).toBe(false);
  });

  it("keeps a non-expiring memory and archives the expired one by name", () => {
    const plan = planRetention(
      [
        header({ slug: "keeper" }),
        header({ slug: "stale", expires: "2026-01-01" }),
      ],
      { today: TODAY },
    );

    expect(plan.active.map((entry) => entry.slug)).toEqual(["keeper"]);
    expect(plan.archived).toEqual([
      { header: expect.objectContaining({ slug: "stale" }), reason: "expired" },
    ]);
  });
});

describe("memory superseding", () => {
  it("archives the slug another memory replaces", () => {
    const plan = planRetention(
      [
        header({ slug: "old-advice" }),
        header({ slug: "new-advice", supersedes: ["old-advice"] }),
      ],
      { today: TODAY },
    );

    expect(plan.active.map((entry) => entry.slug)).toEqual(["new-advice"]);
    expect(
      plan.archived.map((entry) => [entry.header.slug, entry.reason]),
    ).toEqual([["old-advice", "superseded"]]);
  });

  it("does not let an expired memory replace anything", () => {
    const headers = [
      header({ slug: "old-advice" }),
      header({
        slug: "new-advice",
        supersedes: ["old-advice"],
        expires: "2026-01-01",
      }),
    ];
    expect([...supersededSlugs(headers, TODAY)]).toEqual([]);

    const plan = planRetention(headers, { today: TODAY });
    expect(plan.active.map((entry) => entry.slug)).toEqual(["old-advice"]);
  });

  it("ignores a memory that claims to replace itself", () => {
    expect([
      ...supersededSlugs(
        [header({ slug: "self", supersedes: ["self"] })],
        TODAY,
      ),
    ]).toEqual([]);
  });
});

describe("memory capacity", () => {
  it("keeps the newest memories and archives the oldest past the ceiling", () => {
    const headers = Array.from({ length: 205 }, (_, index) =>
      header({
        slug: `memory-${String(index).padStart(3, "0")}`,
        updated: `2026-11-${String((index % 28) + 1).padStart(2, "0")}`,
      }),
    );

    const plan = planRetention(headers, { today: TODAY });
    expect(plan.active).toHaveLength(DEFAULT_MAX_ACTIVE);
    expect(plan.archived).toHaveLength(5);
    expect(new Set(plan.archived.map((entry) => entry.reason))).toEqual(
      new Set(["over-capacity"]),
    );
    // Nothing is lost: every input memory is either active or archived.
    const names = new Set([
      ...plan.active.map((entry) => entry.slug),
      ...plan.archived.map((entry) => entry.header.slug),
    ]);
    expect(names.size).toBe(headers.length);

    const oldestActive = plan.active[plan.active.length - 1].updated;
    for (const entry of plan.archived) {
      expect(entry.header.updated <= oldestActive).toBe(true);
    }
  });

  it("honours an explicit ceiling", () => {
    const plan = planRetention(
      [
        header({ slug: "a", updated: "2026-12-01" }),
        header({ slug: "b", updated: "2026-12-02" }),
      ],
      { today: TODAY, maxActive: 1 },
    );
    expect(plan.active.map((entry) => entry.slug)).toEqual(["b"]);
    expect(plan.archived.map((entry) => entry.header.slug)).toEqual(["a"]);
  });

  it("sorts the active set newest first even when nothing is archived", () => {
    const plan = planRetention(
      [
        header({ slug: "b", updated: "2026-12-01" }),
        header({ slug: "a", updated: "2026-12-20" }),
      ],
      { today: TODAY },
    );
    expect(plan.active.map((entry) => entry.slug)).toEqual(["a", "b"]);
  });
});

describe("duplicate memories", () => {
  it("reports two files that describe one thing, ignoring case and spacing", () => {
    const groups = duplicateGroups([
      header({ slug: "vitest-pool", description: "Use the forks pool for CI" }),
      header({ slug: "ci-vitest", description: "use the  forks pool for CI " }),
      header({ slug: "other", description: "Something else" }),
    ]);
    expect(groups).toEqual([
      {
        description: "use the forks pool for ci",
        slugs: ["ci-vitest", "vitest-pool"],
      },
    ]);
  });

  it("reports nothing for distinct descriptions or an empty one", () => {
    expect(
      duplicateGroups([
        header({ slug: "a", description: "one" }),
        header({ slug: "b", description: "two" }),
        header({ slug: "c", description: "" }),
        header({ slug: "d", description: "" }),
      ]),
    ).toEqual([]);
  });
});

describe("memory age wording", () => {
  it("says today, yesterday, then a day count", () => {
    expect(formatMemoryAge(TODAY, TODAY)).toBe("today");
    expect(formatMemoryAge("2026-12-23", TODAY)).toBe("yesterday");
    expect(formatMemoryAge("2026-11-07", TODAY)).toBe("47 days ago");
  });

  it("treats a future date as today rather than a negative age", () => {
    expect(formatMemoryAge("2027-01-01", TODAY)).toBe("today");
  });

  it("marks anything older than a day as a snapshot", () => {
    expect(isSnapshot(TODAY, TODAY)).toBe(false);
    expect(isSnapshot("2026-12-23", TODAY)).toBe(false);
    expect(isSnapshot("2026-12-22", TODAY)).toBe(true);
  });
});
