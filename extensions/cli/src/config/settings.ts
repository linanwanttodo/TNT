import fs from "fs";
import path from "path";

import {
  SettingsRuleRepository,
  settingsPermissionsToPolicies as coreSettingsPermissionsToPolicies,
} from "core/permissions/settingsRules.js";
import type { ToolPermissionPolicy } from "core/permissions/types.js";
import { migrateUnifiedSettings } from "core/settings/migration.js";
import type {
  SettingsModel,
  SettingsPermissions,
  TntSettings,
} from "core/settings/schema.js";
import { validateSettingsLayer } from "core/settings/schema.js";
import { applySettingsEnv } from "core/settings/secrets.js";
import { SettingsService } from "core/settings/service.js";
import YAML from "yaml";

import { t } from "../i18n/index.js";
import { logger } from "../utils/logger.js";

import { env } from "./env.js";
import { isProjectTrusted } from "./trust.js";

export type { SettingsModel, SettingsPermissions, TntSettings };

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
  return merged;
}

/** deny is Claude's name for what the policy layer calls exclude. */
export function settingsPermissionsToPolicies(
  permissions: SettingsPermissions,
): ToolPermissionPolicy[] {
  return coreSettingsPermissionsToPolicies(permissions, (pattern, error) => {
    logger.warn("Skipping an unreadable permission rule", {
      pattern,
      error: error instanceof Error ? error.message : String(error),
    });
  });
}

/**
 * The rule repository both surfaces share: layered settings rules with
 * the legacy permissions.yaml fallback, appends to the user layer, and
 * fail-closed handling of settings load errors.
 */
export function permissionRuleRepository(
  cwd = process.cwd(),
): SettingsRuleRepository {
  migrateOnce(cwd);
  return new SettingsRuleRepository({
    service: settingsService(cwd),
    globalDir: env.continueHome,
    logger,
    onLegacyYaml: () => console.warn(t("settings.legacyPermissions")),
    onLoadError: (error, restrictive) => {
      logger.error("Invalid settings field affecting permissions", error);
      let warning = t("settings.invalidFieldWarning", {
        key: error.key || "(file)",
        path: error.path,
        message: error.message,
      });
      if (restrictive) {
        warning += t("settings.restrictivePermissionClosed");
      }
      console.warn(warning);
    },
    formatWriteError: (reason, file) => {
      if (reason === "malformedFile") {
        return t("settings.malformedFileRefuse", { path: file });
      }
      if (reason === "permissionsNotObject") {
        return t("settings.permissionsNotObject", { path: file });
      }
      return t("settings.permissionsAllowNotArray", { path: file });
    },
  });
}

/**
 * The permissions layer seen by the resolver. settings.json wins; when it
 * has no permissions section, permissions.yaml is read once with a
 * deprecation warning and never written again.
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
  return permissionRuleRepository(cwd).loadPolicies();
}

/**
 * Appends a rule to the user's settings.json permissions.allow, under
 * the cross-process lock with an atomic write (core repository).
 */
export async function addSettingsPolicyRule(rule: string): Promise<void> {
  await permissionRuleRepository().appendAllowRule(rule);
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
