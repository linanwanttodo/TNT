import {
  BUILTIN_COMMAND_DESCRIPTORS,
  REMOTE_COMMAND_DESCRIPTORS,
  type CommandDescriptor,
  type CommandSubcommand,
} from "core/commands/registry/index.js";
import {
  LOCALES,
  LOCALE_LABELS,
  t,
  type Locale,
  type TranslationKey,
} from "core/i18n/index.js";

import type { SlashCommand, SystemCommand } from "./types.js";

/**
 * A built-in command carries an i18n key instead of literal text, so a locale
 * change is picked up the next time the command list is built.
 */
export interface BuiltinCommandSpec {
  name: string;
  descriptionKey: TranslationKey;
  subcommands?: Array<{ name: string; description: string }>;
}

/**
 * The declarations themselves live in core (`core/commands/registry`), shared
 * with every other surface; the CLI only fills in what core cannot know: the
 * translated subcommand text. A descriptor's `descriptionKey` is a CLI i18n
 * key verbatim (`cmd.help`, `language.title`, ...), so it is cast rather than
 * re-declared here - a second table of keys is exactly the drift the registry
 * exists to remove.
 */
function subcommandDescription(
  parent: CommandDescriptor,
  subcommand: CommandSubcommand,
): string {
  if (subcommand.descriptionKey) {
    return t(subcommand.descriptionKey as TranslationKey);
  }
  if (subcommand.description) {
    return subcommand.description;
  }
  // `/language` subcommands are locale names; core lists the names and the
  // CLI owns their labels.
  if (
    parent.name === "language" &&
    (LOCALES as string[]).includes(subcommand.name)
  ) {
    return LOCALE_LABELS[subcommand.name as Locale];
  }
  return "";
}

function toBuiltinCommandSpec(
  descriptor: CommandDescriptor,
): BuiltinCommandSpec {
  return {
    name: descriptor.name,
    descriptionKey: descriptor.descriptionKey as TranslationKey,
    ...(descriptor.subcommands
      ? {
          subcommands: descriptor.subcommands.map(
            (subcommand: CommandSubcommand) => ({
              name: subcommand.name,
              description: subcommandDescription(descriptor, subcommand),
            }),
          ),
        }
      : {}),
  };
}

/**
 * CLI-only commands stay out of the shared registry: their handlers and their
 * workspace state exist in this host alone, so other surfaces have nothing to
 * offer. `/checkpoint` restores the CLI's working tree from its git snapshot.
 */
const CLI_ONLY_SLASH_COMMANDS: BuiltinCommandSpec[] = [
  {
    name: "checkpoint",
    descriptionKey: "cmd.checkpoint",
    subcommands: [
      { name: "list", description: t("checkpoint.sub.list") },
      { name: "restore", description: t("checkpoint.sub.restore") },
    ],
  },
];

export const BUILTIN_SLASH_COMMANDS: BuiltinCommandSpec[] = [
  ...BUILTIN_COMMAND_DESCRIPTORS.map(toBuiltinCommandSpec),
  ...CLI_ONLY_SLASH_COMMANDS,
];

export const REMOTE_MODE_SLASH_COMMANDS: BuiltinCommandSpec[] =
  REMOTE_COMMAND_DESCRIPTORS.map(toBuiltinCommandSpec);

export function toSystemCommand(spec: BuiltinCommandSpec): SystemCommand {
  return {
    name: spec.name,
    description: t(spec.descriptionKey),
    category: "system",
    ...(spec.subcommands ? { subcommands: spec.subcommands } : {}),
  };
}

/**
 * Replaces a built-in command description with its translation, leaving
 * commands that carry their own text (plugins, skills, prompts) untouched.
 */
export function translateCommandDescription(
  command: SlashCommand,
  keys: Record<string, TranslationKey> = BUILTIN_DESCRIPTION_KEYS,
): SlashCommand {
  const key = keys[command.name];

  return key ? { ...command, description: t(key) } : command;
}

export const BUILTIN_DESCRIPTION_KEYS: Record<string, TranslationKey> =
  Object.fromEntries(
    BUILTIN_SLASH_COMMANDS.map((spec) => [spec.name, spec.descriptionKey]),
  );
