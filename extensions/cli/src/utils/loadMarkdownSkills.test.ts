import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("core/utils/loadMarkdownSkills.js", async (importOriginal) => {
  const mod =
    await importOriginal<typeof import("core/utils/loadMarkdownSkills.js")>();
  return {
    ...mod,
  };
});

vi.mock("core/util/log.js", () => ({
  logger: {
    debug: vi.fn(),
    info: vi.fn(),
    warn: vi.fn(),
    error: vi.fn(),
    getLogPath: () => "/tmp/tnt-test.log",
  },
}));

vi.mock("core/util/env.js", () => ({
  env: {
    continueHome: "/mock/home/.continue",
  },
}));

describe("loadMarkdownSkills", () => {
  let tmpDir: string;
  let originalCwd: string;
  let fs: typeof import("fs");
  let path: typeof import("path");
  let loadMarkdownSkills: typeof import("core/utils/loadMarkdownSkills.js").loadMarkdownSkills;

  beforeEach(async () => {
    fs = await import("fs");
    path = await import("path");
    const mod = await import("core/utils/loadMarkdownSkills.js");
    loadMarkdownSkills = mod.loadMarkdownSkills;

    originalCwd = process.cwd();
    const os = await import("os");
    tmpDir = path.join(os.tmpdir(), "skills-test");
    if (fs.existsSync(tmpDir)) {
      fs.rmSync(tmpDir, { recursive: true, force: true });
    }
    fs.mkdirSync(tmpDir, { recursive: true });
    process.chdir(tmpDir);
  });

  afterEach(() => {
    process.chdir(originalCwd);
    fs.rmSync(tmpDir, { recursive: true, force: true });
  });

  it("returns empty skills when no skills directories exist", async () => {
    const result = await loadMarkdownSkills();
    expect(result.skills).toEqual([]);
    expect(result.errors).toEqual([]);
  });

  it("loads a valid skill with files from .tnt/skills", async () => {
    const skillDir = path.join(tmpDir, ".tnt", "skills", "my-skill");
    fs.mkdirSync(skillDir, { recursive: true });
    fs.writeFileSync(
      path.join(skillDir, "SKILL.md"),
      `---
name: Test Skill
description: A test skill
---

# Test Skill Content

This is the skill body.
`,
    );
    fs.writeFileSync(path.join(skillDir, "helper.ts"), "// helper code");
    fs.writeFileSync(path.join(skillDir, "data.json"), "{}");

    const result = await loadMarkdownSkills();
    expect(result.errors).toEqual([]);
    expect(result.skills).toHaveLength(1);
    expect(result.skills[0].name).toBe("Test Skill");
    expect(result.skills[0].description).toBe("A test skill");
    expect(result.skills[0].content).toContain("Test Skill Content");
    expect(result.skills[0].files).toHaveLength(2);
    expect(result.skills[0].files).not.toContain(
      expect.stringContaining("SKILL.md"),
    );
  });

  it("returns error for invalid frontmatter", async () => {
    const skillDir = path.join(tmpDir, ".tnt", "skills", "bad-skill");
    fs.mkdirSync(skillDir, { recursive: true });
    fs.writeFileSync(
      path.join(skillDir, "SKILL.md"),
      `---
name: ""
---
Missing description
`,
    );

    const result = await loadMarkdownSkills();
    expect(result.skills).toEqual([]);
    expect(result.errors).toHaveLength(1);
    expect(result.errors[0].fatal).toBe(false);
  });

  it("loads multiple skills from different directories", async () => {
    const skill1Dir = path.join(tmpDir, ".tnt", "skills", "skill-1");
    const skill2Dir = path.join(tmpDir, ".tnt", "skills", "skill-2");
    fs.mkdirSync(skill1Dir, { recursive: true });
    fs.mkdirSync(skill2Dir, { recursive: true });

    const skillContent = (name: string) => `---
name: ${name}
description: Description for ${name}
---
Content
`;
    fs.writeFileSync(
      path.join(skill1Dir, "SKILL.md"),
      skillContent("Skill One"),
    );
    fs.writeFileSync(
      path.join(skill2Dir, "SKILL.md"),
      skillContent("Skill Two"),
    );

    const result = await loadMarkdownSkills();
    expect(result.skills).toHaveLength(2);
    const names = result.skills.map((s) => s.name).sort();
    expect(names).toEqual(["Skill One", "Skill Two"]);
  });

  describe("disable-model-invocation", () => {
    const writeSkill = (
      dir: string,
      frontmatter: string,
      body = "Body\n",
    ): string => {
      fs.mkdirSync(dir, { recursive: true });
      const file = path.join(dir, "SKILL.md");
      fs.writeFileSync(file, `---\n${frontmatter}\n---\n\n${body}`);
      return file;
    };

    it("reads the flag from frontmatter", async () => {
      writeSkill(
        path.join(tmpDir, ".tnt", "skills", "manual"),
        "name: manual\ndescription: Only on request\ndisable-model-invocation: true",
      );

      const result = await loadMarkdownSkills();
      expect(result.errors).toEqual([]);
      expect(result.skills).toHaveLength(1);
      expect(result.skills[0].disableModelInvocation).toBe(true);
    });

    it("leaves the skill selectable when the flag is absent", async () => {
      writeSkill(
        path.join(tmpDir, ".tnt", "skills", "auto"),
        "name: auto\ndescription: Picked by the model",
      );

      const result = await loadMarkdownSkills();
      expect(result.skills[0].disableModelInvocation).toBe(false);
    });

    it("rejects a non-boolean flag instead of guessing", async () => {
      writeSkill(
        path.join(tmpDir, ".tnt", "skills", "broken"),
        'name: broken\ndescription: Quoted flag\ndisable-model-invocation: "true"',
      );

      const result = await loadMarkdownSkills();
      expect(result.skills).toEqual([]);
      expect(result.errors).toHaveLength(1);
    });
  });

  describe("name conflicts and links", () => {
    const writeSkill = (dir: string, name: string): string => {
      fs.mkdirSync(dir, { recursive: true });
      const file = path.join(dir, "SKILL.md");
      fs.writeFileSync(
        file,
        `---\nname: ${name}\ndescription: ${name} skill\n---\n\nBody\n`,
      );
      return file;
    };

    // Windows only creates directory links without elevation as junctions.
    const linkDir = (target: string, linkPath: string) => {
      fs.symlinkSync(
        target,
        linkPath,
        process.platform === "win32" ? "junction" : "dir",
      );
    };

    it("keeps the earlier search path and reports the shadowed copy", async () => {
      writeSkill(path.join(tmpDir, ".tnt", "skills", "deploy"), "deploy");
      writeSkill(
        path.join(tmpDir, ".claude", "skills", "deploy-copy"),
        "deploy",
      );

      const result = await loadMarkdownSkills();

      expect(result.skills).toHaveLength(1);
      expect(result.skills[0].path).toBe(
        path.join(".tnt", "skills", "deploy", "SKILL.md"),
      );
      expect(result.diagnostics).toEqual([
        {
          kind: "duplicate",
          name: "deploy",
          winnerPath: path.join(".tnt", "skills", "deploy", "SKILL.md"),
          loserPath: path.join(".claude", "skills", "deploy-copy", "SKILL.md"),
        },
      ]);
    });

    it("loads a skill folder linked in from outside and says where it points", async () => {
      const sharedDir = path.join(tmpDir, "vendor", "shared");
      writeSkill(sharedDir, "shared");
      const skillsDir = path.join(tmpDir, ".tnt", "skills");
      fs.mkdirSync(skillsDir, { recursive: true });
      linkDir(sharedDir, path.join(skillsDir, "shared"));

      const result = await loadMarkdownSkills();

      expect(result.skills).toHaveLength(1);
      expect(result.skills[0].name).toBe("shared");
      expect(result.diagnostics).toEqual([
        {
          kind: "symlinkOutside",
          name: "shared",
          path: path.join(".tnt", "skills", "shared", "SKILL.md"),
          // Resolved the same way the loader resolves it: Windows reports the
          // short form for a temp path until realpath expands it.
          target: await fs.promises.realpath(sharedDir),
        },
      ]);
    });

    it("loads one file reached through two search paths once", async () => {
      writeSkill(path.join(tmpDir, ".tnt", "skills", "current"), "current");
      const claudeDir = path.join(tmpDir, ".claude", "skills");
      fs.mkdirSync(claudeDir, { recursive: true });
      linkDir(
        path.join(tmpDir, ".tnt", "skills", "current"),
        path.join(claudeDir, "current"),
      );

      const result = await loadMarkdownSkills();

      expect(result.skills).toHaveLength(1);
      expect(result.diagnostics).toEqual([]);
    });
  });
});
