import { computeBackoff } from "./backoff.mjs";

export function retryPlan(attempts, baseMs = 100) {
  return Array.from({ length: attempts }, (_, index) => computeBackoff(index + 1, baseMs));
}
