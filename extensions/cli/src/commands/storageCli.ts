import type { Command } from "commander";

/**
 * `tnt storage` and `tnt uninstall`. Both implementations
 * are dynamically imported so their code stays out of the eager startup
 * graph, matching `doctor`.
 */
function registerStorageCommand(program: Command): void {
  program
    .command("storage")
    .description(
      "Show state directory (~/.tnt) disk usage by category and delete selected categories",
    )
    .option(
      "--clean <categories>",
      "Delete the selected categories (comma separated, or 'all') after confirmation",
    )
    .option("--yes", "Skip the --clean confirmation prompt")
    .option("--json", "Output in JSON format")
    .action(
      async (
        options: { clean?: string; yes?: boolean; json?: boolean },
        command: { parent?: { opts(): { format?: string } } },
      ) => {
        const rootFormat = command.parent?.opts().format;
        const { storageCommand } = await import("./storage.js");
        await storageCommand({
          clean: options.clean,
          yes: options.yes,
          json: options.json || rootFormat === "json",
        });
      },
    );
}

function registerUninstallCommand(program: Command): void {
  program
    .command("uninstall")
    .description(
      "Remove the installed TNT CLI (keeps your data; --purge deletes config and all data)",
    )
    .option(
      "--purge",
      "Also delete configuration and all local data (~/.tnt), with a second confirmation",
    )
    .option("--all", "Alias for --purge")
    .option("--yes", "Skip confirmation prompts")
    .option("--json", "Output in JSON format")
    .action(
      async (
        options: {
          purge?: boolean;
          all?: boolean;
          yes?: boolean;
          json?: boolean;
        },
        command: { parent?: { opts(): { format?: string } } },
      ) => {
        const rootFormat = command.parent?.opts().format;
        const { uninstallCommand } = await import("./uninstall.js");
        await uninstallCommand({
          purge: options.purge,
          all: options.all,
          yes: options.yes,
          json: options.json || rootFormat === "json",
        });
      },
    );
}

/** Register `tnt storage` and `tnt uninstall` together. */
export function registerStorageCommands(program: Command): void {
  void import("./storage.js").then(({ migrateStorageLayout }) =>
    migrateStorageLayout(),
  );
  registerStorageCommand(program);
  registerUninstallCommand(program);
}
