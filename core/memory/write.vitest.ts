import { describe, expect, it } from "vitest";

import { parseMemory } from "./memoryTypes.js";
import {
  formatMemoryFile,
  isSafeTeamName,
  isWithinMemoryDir,
  slugify,
} from "./write.js";

describe("writing a memory file", () => {
  it("round-trips through the reader with the same fields", () => {
    const formatted = formatMemoryFile({
      description: "Integration tests need the forks pool",
      body: "Because the threads pool runs out of memory on CI.",
      type: "feedback",
      tags: ["Test", "ci"],
      now: new Date("2026-12-24T10:00:00Z"),
    });

    expect(formatted.problems).toEqual([]);
    const entry = parseMemory(formatted.content ?? "", {
      filePath: "/memory/vitest-pool.md",
      scope: "project",
      mtimeMs: Date.parse("2026-12-24T10:00:00Z"),
      bytes: formatted.content?.length ?? 0,
    });

    expect(entry).toMatchObject({
      slug: "vitest-pool",
      description: "Integration tests need the forks pool",
      type: "feedback",
      tags: ["test", "ci"],
      updated: "2026-12-24",
      body: "Because the threads pool runs out of memory on CI.",
    });
  });

  it("quotes a description YAML would otherwise misread", () => {
    const formatted = formatMemoryFile({
      description: "Rollback: keep the previous image tag",
      body: "Body",
      type: "project",
    });
    expect(formatted.content).toContain(
      'description: "Rollback: keep the previous image tag"',
    );

    const entry = parseMemory(formatted.content ?? "", {
      filePath: "/memory/rollback.md",
      scope: "project",
      mtimeMs: 0,
      bytes: 0,
    });
    expect(entry.description).toBe("Rollback: keep the previous image tag");
  });

  it("quotes descriptions YAML would resolve to non-strings", () => {
    for (const description of ["true", "123", "null", "2026-12-24"]) {
      const formatted = formatMemoryFile({
        description,
        body: "Body",
        type: "project",
      });
      const entry = parseMemory(formatted.content ?? "", {
        filePath: "/memory/scalar.md",
        scope: "project",
        mtimeMs: 0,
        bytes: 0,
      });
      expect(entry.description).toBe(description);
    }
  });

  it("refuses a body over the limit instead of truncating it", () => {
    const formatted = formatMemoryFile({
      description: "Too long",
      body: "x".repeat(4001),
      type: "project",
    });
    expect(formatted.content).toBeUndefined();
    expect(formatted.problems.join(" ")).toContain("over the 4000 limit");
  });

  it("requires a description and a body", () => {
    expect(
      formatMemoryFile({ description: "  ", body: "b", type: "project" })
        .problems,
    ).toContain("a memory needs a description");
    expect(
      formatMemoryFile({ description: "d", body: "  ", type: "project" })
        .problems,
    ).toContain("a memory needs a body");
  });
});

describe("memory names", () => {
  it("builds a slug from the first words of a note", () => {
    expect(slugify("Integration tests need the forks pool on CI")).toBe(
      "integration-tests-need-the-forks-pool",
    );
    expect(slugify("---")).toBe("memory");
    expect(slugify("1Password keeps the vault")).toBe(
      "1password-keeps-the-vault",
    );
  });

  it("rejects a team name that could leave its directory", () => {
    expect(isSafeTeamName("platform")).toBe(true);
    expect(isSafeTeamName("team-1.2")).toBe(true);
    expect(isSafeTeamName("../escape")).toBe(false);
    expect(isSafeTeamName("a/b")).toBe(false);
    expect(isSafeTeamName("")).toBe(false);
  });

  it("keeps a write inside the directory it names", () => {
    expect(
      isWithinMemoryDir("/home/u/.tnt/memory", "/home/u/.tnt/memory/a.md"),
    ).toBe(true);
    expect(
      isWithinMemoryDir("/home/u/.tnt/memory", "/home/u/.tnt/memory/a/b.md"),
    ).toBe(true);
    expect(
      isWithinMemoryDir("/home/u/.tnt/memory", "/home/u/.tnt/memory-evil/a.md"),
    ).toBe(false);
    expect(
      isWithinMemoryDir("/home/u/.tnt/memory", "/home/u/.tnt/memory/../x.md"),
    ).toBe(false);
    expect(
      isWithinMemoryDir("/home/u/.tnt/memory", "/home/u/.tnt/memory"),
    ).toBe(false);
  });
});
