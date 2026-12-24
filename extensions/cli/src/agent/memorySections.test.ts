import * as fs from "fs";
import * as os from "os";
import * as path from "path";

import { MAX_INDEX_CHARS, MAX_RECALL_BODY_CHARS } from "core/memory/render.js";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

// A suite-wide mock of this module answers with one fixed string, so the builder
// itself is what is under test here.
vi.unmock("core/agent/systemMessage.js");
const { buildSystemMessageSections } =
  await import("core/agent/systemMessage.js");
const { memoryRuleSources } = await import("core/agent/memorySections.js");
const { setMemoryEnabled } = await import("core/utils/memoryState.js");

vi.mock("core/services/ServiceContainer.js", () => ({
  serviceContainer: {
    get: vi.fn().mockResolvedValue({ config: { rules: [] } }),
    set: vi.fn(),
  },
}));
vi.mock("core/config/hubLoader.js", () => ({
  processRule: vi
    .fn()
    .mockImplementation((spec: string) => Promise.resolve(spec)),
}));

const TODAY = new Date();

function isoDaysAgo(days: number): string {
  return new Date(TODAY.getTime() - days * 86_400_000)
    .toISOString()
    .slice(0, 10);
}

describe("memory sections", () => {
  let root = "";
  let home = "";
  let project = "";
  let previousCwd = "";
  let previousGlobalDir: string | undefined;

  const writeMemory = (
    scope: "global" | "project" | "team",
    slug: string,
    content: string,
    team = "platform",
  ): void => {
    const dir =
      scope === "global"
        ? path.join(home, "memory")
        : scope === "project"
          ? path.join(project, ".tnt", "memory")
          : path.join(home, "teams", team, "memory");
    fs.mkdirSync(dir, { recursive: true });
    fs.writeFileSync(path.join(dir, `${slug}.md`), content);
  };

  const memory = (fields: {
    description: string;
    body?: string;
    type?: string;
    updated?: string;
    expires?: string;
    tags?: string[];
  }): string =>
    [
      "---",
      `description: ${fields.description}`,
      `type: ${fields.type ?? "project"}`,
      `updated: ${fields.updated ?? isoDaysAgo(1)}`,
      ...(fields.expires ? [`expires: ${fields.expires}`] : []),
      ...(fields.tags ? [`tags: [${fields.tags.join(", ")}]`] : []),
      "---",
      fields.body ?? `${fields.description}.`,
      "",
    ].join("\n");

  beforeEach(() => {
    root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-memory-sections-"));
    home = path.join(root, "home");
    project = path.join(root, "deploy-service");
    fs.mkdirSync(home, { recursive: true });
    fs.mkdirSync(project, { recursive: true });
    previousCwd = process.cwd();
    previousGlobalDir = process.env.TNT_GLOBAL_DIR;
    process.env.TNT_GLOBAL_DIR = home;
    process.chdir(project);
  });

  afterEach(() => {
    process.chdir(previousCwd);
    if (previousGlobalDir === undefined) delete process.env.TNT_GLOBAL_DIR;
    else process.env.TNT_GLOBAL_DIR = previousGlobalDir;
    fs.rmSync(root, { recursive: true, force: true });
  });

  const sourceIds = (): string[] =>
    memoryRuleSources({
      cwd: project,
      home,
      maxRecall: 5,
      now: TODAY,
    }).map((source) => source.id);

  it("injects an index of every live memory and the body of the matching one", () => {
    writeMemory(
      "project",
      "deploy-rollback",
      memory({
        description: "Deploy rollback needs the previous image tag",
        body: "Run scripts/rollback.sh with the previous tag.",
        tags: ["deploy"],
        updated: isoDaysAgo(3),
      }),
    );
    writeMemory(
      "project",
      "expired-note",
      memory({
        description: "Deploy rollback used to be manual",
        expires: isoDaysAgo(2),
      }),
    );
    writeMemory(
      "global",
      "unrelated",
      memory({
        description: "Kubernetes dashboard lives on the ops box",
      }),
    );

    const sources = memoryRuleSources({
      cwd: project,
      home,
      maxRecall: 5,
      now: TODAY,
    });
    const index = sources.find(
      (source) => source.id === "userRules:memory:index",
    );
    const recalls = sources.filter((source) =>
      source.id.startsWith("userRules:memory:recall:"),
    );

    expect(index).toBeDefined();
    expect(index?.text).toContain("deploy-rollback | project | 3 days ago |");
    expect(index?.text).toContain("unrelated | project |");
    // The expired memory is not offered at all.
    expect(index?.text).not.toContain("expired-note");

    expect(recalls.map((source) => source.id)).toEqual([
      "userRules:memory:recall:deploy-rollback",
    ]);
    expect(recalls[0].text).toContain(
      "Run scripts/rollback.sh with the previous tag.",
    );
    expect(recalls[0].text).toContain(
      "snapshot from when the memory was written",
    );
  });

  it("keeps the whole memory injection inside its budget at 200 memories", () => {
    for (let index = 0; index < 200; index++) {
      writeMemory(
        "project",
        `memory-${String(index).padStart(3, "0")}`,
        memory({
          description: `Deploy service note ${index} ${"detail ".repeat(30)}`,
          body: "b".repeat(4000),
          tags: ["deploy"],
        }),
      );
    }

    const sources = memoryRuleSources({
      cwd: project,
      home,
      maxRecall: 5,
      now: TODAY,
    });
    const total = sources.reduce((sum, source) => sum + source.text.length, 0);
    const recalls = sources.filter((source) =>
      source.id.startsWith("userRules:memory:recall:"),
    );

    // The budget, not the count, is the binding limit: five 4000-character
    // bodies cannot all be carried, and the character cap is what decides.
    expect(recalls.length).toBeGreaterThanOrEqual(2);
    expect(recalls.length).toBeLessThanOrEqual(5);
    expect(total).toBeLessThan(7500);
    for (const source of sources) {
      const limit = source.id.endsWith(":index")
        ? MAX_INDEX_CHARS
        : MAX_RECALL_BODY_CHARS + 700;
      expect(source.text.length).toBeLessThanOrEqual(limit);
    }
  });

  it("reads a memory from the active team's roster root", () => {
    writeMemory(
      "team",
      "review-deadline",
      memory({
        description: "Platform team reviews land within a day",
      }),
    );

    expect(sourceIds()).not.toContain("userRules:memory:index");
    const withTeam = memoryRuleSources({
      cwd: project,
      home,
      activeTeam: "platform",
      maxRecall: 5,
      now: TODAY,
    });
    const index = withTeam.find(
      (source) => source.id === "userRules:memory:index",
    );
    expect(index?.text).toContain("review-deadline | project |");
  });

  it("drops the recall blocks but keeps the index when recall is switched off", () => {
    writeMemory(
      "project",
      "deploy-rollback",
      memory({
        description: "Deploy rollback needs the previous image tag",
      }),
    );

    const ids = memoryRuleSources({
      cwd: project,
      home,
      recall: false,
      maxRecall: 5,
      now: TODAY,
    }).map((source) => source.id);
    expect(ids).toEqual(["userRules:memory:index"]);
  });

  it("injects nothing when the store is empty and the legacy files are absent", () => {
    expect(sourceIds()).toEqual([]);
  });

  it("still injects a legacy TNT.md whole, as before", () => {
    fs.mkdirSync(path.join(project, ".tnt"), { recursive: true });
    fs.writeFileSync(
      path.join(project, ".tnt", "TNT.md"),
      "LEGACY-PROJECT-NOTE",
    );
    fs.writeFileSync(path.join(home, "TNT.md"), "LEGACY-GLOBAL-NOTE");

    const sources = memoryRuleSources({
      cwd: project,
      home,
      maxRecall: 5,
      now: TODAY,
    });
    expect(
      sources.find((source) => source.id === "userRules:memory:global")?.text,
    ).toContain("LEGACY-GLOBAL-NOTE");
    expect(
      sources.find((source) => source.id === "userRules:memory:project")?.text,
    ).toContain("LEGACY-PROJECT-NOTE");
  });
});

describe("memory and the cached prefix", () => {
  let root = "";
  let home = "";
  let project = "";
  let previousCwd = "";
  let previousGlobalDir: string | undefined;

  beforeEach(() => {
    root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-memory-prefix-"));
    home = path.join(root, "home");
    project = path.join(root, "deploy-service");
    fs.mkdirSync(home, { recursive: true });
    fs.mkdirSync(project, { recursive: true });
    previousCwd = process.cwd();
    previousGlobalDir = process.env.TNT_GLOBAL_DIR;
    process.env.TNT_GLOBAL_DIR = home;
    process.chdir(project);
  });

  afterEach(() => {
    process.chdir(previousCwd);
    if (previousGlobalDir === undefined) delete process.env.TNT_GLOBAL_DIR;
    else process.env.TNT_GLOBAL_DIR = previousGlobalDir;
    setMemoryEnabled(true);
    fs.rmSync(root, { recursive: true, force: true });
  });

  const staticText = async (): Promise<string> => {
    const sections = await buildSystemMessageSections(
      "default",
      [],
      undefined,
      false,
    );
    return sections
      .filter((section) => !section.volatile)
      .map((section) => section.text)
      .join("");
  };

  it("leaves the static spine byte-identical when memories exist", async () => {
    const before = await staticText();

    fs.mkdirSync(path.join(project, ".tnt", "memory"), { recursive: true });
    fs.writeFileSync(
      path.join(project, ".tnt", "memory", "deploy-rollback.md"),
      "---\ndescription: Deploy rollback needs the previous tag\ntype: project\n---\nbody\n",
    );

    const after = await staticText();
    expect(after).toBe(before);
  });

  it("puts the memory sections in the volatile part of the prompt", async () => {
    fs.mkdirSync(path.join(project, ".tnt", "memory"), { recursive: true });
    fs.writeFileSync(
      path.join(project, ".tnt", "memory", "deploy-rollback.md"),
      "---\ndescription: Deploy rollback needs the previous tag\ntype: project\n---\nbody\n",
    );

    const sections = await buildSystemMessageSections(
      "default",
      [],
      undefined,
      false,
    );
    const names = sections.map((section) => section.name);
    expect(names).toContain("userRules:memory:index");
    expect(names).toContain("userRules:memory:recall:deploy-rollback");

    for (const section of sections) {
      if (section.name.startsWith("userRules:memory:")) {
        expect(section.volatile).toBe(true);
      }
    }
  });

  it("injects no memory section when memory is disabled", async () => {
    fs.mkdirSync(path.join(project, ".tnt", "memory"), { recursive: true });
    fs.writeFileSync(
      path.join(project, ".tnt", "memory", "deploy-rollback.md"),
      "---\ndescription: Deploy rollback needs the previous tag\ntype: project\n---\nbody\n",
    );
    setMemoryEnabled(false);

    const sections = await buildSystemMessageSections(
      "default",
      [],
      undefined,
      false,
    );
    expect(
      sections.some((section) => section.name.startsWith("userRules:memory:")),
    ).toBe(false);
  });
});
