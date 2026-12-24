import chalk from "chalk";
import { t } from "core/i18n/index.js";

import { getLspManager } from "../../../lsp/manager.js";
import type { SlashCommandResult } from "../types.js";

/**
 * `/lsp` - what the installed plugins declare and where each server stands.
 * Asking never starts a server: startup happens on the first request for a
 * file the server supports, and idle servers are reclaimed.
 */
export async function handleLsp(
  _args: string[] = [],
): Promise<SlashCommandResult> {
  const root = process.cwd();
  const manager = getLspManager(root);
  const statuses = manager.describeServers(root);
  if (statuses.length === 0) {
    return { output: t("lsp.none") };
  }

  const lines: string[] = [chalk.bold(t("lsp.title")), ""];
  for (const entry of statuses) {
    let state: string;
    if (entry.running) {
      state = chalk.green(t("lsp.stateRunning"));
    } else if (entry.applicable === false) {
      state = chalk.dim(t("lsp.stateInactive"));
    } else if (entry.installed === false) {
      state = chalk.red(t("lsp.stateMissing"));
    } else if (entry.reclaimed) {
      state = chalk.dim(t("lsp.stateIdle"));
    } else {
      state = chalk.cyan(t("lsp.stateDiscovered"));
    }
    lines.push(
      `  ${chalk.cyan(entry.name)} ${chalk.dim(`(${entry.plugin})`)} - ${state}`,
    );
    if (entry.applicable && !entry.installed && entry.installHint) {
      lines.push(
        chalk.dim(`    ${t("lsp.installHint", { hint: entry.installHint })}`),
      );
    }
  }
  lines.push("", chalk.dim(t("lsp.footer")));
  return { output: lines.join("\n") };
}
