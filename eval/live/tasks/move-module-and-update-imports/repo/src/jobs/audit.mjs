import { withRetry } from "../legacy/retry.mjs";

export async function auditSource(source) {
  return withRetry(source, { attempts: 2 });
}
