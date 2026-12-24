import { formatPrice, formatTotal } from "./format.mjs";

export function renderReceipt(lines) {
  const rows = lines.map(
    (line) =>
      `${line.name} x${line.quantity}: ${formatPrice(line.priceCents * line.quantity)}`,
  );
  rows.push(`TOTAL: ${formatTotal(lines)}`);
  return rows.join("\n");
}
