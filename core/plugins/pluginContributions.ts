import type { SlashCommandWithSource } from "..";

export interface PluginCommandContribution {
  name: string;
  description: string;
  content: string;
}

export interface PluginSkillContribution {
  name: string;
  description: string;
  /** Absolute path to the plugin's SKILL.md. */
  path: string;
  /** Catalog group, normally the contributing plugin's name. */
  group?: string;
  groupDescription?: string;
}

export interface PluginContributions {
  commands: PluginCommandContribution[];
  skills: PluginSkillContribution[];
  mcpServers: Record<string, unknown>;
}

export type PluginContributionsProvider = () => PluginContributions | undefined;

let provider: PluginContributionsProvider | undefined;

/**
 * The host owns plugin discovery: the CLI and the VS Code extension both read
 * the same installed-plugin tree, and core only merges what the host found.
 */
export function setPluginContributionsProvider(
  next: PluginContributionsProvider | undefined,
): void {
  provider = next;
}

export function getPluginContributions(): PluginContributions | undefined {
  if (!provider) {
    return undefined;
  }
  try {
    return provider();
  } catch (error) {
    console.warn("Failed to read plugin contributions", error);
    return undefined;
  }
}

export function pluginCommandToSlashCommand(
  command: PluginCommandContribution,
): SlashCommandWithSource {
  return {
    name: command.name,
    description: command.description,
    prompt: stripFrontmatter(command.content),
    source: "plugin-command",
  };
}

export function stripFrontmatter(content: string): string {
  return content.replace(/^---\r?\n[\s\S]*?\r?\n---\r?\n/, "").trimStart();
}
