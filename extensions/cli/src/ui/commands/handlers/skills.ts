import chalk from "chalk";

import { t } from "../../../i18n/index.js";
import { buildImportSkillPrompt } from "../../../tools/skills.js";
import {
  getSkillSlashCommandName,
  loadMarkdownSkills,
  type Skill,
} from "../../../utils/loadMarkdownSkills.js";
import { setSkillEnabled } from "../../../utils/skillsState.js";
import type { SlashCommandResult } from "../types.js";

function findSkill(skills: Skill[], requested: string): Skill | undefined {
  return skills.find(
    (skill) =>
      getSkillSlashCommandName(skill) === requested ||
      skill.name.trim().toLowerCase() === requested,
  );
}

export async function handleSkills(
  args: string[] = [],
): Promise<SlashCommandResult> {
  const { skills: allSkills } = await loadMarkdownSkills();
  const skills = allSkills.filter((skill) => skill.enabled !== false);

  // Management verbs first: `list` shows disabled skills too (the bare list
  // below is the runnable set), enable/disable write the same state file
  // the loader and the Skills tool read.
  const verb = (args[0] ?? "").trim().toLowerCase();
  if (verb === "enable" || verb === "disable") {
    const requested = args.slice(1).join(" ").trim().toLowerCase();
    if (!requested) {
      return {
        exit: false,
        output: chalk.yellow(
          t(verb === "enable" ? "skills.enableUsage" : "skills.disableUsage"),
        ),
      };
    }
    const match = findSkill(allSkills, requested);
    if (!match?.absolutePath) {
      return {
        exit: false,
        output: chalk.red(t("skills.notFound", { name: requested })),
      };
    }
    setSkillEnabled(match.absolutePath, verb === "enable");
    return {
      exit: false,
      output: t(
        verb === "enable" ? "skills.enabledDone" : "skills.disabledDone",
        { name: match.name },
      ),
    };
  }
  if (verb === "list") {
    if (!allSkills.length) {
      return { exit: false, output: chalk.yellow(t("skills.none")) };
    }
    const lines = allSkills.map(
      (skill) =>
        `${chalk.cyan(skill.name)} [${skill.enabled === false ? t("plugin.stateDisabled") : t("plugin.stateEnabled")}] - ${skill.description} ${chalk.gray(`(${skill.path})`)}`,
    );
    return {
      exit: false,
      output: [chalk.bold(t("skills.header")), "", ...lines].join("\n"),
    };
  }

  // "/skills <name>" runs the skill, the way the dispatch path does for a
  // bare "/<name>".
  const requested = args.join(" ").trim().toLowerCase();
  if (requested) {
    const match = skills.find(
      (skill) =>
        getSkillSlashCommandName(skill) === requested ||
        skill.name.trim().toLowerCase() === requested,
    );
    if (match) {
      return {
        newInput: `Load the skill using the **Skills** tool and then set the **skill_name** parameter to "${match.name}".`,
      };
    }
    return {
      exit: false,
      output: chalk.red(t("skills.unknown", { name: requested })),
    };
  }

  if (!skills.length) {
    return {
      exit: false,
      output: chalk.yellow(t("skills.none")),
    };
  }

  const header = chalk.bold(t("skills.header"));
  const lines = skills.map(
    (skill) =>
      `${chalk.cyan(skill.name)} - ${skill.description} ${chalk.gray(
        `(${skill.path})`,
      )}`,
  );

  return {
    exit: false,
    output: [header, "", ...lines].join("\n"),
  };
}

export async function handleImportSkill(
  args: string[],
): Promise<SlashCommandResult> {
  const query = args.join(" ").trim();

  if (!query) {
    return {
      exit: false,
      output: chalk.yellow(t("skills.importUsage")),
    };
  }

  return {
    newInput: buildImportSkillPrompt(query),
  };
}
