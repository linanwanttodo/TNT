import { FLAGS } from "../features/flags.mjs";

export function renderXml(rows) {
  const attribute = FLAGS.LEGACY_EXPORT_V1 ? "" : ' version="2"';
  const items = rows
    .map((row) => `  <row>${row.map((cell) => `<cell>${cell}</cell>`).join("")}</row>`)
    .join("\n");
  return `<rows${attribute}>\n${items}\n</rows>`;
}
