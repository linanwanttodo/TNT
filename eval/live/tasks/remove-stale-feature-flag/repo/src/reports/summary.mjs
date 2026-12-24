import { FLAGS } from "../features/flags.mjs";

export function summarizeExport(rows) {
  const prefix = FLAGS.LEGACY_EXPORT_V1 ? "" : "v2:";
  return `${prefix}${rows.length} rows`;
}
