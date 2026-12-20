import type {
  CommandDescriptor,
  CommandSource,
  CommandSurface,
} from "./types.js";

/** One source's commands, in the order they should claim their names. */
export interface CommandContribution {
  source: CommandSource;
  commands: CommandDescriptor[];
}

/**
 * A name (or alias) claimed by more than one command. The first claim wins;
 * later ones are reported here instead of shadowing it silently, so hosts
 * can surface the collision in `/help` or settings.
 */
export interface CommandConflict {
  /** The contested name or alias, lowercased. */
  name: string;
  winner: CommandDescriptor;
  losers: CommandDescriptor[];
}

export interface CommandRegistry {
  /** Every registered command, in claim order. */
  commands: CommandDescriptor[];
  conflicts: CommandConflict[];
  /**
   * Resolve a name or alias (case-insensitive, leading `/` optional) to its
   * command, or `undefined` when nothing claimed it.
   */
  get(name: string): CommandDescriptor | undefined;
  /**
   * Commands offered on a surface: those with no `surfaces` restriction plus
   * those listing it. Hidden commands are included; completion filtering is
   * {@link filterCommands}' job.
   */
  listForSurface(surface: CommandSurface): CommandDescriptor[];
}

/**
 * Merge contributions into one registry. Contributions are applied in the
 * order given - hosts pass them highest priority first (builtin before
 * prompt before rule before local before skill before plugin) - and within
 * that order the first claim on a name wins. Names and aliases share one
 * namespace, compared lowercased: an alias occupies its name exactly like a
 * command name does. A descriptor whose name or any alias is already claimed
 * is rejected whole (recorded in `conflicts`), so a registered descriptor
 * always fully owns every name it advertises.
 */
export function createCommandRegistry(
  contributions: CommandContribution[],
): CommandRegistry {
  const commands: CommandDescriptor[] = [];
  const owners = new Map<string, CommandDescriptor>();
  const conflictsByName = new Map<string, CommandConflict>();

  for (const contribution of contributions) {
    for (const descriptor of contribution.commands) {
      const claimed = [
        ...new Set(
          [descriptor.name, ...(descriptor.aliases ?? [])].map((name) =>
            name.toLowerCase(),
          ),
        ),
      ];
      const contested = claimed.filter((name) => owners.has(name));

      if (contested.length > 0) {
        for (const name of contested) {
          const conflict = conflictsByName.get(name) ?? {
            name,
            winner: owners.get(name)!,
            losers: [],
          };
          conflict.losers.push(descriptor);
          conflictsByName.set(name, conflict);
        }
        continue;
      }

      for (const name of claimed) {
        owners.set(name, descriptor);
      }
      commands.push(descriptor);
    }
  }

  return {
    commands,
    conflicts: [...conflictsByName.values()],
    get(name) {
      return owners.get(name.replace(/^\//, "").toLowerCase());
    },
    listForSurface(surface) {
      return commands.filter(
        (command) =>
          command.surfaces === undefined || command.surfaces.includes(surface),
      );
    },
  };
}

/**
 * Rank descriptors for a completion query. Matching is case-insensitive
 * against the name and aliases; name-prefix matches come first, then
 * alias-prefix, then name-substring, then alias-substring, preserving input
 * order within each group. Hidden commands never complete. An empty query
 * (or a bare `/`) lists everything in input order.
 */
export function filterCommands(
  descriptors: CommandDescriptor[],
  query: string,
  limit?: number,
): CommandDescriptor[] {
  const needle = query.replace(/^\//, "").trim().toLowerCase();
  const visible = descriptors.filter((descriptor) => !descriptor.hidden);

  if (needle === "") {
    return limit === undefined ? visible : visible.slice(0, limit);
  }

  const groups: CommandDescriptor[][] = [[], [], [], []];
  for (const descriptor of visible) {
    const name = descriptor.name.toLowerCase();
    const aliases = (descriptor.aliases ?? []).map((alias) =>
      alias.toLowerCase(),
    );

    if (name.startsWith(needle)) {
      groups[0].push(descriptor);
    } else if (aliases.some((alias) => alias.startsWith(needle))) {
      groups[1].push(descriptor);
    } else if (name.includes(needle)) {
      groups[2].push(descriptor);
    } else if (aliases.some((alias) => alias.includes(needle))) {
      groups[3].push(descriptor);
    }
  }

  const ranked = groups.flat();
  return limit === undefined ? ranked : ranked.slice(0, limit);
}

export interface ParsedSlashInput {
  /** Command name as typed, without the leading `/`. */
  name: string;
  /** `name` lowercased, for registry lookup. */
  normalizedName: string;
  /** Arguments with quotes resolved: `/title "my session"` is one argument. */
  args: string[];
  /** The unparsed remainder after the name, trimmed of leading whitespace. */
  rawArgs: string;
}

/**
 * Parse a possible slash command. Only a `/` at the very start of the input
 * counts - leading whitespace or preceding text makes it ordinary input and
 * returns `null`, as does a bare `/` with no name.
 *
 * The name runs to the first whitespace or `/`, so `/usr/bin` parses as name
 * `usr` with rawArgs `/bin`. Parsing never decides whether that is a
 * command: the dispatch layer looks the name up in the registry and treats
 * a miss as ordinary text for the model, which is what keeps paths and
 * fractions from being intercepted. The name keeps its typed case (the CLI
 * looks handlers up verbatim); use `normalizedName` for registry lookup.
 */
export function parseSlashInput(input: string): ParsedSlashInput | null {
  if (!input.startsWith("/")) {
    return null;
  }

  const rest = input.slice(1);
  const nameEnd = rest.search(/[\s/]/);
  const name = nameEnd === -1 ? rest : rest.slice(0, nameEnd);
  if (name === "") {
    return null;
  }

  const rawArgs = (nameEnd === -1 ? "" : rest.slice(nameEnd)).replace(
    /^\s+/,
    "",
  );

  return {
    name,
    normalizedName: name.toLowerCase(),
    args: tokenizeArgs(rawArgs),
    rawArgs,
  };
}

/**
 * Split an argument string on whitespace, honouring single and double
 * quotes. Backslash escapes are only processed inside double quotes, and
 * only before `"` or `\` itself; inside single quotes everything is
 * literal, and outside quotes a backslash is kept verbatim so Windows
 * paths like `C:\path\file` survive parsing. An unterminated quote takes
 * the rest of the input as part of the argument rather than failing the
 * parse.
 */
function tokenizeArgs(rawArgs: string): string[] {
  const args: string[] = [];
  let current = "";
  let hasCurrent = false;
  let quote: '"' | "'" | null = null;

  for (let i = 0; i < rawArgs.length; i++) {
    const char = rawArgs[i];

    if (quote === "'") {
      if (char === "'") {
        quote = null;
      } else {
        current += char;
      }
      continue;
    }

    if (quote === '"') {
      if (char === '"') {
        quote = null;
      } else if (
        char === "\\" &&
        (rawArgs[i + 1] === '"' || rawArgs[i + 1] === "\\")
      ) {
        current += rawArgs[++i];
      } else {
        current += char;
      }
      continue;
    }

    if (char === '"' || char === "'") {
      quote = char;
      hasCurrent = true;
    } else if (/\s/.test(char)) {
      if (hasCurrent) {
        args.push(current);
        current = "";
        hasCurrent = false;
      }
    } else {
      current += char;
      hasCurrent = true;
    }
  }

  if (hasCurrent) {
    args.push(current);
  }
  return args;
}
