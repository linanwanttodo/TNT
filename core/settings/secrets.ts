import type { ApiKeyValue } from "./schema";

/**
 * Secret reference resolution (design §2.4). Leaf module: environment and
 * secret-store access arrive through ports, never Node globals.
 */

export interface SecretStorePort {
  get(name: string): Promise<string | undefined> | string | undefined;
}

/** Parse .env text: KEY=value lines, optional `export`, quotes, comments. */
export function parseDotEnv(text: string): Record<string, string> {
  const out: Record<string, string> = {};
  for (const rawLine of text.split(/\r?\n/)) {
    const line = rawLine.trim();
    if (!line || line.startsWith("#")) continue;
    const withoutExport = line.startsWith("export ")
      ? line.slice("export ".length).trimStart()
      : line;
    const eq = withoutExport.indexOf("=");
    if (eq <= 0) continue;
    const key = withoutExport.slice(0, eq).trim();
    if (!/^[A-Za-z_][A-Za-z0-9_]*$/.test(key)) continue;
    let value = withoutExport.slice(eq + 1).trim();
    if (
      (value.startsWith('"') && value.endsWith('"') && value.length >= 2) ||
      (value.startsWith("'") && value.endsWith("'") && value.length >= 2)
    ) {
      value = value.slice(1, -1);
    } else {
      // Unquoted values: strip a trailing comment.
      const comment = value.indexOf(" #");
      if (comment >= 0) value = value.slice(0, comment).trimEnd();
    }
    out[key] = value;
  }
  return out;
}

function isEnvRef(value: ApiKeyValue): value is { $env: string } {
  return (
    typeof value === "object" &&
    "$env" in value &&
    typeof value.$env === "string"
  );
}

function isSecretRef(value: ApiKeyValue): value is { $secret: string } {
  return (
    typeof value === "object" &&
    "$secret" in value &&
    typeof value.$secret === "string"
  );
}

/**
 * Resolve an apiKey value: plaintext passes through, $env reads the env
 * port, $secret reads the secret-store port. Empty/missing -> undefined.
 */
export async function resolveApiKeyValue(
  value: ApiKeyValue | undefined,
  ports: {
    env?: Record<string, string | undefined>;
    secretStore?: SecretStorePort;
  },
): Promise<string | undefined> {
  if (value === undefined) return undefined;
  if (typeof value === "string") return value || undefined;
  if (isEnvRef(value)) return ports.env?.[value.$env] || undefined;
  if (isSecretRef(value)) {
    if (!ports.secretStore) return undefined;
    return (await ports.secretStore.get(value.$secret)) || undefined;
  }
  return undefined;
}

/** Synchronous variant; $secret is unavailable sync and yields undefined. */
export function resolveApiKeyValueSync(
  value: ApiKeyValue | undefined,
  env: Record<string, string | undefined>,
): string | undefined {
  if (value === undefined) return undefined;
  if (typeof value === "string") return value || undefined;
  if (isEnvRef(value)) return env[value.$env] || undefined;
  return undefined;
}

/**
 * Inject settings `env` into a target environment without overwriting
 * values that are already set (process env stays authoritative).
 * Returns the keys actually injected.
 */
export function applySettingsEnv(
  env: Record<string, string> | undefined,
  target: Record<string, string | undefined>,
): string[] {
  const injected: string[] = [];
  if (!env) return injected;
  for (const [key, value] of Object.entries(env)) {
    if (target[key] !== undefined) continue;
    target[key] = value;
    injected.push(key);
  }
  return injected;
}
