import { FLAGS } from "../features/flags.mjs";

export function renderJson(rows) {
  const payload = FLAGS.LEGACY_EXPORT_V1
    ? rows.map((row) => Object.fromEntries(Object.entries(row)))
    : { version: 2, items: rows };
  return JSON.stringify(payload);
}
