import * as fs from "fs";
import * as os from "os";
import * as path from "path";

import { afterEach, beforeEach, describe, expect, it } from "vitest";

import {
  buildDistillPrompt,
  descriptionSimilarity,
  extractRuleCandidates,
  parseDistilledMemories,
  planConsolidation,
  sentencesOf,
  transcriptDigest,
  type MemoryCandidate,
  type SessionMessage,
} from "./consolidate.js";
import {
  applyConsolidationPlan,
  consolidationStateFile,
  modelCallsOn,
  readConsolidationState,
  recordModelCall,
  setMemoryExpires,
  undoLastConsolidation,
} from "./consolidationStore.js";
import { memoryLocations } from "./locations.js";
import { parseMemory, type MemoryHeader } from "./memoryTypes.js";
import { scanMemoryDirs } from "./scan.js";

const user = (text: string): SessionMessage => ({ role: "user", text });
const assistant = (text: string): SessionMessage => ({
  role: "assistant",
  text,
});

describe("deterministic memory extraction", () => {
  it("keeps an explicit remember in English and Chinese", () => {
    const candidates = extractRuleCandidates([
      user("Please remember that integration tests need the forks pool."),
      user("记住：发布前先跑 pnpm build"),
    ]);
    expect(candidates.map((candidate) => candidate.description)).toEqual([
      "integration tests need the forks pool.",
      "发布前先跑 pnpm build",
    ]);
  });

  it("classifies a rule as feedback and a stated preference as user", () => {
    const [rule] = extractRuleCandidates([
      user("Always use pnpm, never npm, in this repository."),
    ]);
    expect(rule?.type).toBe("feedback");

    const [preference] = extractRuleCandidates([
      user("Remember that I prefer tabs over spaces."),
    ]);
    expect(preference?.type).toBe("user");
  });

  it("ignores assistant lines, questions and fenced code", () => {
    const candidates = extractRuleCandidates([
      assistant("Always use pnpm in this repository."),
      user("Remember when we fixed the build?"),
      user("```\nAlways use pnpm in this repository.\n```"),
      user("Do you remember whether CI uses forks?"),
    ]);
    expect(candidates).toEqual([]);
  });

  it("ignores a preference that was never asked to be remembered", () => {
    expect(extractRuleCandidates([user("I prefer tabs over spaces.")])).toEqual(
      [],
    );
  });

  it("splits sentences and drops list markers", () => {
    expect(sentencesOf("- one rule here. Another rule here.")).toEqual([
      "one rule here.",
      "Another rule here.",
    ]);
  });
});

describe("merging candidates into the store", () => {
  const existing = (
    slug: string,
    description: string,
  ): Pick<MemoryHeader, "slug" | "description"> => ({ slug, description });

  const candidate = (description: string): MemoryCandidate => ({
    description,
    body: description,
    type: "project",
    tags: [],
  });

  it("skips a candidate that repeats an existing memory", () => {
    const plan = planConsolidation(
      [candidate("Integration tests need the forks pool")],
      [existing("forks-pool", "integration tests need the forks pool.")],
    );
    expect(plan.writes).toEqual([]);
    expect(plan.skipped).toHaveLength(1);
  });

  it("supersedes a near-duplicate instead of writing a second note", () => {
    const plan = planConsolidation(
      [candidate("Integration tests need the forks pool for CI")],
      [existing("forks-pool", "Integration tests need the forks pool")],
    );
    expect(plan.writes).toHaveLength(1);
    expect(plan.writes[0]).toMatchObject({
      action: "supersede",
      supersedes: "forks-pool",
      slug: "integration-tests-need-the-forks-pool",
    });
  });

  it("updates the file in place when the slug is already taken", () => {
    const plan = planConsolidation(
      [candidate("Use pnpm for install dependencies in this project")],
      [
        existing(
          "use-pnpm-for-install-dependencies-in",
          "Use pnpm for install dependencies in this repo",
        ),
      ],
    );
    expect(plan.writes).toEqual([
      {
        action: "update",
        slug: "use-pnpm-for-install-dependencies-in",
        candidate: candidate(
          "Use pnpm for install dependencies in this project",
        ),
      },
    ]);
  });

  it("does not merge two notes that share a single word", () => {
    const plan = planConsolidation(
      [candidate("Use npm in published packages")],
      [existing("use-pnpm", "Use pnpm in this repository")],
    );
    expect(plan.writes[0]?.action).toBe("add");
  });

  it("gives a second similar candidate a distinct slug", () => {
    const plan = planConsolidation(
      [
        candidate("Use pnpm in this repository"),
        candidate("Use pnpm in this repository always"),
      ],
      [],
    );
    expect(plan.writes.map((write) => write.action)).toEqual([
      "add",
      "supersede",
    ]);
    expect(new Set(plan.writes.map((write) => write.slug)).size).toBe(2);
  });

  it("scores similarity by overlap over the smaller set", () => {
    expect(
      descriptionSimilarity("vitest forks pool", "vitest forks pool"),
    ).toBe(1);
    expect(descriptionSimilarity("use pnpm", "use npm")).toBe(0);
  });

  it("never lets a shorter restatement supersede a richer memory", () => {
    const plan = planConsolidation(
      [candidate("Always run vitest")],
      [existing("vitest", "Always run vitest with forks pool for memory")],
    );
    expect(plan.writes).toEqual([expect.objectContaining({ action: "add" })]);
  });
});

describe("reading the model's distillation", () => {
  it("accepts a fenced JSON array", () => {
    const parsed = parseDistilledMemories(
      '```json\n[{"description":"CI uses the forks pool","body":"Because threads OOM.","type":"feedback","tags":["ci"]}]\n```',
    );
    expect(parsed).toEqual([
      {
        description: "CI uses the forks pool",
        body: "Because threads OOM.",
        type: "feedback",
        tags: ["ci"],
      },
    ]);
  });

  it("drops items without a description and unknown types", () => {
    const parsed = parseDistilledMemories(
      '[{"body":"no description"},{"description":"A durable fact about CI","type":"nonsense"}]',
    );
    expect(parsed).toEqual([
      {
        description: "A durable fact about CI",
        body: "A durable fact about CI",
        type: "project",
        tags: expect.any(Array),
      },
    ]);
  });

  it("answers [] for prose with no JSON", () => {
    expect(parseDistilledMemories("I could not find anything.")).toEqual([]);
    expect(parseDistilledMemories("[not json]")).toEqual([]);
  });

  it("builds a prompt that names the existing memories", () => {
    const prompt = buildDistillPrompt({
      transcript: "User: always use pnpm",
      existing: [{ slug: "use-pnpm", description: "Use pnpm" }],
    });
    expect(prompt.user).toContain("- use-pnpm: Use pnpm");
    expect(prompt.system).toContain("JSON array");
  });
});

describe("transcript digest", () => {
  it("keeps the newest messages first and respects the budget", () => {
    const messages = [
      user("first message that is old"),
      assistant("second message"),
      user("third message"),
    ];
    expect(transcriptDigest(messages, { maxChars: 40 })).toBe(
      "User: third message",
    );
    expect(transcriptDigest(messages, { maxChars: 200 })).toContain(
      "User: first message that is old",
    );
  });
});

describe("the consolidation journal and undo", () => {
  let root = "";
  let home = "";
  let cwd = "";

  beforeEach(() => {
    root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-consolidate-"));
    home = path.join(root, "home");
    cwd = path.join(root, "project");
    fs.mkdirSync(home, { recursive: true });
    fs.mkdirSync(cwd, { recursive: true });
  });

  afterEach(() => {
    fs.rmSync(root, { recursive: true, force: true });
  });

  const project = () =>
    memoryLocations({ home, cwd }).find(
      (location) => location.scope === "project",
    )!;

  it("writes a memory with its source and runs retention on it", () => {
    const plan = planConsolidation(
      [
        {
          description: "CI uses the forks pool",
          body: "CI uses the forks pool.",
          type: "feedback",
          tags: ["ci"],
        },
      ],
      [],
    );
    const run = applyConsolidationPlan(plan, project(), {
      stateFile: consolidationStateFile(home),
      sessionId: "abc123",
      trigger: "background",
      source: "rules",
      now: new Date("2026-12-24T10:00:00Z"),
    });
    expect(run?.writes.map((write) => write.slug)).toEqual([
      "ci-uses-the-forks-pool",
    ]);

    const file = path.join(project().dir, "ci-uses-the-forks-pool.md");
    const content = fs.readFileSync(file, "utf-8");
    expect(content).toContain("source: session:abc123");
    expect(content).toContain("created: 2026-12-24");

    const entry = parseMemory(content, {
      filePath: file,
      scope: "project",
      mtimeMs: 0,
      bytes: content.length,
    });
    expect(entry.source).toBe("session:abc123");

    const scanned = scanMemoryDirs([project()], { today: "2026-12-24" });
    expect(scanned.headers[0]?.source).toBe("session:abc123");
  });

  it("undoes an added memory by archiving it", () => {
    const stateFile = consolidationStateFile(home);
    applyConsolidationPlan(
      planConsolidation(
        [
          {
            description: "A durable project convention",
            body: "A durable project convention.",
            type: "project",
            tags: [],
          },
        ],
        [],
      ),
      project(),
      { stateFile, trigger: "manual", source: "rules" },
    );
    const undone = undoLastConsolidation(stateFile);
    expect(undone?.undone).toBe(true);
    expect(
      fs.existsSync(
        path.join(project().dir, "a-durable-project-convention.md"),
      ),
    ).toBe(false);
    expect(
      fs.existsSync(
        path.join(project().dir, "archive", "a-durable-project-convention.md"),
      ),
    ).toBe(true);
    expect(undoLastConsolidation(stateFile)).toBeUndefined();
  });

  it("undoes an update by restoring the previous content", () => {
    const stateFile = consolidationStateFile(home);
    fs.mkdirSync(project().dir, { recursive: true });
    const file = path.join(
      project().dir,
      "use-pnpm-for-install-dependencies-in.md",
    );
    const original =
      "---\ndescription: Use pnpm for install dependencies in this repo\ntype: feedback\ncreated: 2026-12-01\nupdated: 2026-12-01\n---\nUse pnpm for install dependencies in this repo\n";
    fs.writeFileSync(file, original);

    applyConsolidationPlan(
      planConsolidation(
        [
          {
            description: "Use pnpm for install dependencies in this project",
            body: "Use pnpm for install dependencies in this project.",
            type: "feedback",
            tags: [],
          },
        ],
        [
          {
            slug: "use-pnpm-for-install-dependencies-in",
            description: "Use pnpm for install dependencies in this repo",
          },
        ],
      ),
      project(),
      { stateFile, trigger: "manual", source: "rules" },
    );
    expect(fs.readFileSync(file, "utf-8")).toContain("this project");
    expect(fs.readFileSync(file, "utf-8")).toContain("created: 2026-12-01");

    undoLastConsolidation(stateFile);
    expect(fs.readFileSync(file, "utf-8")).toBe(original);
  });

  it("restores a superseded memory from the archive on undo", () => {
    const stateFile = consolidationStateFile(home);
    const location = project();
    fs.mkdirSync(location.dir, { recursive: true });
    const oldPath = path.join(location.dir, "forks-pool.md");
    fs.writeFileSync(
      oldPath,
      "---\ndescription: Integration tests need the forks pool\ntype: project\nupdated: 2026-12-01\n---\nOld body\n",
    );
    applyConsolidationPlan(
      planConsolidation(
        [
          {
            description: "Integration tests need the forks pool for CI",
            body: "New body",
            type: "project",
            tags: [],
          },
        ],
        [
          {
            slug: "forks-pool",
            description: "Integration tests need the forks pool",
          },
        ],
      ),
      location,
      { stateFile, trigger: "manual", source: "rules" },
    );
    // Retention archived the superseded memory after the run.
    const archiveDir = path.join(location.dir, "archive");
    fs.mkdirSync(archiveDir, { recursive: true });
    fs.renameSync(oldPath, path.join(archiveDir, "forks-pool.md"));

    const undone = undoLastConsolidation(stateFile);
    expect(undone?.undone).toBe(true);
    expect(fs.existsSync(oldPath)).toBe(true);
    expect(fs.readFileSync(oldPath, "utf-8")).toContain("Old body");
    expect(
      fs.existsSync(
        path.join(location.dir, "integration-tests-need-the-forks-pool.md"),
      ),
    ).toBe(false);
  });

  it("keeps the run undone untouched when a superseded memory cannot be restored", () => {
    const stateFile = consolidationStateFile(home);
    const location = project();
    fs.mkdirSync(location.dir, { recursive: true });
    const oldPath = path.join(location.dir, "forks-pool.md");
    fs.writeFileSync(
      oldPath,
      "---\ndescription: Integration tests need the forks pool\ntype: project\nupdated: 2026-12-01\n---\nOld body\n",
    );
    applyConsolidationPlan(
      planConsolidation(
        [
          {
            description: "Integration tests need the forks pool for CI",
            body: "New body",
            type: "project",
            tags: [],
          },
        ],
        [
          {
            slug: "forks-pool",
            description: "Integration tests need the forks pool",
          },
        ],
      ),
      location,
      { stateFile, trigger: "manual", source: "rules" },
    );
    // Drop the superseded memory without an archive copy: restore fails.
    fs.rmSync(oldPath);

    expect(undoLastConsolidation(stateFile)).toBeUndefined();
    expect(readConsolidationState(stateFile).runs[0]?.undone).not.toBe(true);
  });

  it("counts model calls per day", () => {
    const stateFile = consolidationStateFile(home);
    expect(modelCallsOn(stateFile, "2026-12-24")).toBe(0);
    recordModelCall(stateFile, "2026-12-24");
    recordModelCall(stateFile, "2026-12-24");
    expect(modelCallsOn(stateFile, "2026-12-24")).toBe(2);
    expect(modelCallsOn(stateFile, "2026-12-25")).toBe(0);
    expect(readConsolidationState(stateFile).modelCalls).toEqual({
      day: "2026-12-24",
      count: 2,
    });
  });

  it("disables a memory by expiring it today and clears the line to enable", () => {
    const source =
      "---\ndescription: A note\ntype: project\nupdated: 2026-12-01\n---\nBody\n";
    const disabled = setMemoryExpires(source, "2026-12-24");
    expect(disabled).toContain("expires: 2026-12-24");
    expect(setMemoryExpires(disabled, undefined)).toBe(source);
    expect(setMemoryExpires("no frontmatter", "2026-12-24")).toContain(
      "---\nexpires: 2026-12-24\n---",
    );
  });

  it("expires a memory with CRLF or empty frontmatter", () => {
    const crlf =
      "---\r\ndescription: A note\r\ntype: project\r\n---\r\nBody\r\n";
    const crlfDisabled = setMemoryExpires(crlf, "2026-12-24");
    expect(crlfDisabled).toContain("expires: 2026-12-24");
    expect(setMemoryExpires(crlfDisabled, undefined)).toBe(crlf);

    const empty = "---\n---\nBody\n";
    const emptyDisabled = setMemoryExpires(empty, "2026-12-24");
    expect(emptyDisabled).toBe("---\nexpires: 2026-12-24\n---\nBody\n");
  });
});
