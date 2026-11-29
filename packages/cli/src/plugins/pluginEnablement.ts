import {
  getUserSettingsPath,
  readSettingsFile,
} from "../config/settingsFiles.js";
import { logger } from "../utils/logger.js";

import type { LoadedPlugin } from "./manifest.js";

/**
 * Installing a plugin is not enabling it.
 *
 * A settings file that names the plugins allowed to load makes everything else
 * installed and idle, which is what lets a user try a plugin without uninstalling
 * it later, and what makes a marketplace install safe to perform before reading
 * what the plugin declares. With no list at all, every installed plugin loads
 * unless its manifest sets `defaultEnabled` to false - the behaviour
 * configurations written before this key expect - so the key is only a
 * restriction once someone writes it.
 *
 * A plugin's `defaultEnabled` only chooses the no-list default. A settings entry
 * that names the plugin always wins, so a user can opt in to a plugin that
 * ships disabled.
 *
 * Enablement is a user-global decision: it is read and written in the user
 * settings file only. A project's settings never decide which plugins load, so
 * an untrusted checkout cannot enable or disable the user's plugins.
 */
export const ENABLED_PLUGINS_KEY = "enabledPlugins";

/** An installed plugin as enablement sees it: a name plus its legacy default. */
export interface InstalledPluginEntry {
  name: string;
  defaultEnabled?: boolean;
}

type InstalledEntry = string | InstalledPluginEntry;

export interface PluginEnablement {
  /** Installed plugins that may load, in the order they were discovered. */
  enabled: string[];
  /** Installed but not loadable: absent from the list or disabled by default. */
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

function entryName(entry: InstalledEntry): string {
  return typeof entry === "string" ? entry : entry.name;
}

function entryDefaultEnabled(entry: InstalledEntry): boolean | undefined {
  return typeof entry === "string" ? undefined : entry.defaultEnabled;
}

/**
 * `installed` accepts bare names for callers that only have them; a bare name
 * has no `defaultEnabled`, so it is enabled when no list is written.
 */
export function resolvePluginEnablement(
  installed: readonly InstalledEntry[],
  configured: readonly string[] | undefined,
): PluginEnablement {
  if (configured === undefined) {
    const enabled: string[] = [];
    const disabled: string[] = [];
    for (const entry of installed) {
      if (entryDefaultEnabled(entry) === false) disabled.push(entryName(entry));
      else enabled.push(entryName(entry));
    }
    return { enabled, disabled, unknown: [] };
  }

  const installedIds = installed.map(entryName);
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
export function applyPluginEnablement(installed: readonly LoadedPlugin[]): {
  plugins: LoadedPlugin[];
  disabledPlugins: string[];
  unknownEnabledPlugins: string[];
} {
  const enablement = resolvePluginEnablement(
    installed.map((plugin) => ({
      name: plugin.name,
      defaultEnabled: plugin.manifest.defaultEnabled,
    })),
    configuredEnabledPlugins(),
  );
  const allowed = new Set(enablement.enabled);
  return {
    plugins: installed.filter((plugin) => allowed.has(plugin.name)),
    disabledPlugins: enablement.disabled,
    unknownEnabledPlugins: enablement.unknown,
  };
}
