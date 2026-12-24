import type { Command } from "commander";
import { readUsageSummary, usageLedgerDir } from "core/usage/usageLedger.js";

import { buildUsageExport } from "../usage/usageExport.js";
import { renderUsageReport } from "../usage/usageReport.js";

function parsePositiveInt(value: string | undefined): number | undefined {
  if (value === undefined) {
    return undefined;
  }
  const parsed = Number.parseInt(value, 10);
  return Number.isFinite(parsed) && parsed > 0 ? parsed : undefined;
}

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
    .action(
      async (options: { json?: boolean; days?: string; width?: string }) => {
        if (options.json) {
          const days = Math.min(371, parsePositiveInt(options.days) ?? 30);
          const summary = readUsageSummary({ windowDays: days });
          process.stdout.write(
            `${JSON.stringify(buildUsageExport(summary), null, 2)}\n`,
          );
          return;
        }
        const summary = readUsageSummary();
        const width =
          parsePositiveInt(options.width) ?? process.stdout.columns ?? 80;
        process.stdout.write(
          `${renderUsageReport(summary, {
            width,
            ledgerDir: usageLedgerDir(),
          }).join("\n")}\n`,
        );
      },
    );
}
