import { z } from "zod";

import { contextWindowValueError } from "./contextWindow.js";

/**
 * Unified settings schema (design: tnt-unified-settings-design.md §2.2).
 *
 * Leaf module: no Node imports, safe for the GUI to import types from.
 * Validation is per-field degradation — a bad field is dropped and reported
 * with its key, the rest of the file survives. Unknown keys pass through at
 * every level so hand edits and external-agent fields coexist.
 */

export type SecretRef = { $env: string } | { $secret: string };
export type ApiKeyValue = string | SecretRef;

export interface SettingsModel {
  name: string;
  provider?: string;
  model?: string;
  apiBase?: string;
  apiKey?: ApiKeyValue;
  roles?: string[];
  capabilities?: Record<string, unknown>;
  completionOptions?: Record<string, unknown>;
  requestOptions?: Record<string, unknown>;
  chatOptions?: Record<string, unknown>;
  [key: string]: unknown;
}

export interface SettingsProvider {
  apiBase?: string;
  apiKey?: ApiKeyValue;
  [key: string]: unknown;
}

export interface SettingsPermissions {
  defaultMode?: string;
  allow?: string[];
  ask?: string[];
  deny?: string[];
  additionalDirectories?: string[];
  [key: string]: unknown;
}

export type SettingsCacheRetention = "short" | "long" | "none";

export type SettingsAdvisorMode = "session" | "model" | "agent";

/**
 * How the advisor picks the model that reviews the work. `mode` unset keeps
 * the long-standing rule: a model declaring the advisor role reviews,
 * otherwise the session model does.
 */
export interface SettingsAdvisor {
  mode?: SettingsAdvisorMode;
  /** Configured model name used when `mode` is "model". */
  model?: string;
  [key: string]: unknown;
}

/**
 * Context and prompt-cache tuning. Every field is optional; an unset
 * field keeps the product default, and an invalid value is dropped
 * rather than rejecting the whole settings file.
 */
export interface SettingsContext {
  cacheRetention?: SettingsCacheRetention;
  cacheTtlMs?: number;
  cacheTtl?: string;
  compactRatio?: number;
  retainRatio?: number;
  compactCeilingTokens?: number;
  retainCeilingTokens?: number;
  keepRecentTokens?: number;
  reserveTokens?: number;
  reserveOutputTokens?: number;
  outputHeadroomTokens?: number;
  /**
   * Global override for the model context window, in tokens. It wins over
   * model metadata; a per-model `contextLength` wins over it. Unset keeps
   * the metadata value (or the 200k default for an unknown model).
   */
  contextWindow?: number;
  defaultContextLength?: number;
  ollamaContextLength?: number;
  /**
   * Fraction of the compaction trigger at which a background summary is
   * prepared so the trigger itself does not block (default 0.7; 0 off).
   */
  prepareRatio?: number;
  /** Background summary timeout in milliseconds. */
  prepareTimeoutMs?: number;
}

export interface SettingsUi {
  theme?: string;
  fontSize?: number;
  codeWrap?: boolean;
  submitWithCtrlEnter?: boolean;
  usageSummary?: string;
  newMessages?: string;
  queuedMessages?: string;
  showSessionTabs?: boolean;
  [key: string]: unknown;
}

export interface TntSettings {
  models?: SettingsModel[];
  model?: string;
  modelRoles?: Record<string, string>;
  providers?: Record<string, SettingsProvider>;
  permissions?: SettingsPermissions;
  context?: SettingsContext;
  hooks?: Record<string, unknown[]>;
  disableAllHooks?: boolean;
  env?: Record<string, string>;
  language?: string;
  outputStyle?: string;
  reasoningEffort?: string;
  /** Code Mode read-only pilot opt-in (default off). */
  codeMode?: boolean;
  enabledPlugins?: Record<string, boolean>;
  enabledMcpServers?: Record<string, boolean>;
  notify?: string[];
  userBrief?: boolean;
  team?: { autoConvoke?: boolean; [key: string]: unknown };
  memory?: { enabled?: boolean; [key: string]: unknown };
  advisor?: SettingsAdvisor;
  tools?: {
    disabled?: string[];
    alwaysAllow?: string[];
    [key: string]: unknown;
  };
  commands?: { disabled?: string[]; [key: string]: unknown };
  skills?: { disabled?: string[]; [key: string]: unknown };
  subagents?: Record<
    string,
    { enabled?: boolean; model?: string; [key: string]: unknown }
  >;
  ui?: SettingsUi;
  autocomplete?: {
    enabled?: boolean;
    multiline?: boolean | string;
    timeout?: number;
    debounce?: number;
    [key: string]: unknown;
  };
  indexing?: { enabled?: boolean; [key: string]: unknown };
  telemetry?: { enabled?: boolean; [key: string]: unknown };
  /** Compatibility projection of `language`, filled by the merge layer. */
  locale?: string;
  /** Compatibility projection of `permissions.defaultMode` (default "auto"). */
  defaultMode?: string;
  [key: string]: unknown;
}

export type SettingsScope = "user" | "project" | "local";

export interface SettingsValidationError {
  key: string;
  message: string;
}

const secretRefSchema = z.union([
  z.object({ $env: z.string().min(1) }).passthrough(),
  z.object({ $secret: z.string().min(1) }).passthrough(),
]);
const apiKeySchema = z.union([z.string(), secretRefSchema]);
const recordSchema = z.record(z.string(), z.unknown());
const contextWindowSchema = z.any().superRefine((value, ctx) => {
  const error = contextWindowValueError(value);
  if (error) ctx.addIssue({ code: z.ZodIssueCode.custom, message: error });
});

// A model's own contextLength may legitimately be small (tiny local models),
// so it is only required to be a positive whole token count; the global
// context.contextWindow keeps its stricter lower bound.
const modelContextLengthSchema = z.any().superRefine((value, ctx) => {
  if (
    typeof value !== "number" ||
    !Number.isFinite(value) ||
    !Number.isInteger(value) ||
    value <= 0 ||
    value > 10_000_000
  ) {
    ctx.addIssue({
      code: z.ZodIssueCode.custom,
      message: "must be an integer between 1 and 10000000 tokens",
    });
  }
});

function isRecord(value: unknown): value is Record<string, unknown> {
  return !!value && typeof value === "object" && !Array.isArray(value);
}

/**
 * Validate one settings layer. Bad known fields are dropped individually and
 * reported; unknown keys pass through untouched. In project/local scope a
 * plaintext string apiKey (models[] or providers.*) is rejected — those
 * layers are committable/shareable, secrets must be $env/$secret refs.
 */
export function validateSettingsLayer(
  raw: unknown,
  scope: SettingsScope,
): { settings: TntSettings; errors: SettingsValidationError[] } {
  const errors: SettingsValidationError[] = [];
  if (!isRecord(raw)) {
    return {
      settings: {},
      errors:
        raw === undefined || raw === null
          ? []
          : [{ key: "", message: "settings root must be an object" }],
    };
  }

  const settings: Record<string, unknown> = { ...raw };

  const check = (
    key: string,
    schema: z.ZodTypeAny,
    value: unknown,
  ): boolean => {
    const result = schema.safeParse(value);
    if (result.success) return true;
    errors.push({
      key,
      message: result.error.issues.map((issue) => issue.message).join("; "),
    });
    return false;
  };

  /** Validate known subfields of an object field, dropping only bad ones. */
  const checkObject = (
    key: string,
    fields: Record<string, z.ZodTypeAny>,
  ): void => {
    const value = settings[key];
    if (value === undefined) return;
    if (!isRecord(value)) {
      errors.push({ key, message: "must be an object" });
      delete settings[key];
      return;
    }
    const cleaned = { ...value };
    for (const [field, schema] of Object.entries(fields)) {
      if (cleaned[field] === undefined) continue;
      if (!check(`${key}.${field}`, schema, cleaned[field])) {
        delete cleaned[field];
      }
    }
    settings[key] = cleaned;
  };

  const checkScalar = (key: string, schema: z.ZodTypeAny): void => {
    if (settings[key] === undefined) return;
    if (!check(key, schema, settings[key])) delete settings[key];
  };

  /**
   * String-array fields degrade per entry, never as a whole (audit #15):
   * a bare string coerces to a one-element array and non-string entries
   * are dropped individually, each with a visible error. This matters
   * most for permissions.deny — deleting the whole list on a type error
   * is fail-open. Only a value with no parseable entries at all (e.g. a
   * number) removes the field, and that error is reported too.
   */
  const sanitizeStringArray = (
    key: string,
    value: unknown,
  ): string[] | undefined => {
    if (typeof value === "string") {
      errors.push({
        key,
        message: "must be an array of strings; coerced the single string",
      });
      return [value];
    }
    if (!Array.isArray(value)) {
      errors.push({ key, message: "must be an array of strings" });
      return undefined;
    }
    const cleaned: string[] = [];
    value.forEach((entry, index) => {
      if (typeof entry === "string") cleaned.push(entry);
      else {
        errors.push({
          key: `${key}[${index}]`,
          message: "must be a string; entry dropped, other entries kept",
        });
      }
    });
    return cleaned;
  };

  /** Like checkObject, but string-array subfields sanitize per entry. */
  const checkObjectWithStringArrays = (
    key: string,
    fields: Record<string, z.ZodTypeAny>,
    stringArrayFields: string[],
  ): void => {
    const value = settings[key];
    if (value === undefined) return;
    if (!isRecord(value)) {
      errors.push({ key, message: "must be an object" });
      delete settings[key];
      return;
    }
    const cleaned = { ...value };
    for (const field of stringArrayFields) {
      if (cleaned[field] === undefined) continue;
      const sanitized = sanitizeStringArray(`${key}.${field}`, cleaned[field]);
      if (sanitized === undefined) delete cleaned[field];
      else cleaned[field] = sanitized;
    }
    for (const [field, schema] of Object.entries(fields)) {
      if (cleaned[field] === undefined) continue;
      if (!check(`${key}.${field}`, schema, cleaned[field])) {
        delete cleaned[field];
      }
    }
    settings[key] = cleaned;
  };

  // --- models -------------------------------------------------------------
  if (settings.models !== undefined) {
    if (!Array.isArray(settings.models)) {
      errors.push({ key: "models", message: "must be an array" });
      delete settings.models;
    } else {
      const models: Record<string, unknown>[] = [];
      settings.models.forEach((entry, index) => {
        if (!isRecord(entry) || typeof entry.name !== "string" || !entry.name) {
          errors.push({
            key: `models[${index}]`,
            message: "model entry must be an object with a string name",
          });
          return;
        }
        const model = { ...entry };
        const label = `models[${entry.name}]`;
        const fields: Record<string, z.ZodTypeAny> = {
          provider: z.string(),
          model: z.string(),
          apiBase: z.string(),
          apiKey: apiKeySchema,
          contextLength: modelContextLengthSchema,
          capabilities: recordSchema,
          completionOptions: recordSchema,
          requestOptions: recordSchema,
          chatOptions: recordSchema,
        };
        for (const [field, schema] of Object.entries(fields)) {
          if (model[field] === undefined) continue;
          if (!check(`${label}.${field}`, schema, model[field])) {
            delete model[field];
          }
        }
        if (model.roles !== undefined) {
          const roles = sanitizeStringArray(`${label}.roles`, model.roles);
          if (roles === undefined) delete model.roles;
          else model.roles = roles;
        }
        if (scope !== "user" && typeof model.apiKey === "string") {
          errors.push({
            key: `${label}.apiKey`,
            message:
              'plaintext apiKey is not allowed in project/local settings; use {"$env": "NAME"} or {"$secret": "name"}',
          });
          delete model.apiKey;
        }
        models.push(model);
      });
      settings.models = models;
    }
  }

  // --- providers ----------------------------------------------------------
  if (settings.providers !== undefined) {
    if (!isRecord(settings.providers)) {
      errors.push({ key: "providers", message: "must be an object" });
      delete settings.providers;
    } else {
      const providers: Record<string, unknown> = {};
      for (const [name, entry] of Object.entries(settings.providers)) {
        if (!isRecord(entry)) {
          errors.push({
            key: `providers.${name}`,
            message: "must be an object",
          });
          continue;
        }
        const provider = { ...entry };
        if (
          provider.apiBase !== undefined &&
          !check(`providers.${name}.apiBase`, z.string(), provider.apiBase)
        ) {
          delete provider.apiBase;
        }
        if (
          provider.apiKey !== undefined &&
          !check(`providers.${name}.apiKey`, apiKeySchema, provider.apiKey)
        ) {
          delete provider.apiKey;
        }
        if (scope !== "user" && typeof provider.apiKey === "string") {
          errors.push({
            key: `providers.${name}.apiKey`,
            message:
              'plaintext apiKey is not allowed in project/local settings; use {"$env": "NAME"} or {"$secret": "name"}',
          });
          delete provider.apiKey;
        }
        providers[name] = provider;
      }
      settings.providers = providers;
    }
  }

  // --- scalar / simple fields ---------------------------------------------
  checkScalar("model", z.string());
  checkScalar("language", z.string());
  checkScalar("locale", z.string());
  checkScalar("outputStyle", z.string());
  checkScalar("reasoningEffort", z.string());
  checkScalar("defaultMode", z.string());
  checkScalar("disableAllHooks", z.boolean());
  checkScalar("codeMode", z.boolean());
  checkScalar("userBrief", z.boolean());
  if (settings.notify !== undefined) {
    const notify = sanitizeStringArray("notify", settings.notify);
    if (notify === undefined) delete settings.notify;
    else settings.notify = notify;
  }

  // --- record-of-string / record-of-boolean fields ------------------------
  const checkStringRecord = (key: string): void => {
    const value = settings[key];
    if (value === undefined) return;
    if (!isRecord(value)) {
      errors.push({ key, message: "must be an object" });
      delete settings[key];
      return;
    }
    const cleaned: Record<string, string> = {};
    for (const [name, entry] of Object.entries(value)) {
      if (typeof entry === "string") cleaned[name] = entry;
      else errors.push({ key: `${key}.${name}`, message: "must be a string" });
    }
    settings[key] = cleaned;
  };
  checkStringRecord("modelRoles");
  checkStringRecord("env");

  const checkBooleanRecord = (key: string): void => {
    const value = settings[key];
    if (value === undefined) return;
    // Legacy array form (enabledPlugins) is normalized in merge.ts, but
    // tolerate it here too so a direct validate never loses the field.
    if (Array.isArray(value)) {
      const converted: Record<string, boolean> = {};
      for (const entry of value) {
        if (typeof entry === "string") converted[entry] = true;
        else {
          errors.push({ key, message: "array entries must be strings" });
        }
      }
      settings[key] = converted;
      return;
    }
    if (!isRecord(value)) {
      errors.push({ key, message: "must be an object" });
      delete settings[key];
      return;
    }
    const cleaned: Record<string, boolean> = {};
    for (const [name, entry] of Object.entries(value)) {
      if (typeof entry === "boolean") cleaned[name] = entry;
      else {
        errors.push({ key: `${key}.${name}`, message: "must be a boolean" });
      }
    }
    settings[key] = cleaned;
  };
  checkBooleanRecord("enabledPlugins");
  checkBooleanRecord("enabledMcpServers");

  // --- hooks: event name -> array of matchers -----------------------------
  if (settings.hooks !== undefined) {
    if (!isRecord(settings.hooks)) {
      errors.push({ key: "hooks", message: "must be an object" });
      delete settings.hooks;
    } else {
      const hooks: Record<string, unknown[]> = {};
      for (const [event, entries] of Object.entries(settings.hooks)) {
        if (Array.isArray(entries)) hooks[event] = entries;
        else {
          errors.push({
            key: `hooks.${event}`,
            message: "must be an array",
          });
        }
      }
      settings.hooks = hooks;
    }
  }

  // --- nested object fields, per-subfield degradation ---------------------
  checkObjectWithStringArrays("permissions", { defaultMode: z.string() }, [
    "allow",
    "ask",
    "deny",
    "additionalDirectories",
  ]);
  checkObject("team", { autoConvoke: z.boolean() });
  checkObject("advisor", {
    mode: z.enum(["session", "model", "agent"]),
    model: z.string(),
  });
  checkObject("memory", { enabled: z.boolean() });
  checkObjectWithStringArrays("tools", {}, ["disabled", "alwaysAllow"]);
  checkObjectWithStringArrays("commands", {}, ["disabled"]);
  checkObjectWithStringArrays("skills", {}, ["disabled"]);
  checkObject("ui", {
    theme: z.string(),
    fontSize: z.number(),
    codeWrap: z.boolean(),
    submitWithCtrlEnter: z.boolean(),
    usageSummary: z.string(),
    newMessages: z.string(),
    queuedMessages: z.string(),
    showSessionTabs: z.boolean(),
  });
  checkObject("autocomplete", {
    enabled: z.boolean(),
    multiline: z.union([z.boolean(), z.string()]),
    timeout: z.number(),
    debounce: z.number(),
  });
  checkObject("indexing", { enabled: z.boolean() });
  checkObject("telemetry", { enabled: z.boolean() });

  // --- context: per-field degradation with a known field whitelist -------
  // Context tuning is numeric/enum only; a foreign key is dropped rather
  // than kept, so a typo cannot silently ride along as an unknown option.
  if (settings.context !== undefined) {
    if (!isRecord(settings.context)) {
      errors.push({ key: "context", message: "must be an object" });
      delete settings.context;
    } else {
      const value = settings.context;
      const cleaned: Record<string, unknown> = {};
      const fields: Record<string, z.ZodTypeAny> = {
        cacheRetention: z.enum(["short", "long", "none"]),
        cacheTtl: z
          .string()
          .refine(
            (raw) =>
              /^(\d+(?:\.\d+)?)\s*(ms|s|m|h|d)?$/i.test(raw.trim()) &&
              Number(raw.trim().replace(/\s*(ms|s|m|h|d)?$/i, "")) > 0,
            { message: "must be a positive duration such as 5m or 1h" },
          ),
        cacheTtlMs: z.number().finite(),
        compactRatio: z.number().finite(),
        retainRatio: z.number().finite(),
        compactCeilingTokens: z.number().finite(),
        retainCeilingTokens: z.number().finite(),
        keepRecentTokens: z.number().finite(),
        reserveTokens: z.number().finite(),
        reserveOutputTokens: z.number().finite(),
        outputHeadroomTokens: z.number().finite(),
        contextWindow: contextWindowSchema,
        defaultContextLength: z.number().finite(),
        ollamaContextLength: z.number().finite(),
        prepareRatio: z.number().finite(),
        prepareTimeoutMs: z.number().finite(),
      };
      for (const [field, schema] of Object.entries(fields)) {
        if (value[field] === undefined) continue;
        if (check(`context.${field}`, schema, value[field])) {
          cleaned[field] = value[field];
        }
      }
      settings.context = cleaned;
    }
  }

  // subagents: name -> {enabled?, model?, ...}
  if (settings.subagents !== undefined) {
    if (!isRecord(settings.subagents)) {
      errors.push({ key: "subagents", message: "must be an object" });
      delete settings.subagents;
    } else {
      const subagents: Record<string, unknown> = {};
      for (const [name, entry] of Object.entries(settings.subagents)) {
        if (!isRecord(entry)) {
          errors.push({
            key: `subagents.${name}`,
            message: "must be an object",
          });
          continue;
        }
        const cleaned = { ...entry };
        if (
          cleaned.enabled !== undefined &&
          !check(`subagents.${name}.enabled`, z.boolean(), cleaned.enabled)
        ) {
          delete cleaned.enabled;
        }
        if (
          cleaned.model !== undefined &&
          !check(`subagents.${name}.model`, z.string(), cleaned.model)
        ) {
          delete cleaned.model;
        }
        subagents[name] = cleaned;
      }
      settings.subagents = subagents;
    }
  }

  return { settings: settings as TntSettings, errors };
}
