/**
 * Hook configuration loader.
 *
 * Loads hooks from settings files in these locations:
 * - ~/.tnt/settings.json  (user-global)
 * - .tnt/settings.json    (project, committable)
 * - .tnt/settings.local.json (project-local, gitignored)
 *
 * Also reads the equivalent external-agent settings locations for
 * cross-compatibility:
 * - ~/.claude/settings.json
 * - .claude/settings.json
 * - .claude/settings.local.json
 *
 * Hooks from all sources are merged (project > user, tnt > compat).
 */

import * as fs from "fs";

import {
  HookHandler,
  HookMatcherGroup,
  HooksConfig,
  HookSettingsFile,
} from "core/hooks/types.js";
import { loadAllPlugins } from "core/plugins/loader.js";
import { getEffectiveSettingsFilePaths } from "core/settings/settingsFiles.js";
import { logger } from "core/util/log.js";

/**
 * Load and parse a settings JSON file, returning only the hooks portion.
 * Returns null if file doesn't exist or fails to parse.
 */
function loadSettingsFile(filePath: string): HookSettingsFile | null {
  try {
    if (!fs.existsSync(filePath)) {
      return null;
    }
    const content = fs.readFileSync(filePath, "utf-8");
    const parsed = JSON.parse(content);
    return parsed as HookSettingsFile;
  } catch (error) {
    logger.warn(`Failed to load hooks settings from ${filePath}:`, error);
    return null;
  }
}

/**
 * Merge two hook configs. Later config entries are appended (not replaced).
 * Hooks from multiple sources all run.
 */
function mergeHooksConfigs(
  base: HooksConfig,
  overlay: HooksConfig,
): HooksConfig {
  const merged: HooksConfig = { ...base };

  for (const [eventName, matcherGroups] of Object.entries(overlay)) {
    const key = eventName as keyof HooksConfig;
    if (merged[key]) {
      merged[key] = [...merged[key]!, ...matcherGroups!];
    } else {
      merged[key] = matcherGroups;
    }
  }

  return merged;
}

/**
 * Settings key holding the operator's per-hook off list. A hook has no name
 * of its own, so identity is the declaration itself - event, matcher, type
 * and the command/URL/prompt it runs. The same identity works for settings
 * hooks and plugin hooks, which no settings-file edit could reach.
 */
export const DISABLED_HOOKS_KEY = "disabledHooks";

export function hookIdentity(
  event: string,
  matcher: string | undefined,
  handler: HookHandler,
): string {
  const target =
    handler.type === "command"
      ? handler.command
      : handler.type === "http"
        ? handler.url
        : handler.prompt;
  return [event, matcher ?? "*", handler.type, target].join("|");
}

/** The disabled-hook identities declared across the settings layers. */
export function loadDisabledHookIdentities(
  cwd: string = process.cwd(),
  homeDir?: string,
): Set<string> {
  const identities = new Set<string>();
  for (const filePath of getEffectiveSettingsFilePaths(cwd, homeDir)) {
    const settings = loadSettingsFile(filePath) as
      (HookSettingsFile & { disabledHooks?: unknown }) | null;
    if (!Array.isArray(settings?.disabledHooks)) continue;
    for (const entry of settings.disabledHooks) {
      if (typeof entry === "string") identities.add(entry);
    }
  }
  return identities;
}

function withoutDisabledHooks(
  hooks: HooksConfig,
  disabledIdentities: Set<string>,
): HooksConfig {
  if (disabledIdentities.size === 0) return hooks;
  const filtered: HooksConfig = {};
  for (const [event, groups] of Object.entries(hooks)) {
    const kept = (groups ?? [])
      .map((group) => ({
        ...group,
        hooks: group.hooks.filter(
          (handler) =>
            !disabledIdentities.has(
              hookIdentity(event, group.matcher, handler),
            ),
        ),
      }))
      .filter((group) => group.hooks.length > 0);
    if (kept.length > 0) {
      filtered[event as keyof HooksConfig] = kept;
    }
  }
  return filtered;
}

export interface LoadedHooksConfig {
  hooks: HooksConfig;
  disabled: boolean;
}

/**
 * Load all hook configurations from settings files and merge them.
 */
export function loadHooksConfig(
  cwd: string = process.cwd(),
  homeDir?: string,
): LoadedHooksConfig {
  const paths = getEffectiveSettingsFilePaths(cwd, homeDir);
  let mergedHooks: HooksConfig = {};
  let disabled = false;

  for (const filePath of paths) {
    const settings = loadSettingsFile(filePath);
    if (!settings) continue;

    if (settings.disableAllHooks) {
      disabled = true;
    }

    if (settings.hooks) {
      mergedHooks = mergeHooksConfigs(mergedHooks, settings.hooks);
    }
  }

  // Plugins contribute hooks last so settings stay authoritative for ordering
  // of the built-in sources, while plugin hooks still all run.
  try {
    const plugins = loadAllPlugins();
    if (plugins.hooks.disabled) {
      disabled = true;
    }
    mergedHooks = mergeHooksConfigs(mergedHooks, plugins.hooks.config);
  } catch (error) {
    logger.warn("Failed to load plugin hooks:", error);
  }

  return {
    hooks: withoutDisabledHooks(
      mergedHooks,
      loadDisabledHookIdentities(cwd, homeDir),
    ),
    disabled,
  };
}

/**
 * Get matching hook handlers for a given event and matcher value.
 *
 * @param config - The merged hooks config
 * @param eventName - The hook event name
 * @param matcherValue - The value to match against (e.g., tool name). Undefined for events without matchers.
 * @returns Array of matching hook handler groups
 */
export function getMatchingHookGroups(
  config: HooksConfig,
  eventName: string,
  matcherValue?: string,
): HookMatcherGroup[] {
  const groups = config[eventName as keyof HooksConfig];
  if (!groups) return [];

  return groups.filter((group) => {
    // No matcher, empty matcher, or "*" = match all
    if (!group.matcher || group.matcher === "" || group.matcher === "*") {
      return true;
    }

    // If no matcher value provided (e.g., events without matcher support), match all
    if (matcherValue === undefined) {
      return true;
    }

    // Regex match
    try {
      const regex = new RegExp(group.matcher);
      return regex.test(matcherValue);
    } catch (error) {
      logger.warn(
        `Invalid hook matcher regex "${group.matcher}" for event ${eventName}:`,
        error,
      );
      return false;
    }
  });
}
