import type { Command } from "commander";

import { gracefulExit } from "core/utils/exit.js";

/**
 * Plugin subcommand: the argv form of /plugins, sharing its executor.
 * Declared as nested commander commands so `tnt plugin --help` and each
 * action's help work; the implementation is dynamically imported so the
 * plugin machinery stays out of the eager startup graph.
 */
export function registerPluginCommand(program: Command): void {
  const pluginProgram = program
    .command("plugin")
    .description("Manage plugins (same actions as the /plugins slash command)");
  for (const [action, summary] of [
    ["install", "Install a plugin from a marketplace (asks before fetching)"],
    ["uninstall", "Uninstall a plugin"],
    ["list", "List installed plugins and their enabled state"],
    ["search", "Search registered marketplaces"],
    ["enable", "Enable an installed plugin"],
    ["disable", "Disable an installed plugin without uninstalling it"],
  ] as const) {
    const sub = pluginProgram
      .command(action === "list" ? "list" : `${action} [name]`)
      .description(summary);
    if (action === "install") {
      sub.option(
        "--yes",
        "Confirm the install without the interactive source prompt",
      );
    }
    sub.action(async (name: string | undefined, options: { yes?: boolean }) => {
      const { pluginCommand } = await import("./plugin.js");
      const args = [
        action,
        ...(name ? [name] : []),
        ...(options?.yes ? ["--yes"] : []),
      ];
      const code = await pluginCommand(args);
      if (code !== 0) {
        await gracefulExit(code);
      }
    });
  }
}
