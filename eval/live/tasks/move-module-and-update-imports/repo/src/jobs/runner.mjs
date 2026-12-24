import { withRetry } from "../legacy/retry.mjs";

export async function runJob(job) {
  return withRetry(job, { attempts: 3 });
}
