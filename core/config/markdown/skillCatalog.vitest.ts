import { encodingForModel } from "js-tiktoken";
import { describe, expect, it } from "vitest";

import {
  groupSkills,
  renderSkillCatalog,
  renderSkillGroupExpansion,
  shouldGroupSkills,
  skillGroupNames,
  skillGroupsEnabled,
  SkillCatalogEntry,
} from "./skillCatalog";

const enc = encodingForModel("gpt-4");
const tokens = (text: string) => enc.encode(text).length;

// Description shape taken from real installed skills: a trigger sentence
// plus scope detail, roughly 70 tokens each in the full list.
function makeSkills(count: number, groups: string[]): SkillCatalogEntry[] {
  return Array.from({ length: count }, (_, i) => ({
    name: `skill-${String(i).padStart(2, "0")}`,
    description:
      `Use this skill whenever the user wants to work with topic ${i} files or tasks, ` +
      `including creating, editing, analyzing, converting and validating them. ` +
      `Trigger on mentions of topic ${i} or requests that imply this workflow ` +
      `even if not named explicitly. Covers templates, formatting rules, ` +
      `common pitfalls and verification steps.`,
    group: groups[i % groups.length],
    groupDescription: `Skills for ${groups[i % groups.length]} work`,
  }));
}

const hint = "Call with `group` to expand.";

describe("skill catalog grouping", () => {
  it("keeps the full list at or below the threshold", () => {
    const skills = makeSkills(8, ["docs"]);
    expect(shouldGroupSkills(skills, true)).toBe(false);
    const catalog = renderSkillCatalog(skills, {
      grouped: shouldGroupSkills(skills, true),
      expandHint: hint,
    });
    expect(catalog).toContain("name: skill-00");
    expect(catalog).toContain("description: Use this skill");
    expect(catalog).not.toContain('group "docs"');
  });

  it("folds above the threshold into one line per group", () => {
    const skills = makeSkills(24, ["docs", "code", "data"]);
    expect(shouldGroupSkills(skills, true)).toBe(true);
    const catalog = renderSkillCatalog(skills, {
      grouped: true,
      expandHint: hint,
    });
    expect(catalog).toContain('- group "code" (8 skills)');
    expect(catalog).toContain("Skills for code work");
    expect(catalog).toContain("Members: skill-01");
    // Descriptions are what cost tokens; none may leak into the catalog.
    expect(catalog).not.toContain("Use this skill whenever");
    expect(catalog).toContain(hint);
  });

  it("cuts catalog tokens by more than half at plugin-bundle scale", () => {
    for (const count of [24, 60]) {
      const skills = makeSkills(count, ["docs", "code", "data", "ops"]);
      const full = renderSkillCatalog(skills, {
        grouped: false,
        expandHint: hint,
      });
      const folded = renderSkillCatalog(skills, {
        grouped: true,
        expandHint: hint,
      });
      // Measured with the same encoder the token counter uses for GPT
      // models; the exact counts are asserted as a ratio so the test does
      // not rot when fixture wording changes.
      expect(tokens(folded)).toBeLessThan(tokens(full) / 2);
    }
  });

  it("is byte-stable regardless of input order, so the cached prefix holds", () => {
    const skills = makeSkills(24, ["docs", "code", "data"]);
    const shuffled = [...skills].reverse();
    const a = renderSkillCatalog(skills, { grouped: true, expandHint: hint });
    const b = renderSkillCatalog(shuffled, {
      grouped: true,
      expandHint: hint,
    });
    expect(b).toBe(a);
    // Expanding a group is a tool result appended at the tail; it must not
    // be part of (or alter) the catalog text in the prefix.
    expect(a).not.toContain("Skills in group");
  });

  it("expands a group to full descriptions for correct selection", () => {
    const skills = makeSkills(24, ["docs", "code", "data"]);
    const expansion = renderSkillGroupExpansion(skills, "code");
    expect(expansion).toContain('Skills in group "code":');
    expect(expansion).toContain("name: skill-01");
    expect(expansion).toContain("description: Use this skill");
    expect(expansion).not.toContain("name: skill-00");
    expect(renderSkillGroupExpansion(skills, "nope")).toBeUndefined();
    expect(skillGroupNames(skills)).toEqual(["code", "data", "docs"]);
  });

  it("puts ungrouped skills in general and keeps explicit groups", () => {
    const groups = groupSkills([
      { name: "a", description: "x" },
      { name: "b", description: "y", group: "mine" },
    ]);
    expect(groups.map((g) => g.name)).toEqual(["general", "mine"]);
  });

  it("can be switched off to restore the full list", () => {
    expect(skillGroupsEnabled({})).toBe(true);
    expect(skillGroupsEnabled({ TNT_SKILL_GROUPS: "0" })).toBe(false);
    expect(skillGroupsEnabled({ TNT_SKILL_GROUPS: "off" })).toBe(false);
    expect(skillGroupsEnabled({ TNT_SKILL_GROUPS: "1" })).toBe(true);
    const skills = makeSkills(24, ["docs"]);
    expect(
      shouldGroupSkills(
        skills,
        skillGroupsEnabled({
          TNT_SKILL_GROUPS: "0",
        }),
      ),
    ).toBe(false);
  });
});
