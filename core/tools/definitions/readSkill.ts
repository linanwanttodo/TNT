import { GetTool } from "../..";
import { loadMarkdownSkills } from "../../config/markdown/loadMarkdownSkills";
import {
  renderSkillCatalog,
  shouldGroupSkills,
  skillGroupsEnabled,
} from "../../config/markdown/skillCatalog";
import { BUILT_IN_GROUP_NAME, BuiltInToolNames } from "../builtIn";

export const readSkillTool: GetTool = async (params) => {
  const { skills } = await loadMarkdownSkills(params.ide);
  const grouped = shouldGroupSkills(skills, skillGroupsEnabled());
  return {
    type: "function",
    displayTitle: "Read Skill",
    wouldLikeTo: "read skill {{{ skillName }}}",
    isCurrently: "reading skill {{{ skillName }}}",
    hasAlready: "read skill {{{ skillName }}}",
    readonly: true,
    isInstant: true,
    group: BUILT_IN_GROUP_NAME,
    function: {
      name: BuiltInToolNames.ReadSkill,
      description: `
Use this tool to read the content of a skill by its name. Skills contain detailed instructions for specific tasks. The skill name should match one of the available skills listed below: ${renderSkillCatalog(
        skills,
        {
          grouped,
          expandHint:
            "Call this tool with `group` set to a group name to see that group's skill descriptions, then call it again with `skillName` to read the chosen skill. Expand a group only when its summary or member names match the task.",
        },
      )}`,
      parameters: {
        type: "object",
        anyOf: [{ required: ["skillName"] }, { required: ["group"] }],
        properties: {
          skillName: {
            type: "string",
            description:
              "The name of the skill to read. This should match the name from the available skills. Provide either skillName or group, not both.",
          },
          group: {
            type: "string",
            description:
              "Name of a skill group from the catalog. Returns the full descriptions of that group's skills so one can be chosen by skillName.",
          },
        },
      },
    },
  };
};
