import { formatPrice } from "./index.mjs";

export function confirmationSubject(lines) {
  const total = lines.reduce(
    (sum, line) => sum + line.priceCents * line.quantity,
    0,
  );
  return `Order confirmed: ${formatPrice(total)}`;
}
