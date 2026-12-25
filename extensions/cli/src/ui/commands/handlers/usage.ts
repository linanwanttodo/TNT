import { readUsageSummary, usageLedgerDir } from "core/usage/usageLedger.js";

import { renderUsageReport } from "../../../usage/usageReport.js";
import type { SlashCommandResult } from "../types.js";

import { handleCost } from "./cost.js";
import { handleContext } from "./management.js";

/**
 * `/usage`: the local ledger across sessions, not just this one, plus the
 * current session's spend and context occupancy so one command answers
 * "what have I used" and "what am I using right now". The width comes from
 * the terminal so the heatmap uses the space it is given.
 */
export function handleUsage(): SlashCommandResult {
  const summary = readUsageSummary();
  const width = process.stdout.columns || 80;
  const lines = renderUsageReport(summary, {
    width,
    ledgerDir: usageLedgerDir(),
  });

  // The session sections are best-effort: /usage must still list the ledger
  // when no model or session is wired (headless, tests, first run).
  try {
    const cost = handleCost();
    if (typeof cost.output === "string" && cost.output.trim().length > 0) {
      lines.push("", cost.output);
    }
  } catch {
    // ignore
  }

  try {
    const context = handleContext([]);
    if (
      typeof context.output === "string" &&
      context.output.trim().length > 0
    ) {
      lines.push("", context.output);
    }
  } catch {
    // ignore
  }

  return { output: lines.join("\n"), openUsageScreen: true };
}
