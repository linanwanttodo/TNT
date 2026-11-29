import {
  getUserSettingsPath,
  readSettingsFile,
} from "../config/settingsFiles.js";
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
 *
 * Enablement is a user-global decision: it is read and written in the user
 * settings file only. A project's settings never decide which plugins load, so
 * an untrusted checkout cannot enable or disable the user's plugins.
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
 * The enabled ids a settings value names. Accepts the legacy array and Claude
 * Code's object map (`{"name@marketplace": true}`). An object map is treated
 * the same way the array is: only explicit `true` entries enable, so an entry
 * set to `false` (or absent) stays idle. Anything else is not a list.
 */
function parseEnabledIds(value: unknown): string[] | undefined {
  if (Array.isArray(value)) {
    return value
      .filter((entry): entry is string => typeof entry === "string")
      .map((entry) => entry.trim())
      .filter((entry) => entry !== "");
  }
  if (value && typeof value === "object") {
    return Object.entries(value as Record<string, unknown>)
      .filter(([, on]) => on === true)
      .map(([id]) => id.trim())
      .filter((id) => id !== "");
  }
  return undefined;
}

/**
 * What the user settings say. Read per call rather than cached: a user editing
 * the list mid-session expects the next reload to see it.
 */
export function configuredEnabledPlugins(
  _cwd: string = process.cwd(),
  homeDir?: string,
): string[] | undefined {
  const settings = readSettingsFile(getUserSettingsPath(homeDir));
  if (!settings || !(ENABLED_PLUGINS_KEY in settings)) return undefined;

  const configured = parseEnabledIds(settings[ENABLED_PLUGINS_KEY]);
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
