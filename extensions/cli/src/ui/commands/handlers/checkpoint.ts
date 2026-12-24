import chalk from "chalk";
import { t } from "core/i18n/index.js";
import { getCurrentSession } from "core/session/index.js";
import {
  findWorkspaceCheckpoint,
  listWorkspaceCheckpoints,
  restoreWorkspaceCheckpoint,
} from "core/session/workspaceCheckpoints.js";

import type { SlashCommandResult } from "../types.js";

/**
 * `/checkpoint` — list the workspace checkpoints recorded before each turn,
 * and restore the working tree to one of them. Restoring never touches the
 * conversation or the user's git index.
 */
export async function handleCheckpoint(
  args: string[] = [],
): Promise<SlashCommandResult> {
  const subcommand = (args[0] ?? "list").toLowerCase();
  const session = getCurrentSession();
  const sessionId = session.sessionId;
  const workspaceDir = session.workspaceDirectory || process.cwd();

  if (subcommand === "list") {
    const checkpoints = await listWorkspaceCheckpoints(sessionId);
    if (checkpoints.length === 0) {
      return { exit: false, output: chalk.dim(t("checkpoint.empty")) };
    }
    const lines = [
      chalk.bold(t("checkpoint.header", { count: checkpoints.length })),
    ];
    for (const entry of checkpoints) {
      const label = entry.label ? `  ${entry.label}` : "";
      lines.push(
        `  ${chalk.cyan(entry.id)}  ${chalk.dim(`turn ${entry.turnIndex}`)}${chalk.dim(label)}  ${chalk.dim(entry.createdAt)}`,
      );
    }
    return { exit: false, output: lines.join("\n") };
  }

  if (subcommand === "restore" || subcommand === "rollback") {
    const query = args[1];
    if (!query) {
      return { exit: false, output: chalk.yellow(t("checkpoint.usage")) };
    }
    const entry = findWorkspaceCheckpoint(sessionId, query);
    if (!entry) {
      return {
        exit: false,
        output: chalk.red(t("checkpoint.notFound", { query })),
      };
    }
    try {
      const result = await restoreWorkspaceCheckpoint({
        sessionId,
        workspaceDir,
        checkpointId: entry.id,
      });
      return {
        exit: false,
        output: chalk.green(
          t("checkpoint.restored", {
            id: entry.id,
            turn: entry.turnIndex,
            restored: result.restored.length,
            deleted: result.deleted.length,
          }),
        ),
      };
    } catch (error) {
      return {
        exit: false,
        output: chalk.red(
          t("checkpoint.restoreFailed", {
            id: entry.id,
            error: (error as Error).message,
          }),
        ),
      };
    }
  }

  return {
    exit: false,
    output: chalk.yellow(t("checkpoint.unknownSubcommand", { subcommand })),
  };
}
