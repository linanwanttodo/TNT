export function sortByAmount(entries) {
  return [...entries].sort((a, b) => a.amount > b.amount);
}
