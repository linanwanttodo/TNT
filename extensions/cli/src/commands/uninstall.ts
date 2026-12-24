import readline from "readline";

import {
  formatUninstallPlan,
  planUninstall,
  runUninstall,
  type UninstallOptions,
  type UninstallPlan,
  type UninstallResult,
} from "core/storage/uninstall.js";
import { globalDir } from "core/util/globalDir.js";

/**
 * `tnt uninstall` - removes the installed CLI program but keeps user data by
 * default. `--purge` / `--all` also deletes configuration and every stored
 * session; that path asks twice and spells out what will be removed.
 */

export interface UninstallCommandOptions extends UninstallOptions {
  all?: boolean;
  yes?: boolean;
  json?: boolean;
  write?: (text: string) => void;
  confirm?: (question: string) => Promise<string>;
  isTTY?: boolean;
}

export interface UninstallOutcome {
  plan: UninstallPlan;
  executed: boolean;
  needsConfirmation: boolean;
  result?: UninstallResult;
}

async function prompt(question: string): Promise<string> {
  const rl = readline.createInterface({
    input: process.stdin,
    output: process.stderr,
  });
  try {
    return await new Promise<string>((resolve) =>
      rl.question(question, resolve),
    );
  } finally {
    rl.close();
  }
}

export async function uninstallCommand(
  options: UninstallCommandOptions = {},
): Promise<UninstallOutcome> {
  const write = options.write ?? ((text: string) => console.log(text));
  const purge = Boolean(options.purge || options.all);
  const plan = planUninstall({
    root: options.root ?? globalDir(),
    home: options.home,
    platform: options.platform,
    env: options.env,
    purge,
  });
  const outcome: UninstallOutcome = {
    plan,
    executed: false,
    needsConfirmation: false,
  };

  if (!options.yes) {
    const interactive =
      !options.json && (options.isTTY ?? Boolean(process.stdin.isTTY));
    if (!interactive) {
      outcome.needsConfirmation = true;
      write(formatUninstallPlan(plan));
      write(
        "\nRefusing to uninstall without confirmation: stdin is not a TTY. " +
          "Re-run with --yes to apply this plan.",
      );
      return outcome;
    }
    const ask = options.confirm ?? prompt;
    write(formatUninstallPlan(plan));
    const first = await ask(
      purge
        ? "\nUninstall TNT and delete all local data? [y/N] "
        : "\nUninstall the TNT CLI program (keeping your data)? [y/N] ",
    );
    if (!/^y(es)?$/i.test(first.trim())) {
      outcome.needsConfirmation = true;
      write("Aborted; nothing was changed.");
      return outcome;
    }
    if (purge) {
      const second = await ask(
        `This permanently deletes ${plan.dataRoot} ` +
          `(${plan.dataFileCount} files, ${plan.dataBytes} bytes), including ` +
          "settings, API keys, sessions and the index. Type 'delete' to continue: ",
      );
      if (second.trim().toLowerCase() !== "delete") {
        outcome.needsConfirmation = true;
        write("Aborted; nothing was changed.");
        return outcome;
      }
    }
  }

  const result = runUninstall(plan);
  outcome.executed = true;
  outcome.result = result;
  if (options.json) {
    write(JSON.stringify({ plan, result }, null, 2));
    return outcome;
  }
  if (result.removed.length === 0 && result.errors.length === 0) {
    write("Nothing to uninstall: no installed CLI program or data was found.");
  } else {
    for (const removed of result.removed) {
      write(`removed ${removed.kind}: ${removed.path}`);
    }
  }
  for (const error of result.errors) {
    write(`error: ${error.path}: ${error.message}`);
  }
  if (plan.purge) {
    write(`Purged all local data under ${plan.dataRoot}.`);
  } else {
    write(
      `Kept local data under ${plan.dataRoot} (${plan.dataFileCount} files, ` +
        `${plan.dataBytes} bytes). Run \`tnt uninstall --purge\` to delete it.`,
    );
  }
  return outcome;
}
