import { formatPrice, formatTotal } from "./format.mjs";

export function cartSummary(lines) {
  const total = formatTotal(lines);
  const cheapest = lines.length
    ? Math.min(...lines.map((line) => line.priceCents))
    : 0;
  return `items=${lines.length} total=${total} cheapest=${formatPrice(cheapest)}`;
}
