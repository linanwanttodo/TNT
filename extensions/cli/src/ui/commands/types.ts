import type { AssistantConfig } from "@tnt/sdk";

export interface SlashSubcommand {
  /** The token typed after the parent command (`/parent token`). */
  name: string;
  description: string;
}

export interface SlashCommand {
  name: string;
  description: string;
  category: "system" | "assistant";
  /** Commands that take a fixed set of tokens instead of free-form args. */
  subcommands?: SlashSubcommand[];
  /** The loader that produced this command; set by the resolver. */
  source?: CommandSource;
  /** Argument hint shown next to the command in a palette (`/think <depth>`). */
  inputHint?: string;
  /**
   * Enter on the exact command name runs it even when subcommands exist: the
   * command opens its own panel, and the subcommands stay reachable by typing
   * the full path or a trailing space.
   */
  runsDirectly?: boolean;
}

export interface SystemCommand extends SlashCommand {
  category: "system";
}

export interface SlashCommandResult {
  output?: string;
  /**
   * Screen-only output: a command answer that belongs to the terminal, not to
   * the conversation. It is shown as a transient status row and is never
   * appended to chat history, so a shared web view never sees it. Mirrors
   * atomcode's separate publish_command_output channel.
   */
  localOnly?: boolean;
  exit?: boolean;
  newInput?: string;
  clear?: boolean;
  openModelSelector?: boolean;
  openMcpSelector?: boolean;
  openMcpMarketplace?: boolean;
  openPluginsBrowser?: boolean;
  openUsageScreen?: boolean;
  openSkillsBrowser?: boolean;
  openUpdateSelector?: boolean;
  openSessionSelector?: boolean;
  openSubagentsSelector?: boolean;
  openTreeSelector?: boolean;
  openTeamTasksSelector?: boolean;
  /** Load this session instead of the current one, e.g. returning to a parent. */
  loadSessionId?: string;
  openJobsSelector?: boolean;
  /** Open the unified task board (todos, jobs and team tasks). */
  openTaskBoard?: boolean;
  openExportSelector?: boolean;
  openThemeSelector?: boolean;
  openConfigSelector?: boolean;
  compact?: boolean;
  diffContent?: string;
}

export type CommandHandler = (
  args: string[],
  assistant: AssistantConfig,
) => Promise<SlashCommandResult> | SlashCommandResult;

/**
 * Where a slash command came from. The order of this union is also the
 * resolution priority used by the resolver: a name claimed by an earlier
 * source is never taken over by a later one.
 */
export type CommandSource =
  "builtin" | "remote" | "prompt" | "rule" | "local" | "skill" | "plugin";

export interface CommandLoadContext {
  assistant: AssistantConfig;
  isRemoteMode: boolean;
}

export interface CommandLoader {
  readonly source: CommandSource;
  loadCommands(context: CommandLoadContext): Promise<SlashCommand[]>;
}

export interface LoadedCommandSet {
  source: CommandSource;
  commands: SlashCommand[];
}

export interface CommandConflict {
  name: string;
  winner: CommandSource;
  losers: Array<{ source: CommandSource; command: SlashCommand }>;
}
