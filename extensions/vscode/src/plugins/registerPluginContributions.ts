import { setPluginContributionsProvider } from "core/plugins/pluginContributions";

import { loadAllPlugins } from "../../../cli/src/plugins/loader";
import { PluginManager } from "./pluginManager";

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

export function listInstalledPlugins(cwd?: string) {
  return PluginManager.create(cwd).list();
}
