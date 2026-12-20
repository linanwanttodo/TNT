/**
 * Shared slash-command vocabulary for every surface (CLI, VS Code, ACP,
 * serve). This module is a leaf: pure data types, no Node imports and no
 * runtime dependencies, so the GUI can import the types and hosts can ship
 * descriptors across the webview message boundary as plain JSON.
 *
 * Descriptors describe a command; they do not execute it. Execution lives in
 * the host (or in core executor modules the host injects), and its outcome is
 * reported back as a {@link CommandResult}.
 */

/** A host surface a command can be offered on. */
export type CommandSurface = "cli" | "vscode" | "acp" | "serve";

/**
 * `system` commands are executed by the host/engine and never reach the
 * model as a prompt. `prompt` commands expand to prompt text and run as a
 * normal turn.
 */
export type CommandKind = "system" | "prompt";

/** Where a command contribution came from. */
export type CommandSource =
  | "builtin"
  | "remote"
  | "custom"
  | "prompt"
  | "rule"
  | "local"
  | "skill"
  | "plugin"
  | "mcp-prompt";

/** A completable first argument of a command, e.g. `/think high`. */
export interface CommandSubcommand {
  name: string;
  /** i18n key the host translates; preferred over `description`. */
  descriptionKey?: string;
  /** Literal description, for sources that carry their own text. */
  description?: string;
}

export interface CommandDescriptor {
  /** Command name without the leading `/`, e.g. `"compact"`. */
  name: string;
  /** Alternative names that resolve to this command, e.g. `["sessions"]`. */
  aliases?: string[];
  /** i18n key the host translates; preferred over `description`. */
  descriptionKey?: string;
  /** Literal description, for sources that carry their own text. */
  description?: string;
  kind: CommandKind;
  source: CommandSource;
  /** Surfaces this command is offered on. Omitted means every surface. */
  surfaces?: CommandSurface[];
  /** Argument hint for completion/help, e.g. `"<session-id>"`. */
  argsHint?: string;
  subcommands?: CommandSubcommand[];
  /** Selecting the command in a palette executes it without arguments. */
  immediate?: boolean;
  /** Executable, but kept out of completion lists. */
  hidden?: boolean;
}

/**
 * The single outcome of executing a command. A discriminated union replaces
 * the old flag bag (`output` + `openXSelector` booleans), so a command
 * returns exactly one intent and each host decides how to render it - a host
 * that cannot honour a `hostAction` downgrades it to a `message` itself.
 */
export type CommandResult =
  /** Local text output; shown to the user, never added to history. */
  | { type: "message"; text: string; localOnly: true }
  /** Expanded prompt text; run as a normal model turn. */
  | { type: "prompt"; text: string }
  /**
   * The host should perform a UI action. Known kinds (Phase 2):
   * `{kind:"openPicker", picker:"model"|"session"}` and
   * `{kind:"openConfig", tab:string}`. The shape stays open so new
   * surfaces can add actions without a core release; a host that does
   * not know a kind must degrade to an error message, never crash.
   */
  | { type: "hostAction"; action: { kind: string; [key: string]: unknown } }
  /** The host should perform a session operation. */
  | {
      type: "sessionOp";
      op: "clear" | "compact" | "load";
      sessionId?: string;
    }
  /**
   * Engine state changed; the host re-syncs its UI. Known kinds:
   * `{kind:"model", modelTitle}` and
   * `{kind:"compacted", sessionId, historyLength, message}`. Unknown
   * kinds degrade to an error message on the receiving surface.
   */
  | { type: "stateChange"; change: { kind: string; [key: string]: unknown } }
  | { type: "error"; message: string }
  /** No command matched; the input is ordinary text for the model. */
  | { type: "none" };
