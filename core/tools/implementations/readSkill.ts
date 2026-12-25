import { ToolImpl } from ".";
import { loadMarkdownSkills } from "../../config/markdown/loadMarkdownSkills";
import {
  renderSkillGroupExpansion,
  skillGroupNames,
} from "../../config/markdown/skillCatalog";
import { TntError, TntErrorReason } from "../../util/errors";
import { formatToolError } from "../toolOutput";

function optionalStringArg(args: any, argName: string): string | undefined {
  const value = args?.[argName];
  return typeof value === "string" && value.trim() ? value.trim() : undefined;
}

export const readSkillImpl: ToolImpl = async (args, extras) => {
  const skillName = optionalStringArg(args, "skillName");
  const group = optionalStringArg(args, "group");

  if (Boolean(skillName) === Boolean(group)) {
    throw new TntError(
      TntErrorReason.InvalidToolArgs,
      formatToolError({
        what: "ReadSkill needs exactly one of `skillName` or `group`",
        why: skillName
          ? "both skillName and group were passed"
          : "neither skillName nor group was passed",
        nextStep:
          "pass skillName from the available skills, or a group to list its skills",
      }),
    );
  }

  const { skills } = await loadMarkdownSkills(extras.ide);

  if (group) {
    const expansion = renderSkillGroupExpansion(skills, group);
    if (!expansion) {
      throw new TntError(
        TntErrorReason.SkillNotFound,
        formatToolError({
          what: `Skill group "${group}" not found. Available groups: ${skillGroupNames(skills).join(", ") || "none"}`,
          why: "no installed skill group carries that name",
          nextStep:
            "pass one of the listed group names, or a skillName instead",
        }),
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
      formatToolError({
        what: `Skill "${skillName}" not found. Available skills: ${availableSkills || "none"}`,
        why: "no installed skill carries that name",
        nextStep:
          "pass one of the listed skill names as skillName, or a group to list its skills",
      }),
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
