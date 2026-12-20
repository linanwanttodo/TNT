import { JSONContent } from "@tiptap/core";
import { SlashCommandDescWithSource } from "core";
import { BUILTIN_COMMAND_DESCRIPTORS } from "core/commands/registry/builtins";
import { parseSlashInput } from "core/commands/registry/registry";
import type { CommandDescriptor } from "core/commands/registry/types";
import { ComboBoxItem } from "../components/mainInput/types";

/**
 * Pure helpers for system slash commands in the GUI: merging the host's
 * registry descriptors (`commands/list`) with config prompt commands for
 * the dropdown, and recognising a hand-typed system command at send time.
 *
 * The registry's own `parseSlashInput`/`filterCommands` are the shared
 * implementation; this module only adapts them to GUI shapes.
 */

/** Commands that take an argument, so selecting one inserts `/name `. */
const ARG_TAKING_COMMANDS = new Set([
  "title",
  "goal",
  "language",
  "rename",
  "export",
]);

/**
 * Commands that run on selection even though they accept an optional
 * argument (`/help [command]` still just shows help when picked).
 */
const IMMEDIATE_COMMANDS = new Set([
  "help",
  "cost",
  "info",
  "todos",
  "clear",
  "init",
  // Host-action commands whose bare form is the action (open picker /
  // panel, compact, list). Their optional argument is for hand-typed use:
  // selecting from the dropdown runs the bare form, typing `/model foo`
  // still switches directly.
  "model",
  "resume",
  "sessions",
  "compact",
  "plugins",
  "mcp",
  "subagents",
  "jobs",
]);

/**
 * Whether selecting this command in the dropdown executes it right away.
 * The descriptor's `immediate` flag wins when set; otherwise the known
 * no-argument commands run on selection and commands that take an
 * argument are inserted as `/name ` for the user to finish.
 */
export function isImmediateSystemCommand(
  descriptor: CommandDescriptor,
): boolean {
  if (descriptor.immediate !== undefined) {
    return descriptor.immediate;
  }
  const name = descriptor.name.toLowerCase();
  if (ARG_TAKING_COMMANDS.has(name)) {
    return false;
  }
  if (IMMEDIATE_COMMANDS.has(name)) {
    return true;
  }
  return !descriptor.argsHint;
}

/**
 * Resolve a descriptor's dropdown description: translate its i18n key when
 * the GUI dictionary knows it, otherwise fall back to the literal
 * description the host sent (never show a raw key like `cmd.help`).
 */
export function describeSystemCommand(
  descriptor: CommandDescriptor,
  translate: (key: string) => string,
): string {
  if (descriptor.descriptionKey) {
    const translated = translate(descriptor.descriptionKey);
    if (translated !== descriptor.descriptionKey) {
      return translated;
    }
  }
  return descriptor.description ?? "";
}

export function systemCommandToComboBoxItem(
  descriptor: CommandDescriptor,
  translate: (key: string) => string,
): ComboBoxItem {
  return {
    title: descriptor.name,
    description: describeSystemCommand(descriptor, translate),
    type: "slashCommand",
    aliases: descriptor.aliases,
    systemCommand: descriptor,
  };
}

export function configCommandToComboBoxItem(
  cmd: SlashCommandDescWithSource,
): ComboBoxItem {
  let content = cmd.prompt;
  // For MCP prompts without content, show that it failed to load
  if (cmd.source === "mcp-prompt" && !content) {
    content = "[MCP Prompt - failed to load content during startup]";
  }
  return {
    title: cmd.name,
    description: cmd.description,
    type: "slashCommand",
    content,
    // The field the edit-mode whitelist reads. This used to be written as
    // `source`, which nothing read, so edit mode filtered out every
    // command.
    slashCommandSource: cmd.source,
  };
}

/**
 * Merge system commands ahead of config prompt commands, de-duplicated by
 * name and alias (case-insensitive): a system command shadows a config
 * prompt of the same name, matching the registry's builtin-first priority.
 */
export function mergeSlashCommandItems(
  systemCommands: CommandDescriptor[],
  configCommands: SlashCommandDescWithSource[] | undefined,
  translate: (key: string) => string,
): ComboBoxItem[] {
  const claimed = new Set<string>();
  const items: ComboBoxItem[] = [];

  for (const descriptor of systemCommands) {
    if (descriptor.hidden) {
      continue;
    }
    const names = [descriptor.name, ...(descriptor.aliases ?? [])].map((name) =>
      name.toLowerCase(),
    );
    if (names.some((name) => claimed.has(name))) {
      continue;
    }
    names.forEach((name) => claimed.add(name));
    items.push(systemCommandToComboBoxItem(descriptor, translate));
  }

  for (const cmd of configCommands ?? []) {
    const name = cmd.name.toLowerCase();
    if (claimed.has(name)) {
      continue;
    }
    claimed.add(name);
    items.push(configCommandToComboBoxItem(cmd));
  }

  return items;
}

/**
 * Rank dropdown items for a query the way the registry's `filterCommands`
 * ranks descriptors: name-prefix, then alias-prefix, then name-substring,
 * then alias-substring, preserving input order within each group.
 */
export function filterSlashCommandItems(
  items: ComboBoxItem[],
  query: string,
): ComboBoxItem[] {
  const needle = query.replace(/^\//, "").trim().toLowerCase();
  if (needle === "") {
    return items;
  }
  const groups: ComboBoxItem[][] = [[], [], [], []];
  for (const item of items) {
    const name = item.title.toLowerCase();
    const aliases = (item.aliases ?? []).map((alias) => alias.toLowerCase());
    if (name.startsWith(needle)) {
      groups[0].push(item);
    } else if (aliases.some((alias) => alias.startsWith(needle))) {
      groups[1].push(item);
    } else if (name.includes(needle)) {
      groups[2].push(item);
    } else if (aliases.some((alias) => alias.includes(needle))) {
      groups[3].push(item);
    }
  }
  return groups.flat();
}

export interface ParsedSystemCommand {
  descriptor: CommandDescriptor;
  /** Canonical command name (aliases resolved). */
  name: string;
  args: string[];
  /**
   * The name is a known builtin the host does not offer on this surface
   * (not implemented yet, or CLI-only). It must still go to the host so
   * the user gets a local error; it must never fall through to the model
   * as ordinary text. The one exception is a config prompt command of
   * the same name, which the send path checks for before intercepting.
   */
  unavailable?: boolean;
}

function findDescriptor(
  descriptors: CommandDescriptor[],
  normalizedName: string,
): CommandDescriptor | undefined {
  return descriptors.find(
    (cmd) =>
      cmd.name.toLowerCase() === normalizedName ||
      (cmd.aliases ?? []).some(
        (alias) => alias.toLowerCase() === normalizedName,
      ),
  );
}

/**
 * Recognise hand-typed input as a system command. Returns undefined for
 * anything else — including unknown slash names like `/usr/bin` and
 * path-shaped input like `/title/foo` (the name is terminated by `/`,
 * not whitespace) — so the caller sends it to the model as ordinary
 * text. A known builtin the host does not offer here (e.g. `/compact`
 * before it shipped, `/rename` when the host list lacks the alias, or
 * CLI-only `/theme`) is returned with `unavailable: true` so the host
 * can answer with a local error instead of the text reaching the model.
 */
export function parseSystemCommandInput(
  text: string,
  descriptors: CommandDescriptor[],
): ParsedSystemCommand | undefined {
  const parsed = parseSlashInput(text);
  if (!parsed) {
    return undefined;
  }
  // `/title/foo` is a path, not `/title` with argument `/foo`. Mirrors
  // the CLI dispatch guard; `/title /foo` (whitespace) still parses.
  if (text[1 + parsed.name.length] === "/") {
    return undefined;
  }
  const descriptor = findDescriptor(descriptors, parsed.normalizedName);
  if (descriptor) {
    return { descriptor, name: descriptor.name, args: parsed.args };
  }
  const builtin = findDescriptor(
    BUILTIN_COMMAND_DESCRIPTORS,
    parsed.normalizedName,
  );
  if (!builtin) {
    return undefined;
  }
  return {
    descriptor: builtin,
    name: builtin.name,
    args: parsed.args,
    unavailable: true,
  };
}

/**
 * The editor's content as plain text, when it is only text. Returns
 * undefined when the input carries a prompt block, mention, image or code
 * block, none of which can be a hand-typed system command.
 */
export function editorPlainText(editorState: JSONContent): string | undefined {
  const paragraphs: string[] = [];
  for (const node of editorState?.content ?? []) {
    if (node.type !== "paragraph") {
      return undefined;
    }
    let text = "";
    for (const child of node.content ?? []) {
      if (child.type !== "text") {
        return undefined;
      }
      text += child.text ?? "";
    }
    paragraphs.push(text);
  }
  return paragraphs.join("\n");
}
