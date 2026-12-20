import { ToolImpl } from ".";
import { loadMarkdownSkills } from "../../config/markdown/loadMarkdownSkills";
import {
  renderSkillGroupExpansion,
  skillGroupNames,
} from "../../config/markdown/skillCatalog";
import { TntError, TntErrorReason } from "../../util/errors";

function optionalStringArg(args: any, argName: string): string | undefined {
  const value = args?.[argName];
  return typeof value === "string" && value.trim() ? value.trim() : undefined;
}

export const readSkillImpl: ToolImpl = async (args, extras) => {
  const skillName = optionalStringArg(args, "skillName");
  const group = optionalStringArg(args, "group");

  if (Boolean(skillName) === Boolean(group)) {
    throw new TntError(
      TntErrorReason.SkillNotFound,
      "Provide exactly one of `skillName` (read a skill) or `group` (list a group's skills).",
    );
  }

  const { skills } = await loadMarkdownSkills(extras.ide);

  if (group) {
    const expansion = renderSkillGroupExpansion(skills, group);
    if (!expansion) {
      throw new TntError(
        TntErrorReason.SkillNotFound,
        `Skill group "${group}" not found. Available groups: ${skillGroupNames(skills).join(", ") || "none"}`,
      );
    }
    return [
      {
        name: `Skill group: ${group}`,
        description: `Full descriptions of the skills in group "${group}". Read the chosen skill by skillName.`,
        content: expansion,
      },
    ];
  }

  const skill = skills.find((s) => s.name === skillName);

  if (!skill) {
    const availableSkills = skills.map((s) => s.name).join(", ");
    throw new TntError(
      TntErrorReason.SkillNotFound,
      `Skill "${skillName}" not found. Available skills: ${availableSkills || "none"}`,
    );
  }

  let content = skill.content;

  if (skill.files.length > 0) {
    content += `\n\n## Supporting files\nSkill directory:\n${skill.files.join("\n")}\n\nUse the read file tool to access these files as needed.`;
  }

  return [
    {
      name: `Skill: ${skill.name}`,
      description: skill.description,
      content,
      uri: {
        type: "file",
        value: skill.path,
      },
    },
  ];
};
