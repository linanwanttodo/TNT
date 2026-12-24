import { FLAGS } from "../features/flags.mjs";

export function renderCsv(rows) {
  if (FLAGS.LEGACY_EXPORT_V1) {
    return rows.map((row) => row.join(",")).join("\n");
  }
  return rows
    .map((row) => row.map((cell) => `"${cell}"`).join(","))
    .join("\n");
}
