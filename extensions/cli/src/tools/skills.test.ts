import { TntError, TntErrorReason } from "core/util/errors.js";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { Skill } from "core/utils/loadMarkdownSkills.js";

import {
  SKILLS_INTRO,
  SKILLS_TOOL_META,
  skillsTool,
} from "core/tools/skills.js";

vi.mock("core/utils/loadMarkdownSkills.js");
vi.mock("core/util/log.js", () => ({
  logger: { debug: vi.fn(), info: vi.fn(), warn: vi.fn(), error: vi.fn() },
  closeLogs: vi.fn(async () => {}),
  flushLogs: vi.fn(async () => {}),
}));

const mockSkills: Skill[] = [
  {
    name: "test-skill",
    description: "A test skill",
    path: "/path/to/skill",
    content: "Skill content here",
    files: [],
  },
  {
    name: "skill-with-files",
    description: "Skill with extra files",
    path: "/path/to/skill2",
    content: "Another skill",
    files: ["/path/to/file1.ts", "/path/to/file2.ts"],
  },
];

describe("skillsTool", () => {
  beforeEach(async () => {
    vi.clearAllMocks();
    const { loadMarkdownSkills } =
      await import("core/utils/loadMarkdownSkills.js");
    vi.mocked(loadMarkdownSkills).mockResolvedValue({
      skills: mockSkills,
      errors: [],
      diagnostics: [],
    });
  });

  it("should include skill names in description", async () => {
    const tool = await skillsTool();
    expect(tool.description).toContain("test-skill");
    expect(tool.description).toContain("skill-with-files");
  });

  it("is offered as a read-only tool", async () => {
    // Reading a skill changes nothing in the project, and the metadata is what
    // the policy coverage guard uses to insist a read-only tool stays allowed in
    // both agent and plan mode. Marking it writable loses that check.
    expect(SKILLS_TOOL_META.readonly).toBe(true);
    expect((await skillsTool()).readonly).toBe(true);
  });

  it("hands the same rules to the offered tool", async () => {
    // One source for the copy: the metadata and the dynamic tool must not drift
    // into two descriptions of the same call.
    const tool = await skillsTool();
    expect(tool.description.startsWith(SKILLS_INTRO)).toBe(true);
    expect(tool.description).toContain("name: test-skill");
  });

  it("offers optional activation without overriding task boundaries", async () => {
    const tool = await skillsTool();
    expect(tool.description).toContain("Calling no skill is valid");
    expect(tool.description).toContain("before applying the procedure");
    expect(tool.description).toContain(
      "do not create unrelated work or override",
    );
    expect(tool.description).toContain("while its content remains in context");
    expect(tool.description).not.toContain(
      "Read a skill before starting the task it describes",
    );
  });

  it("says so when the workspace has no skills", async () => {
    const { loadMarkdownSkills } =
      await import("core/utils/loadMarkdownSkills.js");
    vi.mocked(loadMarkdownSkills).mockResolvedValue({
      skills: [],
      errors: [],
      diagnostics: [],
    });

    const tool = await skillsTool();
    expect(tool.description).toContain("No skills are installed");
  });

  describe("preprocess", () => {
    it("should return preview with skill name", async () => {
      const tool = await skillsTool();
      const result = await tool.preprocess!({ skill_name: "test-skill" });
      expect(result.preview).toEqual([
        { type: "text", content: "Reading skill: test-skill" },
      ]);
    });
  });

  describe("run", () => {
    it("should return skill content when found", async () => {
      const tool = await skillsTool();
      const result = await tool.run({ skill_name: "test-skill" });
      expect(result).toContain("<skill_name>test-skill</skill_name>");
      expect(result).toContain(
        "<skill_description>A test skill</skill_description>",
      );
      expect(result).toContain(
        "<skill_content>Skill content here</skill_content>",
      );
    });

    it("should include files when skill has files", async () => {
      const tool = await skillsTool();
      const result = await tool.run({ skill_name: "skill-with-files" });
      expect(result).toContain("<skill_files>");
      expect(result).toContain("/path/to/file1.ts");
      expect(result).toContain("<other_instructions>");
    });

    it("should throw TntError when skill not found", async () => {
      const tool = await skillsTool();
      const error = await tool
        .run({ skill_name: "nonexistent" })
        .catch((e) => e);
      expect(error).toBeInstanceOf(TntError);
      expect(error.reason).toBe(TntErrorReason.SkillNotFound);
      expect(error.message).toContain("nonexistent");
    });
  });

  describe("grouped catalog", () => {
    const manySkills: Skill[] = Array.from({ length: 12 }, (_, i) => ({
      name: `skill-${i}`,
      description: `Long description for skill ${i} that should fold away`,
      path: `/path/to/skill-${i}`,
      content: `Content ${i}`,
      files: [],
      group: i % 2 === 0 ? "docs" : "code",
      groupDescription: i % 2 === 0 ? "Document skills" : "Coding skills",
    }));

    beforeEach(async () => {
      const { loadMarkdownSkills } =
        await import("core/utils/loadMarkdownSkills.js");
      vi.mocked(loadMarkdownSkills).mockResolvedValue({
        skills: manySkills,
        errors: [],
        diagnostics: [],
      });
    });

    it("folds descriptions into a group directory above the threshold", async () => {
      const tool = await skillsTool();
      expect(tool.description).toContain('- group "docs" (6 skills)');
      expect(tool.description).toContain("Document skills");
      expect(tool.description).toContain("Members: skill-0");
      expect(tool.description).not.toContain("should fold away");
    });

    it("expands a group, then reads the chosen skill", async () => {
      const tool = await skillsTool();
      const expansion = await tool.run({ group: "code" });
      expect(expansion).toContain('Skills in group "code":');
      expect(expansion).toContain("name: skill-1");
      expect(expansion).toContain("Long description for skill 1");
      const content = await tool.run({ skill_name: "skill-1" });
      expect(content).toContain("<skill_content>Content 1</skill_content>");
    });

    it("rejects unknown groups and ambiguous arguments", async () => {
      const tool = await skillsTool();
      await expect(tool.run({ group: "nope" })).rejects.toThrow(
        /Available groups: code, docs/,
      );
      await expect(tool.run({})).rejects.toThrow(/exactly one/);
      await expect(
        tool.run({ skill_name: "skill-1", group: "code" }),
      ).rejects.toThrow(/exactly one/);
    });

    it("restores the full list when grouping is switched off", async () => {
      vi.stubEnv("TNT_SKILL_GROUPS", "0");
      try {
        const tool = await skillsTool();
        expect(tool.description).toContain("name: skill-0");
        expect(tool.description).toContain("should fold away");
      } finally {
        vi.unstubAllEnvs();
      }
    });
  });

  describe("explicit-only skills", () => {
    const explicitOnly: Skill = {
      name: "release-checklist",
      description: "Follow the release checklist",
      path: "/path/to/release-checklist",
      content: "Checklist content",
      files: [],
      group: "docs",
      groupDescription: "Document skills",
      disableModelInvocation: true,
    };

    const load = async (skills: Skill[]) => {
      const { loadMarkdownSkills } =
        await import("core/utils/loadMarkdownSkills.js");
      vi.mocked(loadMarkdownSkills).mockResolvedValue({
        skills,
        errors: [],
        diagnostics: [],
      });
      return skillsTool();
    };

    it("keeps the skill out of the catalog the model picks from", async () => {
      const tool = await load([
        ...mockSkills,
        ...Array.from({ length: 10 }, (_, i) => ({
          name: `filler-${i}`,
          description: `Filler description ${i}`,
          path: `/path/to/filler-${i}`,
          content: `Filler ${i}`,
          files: [],
          group: "docs",
        })),
        explicitOnly,
      ]);

      expect(tool.description).not.toContain("release-checklist");
      expect(tool.description).toContain('- group "docs" (10 skills)');
    });

    it("still reads the skill when a call names it", async () => {
      const tool = await load([explicitOnly]);

      const content = await tool.run({ skill_name: "release-checklist" });
      expect(content).toContain(
        "<skill_content>Checklist content</skill_content>",
      );
    });

    it("says why the catalog is empty instead of claiming there are no skills", async () => {
      const tool = await load([explicitOnly]);

      expect(tool.description).toContain("No skill is offered for automatic");
      expect(tool.description).toContain("disable-model-invocation");
      expect(tool.description).not.toContain("No skills are installed");
    });

    it("marks a skill that is switched off as unavailable to both paths", async () => {
      const tool = await load([{ ...explicitOnly, enabled: false }]);

      await expect(
        tool.run({ skill_name: "release-checklist" }),
      ).rejects.toThrow(/not found/);
      expect(tool.description).toContain("No skills are installed");
    });
  });
});
