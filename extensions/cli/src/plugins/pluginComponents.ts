import fs from "fs";
import path from "path";

import { expandListField } from "./loaderContributions.js";
import type { LoadedPlugin } from "./manifest.js";

/**
 * What one installed plugin actually contributes, read from its own tree.
 * Shared by the CLI browser's details view and the editor host's plugin
 * page so both surfaces list the same capabilities. A catalogue entry that
 * has not been downloaded has no tree to read: callers show its declared
 * component types instead and never invent names.
 */
export interface PluginComponents {
  commands: string[];
  agents: string[];
  skills: string[];
  mcpServers: string[];
  /** Hook event names (PreToolUse, Stop, …) the plugin registers. */
  hooks: string[];
}

function readMarkdownNames(dir: string): string[] {
  try {
    return fs
      .readdirSync(dir)
      .filter((file) => file.endsWith(".md"))
      .sort()
      .map((file) => path.basename(file, ".md"));
  } catch {
    return [];
  }
}

function safeSubdirectories(dir: string): string[] {
  try {
    return fs
      .readdirSync(dir)
      .filter((entry) => {
        try {
          return fs.statSync(path.join(dir, entry)).isDirectory();
        } catch {
          return false;
        }
      })
      .sort();
  } catch {
    return [];
  }
}

function readSkillName(file: string, fallback: string): string {
  try {
    const match = /^name:\s*(.+)$/m.exec(fs.readFileSync(file, "utf-8"));
    return match?.[1]?.trim() || fallback;
  } catch {
    return fallback;
  }
}

function readSkillNames(dir: string): string[] {
  const names: string[] = [];
  const direct = path.join(dir, "SKILL.md");
  if (fs.existsSync(direct)) {
    names.push(readSkillName(direct, path.basename(dir)));
  }
  for (const entry of safeSubdirectories(dir)) {
    const nested = path.join(dir, entry, "SKILL.md");
    if (fs.existsSync(nested)) {
      names.push(readSkillName(nested, entry));
    }
  }
  return names;
}

function contributionDirectories(
  plugin: LoadedPlugin,
  field: unknown,
  fallback: string,
): string[] {
  const declared = expandListField(field);
  const entries = declared.length > 0 ? declared : [fallback];
  return entries.map((entry) =>
    path.isAbsolute(entry) ? entry : path.resolve(plugin.path, entry),
  );
}

function readMcpServerNames(plugin: LoadedPlugin): string[] {
  const value = plugin.manifest.mcpServers;
  if (!value) return [];
  if (typeof value === "string") {
    try {
      const parsed: unknown = JSON.parse(
        fs.readFileSync(path.resolve(plugin.path, value), "utf-8"),
      );
      if (!parsed || typeof parsed !== "object") return [];
      const wrapped = (parsed as Record<string, unknown>).mcpServers;
      const servers =
        wrapped && typeof wrapped === "object" && !Array.isArray(wrapped)
          ? (wrapped as Record<string, unknown>)
          : (parsed as Record<string, unknown>);
      return Object.keys(servers);
    } catch {
      return [];
    }
  }
  return Object.keys(value);
}

/**
 * Hook events from both declaration sites the loader merges:
 * `hooks/hooks.json` and the manifest's inline or file-referenced `hooks`.
 */
function readHookEvents(plugin: LoadedPlugin): string[] {
  const events = new Set<string>();
  const collect = (value: unknown): void => {
    if (!value || typeof value !== "object" || Array.isArray(value)) return;
    const record = value as Record<string, unknown>;
    const hooks =
      record.hooks && typeof record.hooks === "object"
        ? (record.hooks as Record<string, unknown>)
        : record;
    for (const [event, groups] of Object.entries(hooks)) {
      if (Array.isArray(groups) && groups.length > 0) {
        events.add(event);
      }
    }
  };
  try {
    collect(
      JSON.parse(
        fs.readFileSync(path.join(plugin.path, "hooks", "hooks.json"), "utf-8"),
      ) as unknown,
    );
  } catch {
    // No hooks file is the common case, not an error.
  }
  const declared = plugin.manifest.hooks;
  if (typeof declared === "string") {
    try {
      collect(
        JSON.parse(
          fs.readFileSync(path.resolve(plugin.path, declared), "utf-8"),
        ) as unknown,
      );
    } catch {
      // An unreadable declared file contributes nothing we can name.
    }
  } else if (declared) {
    collect(declared);
  }
  return [...events].sort();
}

export function componentsFor(plugin: LoadedPlugin): PluginComponents {
  return {
    commands: contributionDirectories(
      plugin,
      plugin.manifest.commands,
      "commands",
    ).flatMap(readMarkdownNames),
    agents: contributionDirectories(
      plugin,
      plugin.manifest.agents,
      "agents",
    ).flatMap(readMarkdownNames),
    skills: contributionDirectories(
      plugin,
      plugin.manifest.skills,
      "skills",
    ).flatMap(readSkillNames),
    mcpServers: readMcpServerNames(plugin),
    hooks: readHookEvents(plugin),
  };
}

export function hasComponents(components: PluginComponents): boolean {
  return (
    components.commands.length > 0 ||
    components.agents.length > 0 ||
    components.skills.length > 0 ||
    components.mcpServers.length > 0 ||
    components.hooks.length > 0
  );
}

/** Files larger than this are not contribution markdown; skip, don't guess. */
const MAX_CONTRIBUTION_FILE_BYTES = 1024 * 1024;

function markdownChars(dir: string): number {
  let total = 0;
  let entries: string[];
  try {
    entries = fs.readdirSync(dir);
  } catch {
    return 0;
  }
  for (const entry of entries) {
    if (!entry.endsWith(".md")) continue;
    try {
      const file = path.join(dir, entry);
      const stat = fs.statSync(file);
      if (stat.isFile() && stat.size <= MAX_CONTRIBUTION_FILE_BYTES) {
        total += fs.readFileSync(file, "utf-8").length;
      }
    } catch {
      // Unreadable files contribute nothing to the estimate.
    }
  }
  return total;
}

function skillChars(dir: string): number {
  let total = 0;
  const files = [path.join(dir, "SKILL.md")];
  for (const entry of safeSubdirectories(dir)) {
    files.push(path.join(dir, entry, "SKILL.md"));
  }
  for (const file of files) {
    try {
      const stat = fs.statSync(file);
      if (stat.isFile() && stat.size <= MAX_CONTRIBUTION_FILE_BYTES) {
        total += fs.readFileSync(file, "utf-8").length;
      }
    } catch {
      // Missing SKILL.md in a subdirectory is normal.
    }
  }
  return total;
}

export interface PluginTokenEstimate {
  /** Approximate tokens, characters / 4 over the contribution files. */
  tokens: number;
  /** Characters actually counted, so the basis can be disclosed. */
  chars: number;
}

/**
 * Context-cost estimate for an installed plugin, computed from the real
 * contribution files on disk (command/agent markdown and SKILL.md bodies).
 * Bodies load on demand, so this is an upper-bound style estimate, not a
 * per-turn charge; callers must label it as such. Returns undefined when
 * there is nothing measurable rather than showing a fabricated zero.
 */
export function estimatePluginTokens(
  plugin: LoadedPlugin,
): PluginTokenEstimate | undefined {
  let chars = 0;
  for (const dir of contributionDirectories(
    plugin,
    plugin.manifest.commands,
    "commands",
  )) {
    chars += markdownChars(dir);
  }
  for (const dir of contributionDirectories(
    plugin,
    plugin.manifest.agents,
    "agents",
  )) {
    chars += markdownChars(dir);
  }
  for (const dir of contributionDirectories(
    plugin,
    plugin.manifest.skills,
    "skills",
  )) {
    chars += skillChars(dir);
  }
  if (chars === 0) return undefined;
  return { tokens: Math.ceil(chars / 4), chars };
}
