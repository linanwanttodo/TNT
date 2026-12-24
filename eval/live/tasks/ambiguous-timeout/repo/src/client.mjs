import config from "../config/default.json" with { type: "json" };

export const TIMEOUT_MS = config.http.timeoutMs;

export function clientSettings() {
  return {
    timeoutMs: TIMEOUT_MS,
    retries: config.http.retries,
  };
}
