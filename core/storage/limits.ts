import fs from "fs";
import path from "path";

/**
 * Hard caps for the two directories that grow without a natural bound: the
 * code index and the disposable cache. Defaults are deliberately modest so a
 * long-lived install cannot fill a disk; both can be raised or lowered in
 * `<state>/settings.json`:
 *
 *   "storage": { "indexMaxBytes": 1073741824, "cacheMaxBytes": 536870912 }
 *
 * or through `TNT_INDEX_MAX_BYTES` / `TNT_CACHE_MAX_BYTES` for one process.
 */
export const DEFAULT_INDEX_MAX_BYTES = 512 * 1024 * 1024;
export const DEFAULT_CACHE_MAX_BYTES = 512 * 1024 * 1024;

export interface StorageLimits {
  indexMaxBytes: number;
  cacheMaxBytes: number;
}

export type StorageLimitSource = "env" | "settings" | "default";

export interface ResolvedStorageLimits {
  limits: StorageLimits;
  sources: { index: StorageLimitSource; cache: StorageLimitSource };
  errors: string[];
}

/**
 * A positive byte count from a number or a string such as "2gb"; shared so the
 * index cap and the storage cap read the same variable the same way.
 */
export function parseByteSize(value: unknown): number | undefined {
  if (typeof value === "number") {
    return Number.isFinite(value) && value > 0 ? Math.floor(value) : undefined;
  }
  if (typeof value === "string") {
    const trimmed = value.trim();
    if (!trimmed) return undefined;
    const match = /^(\d+(?:\.\d+)?)\s*(b|kib|kb|mib|mb|gib|gb)?$/i.exec(
      trimmed,
    );
    if (!match) return undefined;
    const amount = Number(match[1]);
    const unit = (match[2] ?? "b").toLowerCase();
    const factor =
      unit === "kib" || unit === "kb"
        ? 1024
        : unit === "mib" || unit === "mb"
          ? 1024 * 1024
          : unit === "gib" || unit === "gb"
            ? 1024 * 1024 * 1024
            : 1;
    const bytes = Math.floor(amount * factor);
    return Number.isFinite(bytes) && bytes > 0 ? bytes : undefined;
  }
  return undefined;
}

function readStorageSettings(root: string): {
  indexMaxBytes?: unknown;
  cacheMaxBytes?: unknown;
} {
  try {
    const parsed = JSON.parse(
      fs.readFileSync(path.join(root, "settings.json"), "utf8"),
    ) as Record<string, unknown>;
    if (!parsed || typeof parsed !== "object") return {};
    const nested = parsed.storage as Record<string, unknown> | undefined;
    return {
      indexMaxBytes:
        nested && typeof nested === "object"
          ? nested.indexMaxBytes
          : parsed["storage.indexMaxBytes"],
      cacheMaxBytes:
        nested && typeof nested === "object"
          ? nested.cacheMaxBytes
          : parsed["storage.cacheMaxBytes"],
    };
  } catch {
    return {};
  }
}

export function resolveStorageLimits(
  root: string,
  env: Record<string, string | undefined> = process.env,
): ResolvedStorageLimits {
  const errors: string[] = [];
  const settings = readStorageSettings(root);
  const resolveOne = (
    envName: string,
    settingValue: unknown,
    settingName: string,
    fallback: number,
  ): { bytes: number; source: StorageLimitSource } => {
    const envRaw = env[envName];
    if (envRaw !== undefined && envRaw.trim() !== "") {
      const bytes = parseByteSize(envRaw);
      if (bytes === undefined) {
        errors.push(
          `${envName}=${JSON.stringify(envRaw)} is not a positive byte size; using the configured default`,
        );
      } else {
        return { bytes, source: "env" };
      }
    }
    if (settingValue !== undefined) {
      const bytes = parseByteSize(settingValue);
      if (bytes === undefined) {
        errors.push(
          `storage.${settingName}=${JSON.stringify(settingValue)} is not a positive byte size; using the default`,
        );
      } else {
        return { bytes, source: "settings" };
      }
    }
    return { bytes: fallback, source: "default" };
  };

  const index = resolveOne(
    "TNT_INDEX_MAX_BYTES",
    settings.indexMaxBytes,
    "indexMaxBytes",
    DEFAULT_INDEX_MAX_BYTES,
  );
  const cache = resolveOne(
    "TNT_CACHE_MAX_BYTES",
    settings.cacheMaxBytes,
    "cacheMaxBytes",
    DEFAULT_CACHE_MAX_BYTES,
  );
  return {
    limits: { indexMaxBytes: index.bytes, cacheMaxBytes: cache.bytes },
    sources: { index: index.source, cache: cache.source },
    errors,
  };
}
