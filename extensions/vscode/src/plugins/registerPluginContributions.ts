import { setPluginContributionsProvider } from "core/plugins/pluginContributions";

import { loadAllPlugins } from "../../../cli/src/plugins/loader";

/**
 * Both surfaces read the same installed plugin tree through the CLI loader,
 * so a plugin enabled for the terminal is enabled for the editor too.
 */
export function registerPluginContributions(): void {
  setPluginContributionsProvider(() => {
    const loaded = loadAllPlugins();
    return {
      commands: loaded.commands
        .filter((command) => command.content)
        .map((command) => ({
          name: command.name,
          description: command.description,
          content: command.content ?? "",
        })),
      skills: loaded.skills.map((skill) => ({
        name: skill.name,
        description: skill.description,
        path: skill.path,
        group: skill.group,
        groupDescription: skill.groupDescription,
      })),
      mcpServers: loaded.mcpServers,
    };
  });
}

export function listInstalledPlugins(): {
  plugins: {
    id: string;
    name: string;
    version?: string;
    description?: string;
    enabled: boolean;
  }[];
  error?: string;
} {
  try {
    const loaded = loadAllPlugins();
    const disabled = new Set(loaded.disabledPlugins);
    return {
      plugins: loaded.plugins.map((plugin) => ({
        id: plugin.id,
        name: plugin.name,
        version: plugin.version,
        description: plugin.description,
        enabled: !disabled.has(plugin.id),
      })),
    };
  } catch (error) {
    return {
      plugins: [],
      error: error instanceof Error ? error.message : String(error),
    };
  }
}
