import {
  renderSkillCatalog,
  renderSkillGroupExpansion,
  shouldGroupSkills,
  skillGroupNames,
  skillGroupsEnabled,
} from "../config/markdown/skillCatalog.js";
import { readFileTool } from "./readFile.js";
import { Tool } from "./types.js";
import { TntError, TntErrorReason } from "../util/errors.js";
import { logger } from "../util/log.js";

import { loadMarkdownSkills, type Skill } from "../utils/loadMarkdownSkills.js";

/**
 * The rules that decide whether a skill call is worth making. They live here
 * rather than in the system prompt because the model reads them at the moment it
 * picks this call, and the skill registry below is the same static text for the
 * whole session, so the cached prompt prefix survives it.
 */
export const SKILLS_INTRO = `Read a listed skill when you choose its procedure for a matching task, or the user requests it. Calling no skill is valid; a greeting, identity question or simple fact does not require one.
After selecting a skill, read its instructions before applying the procedure. Skills do not create unrelated work or override the user's scope and applicable project rules. Never invent a skill name.
Reuse a skill already read while its content remains in context. When it references supporting files needed for the task, open them with Read.`;

export const SKILLS_TOOL_META: Tool = {
  name: "Skills",
  displayName: "Skills",
  description: SKILLS_INTRO,
  // Reading a skill changes nothing in the project, and the policy coverage
  // guard uses this flag to insist a read-only tool stays allowed in both modes.
  readonly: true,
  isBuiltIn: true,
  interruptible: "never",
  parameters: {
    type: "object",
    anyOf: [{ required: ["skill_name"] }, { required: ["group"] }],
    properties: {
      skill_name: {
        type: "string",
        description:
          "The name of the skill to read. This should match the name from the available skills. Provide either skill_name or group, not both.",
      },
      group: {
        type: "string",
        description:
          "Name of a skill group from the catalog. Returns the full descriptions of that group's skills so one can be chosen by skill_name.",
      },
    },
  },
  run: async () => "",
};

/**
 * The catalog half of the tool description. `catalog` holds the skills the
 * model may pick on its own; `installed` counts every enabled skill, so a
 * workspace whose skills all run only on request says that instead of
 * claiming there are none.
 */
function renderCatalog(catalog: Skill[], installed: number): string {
  if (catalog.length === 0) {
    return installed === 0
      ? "No skills are installed for this workspace, so there is nothing for this tool to read."
      : "No skill is offered for automatic selection: every installed skill sets disable-model-invocation and runs only when the user asks for it by name.";
  }
  return renderSkillCatalog(catalog, {
    grouped: shouldGroupSkills(catalog, skillGroupsEnabled()),
    expandHint:
      "Call this tool with `group` set to a group name to see that group's skill descriptions, then call it again with `skill_name` to read the chosen skill. Expand a group only when its summary or member names match the task.",
  });
}

export const skillsTool = async (): Promise<Tool> => {
  const { skills: allSkills } = await loadMarkdownSkills();
  // A call that names a skill reads any enabled one; disable-model-invocation
  // only hides a skill from the catalog the model picks from by itself.
  const skills = allSkills.filter((skill) => skill.enabled !== false);
  const catalog = skills.filter((skill) => !skill.disableModelInvocation);

  return {
    ...SKILLS_TOOL_META,
    interruptible: "never",

    description: `${SKILLS_INTRO}\n${renderCatalog(catalog, skills.length)}`,
    run: async (args: any, context?: { toolCallId: string }) => {
      const skill_name =
        typeof args?.skill_name === "string" && args.skill_name.trim()
          ? args.skill_name.trim()
          : undefined;
      const group =
        typeof args?.group === "string" && args.group.trim()
          ? args.group.trim()
          : undefined;

      logger.debug("skill args", { args, context });

      if (Boolean(skill_name) === Boolean(group)) {
        throw new TntError(
          TntErrorReason.InvalidToolArgs,
          "Provide exactly one of `skill_name` (read a skill) or `group` (list a group's skills).",
        );
      }

      if (group) {
        const expansion = renderSkillGroupExpansion(catalog, group);
        if (!expansion) {
          throw new TntError(
            TntErrorReason.SkillNotFound,
            `Skill group "${group}" not found. Available groups: ${skillGroupNames(catalog).join(", ") || "none"}`,
          );
        }
        return expansion;
      }

      const skill = skills.find((sk) => sk.name === skill_name);
      if (!skill) {
        // A name the model got wrong is answered with every installed skill,
        // including explicit-only ones the user can name by hand.
        const availableSkills = skills.map((sk) => sk.name).join(", ");
        throw new TntError(
          TntErrorReason.SkillNotFound,
          `Skill "${skill_name}" not found. Available skills: ${availableSkills || "none"}`,
        );
      }

      const content = [
        `<skill_name>${skill.name}</skill_name>`,
        `<skill_description>${skill.description}</skill_description>`,
        `<skill_content>${skill.content}</skill_content>`,
      ];

      if (skill.files.length > 0) {
        content.push(
          `<skill_files>${skill.files.join(",")}</skill_files>`,
          `<other_instructions>Use the ${readFileTool.name} tool to access skill files as needed.</other_instructions>`,
        );
      }

      return content.join("\n");
    },

    preprocess: async (args: any) => {
      const { skill_name, group } = args;

      return {
        args,
        preview: [
          {
            type: "text",
            content: group
              ? `Listing skill group: ${group}`
              : `Reading skill: ${skill_name}`,
          },
        ],
      };
    },
  };
};

export function buildImportSkillPrompt(identifier: string): string {
  return `
# Overview

The user wants to import skills.

User-provided skill identifier:
${identifier}

# Guidelines
- There can be multiple skills in a single repository.
- Use the available tools to fetch content and write files. When you are done, briefly summarize which skill you imported and where you saved it.
- Use the "AskQuestion" tool where required to clarify with the user.

# Process:

**Identifier can either be a URL or a skill name**

- If it looks like a URL (for example, it starts with http:// or https://), open that URL and inspect its contents to find the code or files that define the skill. 
- If the URL is a GitHub repository, look for the skills folder. There can be multiple skills within subdirectories.
- If it looks like a skill name, you should search for the most relevant open-source skill or repository that matches the skill identifier.
- Ask questions to the user to clarify which skill they are referring to if there are multiple options in your findings.

**Create the skill files**

- The skills should be created under the directory: ~/.tnt/skills/<skill-name>
- The subdirectory name should match the name of the skill directory in the fetched repository.
- The relevant files and folders along with SKILL.md should be present inside the created skill subdirectory.
- If the skill already exists, ask question to the user to clarify whether they want to update it.
- Important: Before writing any files, ask the user if they want to proceed with the import.
`;
}
