import chalk from "chalk";
import { t } from "core/i18n/index.js";
import { readPlanSnapshot } from "core/plans/planFile.js";
import { workspaceRoot } from "core/util/workspaceScope.js";

import type { SlashCommandResult } from "../types.js";

/**
 * `/plan` shows the session's markdown plan with its checklist progress.
 * `/plan edit` prints the path for the terminal user to open; the VS Code host
 * opens the same file in the editor instead.
 */
export function handlePlan(args: string[] = []): SlashCommandResult {
  const subcommand = (args[0] ?? "").toLowerCase();
  const snapshot = readPlanSnapshot({ root: workspaceRoot() });

  if (subcommand === "edit") {
    if (!snapshot.exists) {
      return {
        output: chalk.yellow(t("plan.none", { path: snapshot.relativePath })),
      };
    }
    return {
      output: t("plan.editPath", { path: snapshot.path }),
    };
  }

  if (subcommand && subcommand !== "show" && subcommand !== "view") {
    return {
      output: chalk.yellow(t("plan.unknown", { subcommand })),
    };
  }

  if (!snapshot.exists) {
    return {
      output: chalk.dim(t("plan.none", { path: snapshot.relativePath })),
    };
  }

  const lines = [
    chalk.bold(
      t("plan.header", {
        done: snapshot.done,
        total: snapshot.total,
        path: snapshot.relativePath,
      }),
    ),
    "",
    snapshot.content.trimEnd(),
  ];
  if (snapshot.total === 0) {
    lines.push("", chalk.dim(t("plan.noSteps")));
  } else if (snapshot.currentStep) {
    lines.push(
      "",
      t("plan.nextStep", {
        step: snapshot.currentStep.index,
        text: snapshot.currentStep.text,
      }),
    );
  } else {
    lines.push("", chalk.green(t("plan.allDone")));
  }
  return { output: lines.join("\n") };
}
