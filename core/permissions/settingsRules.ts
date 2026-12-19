import fs from "fs";
import path from "path";

import YAML from "yaml";

import type { SettingsPermissions } from "../settings/schema";
import { readSettingsFileSafe, SettingsService } from "../settings/service";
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

export interface SettingsRuleRepositoryOptions {
  service: SettingsService;
  /** Directory holding the user settings layer (`~/.tnt`). */
  globalDir: string;
  logger?: {
    warn(message: string, meta?: unknown): void;
    info?(message: string, meta?: unknown): void;
  };
  /** Called once when the legacy permissions.yaml fallback is read. */
  onLegacyYaml?: () => void;
}

interface PermissionsYamlConfig {
  allow?: string[];
  ask?: string[];
  exclude?: string[];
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

  loadPolicies(): ToolPermissionPolicy[] | null {
    // Highest precedence first: a project-local rule beats a project
    // rule, which beats a user rule for the same tool, while unmentioned
    // tools keep falling through to the lower layers. This is why the
    // repository reads layers instead of the merged union.
    const layered: ToolPermissionPolicy[] = [];
    const { layers } = this.options.service.load();
    for (const { settings } of [...layers].reverse()) {
      if (settings.permissions) {
        layered.push(
          ...settingsPermissionsToPolicies(
            settings.permissions,
            this.skipLogger,
          ),
        );
      }
    }
    if (layered.length > 0) return layered;

    const legacy = this.loadLegacyYaml();
    if (!legacy) return null;
    if (!this.warnedLegacy) {
      this.warnedLegacy = true;
      this.options.onLegacyYaml?.();
    }
    return ruleListsToPolicies(legacy, this.skipLogger);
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
        throw new Error(
          `Refusing to overwrite malformed settings file: ${file}. Fix it manually; the rule was not saved.`,
        );
      }
      const settings = (parsed ?? {}) as Record<string, any>;
      if (
        settings.permissions !== undefined &&
        (typeof settings.permissions !== "object" ||
          settings.permissions === null ||
          Array.isArray(settings.permissions))
      ) {
        throw new Error(
          `Refusing to overwrite malformed permissions section in ${file}; the rule was not saved.`,
        );
      }
      const rawAllow = settings.permissions?.allow;
      // Preserve existing entries as written (including a bare-string
      // allow, which the schema coerces on read); only an unreadable
      // shape refuses instead of being silently reset to [].
      const allow: unknown[] = Array.isArray(rawAllow)
        ? [...rawAllow]
        : typeof rawAllow === "string"
          ? [rawAllow]
          : rawAllow === undefined
            ? []
            : (() => {
                throw new Error(
                  `Refusing to overwrite malformed permissions.allow in ${file}; the rule was not saved.`,
                );
              })();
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
