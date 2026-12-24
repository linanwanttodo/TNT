import * as fs from "fs";
import * as os from "os";
import * as path from "path";

import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { buildMemoryIndex } from "./memoryIndex.js";
import { memoryLocations, type MemoryLocation } from "./locations.js";
import { normalizeTokens } from "./memoryIndex.js";
import { rankMemories } from "./recall.js";
import { scanMemoryDirs, readMemoryEntry } from "./scan.js";

const TODAY = "2026-12-24";

describe("scanning the memory store", () => {
  let root = "";
  let home = "";
  let cwd = "";

  const write = (relative: string, content: string): string => {
    const filePath = path.join(root, relative);
    fs.mkdirSync(path.dirname(filePath), { recursive: true });
    fs.writeFileSync(filePath, content);
    return filePath;
  };

  const locations = (activeTeam?: string): MemoryLocation[] =>
    memoryLocations({ home, cwd, ...(activeTeam ? { activeTeam } : {}) });

  beforeEach(() => {
    root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-memory-"));
    home = path.join(root, "home");
    cwd = path.join(root, "project");
    fs.mkdirSync(home, { recursive: true });
    fs.mkdirSync(cwd, { recursive: true });
  });

  afterEach(() => {
    fs.rmSync(root, { recursive: true, force: true });
  });

  it("reads the frontmatter of a well-formed memory", () => {
    write(
      "project/.tnt/memory/vitest-pool.md",
      [
        "---",
        "description: Integration tests need the forks pool",
        "type: feedback",
        "updated: 2026-12-20",
        "created: 2026-10-01",
        "expires: 2027-03-01",
        "tags: [test, ci]",
        "supersedes: [old-vitest]",
        "---",
        "Use vitest run --pool=forks.",
        "",
      ].join("\n"),
    );

    const { headers } = scanMemoryDirs(locations(), { today: TODAY });
    expect(headers).toHaveLength(1);
    expect(headers[0]).toMatchObject({
      slug: "vitest-pool",
      scope: "project",
      type: "feedback",
      description: "Integration tests need the forks pool",
      tags: ["test", "ci"],
      updated: "2026-12-20",
      created: "2026-10-01",
      expires: "2027-03-01",
      supersedes: ["old-vitest"],
    });
  });

  it("degrades a file with no frontmatter to a legacy memory instead of dropping it", () => {
    write(
      "home/memory/handwritten.md",
      "Always run the typecheck before pushing.\n",
    );

    const { headers } = scanMemoryDirs(locations(), { today: TODAY });
    expect(headers).toHaveLength(1);
    expect(headers[0]).toMatchObject({
      slug: "handwritten",
      type: "legacy",
      description: "Always run the typecheck before pushing.",
    });
    // No `updated` in the file: the file's own modification date is the age.
    expect(headers[0].updated).toMatch(/^\d{4}-\d{2}-\d{2}$/);
  });

  it("survives broken YAML, a directory named like a memory and a missing root", () => {
    write(
      "home/memory/broken.md",
      "---\ndescription: [unclosed\ntype: feedback\n---\nbody\n",
    );
    fs.mkdirSync(path.join(home, "memory", "not-a-memory.md"), {
      recursive: true,
    });
    write(
      "home/memory/ok.md",
      "---\ndescription: fine\ntype: project\n---\nbody\n",
    );
    fs.mkdirSync(path.join(cwd, ".tnt", "memory"), { recursive: true });

    const { headers } = scanMemoryDirs(locations(), { today: TODAY });
    const slugs = headers.map((header) => header.slug).sort();
    expect(slugs).toEqual(["broken", "ok"]);
    for (const header of headers) {
      expect(() => readMemoryEntry(header)).not.toThrow();
    }
  });

  it("does not scan the archive directory that retention writes", () => {
    write(
      "home/memory/active.md",
      "---\ndescription: active\ntype: project\n---\nbody\n",
    );
    write(
      "home/memory/archive/retired.md",
      "---\ndescription: retired\ntype: project\n---\nbody\n",
    );

    expect(
      scanMemoryDirs(locations(), { today: TODAY }).headers.map((h) => h.slug),
    ).toEqual(["active"]);
  });

  it("drops an expired memory before it can be recalled", () => {
    write(
      "home/memory/expired.md",
      "---\ndescription: old deploy steps\ntype: project\nupdated: 2026-01-01\nexpires: 2026-06-01\n---\nbody\n",
    );
    write(
      "home/memory/fresh.md",
      "---\ndescription: new deploy steps\ntype: project\n---\nbody\n",
    );

    const { headers } = scanMemoryDirs(locations(), { today: TODAY });
    expect(headers.map((header) => header.slug)).toEqual(["fresh"]);

    const index = buildMemoryIndex(headers);
    const ranked = rankMemories(index, { text: "deploy steps" }, TODAY);
    expect(ranked.map((entry) => entry.header.slug)).toEqual(["fresh"]);
  });

  it("lets the project memory win over a global one with the same name", () => {
    write(
      "home/memory/deploy.md",
      "---\ndescription: global deploy\ntype: project\n---\nglobal\n",
    );
    write(
      "project/.tnt/memory/deploy.md",
      "---\ndescription: project deploy\ntype: project\n---\nproject\n",
    );

    const { headers } = scanMemoryDirs(locations(), { today: TODAY });
    expect(headers).toHaveLength(1);
    expect(headers[0]).toMatchObject({
      slug: "deploy",
      scope: "project",
      description: "project deploy",
    });
  });

  it("reads a team memory from the roster root and only for the active team", () => {
    write(
      "home/teams/platform/memory/review-deadline.md",
      "---\ndescription: reviews land within a day\ntype: project\n---\nbody\n",
    );

    expect(scanMemoryDirs(locations(), { today: TODAY }).headers).toEqual([]);
    const withTeam = scanMemoryDirs(locations("platform"), { today: TODAY });
    expect(withTeam.headers).toHaveLength(1);
    expect(withTeam.headers[0]).toMatchObject({
      scope: "team",
      team: "platform",
    });
  });

  it("reads a body for the entries that are injected", () => {
    write(
      "home/memory/body.md",
      "---\ndescription: has a body\ntype: project\n---\nBODY-LINE-ONE\nBODY-LINE-TWO\n",
    );

    const [header] = scanMemoryDirs(locations(), { today: TODAY }).headers;
    const entry = readMemoryEntry(header);
    expect(entry?.body).toBe("BODY-LINE-ONE\nBODY-LINE-TWO");
  });

  it("finds a stored memory from the words a session would use", () => {
    write(
      "home/memory/backups.md",
      "---\ndescription: Database backup runs nightly with pg_dump\ntype: project\ntags: [ops]\n---\nbody\n",
    );

    const index = buildMemoryIndex(
      scanMemoryDirs(locations(), { today: TODAY }).headers,
    );
    expect(normalizeTokens("backup")).toEqual(["backup"]);
    expect(
      rankMemories(index, { text: "backup" }, TODAY).map((e) => e.header.slug),
    ).toEqual(["backups"]);
  });
});
