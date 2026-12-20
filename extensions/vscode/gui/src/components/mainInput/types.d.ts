import { ContextProviderDescription, SlashCommandSource } from "core";
import type { CommandDescriptor } from "core/commands/registry/types";

export type ComboBoxItemType =
  "contextProvider" | "slashCommand" | "file" | "query" | "folder" | "action";

export interface ComboBoxSubAction {
  label: string;
  icon: string;
  action: (item: ComboBoxItem) => void;
}

export interface ComboBoxItem {
  title: string;
  description: string;
  id?: string;
  content?: string;
  type: ComboBoxItemType;
  contextProvider?: ContextProviderDescription;
  query?: string;
  label?: string;
  icon?: string;
  action?: () => void;
  subActions?: ComboBoxSubAction[];
  /** Source of a config prompt command; drives the edit-mode whitelist. */
  slashCommandSource?: SlashCommandSource;
  /** Alternative names that also match this item in the slash dropdown. */
  aliases?: string[];
  /**
   * Set when this item is a system command from the core registry
   * (`commands/list`), as opposed to a config prompt command. Selecting it
   * executes (or inserts `/name `) instead of inserting a prompt block.
   */
  systemCommand?: CommandDescriptor;
}
