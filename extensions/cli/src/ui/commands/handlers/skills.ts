import chalk from "chalk";
import { t } from "core/i18n/index.js";

import { buildImportSkillPrompt } from "../../../tools/skills.js";
import {
  getSkillSlashCommandName,
  loadMarkdownSkills,
  type Skill,
  type SkillDiagnostic,
} from "../../../utils/loadMarkdownSkills.js";
import { buildSkillInvocationInput } from "../../../utils/skillInvocation.js";
import { setSkillEnabled } from "../../../utils/skillsState.js";
import type { SlashCommandResult } from "../types.js";

function findSkill(skills: Skill[], requested: string): Skill | undefined {
  return skills.find(
    (skill) =>
      getSkillSlashCommandName(skill) === requested ||
      skill.name.trim().toLowerCase() === requested,
  );
}

/** Skill name, plus the marker for one that never enters the model catalog. */
function skillLabel(skill: Skill): string {
  const name = chalk.cyan(skill.name);
  return skill.disableModelInvocation
    ? `${name} ${chalk.magenta(`[${t("skills.explicitOnly")}]`)}`
    : name;
}

/**
 * Problems with the skill scan, printed under the list: a skill shadowed by
 * the same name on an earlier search path, or a folder linked in from outside
 * the skills directory. Both still resolve, so they are warnings, and they
 * belong on the page where a user goes to see which skills exist.
 */
function diagnosticLines(diagnostics: SkillDiagnostic[]): string[] {
  if (diagnostics.length === 0) return [];

  const lines = diagnostics.map((diagnostic) =>
    chalk.yellow(
      diagnostic.kind === "duplicate"
        ? t("skills.duplicateDiagnostic", {
            name: diagnostic.name,
            winner: diagnostic.winnerPath,
            loser: diagnostic.loserPath,
          })
        : t("skills.symlinkDiagnostic", {
            name: diagnostic.name,
            path: diagnostic.path,
            target: diagnostic.target,
          }),
    ),
  );

  return ["", chalk.bold(t("skills.diagnosticsHeader")), ...lines];
}

export async function handleSkills(
  args: string[] = [],
): Promise<SlashCommandResult> {
  const { skills: allSkills, diagnostics } = await loadMarkdownSkills();
  const skills = allSkills.filter((skill) => skill.enabled !== false);
  const warnings = diagnosticLines(diagnostics);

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
      return {
        exit: false,
        output: chalk.yellow(t("skills.none")),
      };
    }
    const lines = allSkills.map(
      (skill) =>
        `${skillLabel(skill)} [${skill.enabled === false ? t("plugin.stateDisabled") : t("plugin.stateEnabled")}] - ${skill.description} ${chalk.gray(`(${skill.path})`)}`,
    );
    return {
      exit: false,
      output: [chalk.bold(t("skills.header")), "", ...lines, ...warnings].join(
        "\n",
      ),
    };
  }

  // "/skills <name>" runs the skill, the way the dispatch path does for a
  // bare "/<name>".
  const requested = args.join(" ").trim().toLowerCase();
  if (requested) {
    const match = findSkill(skills, requested);
    if (match) {
      return {
        newInput: buildSkillInvocationInput(match.name),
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
      openSkillsBrowser: true,
      output: [chalk.yellow(t("skills.none")), ...warnings].join("\n"),
    };
  }

  const header = chalk.bold(t("skills.header"));
  const lines = skills.map(
    (skill) =>
      `${skillLabel(skill)} - ${skill.description} ${chalk.gray(
        `(${skill.path})`,
      )}`,
  );

  return {
    exit: false,
    openSkillsBrowser: true,
    output: [header, "", ...lines, ...warnings].join("\n"),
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
