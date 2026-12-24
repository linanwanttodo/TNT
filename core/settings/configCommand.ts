/**
 * Shared `/config` executor: the CLI text command and the TUI config panel
 * both go through here, so browsing/editing common settings behaves the
 * same in either surface. Leaf module: no Node imports, hosts inject the
 * settings load/write ports.
 */

import {
  contextWindowValueError,
  MAX_CONTEXT_WINDOW_TOKENS,
  MIN_CONTEXT_WINDOW_TOKENS,
} from "./contextWindow.js";

export interface CommonSettingField {
  key: string;
  label: string;
  labelZh: string;
  type: "enum" | "boolean" | "number" | "string";
  options?: string[];
  defaultValue?: unknown;
  min?: number;
  max?: number;
}

export const COMMON_SETTING_FIELDS: CommonSettingField[] = [
  {
    key: "permissions.defaultMode",
    label: "Default permission mode",
    labelZh: "默认权限模式",
    type: "enum",
    options: [
      "default",
      "acceptEdits",
      "plan",
      "auto",
      "dontAsk",
      "bypassPermissions",
    ],
    defaultValue: "auto",
  },
  {
    key: "language",
    label: "Language",
    labelZh: "语言",
    type: "enum",
    options: ["zh-CN", "en"],
  },
  {
    key: "reasoningEffort",
    label: "Reasoning effort",
    labelZh: "推理强度",
    type: "enum",
    options: ["off", "low", "medium", "high", "xhigh", "max"],
  },
  {
    key: "model",
    label: "Default model",
    labelZh: "默认模型",
    type: "string",
  },
  {
    key: "context.contextWindow",
    label: "Context window (tokens)",
    labelZh: "上下文窗口（tokens）",
    type: "number",
    min: MIN_CONTEXT_WINDOW_TOKENS,
    max: MAX_CONTEXT_WINDOW_TOKENS,
  },
  {
    key: "ui.fontSize",
    label: "Font size",
    labelZh: "字号",
    type: "number",
    defaultValue: 14,
  },
  {
    key: "ui.codeWrap",
    label: "Wrap code",
    labelZh: "代码换行",
    type: "boolean",
    defaultValue: true,
  },
  {
    key: "ui.submitWithCtrlEnter",
    label: "Submit with Ctrl+Enter",
    labelZh: "Ctrl+Enter 发送",
    type: "boolean",
    // Unified default (audit #20): GUI editor, settings page and /config
    // all default to Ctrl/Cmd+Enter to send.
    defaultValue: true,
  },
  {
    key: "ui.usageSummary",
    label: "Usage summary",
    labelZh: "用量摘要",
    type: "enum",
    options: ["auto", "always", "never"],
    defaultValue: "auto",
  },
  {
    key: "autocomplete.enabled",
    label: "Autocomplete",
    labelZh: "自动补全",
    type: "boolean",
    defaultValue: true,
  },
  {
    key: "telemetry.enabled",
    label: "Telemetry",
    labelZh: "遥测",
    type: "boolean",
    defaultValue: true,
  },
  {
    key: "cleanupPeriodDays",
    label: "Session cleanup days",
    labelZh: "会话保留天数",
    type: "number",
    defaultValue: 90,
  },
];

export type SettingsLayerName = "user" | "project" | "local";

export interface ConfigCommandPorts {
  load: () => {
    settings: Record<string, unknown>;
    sources?: Record<string, { scope: string }>;
  };
  write: (key: string, value: unknown, layer: SettingsLayerName) => void;
}

export interface ConfigCommandResult {
  output?: string;
  openPanel?: boolean;
}

export function settingsValueAt(
  settings: Record<string, unknown>,
  key: string,
): unknown {
  let cursor: unknown = settings;
  for (const part of key.split(".")) {
    if (!cursor || typeof cursor !== "object") return undefined;
    cursor = (cursor as Record<string, unknown>)[part];
  }
  return cursor;
}

export function formatSettingValue(value: unknown): string {
  if (value === undefined) return "(unset)";
  if (typeof value === "string") return value;
  return JSON.stringify(value);
}

const SECRET_KEY_PATTERN =
  /^(apiKey|api_key|secret|token|password|passwd|authorization)$/i;

/**
 * Redact a settings value for display (audit #20): `/config get models`
 * or `/config get env` must never print plaintext keys into the session
 * transcript. $env/$secret references pass through (they name a secret,
 * they are not one); `env` values are masked wholesale.
 *
 * The wholesale rule applies at any depth and to dotted paths into the
 * table: `/config get env.MY_CUSTOM` used to echo the value in
 * plaintext because only the last path segment was inspected and
 * `MY_CUSTOM` matches no secret-name pattern (re-audit #20). Any key
 * with an `env` segment — `env`, `env.<name>`, `mcpServers.x.env.<name>`
 * — masks every string at or below it, exactly like the whole table.
 */
export function redactSettingValueForDisplay(
  key: string,
  value: unknown,
): unknown {
  const visit = (node: unknown, nodeKey: string, inEnv: boolean): unknown => {
    if (typeof node === "string") {
      return node.length > 0 && (inEnv || SECRET_KEY_PATTERN.test(nodeKey))
        ? "********"
        : node;
    }
    if (Array.isArray(node)) {
      return node.map((entry) => visit(entry, nodeKey, inEnv));
    }
    if (node && typeof node === "object") {
      const out: Record<string, unknown> = {};
      for (const [childKey, childValue] of Object.entries(
        node as Record<string, unknown>,
      )) {
        out[childKey] = visit(
          childValue,
          childKey,
          inEnv || childKey === "env",
        );
      }
      return out;
    }
    return node;
  };
  const segments = key.split(".");
  const lastSegment = segments[segments.length - 1] ?? key;
  return visit(value, lastSegment, segments.includes("env"));
}

/** Next value when cycling a field in the panel; undefined = not cyclable. */
export function cycleSettingValue(
  field: CommonSettingField,
  current: unknown,
): unknown {
  if (field.type === "boolean") {
    return !(current ?? field.defaultValue ?? false);
  }
  if (field.type === "enum" && field.options?.length) {
    const index = field.options.indexOf(String(current ?? field.defaultValue));
    return field.options[(index + 1) % field.options.length];
  }
  return undefined;
}

function parseValue(field: CommonSettingField, raw: string): unknown {
  if (field.type === "boolean") {
    if (["true", "on", "yes", "1"].includes(raw.toLowerCase())) return true;
    if (["false", "off", "no", "0"].includes(raw.toLowerCase())) return false;
    throw new Error(`${field.key} expects true or false, got "${raw}"`);
  }
  if (field.type === "number") {
    const value = Number(raw);
    if (!Number.isFinite(value)) {
      throw new Error(`${field.key} expects a number, got "${raw}"`);
    }
    if (field.key === "context.contextWindow") {
      const windowError = contextWindowValueError(value);
      if (windowError) throw new Error(`${field.key} ${windowError}`);
    }
    if (field.min !== undefined && value < field.min) {
      throw new Error(
        `${field.key} must be at least ${field.min}, got ${value}`,
      );
    }
    if (field.max !== undefined && value > field.max) {
      throw new Error(
        `${field.key} must be at most ${field.max}, got ${value}`,
      );
    }
    return value;
  }
  if (field.type === "enum" && field.options && !field.options.includes(raw)) {
    throw new Error(
      `${field.key} expects one of ${field.options.join("|")}, got "${raw}"`,
    );
  }
  return raw;
}

export function listCommonSettings(
  ports: ConfigCommandPorts,
  zh = false,
): string {
  const { settings, sources } = ports.load();
  const lines = COMMON_SETTING_FIELDS.map((field) => {
    const value = settingsValueAt(settings, field.key);
    const source = sources?.[field.key]?.scope ?? "default";
    return `${field.key} = ${formatSettingValue(value ?? field.defaultValue)}  [${source}]  ${zh ? field.labelZh : field.label}`;
  });
  return lines.join("\n");
}

function parseLayerFlags(rest: string[]): {
  positionals: string[];
  layer: SettingsLayerName;
  error?: string;
} {
  let layer: SettingsLayerName = "user";
  const positionals: string[] = [];
  for (let i = 0; i < rest.length; i++) {
    const arg = rest[i];
    if (arg === "--layer") {
      const candidate = rest[++i];
      if (!candidate || !["user", "project", "local"].includes(candidate)) {
        return {
          positionals,
          layer,
          error: `--layer expects user|project|local, got "${candidate ?? ""}"`,
        };
      }
      layer = candidate as SettingsLayerName;
    } else if (arg === "--project") {
      layer = "project";
    } else if (arg === "--user") {
      layer = "user";
    } else if (arg === "--local") {
      layer = "local";
    } else {
      positionals.push(arg);
    }
  }
  return { positionals, layer };
}

/**
 * `/config` opens the panel; `/config list|get <key>|set <key> <value>|unset
 * <key> [--layer user|project|local]` is the text form. Both share this
 * executor.
 */
export function executeConfigCommand(
  args: string[],
  ports: ConfigCommandPorts,
  zh = false,
): ConfigCommandResult {
  const [sub, ...rest] = args;
  if (!sub) return { openPanel: true };
  if (sub === "list") return { output: listCommonSettings(ports, zh) };
  if (sub === "get") {
    const key = rest[0];
    if (!key) return { output: "Usage: /config get <key>" };
    const { settings, sources } = ports.load();
    const field = COMMON_SETTING_FIELDS.find((entry) => entry.key === key);
    const value = settingsValueAt(settings, key) ?? field?.defaultValue;
    const source = sources?.[key]?.scope ?? "default";
    return {
      output: `${key} = ${formatSettingValue(
        redactSettingValueForDisplay(key, value),
      )}  [${source}]`,
    };
  }
  if (sub === "set") {
    const parsedArgs = parseLayerFlags(rest);
    if (parsedArgs.error) return { output: parsedArgs.error };
    const [key, ...valueParts] = parsedArgs.positionals;
    const field = COMMON_SETTING_FIELDS.find((entry) => entry.key === key);
    if (!field) {
      return {
        output: `Unknown setting "${key ?? ""}". Known: ${COMMON_SETTING_FIELDS.map((entry) => entry.key).join(", ")}`,
      };
    }
    const raw = valueParts.join(" ").trim();
    if (!raw)
      return {
        output: `Usage: /config set ${key} <value> [--layer user|project|local]`,
      };
    try {
      const value = parseValue(field, raw);
      ports.write(key, value, parsedArgs.layer);
      return {
        output: `${key} = ${formatSettingValue(value)}  [${parsedArgs.layer}]`,
      };
    } catch (error) {
      return { output: error instanceof Error ? error.message : String(error) };
    }
  }
  if (sub === "unset") {
    const parsedArgs = parseLayerFlags(rest);
    if (parsedArgs.error) return { output: parsedArgs.error };
    const key = parsedArgs.positionals[0];
    if (!key) return { output: "Usage: /config unset <key>" };
    const field = COMMON_SETTING_FIELDS.find((entry) => entry.key === key);
    if (!field) {
      return {
        output: `Unknown setting "${key ?? ""}". Known: ${COMMON_SETTING_FIELDS.map((entry) => entry.key).join(", ")}`,
      };
    }
    const { settings } = ports.load();
    const current = settingsValueAt(settings, key);
    try {
      ports.write(key, undefined, parsedArgs.layer);
    } catch (error) {
      return { output: error instanceof Error ? error.message : String(error) };
    }
    return {
      output:
        current === undefined
          ? `${key} was not set in the ${parsedArgs.layer} layer.`
          : `Removed ${key} from the ${parsedArgs.layer} layer.`,
    };
  }
  return {
    output:
      "Usage: /config [list | get <key> | set <key> <value> | unset <key> [--layer user|project|local]]",
  };
}
