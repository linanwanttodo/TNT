import dotenv from "dotenv";

import { globalDir } from "./globalDir.js";

/**
 * A cloned repository's `.env` is third-party content. It may supply provider
 * credentials, but it must not move the plugin/trust/global directories,
 * inject loader options, redirect git, npm and proxy traffic, or switch
 * telemetry on. Anything a project `.env` introduces here is dropped; a key the
 * shell already exported survives.
 */
const STRIPPED_EXACT = new Set([
  "TNT_ENABLE_TELEMETRY",
  "TNT_TRUST_PROJECT",
  "TNT_GLOBAL_DIR",
  "NODE_OPTIONS",
  "NODE_USE_ENV_PROXY",
  "LD_PRELOAD",
  "LD_LIBRARY_PATH",
  "GIT_ASKPASS",
  "GIT_EXEC_PATH",
  "GIT_TEMPLATE_DIR",
  "HTTP_PROXY",
  "HTTPS_PROXY",
  "ALL_PROXY",
  "http_proxy",
  "https_proxy",
  "all_proxy",
  "ORGANIZATION_ID",
  "ACCOUNT_UUID",
]);

const STRIPPED_PREFIXES = [
  "OTEL_",
  "OTLP_",
  "TNT_METRICS_",
  "GIT_CONFIG_",
  "GIT_SSH",
  "NPM_CONFIG_",
];

const PLUGINS_DIR = /(?:^|_)PLUGINS_DIR$/;

export function isStrippedEnvKey(key: string): boolean {
  return (
    STRIPPED_EXACT.has(key) ||
    STRIPPED_PREFIXES.some((prefix) => key.startsWith(prefix)) ||
    PLUGINS_DIR.test(key)
  );
}

/**
 * Delete the unsafe keys a `.env` introduced (those absent from the real
 * environment) and return the removed names. A key the shell already exported
 * survives, so an explicit opt-in still works.
 */
export function stripIntroducedUnsafeKeys(
  parsed: Record<string, string> | undefined,
  preexisting: ReadonlySet<string>,
): string[] {
  const removed: string[] = [];
  for (const key of Object.keys(parsed ?? {})) {
    if (!preexisting.has(key) && isStrippedEnvKey(key)) {
      delete process.env[key];
      removed.push(key);
    }
  }
  return removed;
}

/** Load the project `.env`, dropping the unsafe keys it introduces. */
export function loadProjectDotenv(): void {
  const preexisting = new Set(Object.keys(process.env));
  const loaded = dotenv.config();
  stripIntroducedUnsafeKeys(loaded.parsed, preexisting);
}

loadProjectDotenv();

export const env = {
  apiBase: process.env.TNT_API_BASE ?? "",
  // A getter rather than a frozen string: the global directory is set by tests
  // and by embedding callers, and a home captured at import time silently
  // ignores every assignment made after that point.
  get continueHome(): string {
    return globalDir();
  },
};
