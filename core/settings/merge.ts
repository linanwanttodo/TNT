import type { SettingsScope, TntSettings } from "./schema";

/**
 * Layer discovery, alias normalization and merge semantics for unified
 * settings (design §2.1, §3.3). Leaf module: no Node imports. Path joining
 * is string-based with an injectable separator so the GUI can compute the
 * same descriptors.
 */

export type SettingsLayerKind =
  "claudeUser" | "user" | "claudeProject" | "project" | "claudeLocal" | "local";

export interface SettingsLayerDescriptor {
  kind: SettingsLayerKind;
  path: string;
  scope: SettingsScope;
  /** Compatibility layers are read-only imports, never written. */
  readonly: boolean;
}

function joinPath(sep: string, ...parts: string[]): string {
  const cleaned = parts
    .filter((part) => part.length > 0)
    .map((part, index) =>
      index === 0
        ? part.replace(/[/\\]+$/, "")
        : part.replace(/^[/\\]+|[/\\]+$/g, ""),
    );
  return cleaned.join(sep);
}

/**
 * The six layers, lowest precedence first. Same-scope compatibility layer comes before
 * .tnt so TNT wins ties; compatibility layers are readonly.
 */
export function settingsLayerDescriptors(opts: {
  homeDir: string;
  globalDir: string;
  cwd: string;
  sep?: string;
}): SettingsLayerDescriptor[] {
  const sep = opts.sep ?? "/";
  return [
    {
      kind: "claudeUser",
      path: joinPath(sep, opts.homeDir, ".claude", "settings.json"),
      scope: "user",
      readonly: true,
    },
    {
      kind: "user",
      path: joinPath(sep, opts.globalDir, "settings.json"),
      scope: "user",
      readonly: false,
    },
    {
      kind: "claudeProject",
      path: joinPath(sep, opts.cwd, ".claude", "settings.json"),
      scope: "project",
      readonly: true,
    },
    {
      kind: "project",
      path: joinPath(sep, opts.cwd, ".tnt", "settings.json"),
      scope: "project",
      readonly: false,
    },
    {
      kind: "claudeLocal",
      path: joinPath(sep, opts.cwd, ".claude", "settings.local.json"),
      scope: "local",
      readonly: true,
    },
    {
      kind: "local",
      path: joinPath(sep, opts.cwd, ".tnt", "settings.local.json"),
      scope: "local",
      readonly: false,
    },
  ];
}

/** zh* -> zh-CN, en* -> en; anything else passes through unchanged. */
export function normalizeLanguage(value: string): string {
  const lower = value.toLowerCase();
  if (lower === "zh" || lower.startsWith("zh-") || lower.startsWith("zh_")) {
    return "zh-CN";
  }
  if (lower === "en" || lower.startsWith("en-") || lower.startsWith("en_")) {
    return "en";
  }
  return value;
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return !!value && typeof value === "object" && !Array.isArray(value);
}

/**
 * Alias normalization for one raw layer (design §2.2/§3.1):
 * - locale -> language (value normalized), language itself normalized
 * - top-level defaultMode -> permissions.defaultMode
 * - enabledPlugins array form -> object form {name: true}
 * - flat "team.autoConvoke" key -> nested team.autoConvoke
 * The locale/defaultMode compatibility projections are kept in sync for
 * legacy consumers. Explicit new-form values win over aliases.
 */
export function normalizeSettingsLayer(raw: unknown): TntSettings {
  if (!isRecord(raw)) return {};
  const settings: Record<string, unknown> = { ...raw };

  // language / locale
  const languageRaw =
    typeof settings.language === "string"
      ? settings.language
      : typeof settings.locale === "string"
        ? settings.locale
        : undefined;
  if (languageRaw !== undefined) {
    const language = normalizeLanguage(languageRaw);
    settings.language = language;
    settings.locale = language;
  }

  // permissions.defaultMode / top-level defaultMode
  const permissions = isRecord(settings.permissions)
    ? { ...settings.permissions }
    : undefined;
  if (
    permissions &&
    permissions.defaultMode === undefined &&
    typeof settings.defaultMode === "string"
  ) {
    permissions.defaultMode = settings.defaultMode;
  }
  if (!permissions && typeof settings.defaultMode === "string") {
    settings.permissions = { defaultMode: settings.defaultMode };
  } else if (permissions) {
    settings.permissions = permissions;
  }
  const effectivePermissions = settings.permissions as
    Record<string, unknown> | undefined;
  if (typeof effectivePermissions?.defaultMode === "string") {
    settings.defaultMode = effectivePermissions.defaultMode;
  }

  // enabledPlugins array -> object
  if (Array.isArray(settings.enabledPlugins)) {
    const converted: Record<string, boolean> = {};
    for (const entry of settings.enabledPlugins) {
      if (typeof entry === "string") converted[entry] = true;
    }
    settings.enabledPlugins = converted;
  }

  // flat "team.autoConvoke" -> nested
  if ("team.autoConvoke" in settings) {
    const flat = settings["team.autoConvoke"];
    delete settings["team.autoConvoke"];
    const team = isRecord(settings.team) ? { ...settings.team } : {};
    if (team.autoConvoke === undefined) team.autoConvoke = flat;
    settings.team = team;
  }

  return settings as TntSettings;
}

/** Object fields merged key-by-key (higher layer wins per key). */
const KEY_MERGE_FIELDS = [
  "env",
  "ui",
  "autocomplete",
  "indexing",
  "telemetry",
  "memory",
  "tools",
  "commands",
  "skills",
  "subagents",
  "modelRoles",
  "providers",
  "enabledPlugins",
  "enabledMcpServers",
  "team",
  "context",
  "advisor",
] as const;

function unionStrings(lower: unknown, higher: unknown): string[] | undefined {
  const out: string[] = [];
  for (const list of [lower, higher]) {
    if (!Array.isArray(list)) continue;
    for (const entry of list) {
      if (typeof entry === "string" && !out.includes(entry)) out.push(entry);
    }
  }
  return out.length > 0 ? out : undefined;
}

/**
 * Merge normalized+validated layers, lowest precedence first (design §3.3):
 * - scalars and unknown keys: higher layer wins
 * - permissions allow/ask/deny/additionalDirectories: union, deduped;
 *   defaultMode: higher layer wins
 * - hooks: appended per event
 * - env/ui/autocomplete/indexing/telemetry/memory/tools/commands/skills/
 *   subagents/modelRoles/providers/enabledPlugins/enabledMcpServers/team:
 *   merged key-by-key
 * - models: whole-entry override by name, first-seen order preserved
 * Compatibility projections are recomputed at the end; defaultMode projects
 * the schema default "auto" when no layer sets it (permissions itself is
 * not fabricated).
 */
export function mergeSettingsLayers(
  layers: { kind: SettingsLayerKind; settings: TntSettings }[],
): TntSettings {
  const merged: Record<string, unknown> = {};

  for (const { settings } of layers) {
    for (const [key, value] of Object.entries(settings)) {
      if (value === undefined) continue;

      if (key === "models" && Array.isArray(value)) {
        const existing = Array.isArray(merged.models)
          ? [...(merged.models as Record<string, unknown>[])]
          : [];
        for (const entry of value as Record<string, unknown>[]) {
          const index = existing.findIndex(
            (candidate) => candidate.name === entry.name,
          );
          if (index >= 0) existing[index] = entry;
          else existing.push(entry);
        }
        merged.models = existing;
        continue;
      }

      if (key === "permissions" && isRecord(value)) {
        const lower = isRecord(merged.permissions) ? merged.permissions : {};
        const next: Record<string, unknown> = { ...lower, ...value };
        for (const listKey of [
          "allow",
          "ask",
          "deny",
          "additionalDirectories",
        ]) {
          const union = unionStrings(lower[listKey], value[listKey]);
          if (union) next[listKey] = union;
          else delete next[listKey];
        }
        merged.permissions = next;
        continue;
      }

      if (key === "hooks" && isRecord(value)) {
        const lower = isRecord(merged.hooks) ? merged.hooks : {};
        const next: Record<string, unknown> = { ...lower };
        for (const [event, entries] of Object.entries(value)) {
          const prior = Array.isArray(next[event]) ? next[event] : [];
          next[event] = [
            ...(prior as unknown[]),
            ...(Array.isArray(entries) ? entries : []),
          ];
        }
        merged.hooks = next;
        continue;
      }

      if (
        (KEY_MERGE_FIELDS as readonly string[]).includes(key) &&
        isRecord(value)
      ) {
        const lower = isRecord(merged[key]) ? merged[key] : {};
        merged[key] = { ...lower, ...value };
        continue;
      }

      merged[key] = value;
    }
  }

  // Compatibility projections.
  if (typeof merged.language === "string") {
    merged.locale = merged.language;
  }
  const permissions = merged.permissions as Record<string, unknown> | undefined;
  merged.defaultMode =
    typeof permissions?.defaultMode === "string"
      ? permissions.defaultMode
      : "auto";

  return merged as TntSettings;
}

export interface SettingsSourceInfo {
  scope: SettingsScope;
  kind: SettingsLayerKind;
  path: string;
  readonly: boolean;
}

/**
 * Winning source layer per dot-path key, for settings UIs ("where did this
 * value come from?"). Nested objects are walked to leaves; arrays and
 * union-merged lists report the highest contributing layer. Keys absent
 * from the map are schema defaults / unset.
 */
export function computeSettingsSources(
  layers: {
    descriptor: SettingsLayerDescriptor;
    settings: TntSettings;
  }[],
): Record<string, SettingsSourceInfo> {
  const sources: Record<string, SettingsSourceInfo> = {};
  const walk = (
    value: unknown,
    prefix: string,
    source: SettingsSourceInfo,
  ): void => {
    if (isRecord(value) && Object.keys(value).length > 0) {
      for (const [key, child] of Object.entries(value)) {
        if (child !== undefined) walk(child, `${prefix}.${key}`, source);
      }
      return;
    }
    sources[prefix] = source;
  };
  for (const { descriptor, settings } of layers) {
    const source: SettingsSourceInfo = {
      scope: descriptor.scope,
      kind: descriptor.kind,
      path: descriptor.path,
      readonly: descriptor.readonly,
    };
    for (const [key, value] of Object.entries(settings)) {
      if (value !== undefined) walk(value, key, source);
    }
  }
  return sources;
}

/** Top-level keys whose JSON value differs between two settings objects. */
export function diffSettingsKeys(a: TntSettings, b: TntSettings): string[] {
  const keys = new Set([...Object.keys(a), ...Object.keys(b)]);
  const changed: string[] = [];
  for (const key of keys) {
    if (JSON.stringify(a[key]) !== JSON.stringify(b[key])) {
      changed.push(key);
    }
  }
  return changed.sort();
}
