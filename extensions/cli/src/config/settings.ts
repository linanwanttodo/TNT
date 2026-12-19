import fs from "fs";
import path from "path";

import {
  CACHE_RETENTION_ENV,
  CACHE_TTL_ENV,
  CACHE_TTL_MS_ENV,
  DEFAULT_CACHE_TTL_MS,
  parseCacheTtlMs,
  type CacheRetention,
} from "@tnt/openai-adapters/dist/apis/cachePolicy.js";
import {
  DEFAULT_CONTEXT_LENGTH,
  DEFAULT_OLLAMA_CONTEXT_LENGTH,
} from "core/llm/constants.js";
import { writeFileAtomically } from "core/util/atomicWrite.js";
import {
  resolveContextPolicy,
  type ContextPolicy,
} from "core/util/contextPolicy.js";

import { t } from "../i18n/index.js";
import {
  loadPermissionsYaml,
  parseToolPattern,
  yamlConfigToPolicies,
} from "../permissions/permissionsYamlLoader.js";
import { withPermissionWriteLock } from "../permissions/permissionWriteLock.js";
import type {
  PermissionPolicy,
  ToolPermissionPolicy,
} from "../permissions/types.js";
import { logger } from "../utils/logger.js";
import { setCompactionSettingsOverrides } from "../compaction/contextSettingsRegistry.js";
import { setModelCapabilityDefaults } from "../utils/tokenizer.js";

import { env } from "./env.js";
import {
  getEffectiveSettingsFilePaths,
  readSettingsFile,
} from "./settingsFiles.js";

export interface SettingsPermissions {
  allow?: string[];
  ask?: string[];
  deny?: string[];
}

/**
 * The user-owned settings file. Model definitions and the current model live in
 * config.yaml; this file deliberately has no model fields.
 */
/**
 * Context and prompt-cache tuning. Every field is optional; an unset
 * field keeps the product default, and an invalid value is dropped
 * rather than rejecting the whole settings file. Example:
 *
 * ```json
 * { "context": { "cacheTtlMs": 3600000, "compactRatio": 0.9 } }
 * ```
 */
export interface SettingsContext {
  /** `short` (provider minimum), `long` (provider maximum), or `none`. */
  cacheRetention?: CacheRetention;
  /**
   * Requested cache lifetime in milliseconds (default one hour),
   * matched to what each provider offers: five minutes where that is
   * all there is, one hour where offered, the largest step not
   * exceeding the request elsewhere.
   */
  cacheTtlMs?: number;
  /** The same lifetime as a duration string (`"5m"`, `"1h"`). */
  cacheTtl?: string;
  /** Compact once input reaches this fraction of the window (0-1). */
  compactRatio?: number;
  /** Fraction of the input capacity retained after a compaction (0-1). */
  retainRatio?: number;
  /** Absolute compaction threshold cap, in tokens. */
  compactCeilingTokens?: number;
  /** Absolute cap on the retained tail, in tokens. */
  retainCeilingTokens?: number;
  /** Alias for `retainCeilingTokens`. */
  keepRecentTokens?: number;
  /** Output tokens reserved when budgeting input. */
  reserveTokens?: number;
  /** Alias for `reserveTokens`. */
  reserveOutputTokens?: number;
  outputHeadroomTokens?: number;
  /** Window assumed for a model with no declared/configured window. */
  defaultContextLength?: number;
  /** Window assumed for an Ollama model with no probed window. */
  ollamaContextLength?: number;
  /**
   * Fraction of the compaction trigger at which a background summary is
   * prepared so the trigger itself does not block (default 0.7; 0 off).
   */
  prepareRatio?: number;
  /** Background summary timeout in milliseconds. */
  prepareTimeoutMs?: number;
}

export interface TntSettings {
  permissions?: SettingsPermissions;
  hooks?: Record<string, unknown>;
  env?: Record<string, string>;
  locale?: string;
  outputStyle?: string;
  defaultMode?: string;
  context?: SettingsContext;
}

const PERMISSION_LISTS = ["allow", "ask", "deny"] as const;

export function settingsPath(continueHome = env.continueHome): string {
  return path.resolve(path.join(continueHome, "settings.json"));
}

function isStringArray(value: unknown): value is string[] {
  return (
    Array.isArray(value) && value.every((item) => typeof item === "string")
  );
}

export function isValidSettings(value: unknown): value is TntSettings {
  if (!value || typeof value !== "object" || Array.isArray(value)) return false;
  const settings = value as Record<string, unknown>;

  if (settings.permissions !== undefined) {
    if (
      !settings.permissions ||
      typeof settings.permissions !== "object" ||
      Array.isArray(settings.permissions)
    ) {
      return false;
    }
    const permissions = settings.permissions as Record<string, unknown>;
    if (
      Object.keys(permissions).some(
        (key) => !PERMISSION_LISTS.includes(key as never),
      )
    ) {
      return false;
    }
    if (
      PERMISSION_LISTS.some(
        (key) =>
          permissions[key] !== undefined && !isStringArray(permissions[key]),
      )
    ) {
      return false;
    }
  }

  if (settings.hooks !== undefined && typeof settings.hooks !== "object") {
    return false;
  }
  if (settings.env !== undefined) {
    if (
      !settings.env ||
      typeof settings.env !== "object" ||
      Array.isArray(settings.env)
    ) {
      return false;
    }
    if (
      Object.values(settings.env as Record<string, unknown>).some(
        (value) => typeof value !== "string",
      )
    ) {
      return false;
    }
  }
  for (const key of ["locale", "outputStyle", "defaultMode"] as const) {
    if (settings[key] !== undefined && typeof settings[key] !== "string") {
      return false;
    }
  }
  if (
    settings.context !== undefined &&
    (!settings.context ||
      typeof settings.context !== "object" ||
      Array.isArray(settings.context))
  ) {
    return false;
  }

  return true;
}

const CONTEXT_NUMBER_FIELDS = [
  "cacheTtlMs",
  "compactRatio",
  "retainRatio",
  "compactCeilingTokens",
  "retainCeilingTokens",
  "keepRecentTokens",
  "reserveTokens",
  "reserveOutputTokens",
  "outputHeadroomTokens",
  "defaultContextLength",
  "ollamaContextLength",
  "prepareRatio",
  "prepareTimeoutMs",
] as const;

/**
 * Keeps the context fields this build understands, with values that can
 * produce a budget. A foreign or mistyped field is dropped on its own;
 * it never costs the rest of the file.
 */
function sanitizeContextSettings(
  value: unknown,
  file: string,
): SettingsContext | undefined {
  if (!value || typeof value !== "object" || Array.isArray(value)) {
    return undefined;
  }
  const record = value as Record<string, unknown>;
  const context: SettingsContext = {};
  const dropped: string[] = [];

  if (record.cacheRetention !== undefined) {
    if (
      record.cacheRetention === "short" ||
      record.cacheRetention === "long" ||
      record.cacheRetention === "none"
    ) {
      context.cacheRetention = record.cacheRetention;
    } else {
      dropped.push("cacheRetention");
    }
  }
  if (record.cacheTtl !== undefined) {
    if (
      typeof record.cacheTtl === "string" &&
      parseCacheTtlMs(record.cacheTtl) !== undefined
    ) {
      context.cacheTtl = record.cacheTtl;
    } else {
      dropped.push("cacheTtl");
    }
  }
  for (const field of CONTEXT_NUMBER_FIELDS) {
    const fieldValue = record[field];
    if (fieldValue === undefined) continue;
    if (typeof fieldValue === "number" && Number.isFinite(fieldValue)) {
      context[field] = fieldValue;
    } else {
      dropped.push(field);
    }
  }
  const known = new Set<string>([
    "cacheRetention",
    "cacheTtl",
    ...CONTEXT_NUMBER_FIELDS,
  ]);
  for (const key of Object.keys(record)) {
    if (!known.has(key)) dropped.push(key);
  }
  if (dropped.length > 0) {
    logger.debug("Ignoring unknown or invalid context settings", {
      path: file,
      keys: dropped,
    });
  }
  return Object.keys(context).length > 0 ? context : undefined;
}

/**
 * Model definitions and the current model live in config.yaml. A settings file
 * that carries them has those two keys dropped; the rest of the file still
 * applies. This is the normal shape of a Claude-compatible settings file, so
 * the drop is a debug note rather than a warning that reads as a failure.
 *
 * The same applies to permission keys TNT does not own (Claude writes
 * `defaultMode` and `additionalDirectories` under `permissions`). They are
 * dropped from the projection, not treated as a malformed file: rejecting the
 * file would discard the allow/ask/deny lists it does understand.
 */
function sanitizeSettings(parsed: unknown, file: string): TntSettings | null {
  if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) {
    return null;
  }
  const copy = { ...(parsed as Record<string, unknown>) };
  if ("model" in copy || "models" in copy) {
    delete copy.model;
    delete copy.models;
    logger.debug("Ignoring model fields in settings.json", { path: file });
  }
  const permissions = copy.permissions;
  if (
    permissions &&
    typeof permissions === "object" &&
    !Array.isArray(permissions)
  ) {
    const record = permissions as Record<string, unknown>;
    const foreign = Object.keys(record).filter(
      (key) => !PERMISSION_LISTS.includes(key as never),
    );
    if (foreign.length > 0) {
      const kept: Record<string, unknown> = {};
      for (const key of PERMISSION_LISTS) {
        if (record[key] !== undefined) kept[key] = record[key];
      }
      copy.permissions = kept;
      logger.debug("Ignoring foreign permission keys in settings.json", {
        path: file,
        keys: foreign,
      });
    }
  }
  if (copy.context !== undefined) {
    const context = sanitizeContextSettings(copy.context, file);
    if (context) {
      copy.context = context;
    } else {
      delete copy.context;
    }
  }
  if (!isValidSettings(copy)) {
    logger.warn("Invalid settings.json structure", { path: file });
    return null;
  }
  return copy as TntSettings;
}

/**
 * Reads every settings file in precedence order (user, project, project-local,
 * including the read-only .claude variants) and merges top-level keys, later
 * files winning. Permissions keep their per-tool layering through
 * loadPermissionPoliciesFromSettings.
 */
export function loadSettings(cwd = process.cwd()): TntSettings {
  let merged: TntSettings = {};
  for (const file of getEffectiveSettingsFilePaths(cwd)) {
    const parsed = readSettingsFile(file);
    if (!parsed) continue;
    const settings = sanitizeSettings(parsed, file);
    if (settings) {
      merged = {
        ...merged,
        ...settings,
        // Context fields layer field-by-field: a project file that only
        // tunes the cache TTL keeps the user's compaction thresholds.
        ...(merged.context || settings.context
          ? { context: { ...merged.context, ...settings.context } }
          : {}),
      };
    }
  }
  // The adapters read the cache request from the environment; settings
  // are bridged there so every provider path sees the same request.
  applyContextSettingsToEnv(merged);
  cachedEffectiveContextSettings = resolveContextSettings(merged);
  setModelCapabilityDefaults({
    defaultContextLength: cachedEffectiveContextSettings.defaultContextLength,
    ollamaContextLength: cachedEffectiveContextSettings.ollamaContextLength,
  });
  const effective = cachedEffectiveContextSettings;
  setCompactionSettingsOverrides({
    reserveTokens: effective.reserveTokens,
    compactRatio: effective.compactRatioExplicit
      ? effective.compactRatio
      : undefined,
    retainRatio: effective.retainRatioExplicit
      ? effective.retainRatio
      : undefined,
    keepRecentTokens: effective.keepRecentExplicit
      ? effective.keepRecentTokens
      : undefined,
    compactCeilingTokens: effective.compactCeilingTokens,
    retainCeilingTokens: effective.keepRecentExplicit
      ? undefined
      : effective.retainCeilingTokens,
    prepareRatio: effective.prepareRatio,
    prepareTimeoutMs: effective.prepareTimeoutMs,
  });
  return merged;
}

let cachedEffectiveContextSettings: EffectiveContextSettings | undefined;

/**
 * The effective context settings for hot paths (tokenizer, compaction)
 * that cannot thread settings through every call. Loaded once from the
 * settings files, refreshed whenever `loadSettings` runs.
 */
export function getEffectiveContextSettings(): EffectiveContextSettings {
  if (!cachedEffectiveContextSettings) {
    try {
      loadSettings();
    } catch {
      cachedEffectiveContextSettings = resolveContextSettings({});
    }
  }
  return cachedEffectiveContextSettings!;
}

/** deny is Claude's name for what the policy layer calls exclude. */
export function settingsPermissionsToPolicies(
  permissions: SettingsPermissions,
): ToolPermissionPolicy[] {
  const policies: ToolPermissionPolicy[] = [];
  // A settings file is shared by every TNT process on the machine, so one
  // unparseable rule must not cost the rest of the list: the session would
  // lose the user's approvals, and before this guard it failed to start at
  // all. The bad entry is named in the log and skipped.
  const add = (
    patterns: string[] | undefined,
    permission: PermissionPolicy,
  ) => {
    for (const pattern of patterns ?? []) {
      try {
        policies.push(parseToolPattern(pattern, permission));
      } catch (error) {
        logger.warn("Skipping an unreadable permission rule", {
          pattern,
          permission,
          error: error instanceof Error ? error.message : String(error),
        });
      }
    }
  };
  add(permissions.deny, "exclude");
  add(permissions.ask, "ask");
  add(permissions.allow, "allow");
  return policies;
}

let warnedLegacyPermissions = false;

/**
 * The permissions layer seen by the resolver. settings.json wins; when it has
 * no permissions section, permissions.yaml is read once with a deprecation
 * warning and never written again.
 */
export function loadPermissionPoliciesFromSettings(
  cwd = process.cwd(),
): ToolPermissionPolicy[] | null {
  // Highest precedence first: a project-local rule beats a project rule, which
  // beats a user rule for the same tool, while unmentioned tools keep falling
  // through to the lower layers.
  const layered: ToolPermissionPolicy[] = [];
  for (const file of getEffectiveSettingsFilePaths(cwd).reverse()) {
    const parsed = readSettingsFile(file);
    if (!parsed) continue;
    const settings = sanitizeSettings(parsed, file);
    if (settings?.permissions) {
      layered.push(...settingsPermissionsToPolicies(settings.permissions));
    }
  }
  if (layered.length > 0) return layered;

  const legacy = loadPermissionsYaml();
  if (!legacy) return null;

  if (!warnedLegacyPermissions) {
    warnedLegacyPermissions = true;
    console.warn(t("settings.legacyPermissions"));
  }
  return yamlConfigToPolicies(legacy);
}

/**
 * Appends a rule to the user's settings.json permissions.allow. The
 * read-modify-write runs under the same lock the old YAML writer used, and the
 * write is atomic.
 */
export async function addSettingsPolicyRule(rule: string): Promise<void> {
  // Round-trip before writing. A rule the loader cannot read is not a rule,
  // and the version that wrote one anyway broke every later process that
  // loaded this shared file.
  parseToolPattern(rule, "allow");
  const file = settingsPath();
  await withPermissionWriteLock(`${file}.lock`, async () => {
    const settings = readSettingsFile(file)
      ? (JSON.parse(fs.readFileSync(file, "utf-8")) as TntSettings)
      : {};
    const allow = settings.permissions?.allow ?? [];
    if (allow.includes(rule)) return;

    const next: TntSettings = {
      ...settings,
      permissions: {
        ...settings.permissions,
        allow: [...allow, rule],
      },
    };
    writeFileAtomically(file, `${JSON.stringify(next, null, 2)}\n`);
    logger.info(`Added policy rule to settings.json: ${rule}`);
  });
}

export interface EffectiveContextSettings {
  cacheRetention: CacheRetention;
  /** The requested cache lifetime; one hour unless configured. */
  cacheTtlMs: number;
  /**
   * Whether a TTL was configured (settings or environment). When only
   * `cacheRetention: "long"` is configured, adapters take each
   * provider's maximum step instead of clamping to `cacheTtlMs`.
   */
  cacheTtlExplicit: boolean;
  compactRatio: number;
  retainRatio: number;
  /** Whether the ratio/ceiling came from settings or env, vs the default. */
  compactRatioExplicit: boolean;
  retainRatioExplicit: boolean;
  keepRecentExplicit: boolean;
  compactCeilingTokens?: number;
  retainCeilingTokens?: number;
  /** How much recent tail a compaction keeps, in tokens. */
  keepRecentTokens?: number;
  /** Configured output reserve; unset means derive it from the model. */
  reserveTokens?: number;
  outputHeadroomTokens: number;
  defaultContextLength: number;
  ollamaContextLength: number;
  prepareRatio?: number;
  prepareTimeoutMs?: number;
  /** Ready to hand to `calculateContextBudget`. */
  contextPolicy: ContextPolicy;
}

function envNumber(
  environ: Record<string, string | undefined>,
  name: string,
): number | undefined {
  const raw = environ[name];
  if (raw === undefined || raw.trim() === "") return undefined;
  const parsed = Number(raw);
  return Number.isFinite(parsed) && parsed > 0 ? parsed : undefined;
}

function positive(value: number | undefined): number | undefined {
  return value !== undefined && Number.isFinite(value) && value > 0
    ? Math.floor(value)
    : undefined;
}

/**
 * The effective context/cache configuration: environment overrides
 * settings, settings override the product defaults (one-hour cache,
 * compact at 90% of the window, 200k unknown-model window, 8k Ollama
 * floor). Stream and compaction wiring should read thresholds from
 * here - `contextPolicy` for `calculateContextBudget`,
 * `defaultContextLength`/`ollamaContextLength` as the defaults argument
 * of `getModelContextLimit`/`getModelMaxTokens`, and `reserveTokens`
 * (when set) in place of the model's full output cap as the budget
 * reserve.
 */
export function resolveContextSettings(
  settings: TntSettings = {},
  environ: Record<string, string | undefined> = process.env,
): EffectiveContextSettings {
  const context = settings.context ?? {};

  const envRetention = (environ[CACHE_RETENTION_ENV] ?? "")
    .trim()
    .toLowerCase();
  const cacheRetention: CacheRetention =
    envRetention === "short" ||
    envRetention === "long" ||
    envRetention === "none"
      ? envRetention
      : (context.cacheRetention ?? "long");

  const envTtl =
    parseCacheTtlMs(environ[CACHE_TTL_MS_ENV]) ??
    parseCacheTtlMs(environ[CACHE_TTL_ENV]);
  const settingsTtl =
    parseCacheTtlMs(context.cacheTtlMs) ?? parseCacheTtlMs(context.cacheTtl);
  const cacheTtlMs = envTtl ?? settingsTtl ?? DEFAULT_CACHE_TTL_MS;

  const contextPolicy = resolveContextPolicy({
    compactRatio: context.compactRatio,
    retainRatio: context.retainRatio,
    outputHeadroomTokens: context.outputHeadroomTokens,
    compactCeilingTokens:
      envNumber(environ, "TNT_COMPACT_CEILING") ?? context.compactCeilingTokens,
    retainCeilingTokens:
      envNumber(environ, "TNT_COMPACT_RETAIN") ?? context.retainCeilingTokens,
    keepRecentTokens: context.keepRecentTokens,
  });

  return {
    cacheRetention,
    cacheTtlMs,
    cacheTtlExplicit: envTtl !== undefined || settingsTtl !== undefined,
    compactRatio: contextPolicy.compactRatio,
    retainRatio: contextPolicy.retainRatio,
    compactRatioExplicit: context.compactRatio !== undefined,
    retainRatioExplicit: context.retainRatio !== undefined,
    keepRecentExplicit: context.keepRecentTokens !== undefined,
    compactCeilingTokens: contextPolicy.compactCeilingTokens,
    retainCeilingTokens: contextPolicy.retainCeilingTokens,
    keepRecentTokens: contextPolicy.retainCeilingTokens,
    reserveTokens:
      positive(context.reserveTokens) ?? positive(context.reserveOutputTokens),
    outputHeadroomTokens: contextPolicy.outputHeadroomTokens,
    defaultContextLength:
      positive(context.defaultContextLength) ?? DEFAULT_CONTEXT_LENGTH,
    ollamaContextLength:
      positive(context.ollamaContextLength) ?? DEFAULT_OLLAMA_CONTEXT_LENGTH,
    prepareRatio:
      context.prepareRatio !== undefined &&
      Number.isFinite(context.prepareRatio) &&
      context.prepareRatio >= 0 &&
      context.prepareRatio < 1
        ? context.prepareRatio
        : undefined,
    prepareTimeoutMs: positive(context.prepareTimeoutMs),
    contextPolicy,
  };
}

/**
 * Values this module last wrote into the environment, so a later
 * settings load can replace its own bridge without ever overwriting a
 * value the user set in the real environment (which always wins).
 */
const appliedEnvValues = new Map<string, string>();

/**
 * Bridges the settings cache request into the environment the provider
 * adapters read. Only fields actually present in settings are bridged;
 * with no cache settings the adapters apply their own one-hour default.
 */
export function applyContextSettingsToEnv(
  settings: TntSettings,
  environ: Record<string, string | undefined> = process.env,
): void {
  const context = settings.context ?? {};
  const ttlMs =
    parseCacheTtlMs(context.cacheTtlMs) ?? parseCacheTtlMs(context.cacheTtl);
  const desired: Record<string, string | undefined> = {
    [CACHE_RETENTION_ENV]: context.cacheRetention,
    [CACHE_TTL_MS_ENV]: ttlMs === undefined ? undefined : String(ttlMs),
  };
  for (const [name, value] of Object.entries(desired)) {
    const current = environ[name];
    const ours = appliedEnvValues.get(name);
    if (current !== undefined && current !== ours) {
      continue; // set by the user; the environment wins
    }
    if (value === undefined) {
      delete environ[name];
      appliedEnvValues.delete(name);
    } else {
      environ[name] = value;
      appliedEnvValues.set(name, value);
    }
  }
}
