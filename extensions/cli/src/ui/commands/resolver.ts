import {
  createCommandRegistry,
  type CommandConflict as RegistryCommandConflict,
  type CommandDescriptor,
} from "core/commands/registry/index.js";

import type {
  CommandConflict,
  CommandSource,
  LoadedCommandSet,
  SlashCommand,
} from "./types.js";

export interface ResolvedCommandSet {
  commands: SlashCommand[];
  conflicts: CommandConflict[];
}

/**
 * Flattens the loaded command sets into one list without duplicate names.
 * The first source that claims a name keeps it; later claims with the same
 * name are reported as conflicts instead of shadowing it silently.
 *
 * The claiming itself is core's registry (`createCommandRegistry`): sets are
 * passed in loader order, which is the priority order, and the registry's
 * first-claim-wins, case-insensitive rule is the one this module always
 * applied. Descriptors are only the registry's currency, though - consumers
 * here speak `SlashCommand` - so each descriptor is mapped back to the
 * command it came from. The queues are keyed by source and lowercased name
 * and consumed winner-first, then loser-by-loser within each conflict,
 * which is the order the originals were encountered in.
 */
export function resolveCommands(sets: LoadedCommandSet[]): ResolvedCommandSet {
  const originals = new Map<string, SlashCommand[]>();
  const contributions = sets.map((set) => ({
    source: set.source,
    commands: set.commands.map((command): CommandDescriptor => {
      const key = `${set.source}\0${command.name.toLowerCase()}`;
      const queue = originals.get(key) ?? [];
      queue.push(command);
      originals.set(key, queue);

      return {
        name: command.name,
        description: command.description,
        kind: command.category === "system" ? "system" : "prompt",
        source: set.source,
        ...(command.inputHint ? { argsHint: command.inputHint } : {}),
        ...(command.subcommands
          ? {
              subcommands: command.subcommands.map((subcommand) => ({
                name: subcommand.name,
                description: subcommand.description,
              })),
            }
          : {}),
      };
    }),
  }));

  const registry = createCommandRegistry(contributions);

  const takeOriginal = (descriptor: CommandDescriptor): SlashCommand =>
    originals
      .get(`${descriptor.source}\0${descriptor.name.toLowerCase()}`)!
      .shift()!;

  const commands = registry.commands.map((descriptor: CommandDescriptor) => ({
    ...takeOriginal(descriptor),
    // Only CLI sources were fed in, so the descriptor's source is one.
    source: descriptor.source as CommandSource,
  }));

  const conflicts: CommandConflict[] = registry.conflicts.map(
    (conflict: RegistryCommandConflict) => {
      const losers = conflict.losers.map((descriptor: CommandDescriptor) => ({
        source: descriptor.source as CommandSource,
        command: takeOriginal(descriptor),
      }));

      return {
        // The contested name as the first loser spelled it, as before; the
        // registry reports it lowercased.
        name: losers[0]?.command.name ?? conflict.name,
        winner: conflict.winner.source as CommandSource,
        losers,
      };
    },
  );

  return { commands, conflicts };
}
