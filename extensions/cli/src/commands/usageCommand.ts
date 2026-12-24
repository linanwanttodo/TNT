import type { Command } from "commander";

export function registerUsageCommand(program: Command): void {
  program
    .command("usage")
    .description(
      "Show local token usage, cost, daily heatmap and session spend",
    )
    .option("--json", "Output the machine-readable usage schema")
    .option(
      "--days <n>",
      "Window in days for --json (default 30, max 371)",
      "30",
    )
    .option("--width <n>", "Terminal width for the heatmap")
    .action(async (options) => {
      const { usageCommand } = await import("./usage.js");
      await usageCommand(options);
    });
}
