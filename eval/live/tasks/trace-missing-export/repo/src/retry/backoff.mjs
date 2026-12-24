export function computeBackoff(attempt, baseMs = 100) {
  return baseMs * 2 ** Math.max(0, attempt - 1);
}
