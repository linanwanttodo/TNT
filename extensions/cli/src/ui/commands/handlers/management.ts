import fs from "fs";
import path from "path";

import {
  setLocale,
  t,
  type Locale,
  type TranslationKey,
} from "core/i18n/index.js";
import {
  deleteSettingsValue,
  getEffectiveSettingsFilePaths,
  getProjectSettingsPath,
  getUserSettingsPath,
  readSettingsFile,
  writeSettingsValue,
} from "core/settings/settingsFiles.js";
import { writeFileAtomically } from "core/util/atomicWrite.js";

import { isProjectTrusted, projectConfigFiles } from "../../../config/trust.js";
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
      t("context.provider", {
        tokens: compactTokenCount(usage.promptTokens),
        limit: limit
          ? t("context.limit", {
              limit: compactTokenCount(limit),
              percent: ((usage.promptTokens / limit) * 100).toFixed(1),
            })
          : "",
      }),
    );
  }
  lines.push(
    t("context.history", {
      tokens: compactTokenCount(estimated),
      items: session.history.length,
      limit: limit
        ? t("context.historyLimit", {
            limit: compactTokenCount(limit),
            percent: ((estimated / limit) * 100).toFixed(1),
          })
        : "",
    }),
  );
  for (const [role, bucket] of [...byRole.entries()].sort(
    (a, b) => b[1].tokens - a[1].tokens,
  )) {
    lines.push(
      t("context.role", {
        role,
        tokens: compactTokenCount(bucket.tokens),
        items: bucket.items,
      }),
    );
  }
  if (usage.completionTokens > 0) {
    lines.push(
      t("context.output", {
        tokens: compactTokenCount(usage.completionTokens),
      }),
    );
  }
  lines.push(t("context.hint"));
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
    t("permissions.mode", {
      mode: services.toolPermissions.getCurrentMode(),
    }),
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
        lines.push(
          t("permissions.rule", {
            list,
            rule,
            layer: layerLabel(file, cwd),
            file,
          }),
        );
      }
    }
  }
  if (!any) {
    lines.push(t("permissions.none"));
  }
  if (projectConfigFiles(cwd).length > 0 && !isProjectTrusted(cwd)) {
    lines.push(t("permissions.untrusted"));
  }
  lines.push(
    t("permissions.usageList"),
    t("permissions.modeUsage", { modes: PERMISSION_MODES.join("|") }),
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
      output: t("permissions.editUsage", { action }),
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
      output: t("permissions.invalidRule", {
        rule,
        message: (error as Error).message,
      }),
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
          ? t("permissions.alreadyPresent", { list: permissionList, rule })
          : t("permissions.notFound", { list: permissionList, rule }),
      localOnly: true,
    };
  }
  return {
    output: t(action === "add" ? "permissions.added" : "permissions.removed", {
      list: permissionList,
      rule,
      file,
    }),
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
        output: t("permissions.modeStatus", {
          mode: services.toolPermissions.getCurrentMode(),
          modes: PERMISSION_MODES.join(", "),
        }),
        localOnly: true,
      };
    }
    if (!PERMISSION_MODES.includes(requested as PermissionMode)) {
      return {
        output: t("permissions.modeUnknown", {
          mode: requested,
          modes: PERMISSION_MODES.join(", "),
        }),
        localOnly: true,
      };
    }
    services.toolPermissions.switchMode(requested as PermissionMode);
    return {
      output: t("permissions.modeSwitched", { mode: requested }),
      localOnly: true,
    };
  }
  return {
    output: t("permissions.usage"),
    localOnly: true,
  };
}

// ---------------------------------------------------------------------------
// /config
// ---------------------------------------------------------------------------

interface ConfigKeySpec {
  type: "string" | "boolean" | "string[]" | "enum";
  values?: readonly string[];
  hint: TranslationKey;
}

/**
 * The settings keys TNT actually reads. Anything else is refused with this
 * list rather than written into a file no reader consults. Object-valued
 * sections (permissions, hooks, env) have their own commands.
 */
export const KNOWN_CONFIG_KEYS: Record<string, ConfigKeySpec> = {
  locale: {
    type: "enum",
    values: ["en", "zh-CN"],
    hint: "config.hint.locale",
  },
  outputStyle: {
    type: "string",
    hint: "config.hint.outputStyle",
  },
  defaultMode: {
    type: "enum",
    values: PERMISSION_MODES,
    hint: "config.hint.defaultMode",
  },
  reasoningEffort: {
    type: "enum",
    values: ["off", "low", "medium", "high", "xhigh", "max", "default"],
    hint: "config.hint.reasoningEffort",
  },
  userBrief: { type: "boolean", hint: "config.hint.userBrief" },
  "team.autoConvoke": { type: "boolean", hint: "config.hint.teamAutoConvoke" },
  disableAllHooks: { type: "boolean", hint: "config.hint.disableAllHooks" },
  enabledPlugins: { type: "string[]", hint: "config.hint.enabledPlugins" },
  disabledHooks: {
    type: "string[]",
    hint: "config.hint.disabledHooks",
  },
  notify: { type: "string[]", hint: "config.hint.notify" },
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
      return {
        problem: t("config.booleanExpected", { key, raw }),
      };
    case "enum":
      return spec.values?.includes(raw)
        ? { value: raw }
        : {
            problem: t("config.enumExpected", {
              key,
              values: spec.values?.join(", ") ?? "",
              raw,
            }),
          };
    case "string[]":
      return {
        value: raw
          .split(",")
          .map((entry) => entry.trim())
          .filter((entry) => entry !== ""),
      };
    default:
      return raw
        ? { value: raw }
        : { problem: t("config.stringExpected", { key }) };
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
      const shown =
        value === undefined ? t("config.unsetValue") : JSON.stringify(value);
      return t("config.line", {
        key,
        value: shown,
        source: source ? t("config.source", { source }) : "",
        hint: t(spec.hint),
      });
    });
    return {
      output: [
        t("config.knownKeys"),
        ...lines,
        t("config.hint.getSet"),
        t("config.hint.otherCommands"),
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
      output: t("config.unknownKey", {
        key,
        keys: Object.keys(KNOWN_CONFIG_KEYS).join(", "),
      }),
      localOnly: true,
    };
  }

  if (sub === "get") {
    const { value, source } = effectiveConfigValue(key, deps);
    return {
      output:
        value === undefined
          ? t("config.unsetEverywhere", { key, hint: t(spec.hint) })
          : t("config.valueOf", {
              key,
              value: JSON.stringify(value),
              source: source ?? "",
            }),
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
        ? t("config.trustedNote")
        : "";
    return {
      output: t("config.setDone", {
        key,
        value: JSON.stringify(parsed.value),
        file,
        layer,
        trustNote,
      }),
      localOnly: true,
    };
  }
  if (sub === "unset") {
    const removed = deleteSettingsValue(file, key);
    return {
      output: removed
        ? t("config.removed", { key, file, layer })
        : t("config.notSet", { key, file, layer }),
      localOnly: true,
    };
  }
  return {
    output: t("config.usage"),
    localOnly: true,
  };
}
