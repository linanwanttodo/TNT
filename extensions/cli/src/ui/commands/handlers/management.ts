import fs from "fs";
import path from "path";

import { writeFileAtomically } from "core/util/atomicWrite.js";

import {
  deleteSettingsValue,
  getEffectiveSettingsFilePaths,
  getProjectSettingsPath,
  getUserSettingsPath,
  readSettingsFile,
  writeSettingsValue,
} from "../../../config/settingsFiles.js";
import { isProjectTrusted, projectConfigFiles } from "../../../config/trust.js";
import { setLocale, type Locale } from "../../../i18n/index.js";
import { parseToolPattern } from "../../../permissions/permissionsYamlLoader.js";
import { withPermissionWriteLock } from "../../../permissions/permissionWriteLock.js";
import {
  PERMISSION_MODES,
  type PermissionMode,
} from "../../../permissions/types.js";
import { services } from "../../../services/index.js";
import { getCurrentSession, getSessionUsage } from "../../../session/index.js";
import {
  countChatHistoryItemTokens,
  getModelContextLimit,
} from "../../../utils/tokenizer.js";
import { compactTokenCount } from "../../utils/contextUsageLine.js";
import type { SlashCommandResult } from "../types.js";

import { cwdOf, layerLabel, type ManagementDeps } from "./managementHelpers.js";

export type { ManagementDeps } from "./managementHelpers.js";
export { handleMemory } from "./managementMemory.js";
export {
  handleAgents,
  handleHooks,
  listHooks,
  type ListedHook,
} from "./managementHooksAgents.js";

/**
 * Management commands (`/context`, `/permissions`, `/config`, `/memory`,
 * `/hooks`, `/agents`): read the real files and services, write through the
 * same mechanisms the rest of the CLI uses. Nothing here renders a control
 * that does not change behavior.
 *
 * `cwd`/`homeDir` are injectable so tests run against fixture trees instead
 * of the operator's home.
 */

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
