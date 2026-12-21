import fs from "fs";
import path from "path";

import {
  CACHE_RETENTION_ENV,
  CACHE_TTL_ENV,
  CACHE_TTL_MS_ENV,
  DEFAULT_CACHE_TTL_MS,
  parseCacheTtlMs,
  type CacheRetention,
} from "@tnt/openai-adapters";
import {
  DEFAULT_CONTEXT_LENGTH,
  DEFAULT_OLLAMA_CONTEXT_LENGTH,
} from "core/llm/constants.js";
import { migrateUnifiedSettings } from "core/settings/migration.js";
import type {
  SettingsContext,
  SettingsModel,
  SettingsPermissions,
  TntSettings,
} from "core/settings/schema.js";
import { validateSettingsLayer } from "core/settings/schema.js";
import { applySettingsEnv } from "core/settings/secrets.js";
import { SettingsService } from "core/settings/service.js";
import { writeFileAtomically } from "core/util/atomicWrite.js";
import {
  resolveContextPolicy,
  type ContextPolicy,
} from "core/util/contextPolicy.js";
import YAML from "yaml";

import { setCompactionSettingsOverrides } from "../compaction/contextSettingsRegistry.js";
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
import { setModelCapabilityDefaults } from "../utils/tokenizer.js";

import { env } from "./env.js";
import { readSettingsFile } from "./settingsFiles.js";
import { isProjectTrusted } from "./trust.js";

export type {
  SettingsContext,
  SettingsModel,
  SettingsPermissions,
  TntSettings,
};

export function settingsPath(continueHome = env.continueHome): string {
  return path.resolve(path.join(continueHome, "settings.json"));
}

export function isValidSettings(value: unknown): value is TntSettings {
  if (!value || typeof value !== "object" || Array.isArray(value)) return false;
  return validateSettingsLayer(value, "user").errors.length === 0;
}

function settingsService(cwd: string): SettingsService {
  return new SettingsService({
    globalDir: env.continueHome,
    cwd,
    isProjectTrusted,
  });
}

let migrationAttempted = false;

/**
 * One-time unified-settings migration, run before the first settings load
 * of the process. The migration itself is marker-guarded and idempotent;
 * a failure leaves the legacy files in charge and is only a warning here,
 * because a settings migration must never stop the CLI from starting.
 * `TNT_DISABLE_SETTINGS_MIGRATION=1` opts out.
 */
function migrateOnce(cwd: string): void {
  if (migrationAttempted) return;
  migrationAttempted = true;
  if (process.env.TNT_DISABLE_SETTINGS_MIGRATION === "1") return;
  try {
    const report = migrateUnifiedSettings({
      globalDir: env.continueHome,
      cwd,
    });
    if (report.status === "migrated") {
      logger.info("Migrated legacy configuration into settings.json", {
        migratedKeys: report.migratedKeys,
        dropped: report.dropped,
        backupDir: report.backupDir,
      });
      for (const warning of report.warnings) console.warn(warning);
    } else if (report.status === "failed") {
      logger.warn("Unified settings migration failed; legacy files kept", {
        error: report.error,
      });
    }
  } catch (error) {
    logger.warn("Unified settings migration failed; legacy files kept", {
      error,
    });
  }
}

interface LegacyModels {
  models?: SettingsModel[];
  model?: string;
  providers?: Record<string, unknown>;
}

let legacyCache: { path: string; mtimeMs: number; value: LegacyModels } | null =
  null;

/**
 * Dual-read fallback for the compatibility window: model definitions that
 * still live only in config.yaml join the merged view underneath settings,
 * so `loadSettings().models`/`model` is the one exit both surfaces read
 * for names/selection. The CLI runtime model table additionally merges
 * settings models in the config loader (settingsModels.ts), so a
 * settings-only model can be selected and run in the CLI. Settings
 * entries win by name; the legacy file is never written here.
 */
function legacyModels(): LegacyModels {
  const file = path.join(env.continueHome, "config.yaml");
  try {
    const stat = fs.statSync(file);
    if (
      legacyCache &&
      legacyCache.path === file &&
      legacyCache.mtimeMs === stat.mtimeMs
    ) {
      return legacyCache.value;
    }
    const parsed: unknown = YAML.parse(fs.readFileSync(file, "utf-8"));
    const record =
      parsed && typeof parsed === "object" && !Array.isArray(parsed)
        ? (parsed as Record<string, unknown>)
        : {};
    const value: LegacyModels = {
      models: Array.isArray(record.models)
        ? (record.models.filter(
            (model): model is SettingsModel =>
              !!model &&
              typeof model === "object" &&
              typeof (model as SettingsModel).name === "string",
          ) as SettingsModel[])
        : undefined,
      model:
        typeof record.model === "string" && record.model.trim()
          ? record.model.trim()
          : undefined,
      providers:
        record.providers &&
        typeof record.providers === "object" &&
        !Array.isArray(record.providers)
          ? (record.providers as Record<string, unknown>)
          : undefined,
    };
    legacyCache = { path: file, mtimeMs: stat.mtimeMs, value };
    return value;
  } catch {
    return {};
  }
}

/**
 * The merged settings across every effective layer (user, project,
 * project-local, including the read-only .claude variants), read through
 * core's settings service: one schema, one merge, trust-gated project
 * layers, per-field degradation instead of whole-file rejection.
 *
 * `env` is applied to this process (without overriding values the shell
 * already exported) so tool subprocesses and provider requests inherit it
 * — the consumer the field always lacked.
 */
export function loadSettings(cwd = process.cwd()): TntSettings {
  migrateOnce(cwd);
  const { settings, errors } = settingsService(cwd).load();
  for (const error of errors) {
    logger.warn("Ignoring invalid settings field", error);
  }

  const legacy = legacyModels();
  const merged: TntSettings = { ...settings };
  if (legacy.models?.length) {
    const byName = new Map<string, SettingsModel>();
    for (const model of legacy.models) byName.set(model.name, model);
    for (const model of merged.models ?? []) byName.set(model.name, model);
    merged.models = [...byName.values()];
  }
  if (!merged.model && legacy.model) merged.model = legacy.model;
  if (!merged.providers && legacy.providers) {
    merged.providers = legacy.providers as TntSettings["providers"];
  }

  applySettingsEnv(merged.env, process.env);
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
const warnedPermissionLoadErrors = new Set<string>();

/**
 * Load errors that can silently weaken a restriction: a whole file that
 * did not parse, a `permissions` section that was dropped, or a dropped
 * deny/ask entry. A dropped allow entry is fail-safe and only warned.
 */
function isRestrictivePermissionError(key: string): boolean {
  return (
    key === "" ||
    key === "permissions" ||
    key === "permissions.deny" ||
    key.startsWith("permissions.deny[") ||
    key === "permissions.ask" ||
    key.startsWith("permissions.ask[")
  );
}

/**
 * The permissions layer seen by the resolver. settings.json wins; when it has
 * no permissions section, permissions.yaml is read once with a deprecation
 * warning and never written again.
 *
 * Load errors are never discarded (external audit I8): they are logged,
 * and when a restrictive rule may have been lost the result fails
 * closed — settings allow rules are dropped, surviving deny/ask rules
 * stay, and a trailing ask-everything policy beats the default allows
 * until the file is fixed. The legacy YAML fallback is not consulted
 * in that state, so stale allows cannot resurrect underneath.
 */
export function loadPermissionPoliciesFromSettings(
  cwd = process.cwd(),
): ToolPermissionPolicy[] | null {
  migrateOnce(cwd);
  // Highest precedence first: a project-local rule beats a project rule, which
  // beats a user rule for the same tool, while unmentioned tools keep falling
  // through to the lower layers.
  const layered: ToolPermissionPolicy[] = [];
  const { layers, errors } = settingsService(cwd).load();
  for (const { settings } of [...layers].reverse()) {
    if (settings.permissions) {
      layered.push(...settingsPermissionsToPolicies(settings.permissions));
    }
  }
  const restrictiveErrors = errors.filter((error) =>
    isRestrictivePermissionError(error.key),
  );
  for (const error of errors) {
    if (error.key !== "" && !error.key.startsWith("permissions")) continue;
    const fingerprint = `${error.path}\0${error.key}\0${error.message}`;
    if (warnedPermissionLoadErrors.has(fingerprint)) continue;
    warnedPermissionLoadErrors.add(fingerprint);
    logger.error("Invalid settings field affecting permissions", error);
    let warning = t("settings.invalidFieldWarning", {
      key: error.key || "(file)",
      path: error.path,
      message: error.message,
    });
    if (isRestrictivePermissionError(error.key)) {
      warning += t("settings.restrictivePermissionClosed");
    }
    console.warn(warning);
  }
  if (restrictiveErrors.length > 0) {
    return [
      ...layered.filter((policy) => policy.permission !== "allow"),
      { tool: "*", permission: "ask" },
    ];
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
    // A malformed existing file is preserved, never overwritten from an
    // empty base (external audit I8): the user's deny rules and model
    // keys live in there even when the JSON does not parse.
    let settings: TntSettings = {};
    if (fs.existsSync(file)) {
      const parsed = readSettingsFile(file);
      if (parsed === null) {
        throw new Error(t("settings.malformedFileRefuse", { path: file }));
      }
      settings = parsed as TntSettings;
    }
    if (
      settings.permissions !== undefined &&
      (typeof settings.permissions !== "object" ||
        settings.permissions === null ||
        Array.isArray(settings.permissions))
    ) {
      throw new Error(t("settings.permissionsNotObject", { path: file }));
    }
    const rawAllow: unknown = settings.permissions?.allow;
    if (
      rawAllow !== undefined &&
      (!Array.isArray(rawAllow) ||
        rawAllow.some((entry) => typeof entry !== "string"))
    ) {
      throw new Error(t("settings.permissionsAllowNotArray", { path: file }));
    }
    const allow = (rawAllow as string[] | undefined) ?? [];
    if (allow.includes(rule)) return;

    const next: TntSettings = {
      ...settings,
      permissions: {
        ...settings.permissions,
        allow: [...allow, rule],
      },
    };
    fs.mkdirSync(path.dirname(file), { recursive: true });
    writeFileAtomically(file, `${JSON.stringify(next, null, 2)}\n`);
    logger.info(`Added policy rule to settings.json: ${rule}`);
  });
}

/** Merged settings plus per-key winning source, for /config browsing. */
export function loadSettingsWithSources(cwd = process.cwd()) {
  migrateOnce(cwd);
  const loaded = settingsService(cwd).load();
  return {
    settings: loaded.settings as Record<string, unknown>,
    sources: loaded.sources,
    layers: loaded.layerInfos,
  };
}

/** Write one setting to a layer through the core settings service. */
export function writeSettingValue(
  key: string,
  value: unknown,
  layer: "user" | "project" | "local" = "user",
  cwd = process.cwd(),
): void {
  migrateOnce(cwd);
  settingsService(cwd).writeValue(key, value, { layer });
}
