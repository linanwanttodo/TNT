import os from "os";
import path from "path";

import { t } from "core/i18n/index.js";
import {
  mergeSettingsLayers,
  normalizeSettingsLayer,
  settingsLayerDescriptors,
} from "core/settings/merge.js";
import {
  readSettingsFileSafe,
  writeSettingsFileValue,
} from "core/settings/service.js";
import { writeFileAtomically } from "core/util/atomicWrite.js";
import { globalDir } from "core/util/globalDir.js";

import { getPluginSettingsBase } from "../plugins/pluginSettings.js";

import { isProjectTrusted, projectConfigFiles } from "./trust.js";

/**
 * The settings files TNT reads, lowest precedence first. The list itself
 * lives in core's settings layer descriptors so the CLI, the VS Code host
 * and the GUI all discover the same six files; this module is the CLI's
 * synchronous reader over them.
 */
export function getSettingsFilePaths(
  cwd: string = process.cwd(),
  homeDir?: string,
): string[] {
  const home = homeDir ?? os.homedir();
  return settingsLayerDescriptors({
    homeDir: home,
    globalDir: globalDir(home),
    cwd,
    sep: path.sep,
  }).map((layer) => layer.path);
}

let warnedUntrustedProject = false;

/**
 * The settings files that may apply right now. User-global layers always do;
 * project layers only after `--trust-project` (or TNT_TRUST_PROJECT=1) has
 * recorded the current contents. An untrusted project gets one notice per
 * process rather than a per-reader warning. Every reader in this module goes
 * through here: a scalar read that skipped the trust gate would let an
 * untrusted checkout inject theme/output-style/reasoning choices.
 */
export function getEffectiveSettingsFilePaths(
  cwd: string = process.cwd(),
  homeDir?: string,
): string[] {
  const paths = getSettingsFilePaths(cwd, homeDir);
  const trustable = projectConfigFiles(cwd);
  if (trustable.length === 0 || isProjectTrusted(cwd)) return paths;

  if (!warnedUntrustedProject) {
    warnedUntrustedProject = true;
    console.warn(t("settings.untrustedProject", { path: cwd }));
  }

  const home = homeDir ?? os.homedir();
  const userOnly = new Set([
    path.join(home, ".claude", "settings.json"),
    path.join(globalDir(home), "settings.json"),
  ]);
  return paths.filter((filePath) => userOnly.has(filePath));
}

export function readSettingsFile(
  filePath: string,
): Record<string, unknown> | null {
  return readSettingsFileSafe(filePath);
}

/** The project settings file: committable, not local. */
export function getProjectSettingsPath(cwd: string = process.cwd()): string {
  return path.join(cwd, ".tnt", "settings.json");
}

/**
 * The user-global settings file. Personal preferences and plugin enablement
 * live here: user decisions that must apply regardless of which project is
 * trusted, and never land in a committable project file by accident.
 */
export function getUserSettingsPath(homeDir?: string): string {
  return path.join(globalDir(homeDir), "settings.json");
}

/**
 * Writes one key into a settings file, keeping every other key in it. The
 * key may be a dotted path (`ui.fontSize`).
 */
export function writeSettingsValue(
  filePath: string,
  key: string,
  value: unknown,
): void {
  writeSettingsFileValue(filePath, key, value);
}

/** Removes one key from a settings file. Returns whether it was present. */
export function deleteSettingsValue(filePath: string, key: string): boolean {
  const existing = readSettingsFile(filePath);
  if (!existing || !(key in existing)) return false;
  const next = { ...existing };
  delete next[key];
  writeFileAtomically(filePath, `${JSON.stringify(next, null, 2)}\n`);
  return true;
}

/**
 * The merged, alias-normalized settings across the effective layers, plus
 * the plugin-declared defaults underneath. Scalar readers read from this
 * one merge so `language`/`locale`, `permissions.defaultMode` and
 * `ui.theme` resolve the same way everywhere.
 */
function mergedSettings(
  cwd: string,
  homeDir?: string,
): Record<string, unknown> {
  const descriptors = settingsLayerDescriptors({
    homeDir: homeDir ?? os.homedir(),
    globalDir: globalDir(homeDir),
    cwd,
    sep: path.sep,
  });
  const effective = new Set(getEffectiveSettingsFilePaths(cwd, homeDir));
  const layers = descriptors
    .filter((layer) => effective.has(layer.path))
    .flatMap((layer) => {
      const raw = readSettingsFileSafe(layer.path);
      return raw
        ? [{ kind: layer.kind, settings: normalizeSettingsLayer(raw) }]
        : [];
    });
  const merged = mergeSettingsLayers(layers) as Record<string, unknown>;
  const pluginBase = getPluginSettingsBase();
  if (pluginBase) {
    // The lowest layer: defaults an installed plugin declares. Every
    // settings file outranks them, so a plugin ships defaults rather than
    // decisions.
    for (const [key, value] of Object.entries(pluginBase)) {
      if (merged[key] === undefined) merged[key] = value;
    }
  }
  return merged;
}

function valueAt(settings: Record<string, unknown>, key: string): unknown {
  let current: unknown = settings;
  for (const part of key.split(".")) {
    if (!current || typeof current !== "object") return undefined;
    current = (current as Record<string, unknown>)[part];
  }
  return current;
}

/**
 * Highest-precedence non-empty string value for a key across the effective
 * settings files. `theme` also resolves from its unified home `ui.theme`,
 * and `language`/`locale` are the same setting under both names.
 */
export function readSettingsString(
  key: string,
  cwd: string = process.cwd(),
  homeDir?: string,
): string | undefined {
  const merged = mergedSettings(cwd, homeDir);
  const candidates =
    key === "theme"
      ? [valueAt(merged, "ui.theme"), merged.theme]
      : key === "language" || key === "locale"
        ? [merged.language, merged.locale]
        : [valueAt(merged, key)];
  for (const candidate of candidates) {
    if (typeof candidate === "string" && candidate.trim()) {
      return candidate.trim();
    }
  }
  return undefined;
}

/**
 * The list value of a key across the effective settings files. A later file
 * replaces an earlier one rather than merging: a list here is a decision
 * ("these may load"), and a merge would silently add to it. Strings are
 * trimmed and empties dropped; anything that is not a list of strings is
 * ignored rather than guessed at.
 */
export function readSettingsStringArray(
  key: string,
  cwd: string = process.cwd(),
  homeDir?: string,
  options: { trustedOnly?: boolean } = {},
): string[] | undefined {
  let value: string[] | undefined;
  const paths = options.trustedOnly
    ? getEffectiveSettingsFilePaths(cwd, homeDir)
    : getEffectiveSettingsFilePaths(cwd, homeDir);
  for (const filePath of paths) {
    const settings = readSettingsFile(filePath);
    const candidate = settings?.[key];
    if (Array.isArray(candidate)) {
      value = candidate
        .filter((entry): entry is string => typeof entry === "string")
        .map((entry) => entry.trim())
        .filter((entry) => entry !== "");
    }
  }
  return value;
}

/**
 * The boolean value of a key across the effective settings files, same
 * precedence rules as the string reader. Only a JSON true or false counts:
 * "true" the string or 1 the number are ignored rather than coerced,
 * because a switch a file never really set must not read as on.
 */
export function readSettingsBoolean(
  key: string,
  cwd: string = process.cwd(),
  homeDir?: string,
): boolean | undefined {
  const candidate = valueAt(mergedSettings(cwd, homeDir), key);
  return typeof candidate === "boolean" ? candidate : undefined;
}
