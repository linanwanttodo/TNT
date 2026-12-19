import fs from "fs";
import path from "path";

import { writeFileAtomically } from "core/util/atomicWrite.js";

import { projectDocFiles } from "../../../agent/projectDocs.js";
import { env } from "../../../config/env.js";
import { isProjectTrusted, projectConfigFiles } from "../../../config/trust.js";
import {
  deleteSettingsValue,
  getEffectiveSettingsFilePaths,
  getProjectSettingsPath,
  getUserSettingsPath,
  readSettingsFile,
  writeSettingsValue,
} from "../../../config/settingsFiles.js";
import {
  DISABLED_HOOKS_KEY,
  hookIdentity,
  loadDisabledHookIdentities,
} from "../../../hooks/hookConfig.js";
import { HOOK_EVENT_NAMES, type HookHandler } from "../../../hooks/types.js";
import { setLocale, t, type Locale } from "../../../i18n/index.js";
import { parseToolPattern } from "../../../permissions/permissionsYamlLoader.js";
import { withPermissionWriteLock } from "../../../permissions/permissionWriteLock.js";
import {
  PERMISSION_MODES,
  type PermissionMode,
} from "../../../permissions/types.js";
import { loadAllPlugins } from "../../../plugins/loader.js";
import { services } from "../../../services/index.js";
import { getCurrentSession, getSessionUsage } from "../../../session/index.js";
import {
  isSubagentEnabled,
  subagentStateKey,
} from "../../../subagent/agentState.js";
import { BUILT_IN_AGENTS } from "../../../subagent/builtInAgents.js";
import {
  loadMarkdownAgents,
  markdownAgentIsEnabled,
} from "../../../subagent/markdownAgents.js";
import {
  isMemoryEnabled,
  setMemoryEnabled,
} from "../../../utils/memoryState.js";
import {
  countChatHistoryItemTokens,
  getModelContextLimit,
} from "../../../utils/tokenizer.js";
import { compactTokenCount } from "../../utils/contextUsageLine.js";
import type { SlashCommandResult } from "../types.js";

/**
 * Management commands (`/context`, `/permissions`, `/config`, `/memory`,
 * `/hooks`, `/agents`): read the real files and services, write through the
 * same mechanisms the rest of the CLI uses. Nothing here renders a control
 * that does not change behavior.
 *
 * `cwd`/`homeDir` are injectable so tests run against fixture trees instead
 * of the operator's home.
 */
export interface ManagementDeps {
  cwd?: string;
  homeDir?: string;
}

function cwdOf(deps: ManagementDeps): string {
  return deps.cwd ?? process.cwd();
}

/** Layer label for a settings file, by where it sits in the precedence list. */
function layerLabel(file: string, cwd: string): string {
  if (file.includes(`${path.sep}.claude${path.sep}`)) {
    return file.startsWith(cwd)
      ? "project (.claude, read-only)"
      : "user (.claude, read-only)";
  }
  if (file.startsWith(cwd)) {
    return file.includes("settings.local.json") ? "project-local" : "project";
  }
  return "user";
}

// ---------------------------------------------------------------------------
// /context
// ---------------------------------------------------------------------------

export function handleContext(): SlashCommandResult {
  const session = getCurrentSession();
  const usage = getSessionUsage();
  const model = services.model?.getState().model as
    Parameters<typeof getModelContextLimit>[0] | null | undefined;
  const limit = model ? getModelContextLimit(model) : undefined;

  // Breakdown by role from the local tokenizer: an estimate, labelled as
  // one. The provider-measured prompt size (when a request has completed)
  // is the number compaction decisions use, so it leads when present.
  const byRole = new Map<string, { items: number; tokens: number }>();
  let estimated = 0;
  for (const item of session.history) {
    const tokens = countChatHistoryItemTokens(
      item,
      (model ?? { model: "" }) as Parameters<
        typeof countChatHistoryItemTokens
      >[1],
    );
    estimated += tokens;
    const role = item.message.role;
    const bucket = byRole.get(role) ?? { items: 0, tokens: 0 };
    bucket.items += 1;
    bucket.tokens += tokens;
    byRole.set(role, bucket);
  }

  const lines: string[] = [];
  if (usage.promptTokens > 0) {
    lines.push(
      `Context (provider-measured, last request): ${compactTokenCount(usage.promptTokens)}${limit ? ` / ${compactTokenCount(limit)} (${((usage.promptTokens / limit) * 100).toFixed(1)}%)` : ""}`,
    );
  }
  lines.push(
    `History estimate (local tokenizer): ${compactTokenCount(estimated)} tokens across ${session.history.length} item(s)${limit ? ` of ${compactTokenCount(limit)} (${((estimated / limit) * 100).toFixed(1)}%)` : ""}`,
  );
  for (const [role, bucket] of [...byRole.entries()].sort(
    (a, b) => b[1].tokens - a[1].tokens,
  )) {
    lines.push(
      `  ${role}: ${compactTokenCount(bucket.tokens)} tokens (${bucket.items} item(s))`,
    );
  }
  if (usage.completionTokens > 0) {
    lines.push(
      `Output so far: ${compactTokenCount(usage.completionTokens)} tokens`,
    );
  }
  lines.push("Run /compact to summarise the history, /cost for spend.");
  return { output: lines.join("\n"), localOnly: true };
}

// ---------------------------------------------------------------------------
// /permissions
// ---------------------------------------------------------------------------

const PERMISSION_LISTS = ["allow", "ask", "deny"] as const;
type PermissionList = (typeof PERMISSION_LISTS)[number];

function listPermissions(deps: ManagementDeps): SlashCommandResult {
  const cwd = cwdOf(deps);
  const lines: string[] = [
    `Mode: ${services.toolPermissions.getCurrentMode()} (session)`,
  ];
  let any = false;
  for (const file of getEffectiveSettingsFilePaths(cwd, deps.homeDir)) {
    const settings = readSettingsFile(file);
    const permissions = settings?.permissions as
      Record<string, unknown> | undefined;
    if (!permissions) continue;
    for (const list of PERMISSION_LISTS) {
      const rules = permissions[list];
      if (!Array.isArray(rules)) continue;
      for (const rule of rules) {
        if (typeof rule !== "string") continue;
        any = true;
        lines.push(`  ${list}: ${rule}  [${layerLabel(file, cwd)}: ${file}]`);
      }
    }
  }
  if (!any) {
    lines.push("No permission rules in any settings layer.");
  }
  if (projectConfigFiles(cwd).length > 0 && !isProjectTrusted(cwd)) {
    lines.push(
      "Note: project settings exist but are not trusted, so their rules are not listed or applied. Re-run with --trust-project to apply them.",
    );
  }
  lines.push(
    "Add/remove: /permissions add|remove <allow|ask|deny> <rule> (writes user settings)",
    `Mode: /permissions mode <${PERMISSION_MODES.join("|")}>`,
  );
  return { output: lines.join("\n"), localOnly: true };
}

async function editPermissionRule(
  action: "add" | "remove",
  list: string | undefined,
  rule: string,
  deps: ManagementDeps,
): Promise<SlashCommandResult> {
  if (!PERMISSION_LISTS.includes(list as PermissionList) || !rule) {
    return {
      output: `Usage: /permissions ${action} <allow|ask|deny> <rule>`,
      localOnly: true,
    };
  }
  const permissionList = list as PermissionList;
  // A rule the loader cannot parse must never reach the shared file.
  try {
    parseToolPattern(
      rule,
      permissionList === "deny" ? "exclude" : permissionList,
    );
  } catch (error) {
    return {
      output: `Invalid rule ${rule}: ${(error as Error).message}`,
      localOnly: true,
    };
  }
  const file = getUserSettingsPath(deps.homeDir);
  let changed = false;
  await withPermissionWriteLock(`${file}.lock`, async () => {
    const settings = readSettingsFile(file) ?? {};
    const permissions = {
      ...((settings.permissions as Record<string, unknown>) ?? {}),
    };
    const current = Array.isArray(permissions[permissionList])
      ? [...(permissions[permissionList] as string[])]
      : [];
    const next =
      action === "add"
        ? current.includes(rule)
          ? current
          : [...current, rule]
        : current.filter((entry) => entry !== rule);
    changed = next.length !== current.length;
    if (!changed) return;
    permissions[permissionList] = next;
    fs.mkdirSync(path.dirname(file), { recursive: true });
    writeFileAtomically(
      file,
      `${JSON.stringify({ ...settings, permissions }, null, 2)}\n`,
    );
  });
  if (!changed) {
    return {
      output:
        action === "add"
          ? `${permissionList} rule already present in user settings: ${rule}`
          : `No ${permissionList} rule in user settings matching: ${rule} (rules in other layers are listed by /permissions list)`,
      localOnly: true,
    };
  }
  return {
    output: `${action === "add" ? "Added" : "Removed"} ${permissionList} rule ${rule} in ${file}. Applies to new sessions; the current session keeps its loaded policies.`,
    localOnly: true,
  };
}

export async function handlePermissions(
  args: string[] = [],
  deps: ManagementDeps = {},
): Promise<SlashCommandResult> {
  const sub = (args[0] ?? "list").trim().toLowerCase();
  if (sub === "list") return listPermissions(deps);
  if (sub === "add" || sub === "remove") {
    return editPermissionRule(
      sub,
      args[1],
      args.slice(2).join(" ").trim(),
      deps,
    );
  }
  if (sub === "mode") {
    const requested = (args[1] ?? "").trim();
    if (!requested) {
      return {
        output: `Mode: ${services.toolPermissions.getCurrentMode()}\nAvailable: ${PERMISSION_MODES.join(", ")}\nSwitch for this session: /permissions mode <mode>; persist as default: /config set defaultMode <mode>`,
        localOnly: true,
      };
    }
    if (!PERMISSION_MODES.includes(requested as PermissionMode)) {
      return {
        output: `Unknown mode ${requested}. Available: ${PERMISSION_MODES.join(", ")}`,
        localOnly: true,
      };
    }
    services.toolPermissions.switchMode(requested as PermissionMode);
    return {
      output: `Permission mode switched to ${requested} for this session. Persist with /config set defaultMode ${requested}.`,
      localOnly: true,
    };
  }
  return {
    output: "Usage: /permissions [list|add|remove|mode] …",
    localOnly: true,
  };
}

// ---------------------------------------------------------------------------
// /config
// ---------------------------------------------------------------------------

interface ConfigKeySpec {
  type: "string" | "boolean" | "string[]" | "enum";
  values?: readonly string[];
  hint: string;
}

/**
 * The settings keys TNT actually reads. Anything else is refused with this
 * list rather than written into a file no reader consults. Object-valued
 * sections (permissions, hooks, env) have their own commands.
 */
export const KNOWN_CONFIG_KEYS: Record<string, ConfigKeySpec> = {
  locale: { type: "enum", values: ["en", "zh-CN"], hint: "interface language" },
  outputStyle: {
    type: "string",
    hint: "output style name (see /output-style)",
  },
  defaultMode: {
    type: "enum",
    values: PERMISSION_MODES,
    hint: "permission mode at startup",
  },
  reasoningEffort: {
    type: "enum",
    values: ["off", "low", "medium", "high", "xhigh", "max", "default"],
    hint: "reasoning depth (see /think)",
  },
  userBrief: { type: "boolean", hint: "brief mode default" },
  "team.autoConvoke": { type: "boolean", hint: "auto-convoke teams" },
  disableAllHooks: { type: "boolean", hint: "disable every hook" },
  enabledPlugins: { type: "string[]", hint: "plugins allowed to load" },
  disabledHooks: {
    type: "string[]",
    hint: "hook identities turned off (see /hooks)",
  },
  notify: { type: "string[]", hint: "completion notification commands" },
};

function effectiveConfigValue(
  key: string,
  deps: ManagementDeps,
): { value: unknown; source?: string } {
  let value: unknown;
  let source: string | undefined;
  for (const file of getEffectiveSettingsFilePaths(cwdOf(deps), deps.homeDir)) {
    const settings = readSettingsFile(file);
    if (settings && key in settings) {
      value = settings[key];
      source = file;
    }
  }
  return { value, source };
}

function parseConfigValue(
  key: string,
  spec: ConfigKeySpec,
  raw: string,
): { value?: unknown; problem?: string } {
  switch (spec.type) {
    case "boolean":
      if (raw === "true") return { value: true };
      if (raw === "false") return { value: false };
      return { problem: `${key} expects true or false, got "${raw}"` };
    case "enum":
      return spec.values?.includes(raw)
        ? { value: raw }
        : {
            problem: `${key} expects one of ${spec.values?.join(", ")}, got "${raw}"`,
          };
    case "string[]":
      return {
        value: raw
          .split(",")
          .map((entry) => entry.trim())
          .filter((entry) => entry !== ""),
      };
    default:
      return raw ? { value: raw } : { problem: `${key} expects a value` };
  }
}

function configLayerFile(layer: string, deps: ManagementDeps): string | null {
  if (layer === "user") return getUserSettingsPath(deps.homeDir);
  if (layer === "project") return getProjectSettingsPath(cwdOf(deps));
  return null;
}

export function handleConfig(
  args: string[] = [],
  deps: ManagementDeps = {},
): SlashCommandResult {
  const sub = (args[0] ?? "list").trim().toLowerCase();

  if (sub === "list") {
    const lines = Object.entries(KNOWN_CONFIG_KEYS).map(([key, spec]) => {
      const { value, source } = effectiveConfigValue(key, deps);
      const shown = value === undefined ? "(unset)" : JSON.stringify(value);
      return `  ${key} = ${shown}${source ? `  [${source}]` : ""} — ${spec.hint}`;
    });
    return {
      output: [
        "Known settings keys:",
        ...lines,
        "Get/set: /config get <key> · /config set [--project] <key> <value> · /config unset [--project] <key>",
        "Permissions and hooks have their own commands: /permissions, /hooks.",
      ].join("\n"),
      localOnly: true,
    };
  }

  const layer = args.includes("--project") ? "project" : "user";
  const rest = args
    .slice(1)
    .filter((arg) => arg !== "--project" && arg !== "--user");
  const key = rest[0] ?? "";
  const spec = KNOWN_CONFIG_KEYS[key];
  if (!spec) {
    return {
      output: `Unknown settings key "${key}". Known keys: ${Object.keys(KNOWN_CONFIG_KEYS).join(", ")}`,
      localOnly: true,
    };
  }

  if (sub === "get") {
    const { value, source } = effectiveConfigValue(key, deps);
    return {
      output:
        value === undefined
          ? `${key} is unset in every layer (${spec.hint}).`
          : `${key} = ${JSON.stringify(value)}  [${source}]`,
      localOnly: true,
    };
  }

  const file = configLayerFile(layer, deps)!;
  if (sub === "set") {
    const parsed = parseConfigValue(key, spec, rest.slice(1).join(" ").trim());
    if (parsed.problem) return { output: parsed.problem, localOnly: true };
    writeSettingsValue(file, key, parsed.value);
    if (key === "locale") {
      // The one key that can take effect immediately; the rest are read at
      // startup or on the next session, which the output does not hide.
      setLocale(parsed.value as Locale);
    }
    const trustNote =
      layer === "project" && !isProjectTrusted(cwdOf(deps))
        ? " Project settings are not trusted yet, so this takes effect after --trust-project."
        : "";
    return {
      output: `Set ${key} = ${JSON.stringify(parsed.value)} in ${file} (${layer} layer).${trustNote}`,
      localOnly: true,
    };
  }
  if (sub === "unset") {
    const removed = deleteSettingsValue(file, key);
    return {
      output: removed
        ? `Removed ${key} from ${file} (${layer} layer).`
        : `${key} was not set in ${file} (${layer} layer).`,
      localOnly: true,
    };
  }
  return {
    output: "Usage: /config [list|get|set|unset] …",
    localOnly: true,
  };
}

// ---------------------------------------------------------------------------
// /memory
// ---------------------------------------------------------------------------

interface MemoryFile {
  label: string;
  path: string;
  kind: "memory" | "instructions";
}

function memoryFiles(deps: ManagementDeps): MemoryFile[] {
  const cwd = cwdOf(deps);
  const files: MemoryFile[] = [
    {
      label: "global memory",
      path: path.join(env.continueHome, "TNT.md"),
      kind: "memory",
    },
    {
      label: "project memory",
      path: path.join(cwd, ".tnt", "TNT.md"),
      kind: "memory",
    },
  ];
  for (const file of projectDocFiles(cwd).files) {
    files.push({
      label: "project instructions",
      path: file,
      kind: "instructions",
    });
  }
  return files;
}

export function handleMemory(
  args: string[] = [],
  deps: ManagementDeps = {},
): SlashCommandResult {
  const sub = (args[0] ?? "list").trim().toLowerCase();
  if (sub === "enable" || sub === "disable") {
    setMemoryEnabled(sub === "enable");
    return {
      output:
        sub === "enable"
          ? "Memory enabled: TNT.md files are injected into the system prompt."
          : "Memory disabled: TNT.md files stay on disk but are not injected.",
      localOnly: true,
    };
  }
  const files = memoryFiles(deps);
  if (sub === "show") {
    const selector = (args[1] ?? "").trim();
    const index = Number.parseInt(selector, 10);
    const file =
      Number.isInteger(index) && index >= 1
        ? files[index - 1]
        : files.find(
            (entry) =>
              entry.path === selector || path.basename(entry.path) === selector,
          );
    if (!file) {
      return {
        output: `No memory file matches "${selector}". Run /memory list first.`,
        localOnly: true,
      };
    }
    if (!fs.existsSync(file.path)) {
      return {
        output: `${file.path} does not exist yet. Create it to add ${file.label}.`,
        localOnly: true,
      };
    }
    const content = fs.readFileSync(file.path, "utf-8");
    const shown =
      content.length > 4000
        ? `${content.slice(0, 4000)}\n… (truncated, ${content.length} chars total)`
        : content;
    return {
      output: `${file.path} (${file.label}):\n\n${shown}\n\nEdit it at that path with your editor.`,
      localOnly: true,
    };
  }
  const lines = files.map((file, index) => {
    let detail = "not present";
    try {
      const stat = fs.statSync(file.path);
      const content = fs.readFileSync(file.path, "utf-8");
      const firstLine =
        content.split("\n").find((line) => line.trim() !== "") ?? "";
      detail = `${stat.size} bytes, ${content.split("\n").length} lines — ${firstLine.slice(0, 80)}`;
    } catch {
      // Absent is a state worth showing, with the path to create.
    }
    return `  ${index + 1}. ${file.path} [${file.label}] ${detail}`;
  });
  return {
    output: [
      `Memory injection: ${isMemoryEnabled() ? "enabled" : "disabled"} (/memory enable|disable)`,
      ...lines,
      "Show: /memory show <number>. Edit the file at its path; there is no in-CLI editor.",
    ].join("\n"),
    localOnly: true,
  };
}

// ---------------------------------------------------------------------------
// /hooks
// ---------------------------------------------------------------------------

export interface ListedHook {
  event: string;
  matcher?: string;
  handler: HookHandler;
  source: string;
  identity: string;
  disabled: boolean;
  /** The declaration itself carries `enabled: false`. */
  declaredOff: boolean;
}

function hookTarget(handler: HookHandler): string {
  return handler.type === "command"
    ? handler.command
    : handler.type === "http"
      ? handler.url
      : handler.prompt;
}

/** Every hook the loader would merge, in load order, with its source. */
export function listHooks(deps: ManagementDeps = {}): ListedHook[] {
  const cwd = cwdOf(deps);
  const disabledIdentities = loadDisabledHookIdentities(cwd, deps.homeDir);
  const listed: ListedHook[] = [];
  const collect = (
    hooks: Record<string, unknown> | undefined,
    source: string,
  ) => {
    if (!hooks) return;
    const events = [
      ...HOOK_EVENT_NAMES.filter((event) => event in hooks),
      ...Object.keys(hooks).filter(
        (event) => !(HOOK_EVENT_NAMES as readonly string[]).includes(event),
      ),
    ];
    for (const event of events) {
      const groups = hooks[event];
      if (!Array.isArray(groups)) continue;
      for (const group of groups) {
        const matcher =
          typeof group?.matcher === "string" ? group.matcher : undefined;
        const handlers = Array.isArray(group?.hooks) ? group.hooks : [];
        for (const handler of handlers) {
          if (!handler || typeof handler !== "object") continue;
          const identity = hookIdentity(event, matcher, handler as HookHandler);
          listed.push({
            event,
            matcher,
            handler: handler as HookHandler,
            source,
            identity,
            disabled: disabledIdentities.has(identity),
            declaredOff: (handler as HookHandler).enabled === false,
          });
        }
      }
    }
  };

  for (const file of getEffectiveSettingsFilePaths(cwd, deps.homeDir)) {
    const settings = readSettingsFile(file);
    collect(
      settings?.hooks as Record<string, unknown> | undefined,
      `${layerLabel(file, cwd)}: ${file}`,
    );
  }
  try {
    collect(loadAllPlugins().hooks.config as Record<string, unknown>, "plugin");
  } catch {
    // A broken plugin tree must not take the listing down with it.
  }
  return listed;
}

export function handleHooks(
  args: string[] = [],
  deps: ManagementDeps = {},
): SlashCommandResult {
  const sub = (args[0] ?? "list").trim().toLowerCase();
  const hooks = listHooks(deps);

  if (sub === "enable" || sub === "disable") {
    const index = Number.parseInt(args[1] ?? "", 10);
    const hook =
      Number.isInteger(index) && index >= 1 ? hooks[index - 1] : undefined;
    if (!hook) {
      return {
        output: `Usage: /hooks ${sub} <number from /hooks list>`,
        localOnly: true,
      };
    }
    if (sub === "enable" && hook.declaredOff && !hook.disabled) {
      return {
        output: `Hook ${index} is declared with "enabled": false in ${hook.source}; edit that declaration to enable it.`,
        localOnly: true,
      };
    }
    const file = getUserSettingsPath(deps.homeDir);
    const settings = readSettingsFile(file) ?? {};
    const current = Array.isArray(settings[DISABLED_HOOKS_KEY])
      ? (settings[DISABLED_HOOKS_KEY] as string[])
      : [];
    const next =
      sub === "disable"
        ? [...new Set([...current, hook.identity])]
        : current.filter((entry) => entry !== hook.identity);
    writeSettingsValue(file, DISABLED_HOOKS_KEY, next);
    return {
      output: `${sub === "disable" ? "Disabled" : "Enabled"} hook ${index} (${hook.event}: ${hookTarget(hook.handler)}). The loader honours this from the next session.`,
      localOnly: true,
    };
  }

  if (hooks.length === 0) {
    return {
      output:
        'No hooks configured. Add them under "hooks" in a settings.json (see /config list for layers).',
      localOnly: true,
    };
  }
  const lines = hooks.map((hook, index) => {
    const state = hook.disabled || hook.declaredOff ? "disabled" : "enabled";
    const matcher = hook.matcher ? ` [${hook.matcher}]` : "";
    return `  ${index + 1}. ${hook.event}${matcher} ${hook.handler.type}: ${hookTarget(hook.handler)} [${state}] (${hook.source})`;
  });
  return {
    output: [
      t("cmd.hooks.list"),
      ...lines,
      "Toggle: /hooks enable|disable <number>",
    ].join("\n"),
    localOnly: true,
  };
}

// ---------------------------------------------------------------------------
// /agents
// ---------------------------------------------------------------------------

export function handleAgents(
  _args: string[] = [],
  deps: ManagementDeps = {},
): SlashCommandResult {
  const cwd = cwdOf(deps);
  const lines: string[] = ["Agents:"];

  for (const agent of BUILT_IN_AGENTS) {
    const enabled = isSubagentEnabled(subagentStateKey("builtin", agent.name));
    lines.push(
      `  ${agent.name} [built-in${enabled ? "" : ", disabled"}] - ${agent.description}`,
    );
  }
  for (const agent of loadMarkdownAgents(cwd, deps.homeDir)) {
    const enabled = markdownAgentIsEnabled(agent);
    lines.push(
      `  ${agent.name} [${agent.scope} markdown${enabled ? "" : ", disabled"}] - ${agent.description} (${agent.path})`,
    );
  }
  try {
    for (const agent of loadAllPlugins().agents) {
      lines.push(`  ${agent.name} [plugin] - ${agent.description ?? ""}`);
    }
  } catch {
    // Plugin agents are one source of three; a broken tree keeps the rest.
  }
  return { output: lines.join("\n"), localOnly: true };
}
