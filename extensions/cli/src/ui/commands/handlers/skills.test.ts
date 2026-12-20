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
