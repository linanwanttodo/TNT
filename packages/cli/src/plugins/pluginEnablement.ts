import { readSettingsValues } from "../config/settingsFiles.js";
import { logger } from "../utils/logger.js";

/**
 * Installing a plugin is not enabling it.
 *
 * A settings file that names the plugins allowed to load makes everything else
 * installed and idle, which is what lets a user try a plugin without uninstalling
 * it later, and what makes a marketplace install safe to perform before reading
 * what the plugin declares. No list at all means every installed plugin loads -
 * the behaviour configurations written before this key expect - so the key is
 * only a restriction once someone writes it.
 */
export const ENABLED_PLUGINS_KEY = "enabledPlugins";

export interface PluginEnablement {
  /** Installed plugins that may load, in the order they were discovered. */
  enabled: string[];
  /** Installed but not named by the list: present on disk, not loaded. */
  disabled: string[];
  /** Names the list mentions that are not installed, so a typo is visible. */
  unknown: string[];
}

/**
 * The bare name of an id, with any `@marketplace` suffix removed.
 */
function bareName(value: string): string {
  const at = value.indexOf("@");
  return at === -1 ? value : value.slice(0, at);
}

/** A configured key (`name@marketplace`) matches an installed id or bare name. */
function entryMatchesId(entry: string, id: string): boolean {
  if (entry === id) return true;
  if (entry.includes("@") && id.includes("@")) return false;
  return bareName(entry) === bareName(id);
}

export function resolvePluginEnablement(
  installedIds: readonly string[],
  configured: readonly string[] | undefined,
): PluginEnablement {
  if (configured === undefined) {
    return { enabled: [...installedIds], disabled: [], unknown: [] };
  }

  const enabled = installedIds.filter((id) =>
    configured.some((entry) => entryMatchesId(entry, id)),
  );
  const disabled = installedIds.filter((id) => !enabled.includes(id));
  const unknown = configured.filter(
    (entry) => !installedIds.some((id) => entryMatchesId(entry, id)),
  );

  return { enabled, disabled, unknown };
}

/**
 * The enabled plugin ids the settings files name. Accepts the legacy array and
 * Claude Code's object map (`{"name@marketplace": true}`); a later file wins.
 * An object map is treated the same way the array is: only explicit `true`
 * entries enable, so an entry set to `false` (or absent) stays idle.
 */
function readEnabledPluginIds(
  cwd: string,
  homeDir?: string,
): string[] | undefined {
  const values = readSettingsValues(ENABLED_PLUGINS_KEY, cwd, homeDir);
  if (values.length === 0) return undefined;

  let ids: string[] | undefined;
  for (const value of values) {
    if (Array.isArray(value)) {
      ids = value
        .filter((entry): entry is string => typeof entry === "string")
        .map((entry) => entry.trim())
        .filter((entry) => entry !== "");
    } else if (value && typeof value === "object") {
      ids = Object.entries(value as Record<string, unknown>)
        .filter(([, on]) => on === true)
        .map(([id]) => id.trim())
        .filter((id) => id !== "");
    }
  }
  return ids;
}

/**
 * What the settings files say. Read per call rather than cached: a user editing
 * the list mid-session expects the next reload to see it.
 */
export function configuredEnabledPlugins(
  cwd: string = process.cwd(),
  homeDir?: string,
): string[] | undefined {
  const configured = readEnabledPluginIds(cwd, homeDir);
  if (configured !== undefined) {
    logger.debug("Plugins restricted by settings", {
      enabledPlugins: configured,
    });
  }
  return configured;
}

/** The wiring the loader uses: what may load, and what it skipped. */
export function applyPluginEnablement<T extends { name: string }>(
  installed: readonly T[],
): {
  plugins: T[];
  disabledPlugins: string[];
  unknownEnabledPlugins: string[];
} {
  const enablement = resolvePluginEnablement(
    installed.map((plugin) => plugin.name),
    configuredEnabledPlugins(),
  );
  const allowed = new Set(enablement.enabled);
  return {
    plugins: installed.filter((plugin) => allowed.has(plugin.name)),
    disabledPlugins: enablement.disabled,
    unknownEnabledPlugins: enablement.unknown,
  };
}
