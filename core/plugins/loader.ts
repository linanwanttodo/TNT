import crypto from "crypto";
import * as fs from "fs";
import * as path from "path";

import { getPluginSearchRoots } from "./directories.js";

import { getUserSettingsPath } from "../settings/settingsFiles.js";

import {
  loadPluginAgents,
  loadPluginCommands,
  loadPluginHooks,
  loadPluginMcpServers,
  loadPluginSkills,
  type PluginAgents,
  type PluginCommands,
  type PluginHooks,
  type PluginSkills,
} from "./loaderContributions.js";
import {
  type PluginLspServer,
  type PluginOutputStyle,
  loadPluginLspServers,
  loadPluginOutputStyles,
} from "./loaderOutputStyles.js";
import { type LoadedPlugin, discoverInstalledPlugins } from "./manifest.js";
import { applyPluginEnablement } from "./pluginEnablement.js";
import {
  mergePluginSettings,
  setPluginSettingsBase,
} from "./pluginSettings.js";

// The contribution loaders and their result types live beside the manifest they
// read; re-exports keep the import path every consumer and test already has.
export {
  readJson,
  expandListField,
  resolvePluginPath,
} from "./loaderContributions.js";
export type {
  PluginHooks,
  PluginCommands,
  PluginAgents,
  PluginSkills,
  PluginMcpServers,
} from "./loaderContributions.js";
export type {
  PluginOutputStyle,
  PluginLspServer,
} from "./loaderOutputStyles.js";
export { selectForcedOutputStyle } from "./loaderOutputStyles.js";

export interface PluginLoadResult {
  plugins: LoadedPlugin[];
  hooks: PluginHooks;
  commands: PluginCommands[];
  agents: PluginAgents[];
  skills: PluginSkills[];
  mcpServers: Record<string, unknown>;
  outputStyles: PluginOutputStyle[];
  lspServers: PluginLspServer[];
  /** Installed but not loaded, because the settings list does not name them. */
  disabledPlugins: string[];
  /** Names the settings list mentions that are not installed, so a typo shows. */
  unknownEnabledPlugins: string[];
}

/**
 * Marketplace names reserved by Claude Code. Registering a third-party
 * marketplace under one of these names is refused so plugin authors cannot
 * impersonate the official catalog.
 */
const RESERVED_MARKETPLACE_NAMES = new Set([
  "claude-code-marketplace",
  "claude-code-plugins",
  "claude-plugins-official",
  "anthropic-marketplace",
  "anthropic-plugins",
  "agent-skills",
  "life-sciences",
  "knowledge-work-plugins",
]);

const RESERVED_NAME_PATTERN =
  /(?:official[^a-z0-9]*(anthropic|claude)|(?:anthropic|claude)[^a-z0-9]*official|^(?:anthropic|claude)[^a-z0-9]*(marketplace|plugins|official))/i;

/** Exact catalogue names that only the official source may claim. */
export function isReservedMarketplaceName(name: string): boolean {
  return RESERVED_MARKETPLACE_NAMES.has(name.toLowerCase());
}

export function isBlockedMarketplaceName(name: string): boolean {
  if (RESERVED_MARKETPLACE_NAMES.has(name.toLowerCase())) {
    return false;
  }
  if (/[^ -~]/.test(name)) {
    return true;
  }
  return RESERVED_NAME_PATTERN.test(name);
}

/**
 * Output style files. A plugin may ship a default output-styles directory and
 * any number of extra files or directories declared in its manifest; both are
 * read, matching Claude Code.
 */

/**
 * A style that a plugin forces is used without the user picking it. When more
 * than one plugin forces a style the first one wins, which is deterministic
 * because discovery order is.
 */

/**
 * Load every installed plugin and project it onto the subsystems TNT already
 * has. Failures are contained: a broken plugin is skipped and logged rather
 * than taking down startup.
 *
 * The result is memoized against a fingerprint of the plugin cache roots'
 * directory trees, because the call sites sit on the per-round critical path
 * (the system message's output style, the subagent roster, the hook table):
 * re-walking every plugin directory several times a round is wasted I/O.
 * Installing or uninstalling changes the fingerprint and triggers a reload;
 * `invalidatePluginCache` covers anything else that mutates plugin files.
 */
let pluginCache: { fingerprint: string; result: PluginLoadResult } | null =
  null;

function addFileStat(hash: crypto.Hash, label: string, filePath: string): void {
  try {
    const stat = fs.statSync(filePath);
    hash.update(`${label}:${stat.mtimeMs}:${stat.size}\n`);
  } catch {
    hash.update(`${label}:missing\n`);
  }
}

function walkPluginTree(hash: crypto.Hash, dir: string, prefix: string): void {
  let entries: fs.Dirent[];
  try {
    entries = fs.readdirSync(dir, { withFileTypes: true });
  } catch {
    hash.update(`${prefix}:unreadable\n`);
    return;
  }
  entries.sort((left, right) => left.name.localeCompare(right.name));
  for (const entry of entries) {
    const relative = prefix ? `${prefix}/${entry.name}` : entry.name;
    const full = path.join(dir, entry.name);
    if (entry.isSymbolicLink()) {
      try {
        const target = fs.readlinkSync(full);
        // The link text alone does not change when the file it points at is
        // edited in place, which would keep a stale plugin cached; the
        // target's own stat is what catches that.
        hash.update(`${relative}:link:${target}\n`);
        addFileStat(hash, `${relative}:target`, full);
      } catch {
        hash.update(`${relative}:link:missing\n`);
      }
      continue;
    }
    if (entry.isDirectory()) {
      hash.update(`${relative}:dir\n`);
      walkPluginTree(hash, full, relative);
      continue;
    }
    addFileStat(hash, relative, full);
  }
}

function fingerprintSearchRoots(roots: string[]): string {
  const hash = crypto.createHash("sha1");
  for (const root of roots) {
    try {
      const stat = fs.statSync(root);
      hash.update(`root:${root}:${stat.mtimeMs}:${stat.size}\n`);
      if (stat.isDirectory()) {
        walkPluginTree(hash, root, "");
      }
    } catch {
      hash.update(`root:${root}:missing\n`);
    }
  }
  // Enablement comes from the user settings file, so editing that list must
  // invalidate the memoized result even when no plugin file changed.
  addFileStat(hash, "settings", getUserSettingsPath());
  return hash.digest("hex");
}

export function loadAllPlugins(): PluginLoadResult {
  const roots = getPluginSearchRoots();
  const fingerprint = fingerprintSearchRoots(roots);
  if (pluginCache && pluginCache.fingerprint === fingerprint) {
    return pluginCache.result;
  }

  const installed = discoverInstalledPlugins(roots);
  // Installing is not enabling: a settings list decides which of them may load.
  const { plugins, disabledPlugins, unknownEnabledPlugins } =
    applyPluginEnablement(installed);
  // Cache the settings layer for the synchronous readers (settingsFiles): a
  // plugin contributes defaults, below every settings file.
  setPluginSettingsBase(mergePluginSettings(plugins));

  const result: PluginLoadResult = {
    plugins,
    hooks: loadPluginHooks(plugins),
    commands: loadPluginCommands(plugins),
    agents: loadPluginAgents(plugins),
    skills: loadPluginSkills(plugins),
    mcpServers: loadPluginMcpServers(plugins),
    outputStyles: loadPluginOutputStyles(plugins),
    lspServers: loadPluginLspServers(plugins),
    disabledPlugins,
    unknownEnabledPlugins,
  };
  pluginCache = { fingerprint, result };
  return result;
}

/**
 * Drop the memoized plugin load, for callers that changed a plugin's files in
 * place. The fingerprint already walks the plugin trees and the user settings
 * file, so this is only needed when a change should bypass that check.
 */
export function invalidatePluginCache(): void {
  pluginCache = null;
}
