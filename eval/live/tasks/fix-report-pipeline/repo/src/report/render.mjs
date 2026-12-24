import { collectEntries } from "./collect.mjs";
import { sortByAmount } from "./sort.mjs";

export function renderReport(events) {
  const entries = sortByAmount(collectEntries(events));
  const total = entries.reduce((sum, entry) => sum + Math.abs(entry.amount), 0);
  const lines = entries.map((entry) => `${entry.id}: ${entry.amount}`);
  lines.push(`total: ${total}`);
  return lines.join("\n");
}
