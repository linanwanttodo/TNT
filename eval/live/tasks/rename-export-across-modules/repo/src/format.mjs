export function formatPrice(cents, currency = "USD") {
  const amount = (cents / 100).toFixed(2);
  if (currency === "USD") return `$${amount}`;
  return `${currency} ${amount}`;
}

export function formatTotal(lines) {
  const cents = lines.reduce(
    (sum, line) => sum + line.priceCents * line.quantity,
    0,
  );
  return formatPrice(cents);
}
