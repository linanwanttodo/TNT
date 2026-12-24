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

export async function usageCommand(options: {
  json?: boolean;
  days?: string;
  width?: string;
}): Promise<void> {
  if (options.json) {
    const days = Math.min(371, parsePositiveInt(options.days) ?? 30);
    const summary = readUsageSummary({ windowDays: days });
    process.stdout.write(
      `${JSON.stringify(buildUsageExport(summary), null, 2)}\n`,
    );
    return;
  }
  const summary = readUsageSummary();
  const width = parsePositiveInt(options.width) ?? process.stdout.columns ?? 80;
  process.stdout.write(
    `${renderUsageReport(summary, {
      width,
      ledgerDir: usageLedgerDir(),
    }).join("\n")}\n`,
  );
}
