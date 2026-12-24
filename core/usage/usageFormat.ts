/** Compact token counts for reports and settings cards: 1.5k, 150.8m. */
export function formatUsageTokens(count: number): string {
  if (!Number.isFinite(count) || count <= 0) {
    return "0";
  }
  if (count < 1000) {
    return String(Math.round(count));
  }
  const units: Array<[number, string]> = [
    [1_000_000_000, "b"],
    [1_000_000, "m"],
    [1_000, "k"],
  ];
  for (const [value, suffix] of units) {
    if (count >= value) {
      const scaled = count / value;
      const rounded =
        scaled >= 10000 ? Math.round(scaled) : Math.round(scaled * 10) / 10;
      return `${rounded}${suffix}`;
    }
  }
  return String(Math.round(count));
}

/** `$0.31` once the amount is worth two digits, `$0.0042` below that. */
export function formatUsageCost(cost: number): string {
  if (!Number.isFinite(cost) || cost <= 0) {
    return "$0.00";
  }
  return cost >= 0.01 ? `$${cost.toFixed(2)}` : `$${cost.toFixed(4)}`;
}
