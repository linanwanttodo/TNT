import { FLAGS } from "../features/flags.mjs";
import { renderCsv } from "../export/csv.mjs";

export function exportRoute(format, rows) {
  if (format !== "csv") {
    return { status: 404, body: "unsupported" };
  }
  if (!FLAGS.LEGACY_EXPORT_V1) {
    return { status: 400, body: "legacy export disabled" };
  }
  return { status: 200, body: renderCsv(rows) };
}
