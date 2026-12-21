import fs from "fs";
import path from "path";

import YAML from "yaml";

import type { SettingsPermissions } from "../settings/schema";
import {
  readSettingsFileSafe,
  SettingsService,
  type SettingsLoadError,
} from "../settings/service";
import { writeFileAtomically } from "../util/atomicWrite";

import { withPermissionWriteLock } from "./permissionWriteLock";
import { parseToolPattern, ruleListsToPolicies } from "./rules";
import type { ToolPermissionPolicy } from "./types";

/**
 * The rule repository port: where permission rules live. The engine
 * loads layered policies through it and an "always" answer appends
 * through it, so CLI and GUI read and write the same settings layers
 * with the same precedence — an approval in the IDE is a rule the CLI
 * honors, and the other way round.
 */
export interface RuleRepository {
  /** Layered policies, highest precedence first; null when no rules. */
  loadPolicies(): ToolPermissionPolicy[] | null;
  /** Persist one allow rule to the user settings layer. */
  appendAllowRule(rule: string): Promise<void>;
  /** Fire when the permissions section changes on disk. */
  watch?(onChange: () => void): () => void;
}

export type PermissionWriteErrorReason =
  "malformedFile" | "permissionsNotObject" | "permissionsAllowNotArray";

export interface SettingsRuleRepositoryOptions {
  service: SettingsService;
  /** Directory holding the user settings layer (`~/.tnt`). */
  globalDir: string;
  logger?: {
    warn(message: string, meta?: unknown): void;
    info?(message: string, meta?: unknown): void;
    error?(message: string, meta?: unknown): void;
  };
  /** Called once when the legacy permissions.yaml fallback is read. */
  onLegacyYaml?: () => void;
  /**
   * Called once per distinct permission-affecting load error. `restrictive`
   * is true when a deny/ask rule (or the whole file) may have been lost and
   * the repository is failing closed. Defaults to logging and a warning.
   */
  onLoadError?: (error: SettingsLoadError, restrictive: boolean) => void;
  /** Localized message for a refused settings write; defaults to English. */
  formatWriteError?: (
    reason: PermissionWriteErrorReason,
    file: string,
  ) => string;
}

interface PermissionsYamlConfig {
  allow?: string[];
  ask?: string[];
  exclude?: string[];
}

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

function defaultWriteErrorMessage(
  reason: PermissionWriteErrorReason,
  file: string,
): string {
  if (reason === "malformedFile") {
    return `Refusing to overwrite malformed settings file: ${file}. Fix the JSON and retry; the original file was left unchanged.`;
  }
  if (reason === "permissionsNotObject") {
    return `Refusing to modify permissions in ${file}: it is not an object. Fix it by hand; the original file was left unchanged.`;
  }
  return `Refusing to modify permissions.allow in ${file}: it is not an array of strings. Fix it by hand; the original file was left unchanged.`;
}

/** deny is the compatibility name for what the policy layer calls exclude. */
export function settingsPermissionsToPolicies(
  permissions: SettingsPermissions,
  onSkip?: (pattern: string, error: unknown) => void,
): ToolPermissionPolicy[] {
  return ruleListsToPolicies(permissions, onSkip);
}

export class SettingsRuleRepository implements RuleRepository {
  private warnedLegacy = false;

  constructor(private readonly options: SettingsRuleRepositoryOptions) {}

  private get logger() {
    return (
      this.options.logger ?? {
        warn: (message: string, meta?: unknown) =>
          console.warn(message, meta ?? ""),
      }
    );
  }

  private skipLogger = (pattern: string, error: unknown): void => {
    this.logger.warn("Skipping an unreadable permission rule", {
      pattern,
      error: error instanceof Error ? error.message : String(error),
    });
  };

  private writeError(reason: PermissionWriteErrorReason, file: string): Error {
    const message = this.options.formatWriteError
      ? this.options.formatWriteError(reason, file)
      : defaultWriteErrorMessage(reason, file);
    return new Error(message);
  }

  loadPolicies(): ToolPermissionPolicy[] | null {
    // Highest precedence first: a project-local rule beats a project
    // rule, which beats a user rule for the same tool, while unmentioned
    // tools keep falling through to the lower layers. This is why the
    // repository reads layers instead of the merged union.
    const layered: ToolPermissionPolicy[] = [];
    let sawPermissionsSection = false;
    const { layers, errors } = this.options.service.load();
    for (const { settings } of [...layers].reverse()) {
      if (settings.permissions !== undefined) {
        sawPermissionsSection = true;
      }
      if (settings.permissions) {
        layered.push(
          ...settingsPermissionsToPolicies(
            settings.permissions,
            this.skipLogger,
          ),
        );
      }
    }

    // Load errors are never discarded (external audit I8): they are
    // reported, and when a restrictive rule may have been lost the
    // result fails closed — settings allow rules are dropped, surviving
    // deny/ask rules stay, and a trailing ask-everything policy beats the
    // default allows until the file is fixed. The legacy YAML fallback
    // is not consulted in that state, so stale allows cannot resurrect
    // underneath.
    const restrictiveErrors = errors.filter((error) =>
      isRestrictivePermissionError(error.key),
    );
    for (const error of errors) {
      if (error.key !== "" && !error.key.startsWith("permissions")) continue;
      const fingerprint = `${error.path}\0${error.key}\0${error.message}`;
      if (warnedPermissionLoadErrors.has(fingerprint)) continue;
      warnedPermissionLoadErrors.add(fingerprint);
      this.reportLoadError(error, isRestrictivePermissionError(error.key));
    }
    if (restrictiveErrors.length > 0) {
      return [
        ...layered.filter((policy) => policy.permission !== "allow"),
        { tool: "*", permission: "ask" },
      ];
    }
    if (layered.length > 0) return layered;
    // An explicit (possibly empty) permissions section clears the rules; it
    // must not silently fall back to a stale legacy permissions.yaml.
    if (sawPermissionsSection) return [];

    const legacy = this.loadLegacyYaml();
    if (!legacy) return null;
    if (!this.warnedLegacy) {
      this.warnedLegacy = true;
      this.options.onLegacyYaml?.();
    }
    return ruleListsToPolicies(legacy, this.skipLogger);
  }

  private reportLoadError(
    error: SettingsLoadError,
    restrictive: boolean,
  ): void {
    if (this.options.onLoadError) {
      this.options.onLoadError(error, restrictive);
      return;
    }
    if (this.options.logger?.error) {
      this.options.logger.error(
        "Invalid settings field affecting permissions",
        error,
      );
    } else {
      this.logger.warn("Invalid settings field affecting permissions", error);
    }
    console.warn(
      `Warning: ignoring invalid settings field ${error.key || "(file)"} in ${error.path}: ${error.message}` +
        (restrictive
          ? " Permission rules from settings are failing closed (ask) until this is fixed."
          : ""),
    );
  }

  /**
   * Append one allow rule to the user layer only. The merged settings
   * value must never be written back — that would copy project and
   * compatibility-layer rules into the user file. Read-modify-write runs under the
   * cross-process lock and writes atomically, preserving unknown keys.
   */
  async appendAllowRule(rule: string): Promise<void> {
    // Round-trip before writing: a rule the loader cannot read is not a
    // rule, and writing one breaks every later process that loads this
    // shared file.
    parseToolPattern(rule, "allow");
    const file = path.join(this.options.globalDir, "settings.json");
    await withPermissionWriteLock(`${file}.lock`, async () => {
      const parsed = readSettingsFileSafe(file);
      if (parsed === null && fs.existsSync(file)) {
        // Malformed settings.json (audit #16): an "always" append must
        // never reset the file to just the new rule, discarding every
        // other setting. Refuse and preserve the original bytes.
        throw this.writeError("malformedFile", file);
      }
      const settings = (parsed ?? {}) as Record<string, any>;
      if (
        settings.permissions !== undefined &&
        (typeof settings.permissions !== "object" ||
          settings.permissions === null ||
          Array.isArray(settings.permissions))
      ) {
        throw this.writeError("permissionsNotObject", file);
      }
      const rawAllow: unknown = settings.permissions?.allow;
      // external audit I8: an unreadable allow shape is refused rather
      // than silently reset to [] or coerced, so the shared file is
      // never rewritten with a guessed meaning.
      if (
        rawAllow !== undefined &&
        (!Array.isArray(rawAllow) ||
          rawAllow.some((entry) => typeof entry !== "string"))
      ) {
        throw this.writeError("permissionsAllowNotArray", file);
      }
      const allow: string[] = (rawAllow as string[] | undefined) ?? [];
      if (allow.includes(rule)) return;
      const next = {
        ...settings,
        permissions: {
          ...settings.permissions,
          allow: [...allow, rule],
        },
      };
      fs.mkdirSync(path.dirname(file), { recursive: true });
      writeFileAtomically(file, `${JSON.stringify(next, null, 2)}\n`);
      try {
        fs.chmodSync(file, 0o600);
      } catch {
        // Permissions are best-effort on filesystems without modes.
      }
      this.logger.info?.(`Added policy rule to settings.json: ${rule}`);
    });
    // Refresh the service cache so this process sees its own write.
    this.options.service.load();
  }

  watch(onChange: () => void): () => void {
    return this.options.service.watch((_settings, changedKeys) => {
      if (
        changedKeys.includes("permissions") ||
        changedKeys.includes("defaultMode")
      ) {
        onChange();
      }
    });
  }

  private loadLegacyYaml(): PermissionsYamlConfig | null {
    const filePath = path.join(this.options.globalDir, "permissions.yaml");
    try {
      if (!fs.existsSync(filePath)) return null;
      const parsed = YAML.parse(
        fs.readFileSync(filePath, "utf-8"),
      ) as PermissionsYamlConfig;
      if (!parsed || typeof parsed !== "object") return null;
      const validKeys = ["allow", "ask", "exclude"];
      const valid = Object.keys(parsed).every(
        (key) =>
          validKeys.includes(key) &&
          (!parsed[key as keyof PermissionsYamlConfig] ||
            Array.isArray(parsed[key as keyof PermissionsYamlConfig])),
      );
      return valid ? parsed : null;
    } catch (error) {
      this.logger.warn("Failed to load permissions YAML", {
        error: error instanceof Error ? error.message : String(error),
        path: filePath,
      });
      return null;
    }
  }
}
