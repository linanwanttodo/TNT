import { FLAGS } from "../features/flags.mjs";

export function renderTsv(rows) {
  if (FLAGS.LEGACY_EXPORT_V10) {
    return rows.map((row) => row.join("\t")).join("\n");
  }
  return rows.map((row) => row.map((cell) => `"${cell}"`).join("\t")).join("\n");
}
