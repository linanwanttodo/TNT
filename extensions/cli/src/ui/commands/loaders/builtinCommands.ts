import {
  getSkillSlashCommandName,
  loadMarkdownSkills,
} from "../../../utils/loadMarkdownSkills.js";
import { BUILTIN_SLASH_COMMANDS, toSystemCommand } from "../builtins.js";
import type {
  CommandLoadContext,
  CommandLoader,
  SlashCommand,
} from "../types.js";

export class BuiltinCommandLoader implements CommandLoader {
  readonly source = "builtin" as const;

  async loadCommands(_context: CommandLoadContext): Promise<SlashCommand[]> {
    const commands = BUILTIN_SLASH_COMMANDS.map(toSystemCommand);
    // Both panels open on the bare command; their subcommands remain valid
    // typed paths, but Enter on the exact name must not descend into the list.
    for (const command of commands) {
      if (command.name === "plugins" || command.name === "skills") {
        command.runsDirectly = true;
      }
    }
    // `/skills` is a built-in descriptor now (list/enable/disable), but its
    // completion still offers the installed skill names after the verbs, so
    // `/skills <name>` stays discoverable. The skill loader no longer
    // declares the parent; this merge is where the two halves meet.
    const skills = commands.find((command) => command.name === "skills");
    if (skills) {
      const { skills: installed } = await loadMarkdownSkills();
      const runnable = installed.filter((skill) => skill.enabled !== false);
      skills.subcommands = [
        ...(skills.subcommands ?? []),
        ...runnable.map((skill) => ({
          name: getSkillSlashCommandName(skill),
          description: skill.description,
        })),
      ];
    }
    return commands;
  }
}
