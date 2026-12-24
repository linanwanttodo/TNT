import { readUsageSummary, usageLedgerDir } from "core/usage/usageLedger.js";

import { renderUsageReport } from "../../../usage/usageReport.js";
import type { SlashCommandResult } from "../types.js";

/**
 * `/usage`: the local ledger across sessions, not just this one. The width
 * comes from the terminal so the heatmap uses the space it is given.
 */
export function handleUsage(): SlashCommandResult {
  const summary = readUsageSummary();
  const width = process.stdout.columns || 80;
  return {
    output: renderUsageReport(summary, {
      width,
      ledgerDir: usageLedgerDir(),
    }).join("\n"),
  };
}
