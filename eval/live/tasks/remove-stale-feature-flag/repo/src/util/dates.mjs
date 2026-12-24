export function dayKey(date) {
  return date.toISOString().slice(0, 10);
}
