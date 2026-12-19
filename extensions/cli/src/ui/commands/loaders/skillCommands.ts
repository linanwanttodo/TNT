import type {
  CommandLoadContext,
  CommandLoader,
  SlashCommand,
} from "../types.js";

/**
 * Skills used to declare their own `/skills` parent here. The parent is a
 * built-in descriptor now (core registry, with list/enable/disable verbs),
 * and the built-in loader appends the installed skill names to its
 * subcommands. This loader stays in the pipeline as the skill source's
 * placeholder so the source ordering is unchanged; it contributes no
 * commands of its own. Bare `/<skill-name>` dispatch is unaffected.
 */
export class SkillCommandLoader implements CommandLoader {
  readonly source = "skill" as const;

  async loadCommands(_context: CommandLoadContext): Promise<SlashCommand[]> {
    return [];
  }
}
