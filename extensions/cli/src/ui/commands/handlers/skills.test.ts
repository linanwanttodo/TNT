import fs from "fs";
import os from "os";
import path from "path";

import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { handleSkills } from "./skills.js";

let root: string;
let previousCwd: string;
let previousGlobalDir: string | undefined;

beforeEach(() => {
  root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-skills-handler-"));
  previousCwd = process.cwd();
  previousGlobalDir = process.env.TNT_GLOBAL_DIR;
  process.env.TNT_GLOBAL_DIR = path.join(root, "global");
  const skillDir = path.join(root, ".tnt", "skills", "demo");
  fs.mkdirSync(skillDir, { recursive: true });
  fs.writeFileSync(
    path.join(skillDir, "SKILL.md"),
    "---\nname: demo\ndescription: Demo skill\n---\nDo the demo.\n",
  );
  process.chdir(root);
});

afterEach(() => {
  process.chdir(previousCwd);
  if (previousGlobalDir === undefined) delete process.env.TNT_GLOBAL_DIR;
  else process.env.TNT_GLOBAL_DIR = previousGlobalDir;
  fs.rmSync(root, { recursive: true, force: true });
});

describe("handleSkills management verbs", () => {
  it("opens the skills browser when called with no arguments", async () => {
    const listed = await handleSkills([]);
    expect(listed.openSkillsBrowser).toBe(true);
    expect(listed.output).toContain("demo");
  });

  it("lists, disables and re-enables a skill through the loader state", async () => {
    const listed = await handleSkills(["list"]);
    expect(listed.output).toContain("demo [enabled]");

    const disabled = await handleSkills(["disable", "demo"]);
    expect(disabled.output).toContain("Disabled skill demo");
    expect((await handleSkills(["list"])).output).toContain("demo [disabled]");
    // A disabled skill no longer runs by name.
    const refused = await handleSkills(["demo"]);
    expect(refused.newInput).toBeUndefined();
    expect(refused.output).toBeTruthy();

    const enabled = await handleSkills(["enable", "demo"]);
    expect(enabled.output).toContain("Enabled skill demo");
    const run = await handleSkills(["demo"]);
    expect(run.newInput).toContain('"demo"');
  });

  it("errors on an unknown skill instead of pretending", async () => {
    const result = await handleSkills(["disable", "ghost"]);
    expect(result.output).toContain("No skill named ghost");
  });
});

describe("handleSkills explicit-only skills", () => {
  const writeSkill = (relativeDir: string, frontmatter: string) => {
    const dir = path.join(root, relativeDir);
    fs.mkdirSync(dir, { recursive: true });
    fs.writeFileSync(
      path.join(dir, "SKILL.md"),
      `---\n${frontmatter}\n---\n\nBody\n`,
    );
  };

  it("marks the skill and still runs it by name", async () => {
    writeSkill(
      ".tnt/skills/manual",
      "name: manual\ndescription: Only when asked\ndisable-model-invocation: true",
    );

    const listed = await handleSkills([]);
    expect(listed.output).toContain("manual [explicit only]");

    // Invoking it by name is the whole point of the flag.
    const run = await handleSkills(["manual"]);
    expect(run.newInput).toContain('"manual"');
  });

  it("lists the shadowed copy and the path that wins", async () => {
    writeSkill(".tnt/skills/deploy", "name: deploy\ndescription: Deploy it");
    writeSkill(".claude/skills/deploy", "name: deploy\ndescription: Old copy");

    const listed = await handleSkills([]);

    expect(listed.output).toContain("Skill scan warnings:");
    expect(listed.output).toContain(
      `Skill "deploy" at ${path.join(".claude", "skills", "deploy", "SKILL.md")} is not loaded`,
    );
    expect(listed.output).toContain(
      path.join(".tnt", "skills", "deploy", "SKILL.md"),
    );
  });

  it("reports a skill folder linked in from outside the tree", async () => {
    const sharedDir = path.join(root, "vendor", "shared");
    const skillDir = path.join(sharedDir, "linked");
    fs.mkdirSync(skillDir, { recursive: true });
    fs.writeFileSync(
      path.join(skillDir, "SKILL.md"),
      "---\nname: linked\ndescription: Linked skill\n---\n\nBody\n",
    );
    const skillsDir = path.join(root, ".tnt", "skills");
    fs.mkdirSync(skillsDir, { recursive: true });
    fs.symlinkSync(
      skillDir,
      path.join(skillsDir, "linked"),
      process.platform === "win32" ? "junction" : "dir",
    );

    const listed = await handleSkills([]);

    expect(listed.output).toContain("Skill scan warnings:");
    expect(listed.output).toContain("outside the skills directory");
    // The warning prints the path the loader resolved, which is the long form
    // on Windows even when the temp directory was handed over shortened.
    expect(listed.output).toContain(await fs.promises.realpath(skillDir));
  });
});
