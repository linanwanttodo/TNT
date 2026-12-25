import fs from "fs";
import path from "path";

import { withPermissionWriteLock } from "core/permissions/permissionWriteLock.js";
import { parseToolPattern } from "core/permissions/rules.js";
import { contextWindowValueError } from "core/settings/contextWindow.js";
import { env } from "core/util/env";
import { loadSettings } from "core/config/settings.js";
import {
  deleteSettingsValue,
  getEffectiveSettingsFilePaths,
  getUserSettingsPath,
  readSettingsFile,
  writeSettingsValue,
} from "core/settings/settingsFiles.js";
import {
  DISABLED_HOOKS_KEY,
  hookIdentity,
  loadDisabledHookIdentities,
  loadHooksConfig,
} from "core/hooks/hookConfig.js";
import type { HookHandler } from "core/hooks/types";
import { isSkillEnabled, setSkillEnabled } from "core/utils/skillsState.js";
import { loadAllPlugins } from "core/plugins/loader.js";
import { listInstalledPlugins as listPluginSnapshot } from "core/plugins/pluginEnablementActions.js";
import {
  isSubagentEnabled,
  setSubagentEnabled,
  subagentStateKey,
} from "core/subagent/agentState.js";
import { BUILT_IN_AGENTS } from "core/subagent/builtInAgents";
import {
  loadMarkdownAgents,
  markdownAgentIsEnabled,
} from "core/subagent/markdownAgents.js";
import { isMemoryEnabled, setMemoryEnabled } from "core/utils/memoryState.js";
import { McpManager, PluginManager } from "../plugins/pluginManager";

import type { ManagementService } from "./hostCommands";

/**
 * Real data behind the management slash commands (`/permissions`,
 * `/config`, `/memory`, `/hooks`, `/skills`, `/agents`, plus the plugin
 * and MCP managers). Every reader/writer here is the CLI's own module or
 * the same file it reads, so the pane and the terminal agree on state.
 */

export interface SkillListEntry {
  name: string;
  description: string;
  scope?: string;
  /** Absolute SKILL.md path (the skills-state key), when known. */
  path?: string;
}

const CONFIG_KEYS: { key: string; description: string }[] = [
  { key: "locale", description: "Display language (en | zh-CN)" },
  { key: "defaultMode", description: "Default permission mode" },
  { key: "outputStyle", description: "Output style name" },
  { key: "reasoningEffort", description: "Reasoning effort level" },
  { key: "disableAllHooks", description: "Disable all hooks (true/false)" },
  {
    key: "enabledPlugins",
    description: "Enabled plugin names (JSON array)",
  },
  {
    key: "disabledHooks",
    description: "Disabled hook identities (JSON array)",
  },
  {
    key: "context.contextWindow",
    description: "Global model context window in tokens",
  },
];

function parseConfigValue(raw: string): unknown {
  const trimmed = raw.trim();
  if (trimmed === "true") return true;
  if (trimmed === "false") return false;
  if (/^-?\d+(\.\d+)?$/.test(trimmed)) return Number(trimmed);
  if (trimmed.startsWith("[") || trimmed.startsWith("{")) {
    return JSON.parse(trimmed) as unknown;
  }
  return trimmed;
}

export function createManagementService(options: {
  cwd: string;
  /** Skills from the core markdown loader (needs the IDE); optional. */
  listSkills?: () => Promise<SkillListEntry[]>;
}): ManagementService {
  const { cwd } = options;
  const plugins = PluginManager.create(cwd);
  const mcp = McpManager.create(cwd);

  async function collectSkills(): Promise<SkillListEntry[]> {
    const fromPlugins = listPluginSnapshot(cwd).skills.map((skill) => ({
      name: skill.name,
      description: skill.description,
      scope: skill.plugin ? `plugin:${skill.plugin}` : "plugin",
      path: skill.path,
    }));
    let fromFiles: SkillListEntry[] = [];
    if (options.listSkills) {
      try {
        fromFiles = await options.listSkills();
      } catch {
        fromFiles = [];
      }
    }
    const seen = new Set<string>();
    return [...fromFiles, ...fromPlugins].filter((skill) => {
      const key = `${skill.name}@${skill.path ?? ""}`;
      if (seen.has(key)) return false;
      seen.add(key);
      return true;
    });
  }

  return {
    plugins,
    mcp,
    permissions: {
      list() {
        const allow = new Set<string>();
        const ask = new Set<string>();
        const deny = new Set<string>();
        for (const file of getEffectiveSettingsFilePaths(cwd)) {
          const parsed = readSettingsFile(file);
          const permissions = parsed?.permissions as
            Record<string, unknown> | undefined;
          if (!permissions) continue;
          const collect = (key: string, into: Set<string>) => {
            const value = permissions[key];
            if (Array.isArray(value)) {
              for (const rule of value) {
                if (typeof rule === "string") into.add(rule);
              }
            }
          };
          collect("allow", allow);
          collect("ask", ask);
          collect("deny", deny);
        }
        return {
          allow: [...allow],
          ask: [...ask],
          deny: [...deny],
          settingsPath: getUserSettingsPath(),
        };
      },
      addRule(list, rule) {
        // The same validation and lock the CLI's /permissions uses: an
        // unparseable rule written here would be dropped (or worse) on every
        // other surface, and an unlocked read-modify-write loses concurrent
        // rules.
        parseToolPattern(rule, list === "deny" ? "exclude" : list);
        const file = getUserSettingsPath();
        return withPermissionWriteLock(`${file}.lock`, async () => {
          const existed = fs.existsSync(file);
          const existing = readSettingsFile(file);
          if (existed && existing === null) {
            throw new Error(
              `Refusing to overwrite malformed settings file: ${file}`,
            );
          }
          const settings = existing ?? {};
          const rawPermissions = settings.permissions;
          if (
            rawPermissions !== undefined &&
            (typeof rawPermissions !== "object" ||
              rawPermissions === null ||
              Array.isArray(rawPermissions))
          ) {
            throw new Error(`permissions in ${file} is not an object`);
          }
          const permissions = {
            ...((rawPermissions as Record<string, unknown>) ?? {}),
          };
          const existingList = permissions[list];
          if (existingList !== undefined && !Array.isArray(existingList)) {
            throw new Error(
              `permissions.${list} in ${file} is not an array of strings`,
            );
          }
          const current = Array.isArray(existingList)
            ? (existingList as string[])
            : [];
          if (!current.includes(rule)) {
            permissions[list] = [...current, rule];
            writeSettingsValue(file, "permissions", permissions);
          }
        });
      },
      removeRule(list, rule) {
        const file = getUserSettingsPath();
        return withPermissionWriteLock(`${file}.lock`, async () => {
          const existing = readSettingsFile(file);
          const permissions = existing?.permissions as
            Record<string, unknown> | undefined;
          const current = permissions?.[list];
          if (!Array.isArray(current) || !current.includes(rule)) {
            return false;
          }
          writeSettingsValue(file, "permissions", {
            ...permissions,
            [list]: current.filter((entry) => entry !== rule),
          });
          return true;
        });
      },
    },
    config: {
      entries() {
        const settings = loadSettings(cwd) as Record<string, unknown>;
        const user = readSettingsFile(getUserSettingsPath()) ?? {};
        return CONFIG_KEYS.map(({ key, description }) => ({
          key,
          description,
          value: settings[key] ?? user[key],
        }));
      },
      get(key) {
        return this.entries().find((entry) => entry.key === key);
      },
      set(key, rawValue) {
        const known = CONFIG_KEYS.find((entry) => entry.key === key);
        if (!known) {
          throw new Error(
            `Unknown settings key "${key}". Known keys: ${CONFIG_KEYS.map((entry) => entry.key).join(", ")}.`,
          );
        }
        const value = parseConfigValue(rawValue);
        if (key === "context.contextWindow") {
          const problem = contextWindowValueError(value);
          if (problem) throw new Error(`context.contextWindow ${problem}`);
        }
        writeSettingsValue(getUserSettingsPath(), key, value);
        return { key, value };
      },
      unset(key) {
        return deleteSettingsValue(getUserSettingsPath(), key);
      },
    },
    memory: {
      list() {
        const files = [
          { label: "global", path: path.join(env.continueHome, "TNT.md") },
          { label: "project", path: path.join(cwd, ".tnt", "TNT.md") },
        ];
        return files.map((file) => {
          try {
            const stat = fs.statSync(file.path);
            return { ...file, exists: true, bytes: stat.size };
          } catch {
            return { ...file, exists: false };
          }
        });
      },
      enabled: () => isMemoryEnabled(),
      setEnabled: (enabled) => setMemoryEnabled(enabled),
    },
    hooks: {
      list() {
        const { disabled } = loadHooksConfig(cwd);
        return { disabledAll: disabled, entries: listHookEntries(cwd) };
      },
      setDisabledAll(disabled) {
        writeSettingsValue(getUserSettingsPath(), "disableAllHooks", disabled);
      },
      setHookEnabled(index, enabled) {
        const entry = listHookEntries(cwd)[index - 1];
        if (!entry) return undefined;
        const file = getUserSettingsPath();
        const settings = readSettingsFile(file) ?? {};
        const current = Array.isArray(settings[DISABLED_HOOKS_KEY])
          ? (settings[DISABLED_HOOKS_KEY] as string[])
          : [];
        const next = enabled
          ? current.filter((identity) => identity !== entry.identity)
          : [...new Set([...current, entry.identity])];
        writeSettingsValue(file, DISABLED_HOOKS_KEY, next);
        return { event: entry.event, target: entry.target };
      },
    },
    skills: {
      async list() {
        const entries = await collectSkills();
        return entries.map((skill) => ({
          ...skill,
          enabled: skill.path ? isSkillEnabled(skill.path) : true,
        }));
      },
      async setEnabled(name, enabled) {
        const needle = name.trim().toLowerCase();
        const match = (await collectSkills()).find(
          (skill) => skill.name.trim().toLowerCase() === needle,
        );
        if (!match?.path) return false;
        setSkillEnabled(match.path, enabled);
        return true;
      },
    },
    agents: {
      list() {
        const builtins = BUILT_IN_AGENTS.map((agent) => ({
          name: agent.name,
          description: agent.description,
          source: "builtin",
          enabled: isSubagentEnabled(subagentStateKey("builtin", agent.name)),
        }));
        const markdown = loadMarkdownAgents(cwd).map((agent) => ({
          name: agent.name,
          description: agent.description,
          source: `markdown:${agent.scope}`,
          enabled: markdownAgentIsEnabled(agent),
        }));
        let pluginAgents: {
          name: string;
          description?: string;
          source: string;
          enabled: boolean;
        }[] = [];
        try {
          pluginAgents = loadAllPlugins().agents.map((agent) => ({
            name: agent.name,
            description: agent.description,
            source: "plugin",
            enabled: isSubagentEnabled(subagentStateKey("plugin", agent.name)),
          }));
        } catch {
          pluginAgents = [];
        }
        return [...builtins, ...markdown, ...pluginAgents];
      },
      setEnabled(name, enabled) {
        const needle = name.trim().toLowerCase();
        const builtin = BUILT_IN_AGENTS.find(
          (agent) => agent.name.toLowerCase() === needle,
        );
        if (builtin) {
          setSubagentEnabled(
            subagentStateKey("builtin", builtin.name),
            enabled,
          );
          return true;
        }
        const markdown = loadMarkdownAgents(cwd).find(
          (agent) => agent.name.toLowerCase() === needle,
        );
        if (markdown) {
          setSubagentEnabled(
            subagentStateKey("markdown", markdown.name, markdown.scope),
            enabled,
          );
          return true;
        }
        try {
          const pluginAgent = loadAllPlugins().agents.find(
            (agent) => agent.name.toLowerCase() === needle,
          );
          if (pluginAgent) {
            setSubagentEnabled(
              subagentStateKey("plugin", pluginAgent.name),
              enabled,
            );
            return true;
          }
        } catch {
          // Fall through to not-found.
        }
        return false;
      },
    },
  };
}

interface HookEntry {
  event: string;
  matcher?: string;
  target: string;
  source: string;
  enabled: boolean;
  identity: string;
}

function hookTarget(handler: HookHandler): string {
  return handler.type === "command"
    ? handler.command
    : handler.type === "http"
      ? handler.url
      : handler.prompt;
}

/**
 * Every hook the loader merges (settings layers, then plugins), in load
 * order with its source and disabled state — the same listing the CLI's
 * `/hooks` prints, so numbers match across surfaces.
 */
function listHookEntries(cwd: string): HookEntry[] {
  const disabledIdentities = loadDisabledHookIdentities(cwd);
  const entries: HookEntry[] = [];
  const collect = (
    hooks: Record<string, unknown> | undefined,
    source: string,
  ) => {
    if (!hooks) return;
    for (const [event, groups] of Object.entries(hooks)) {
      if (!Array.isArray(groups)) continue;
      for (const group of groups) {
        const matcher =
          typeof group?.matcher === "string" ? group.matcher : undefined;
        const handlers = Array.isArray(group?.hooks) ? group.hooks : [];
        for (const handler of handlers) {
          if (!handler || typeof handler !== "object") continue;
          const identity = hookIdentity(event, matcher, handler as HookHandler);
          entries.push({
            event,
            matcher,
            target: hookTarget(handler as HookHandler),
            source,
            enabled:
              !disabledIdentities.has(identity) &&
              (handler as HookHandler).enabled !== false,
            identity,
          });
        }
      }
    }
  };
  for (const file of getEffectiveSettingsFilePaths(cwd)) {
    const settings = readSettingsFile(file);
    collect(settings?.hooks as Record<string, unknown> | undefined, file);
  }
  try {
    collect(loadAllPlugins().hooks.config as Record<string, unknown>, "plugin");
  } catch {
    // A broken plugin tree must not take the listing down with it.
  }
  return entries;
}
