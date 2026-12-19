/**
 * A `Bash(...)` rule grants a shape of command, and the shape has to survive the
 * two ways a single call can hide more than one command: another command after a
 * shell operator, and arbitrary code inside a substitution. Matching the whole
 * command string against the pattern let `Bash(git*)` approve
 * `git add . && rm -rf /`, and `generatePolicyRule` wrote exactly that rule when
 * the user approved such a chain.
 *
 * Restrictive (ask/deny) matching is deliberately asymmetric (audit #16):
 * it normalizes each segment — stripping `FOO=1` assignments, wrapper
 * programs (`env`, `command`, `timeout`, ...), directory prefixes
 * (`/bin/rm`), and unwrapping `bash -c '...'`, `eval ...` and `$(...)` —
 * so a deny written as `Bash(rm*)` cannot be dodged by spelling the same
 * command differently. Allow matching never normalizes: it approves only
 * the shape as written, with a word boundary after the prefix and no
 * redirection (`git status > ~/.bashrc` is not `git status`).
 */

/** The operators that end one command and start another. */
const COMMAND_SEPARATOR = /&&|\|\||[;&|\n]/;

/**
 * Code that runs inside a single segment: a substitution, an eval-shaped
 * backtick, or a process substitution. A rule about a command name cannot speak
 * for what these run.
 */
const EMBEDDED_CODE = /\$\(|`|<\(|>\(/;

export function commandSegments(command: string): string[] {
  return command
    .split(COMMAND_SEPARATOR)
    .map((segment) => segment.trim())
    .filter((segment) => segment !== "");
}

function hasEmbeddedCode(segment: string): boolean {
  return EMBEDDED_CODE.test(segment);
}

/**
 * Unquoted redirection (`>`, `>>`, `<`, `2>`, `&>`, `>|`). An allow shape
 * never covers it: the rule approved reading a command's output, not
 * choosing where that output lands. Quoted `>` is just text.
 */
export function hasRedirection(segment: string): boolean {
  let quote: string | null = null;
  for (let i = 0; i < segment.length; i += 1) {
    const character = segment[i];
    if (quote) {
      if (character === quote) quote = null;
      continue;
    }
    if (character === '"' || character === "'") {
      quote = character;
      continue;
    }
    if (character === ">" || character === "<") return true;
  }
  return false;
}

/**
 * Commands whose effect is not visible in their name: they remove, they reach
 * another machine, they publish, they run what they fetched, or they rewrite
 * history. A rule about a *shape* cannot answer for them, because the shape is
 * exactly what they vary by - `Bash(git*)` written to approve `git status` would
 * also approve `git push --force`. Only a rule that is the whole line the user
 * read covers these, and the approval prompt writes that form for them.
 */
const NEVER_BY_SHAPE: string[][] = [
  ["rm"],
  ["rmdir"],
  ["dd"],
  ["mkfs"],
  ["shred"],
  ["fdisk"],
  ["parted"],
  ["sudo"],
  ["doas"],
  ["su"],
  ["ssh"],
  ["scp"],
  ["sftp"],
  ["curl"],
  ["wget"],
  ["docker"],
  ["podman"],
  ["kubectl"],
  ["helm"],
  ["terraform"],
  ["aws"],
  ["npm", "publish"],
  ["yarn", "publish"],
  ["pnpm", "publish"],
  ["twine", "upload"],
  ["git", "push"],
  ["git", "reset"],
  ["git", "clean"],
  ["git", "rebase"],
  ["git", "filter-branch"],
];

/** Split a segment into shell words, honoring quotes (quotes removed). */
function shellWords(segment: string): string[] {
  const words: string[] = [];
  let current = "";
  let quote: string | null = null;
  let hasCurrent = false;
  for (let i = 0; i < segment.length; i += 1) {
    const character = segment[i];
    if (quote) {
      if (character === quote) quote = null;
      else if (character === "\\" && quote === '"' && i + 1 < segment.length) {
        i += 1;
        current += segment[i];
      } else current += character;
      continue;
    }
    if (character === '"' || character === "'") {
      quote = character;
      hasCurrent = true;
      continue;
    }
    if (/\s/.test(character)) {
      if (hasCurrent || current) words.push(current);
      current = "";
      hasCurrent = false;
      continue;
    }
    current += character;
    hasCurrent = true;
  }
  if (hasCurrent || current) words.push(current);
  return words;
}

function basename(word: string): string {
  const slash = word.lastIndexOf("/");
  return slash >= 0 ? word.slice(slash + 1) : word;
}

const ASSIGNMENT = /^[A-Za-z_][A-Za-z0-9_]*=/;

/** Wrappers that execute the command that follows them. */
const WRAPPER_PROGRAMS = new Set([
  "env",
  "command",
  "builtin",
  "exec",
  "nice",
  "nohup",
  "setsid",
  "stdbuf",
  "time",
  "xargs",
]);

const SHELL_PROGRAMS = new Set(["bash", "sh", "zsh", "dash", "ksh", "fish"]);

/**
 * Normalize one segment for restrictive matching: strip leading
 * assignments and wrapper programs (with their flags/assignments), and
 * reduce the program to its basename. `FOO=1 /bin/rm x`, `env rm x` and
 * `timeout 5 rm x` all normalize to `rm x`. Returns the normalized
 * segment plus any inner commands (`bash -c '...'`, `eval ...`) that
 * must be judged as segments of their own.
 */
export function normalizeSegmentForDeny(segment: string): string[] {
  const words = shellWords(segment.trim());
  let index = 0;
  // Strip assignments and wrappers until a real program remains.
  for (;;) {
    while (index < words.length && ASSIGNMENT.test(words[index])) index += 1;
    if (index >= words.length) return [];
    const program = basename(words[index]);
    if (program === "timeout") {
      // timeout [flags] DURATION command...
      index += 1;
      while (index < words.length && words[index].startsWith("-")) index += 1;
      if (index < words.length) index += 1; // duration
      continue;
    }
    if (WRAPPER_PROGRAMS.has(program)) {
      index += 1;
      // Wrapper flags and (for env) assignments before the real program.
      while (
        index < words.length &&
        (words[index].startsWith("-") || ASSIGNMENT.test(words[index]))
      ) {
        index += 1;
      }
      continue;
    }
    if (program === "sudo" || program === "doas") {
      index += 1;
      while (
        index < words.length &&
        (words[index].startsWith("-") || ASSIGNMENT.test(words[index]))
      ) {
        index += 1;
      }
      continue;
    }
    break;
  }
  if (index >= words.length) return [];
  const program = basename(words[index]);
  const rest = words.slice(index + 1);

  if (SHELL_PROGRAMS.has(program)) {
    const cIndex = rest.findIndex(
      (word) => word === "-c" || /^-[A-Za-z]*c[A-Za-z]*$/.test(word),
    );
    if (cIndex >= 0 && rest[cIndex + 1] !== undefined) {
      // The -c payload is a command line of its own; judge its segments.
      return commandSegments(rest[cIndex + 1]).flatMap(normalizeSegmentForDeny);
    }
    return [[program, ...rest].join(" ")];
  }
  if (program === "eval") {
    return commandSegments(rest.join(" ")).flatMap(normalizeSegmentForDeny);
  }
  return [[program, ...rest].join(" ")];
}

/** Inner commands of `$(...)` and backtick substitutions in a segment. */
function embeddedCommands(segment: string): string[] {
  const found: string[] = [];
  for (let i = 0; i < segment.length; i += 1) {
    if (segment[i] === "$" && segment[i + 1] === "(") {
      let depth = 1;
      let j = i + 2;
      for (; j < segment.length && depth > 0; j += 1) {
        if (segment[j] === "(") depth += 1;
        else if (segment[j] === ")") depth -= 1;
      }
      found.push(segment.slice(i + 2, j - 1));
      i = j - 1;
    } else if (segment[i] === "`") {
      const end = segment.indexOf("`", i + 1);
      if (end > i) {
        found.push(segment.slice(i + 1, end));
        i = end;
      }
    }
  }
  return found;
}

/**
 * Every spelling of a command a restrictive rule must consider: each
 * segment normalized, plus embedded substitution commands normalized.
 */
function denyCandidates(command: string): string[] {
  const candidates: string[] = [];
  for (const segment of commandSegments(command)) {
    candidates.push(segment);
    candidates.push(...normalizeSegmentForDeny(segment));
    for (const inner of embeddedCommands(segment)) {
      for (const innerSegment of commandSegments(inner)) {
        candidates.push(innerSegment);
        candidates.push(...normalizeSegmentForDeny(innerSegment));
      }
    }
  }
  return candidates;
}

/**
 * True when a segment is one of those commands. Matching is by leading words, so
 * `su` does not match `sudo` and `git push` is told apart from `git push-config`.
 * Normalized first, so `/bin/rm`, `FOO=1 rm` and `env rm` count too.
 */
export function isCommandRiskyAlone(segment: string): boolean {
  const candidates = [segment.trim(), ...normalizeSegmentForDeny(segment)];
  return candidates.some((candidate) => {
    const words = candidate.split(/[\s\t]+/).filter(Boolean);
    if (words.length > 0) words[0] = basename(words[0]);
    return NEVER_BY_SHAPE.some((entry) =>
      entry.every((word, index) => words[index] === word),
    );
  });
}

function globToRegExp(pattern: string): RegExp {
  const escaped = pattern.replace(/[.+^${}()|[\]\\]/g, "\\$&");
  return new RegExp(`^${escaped.replace(/\*/g, ".*").replace(/\?/g, ".")}$`);
}

/**
 * Prefix-shape match with a word boundary: `git status*` covers
 * `git status` and `git status --short`, never `git status-xxx`;
 * `ls*` covers `ls -la`, never `lsvirtual`.
 */
function prefixShapeMatches(segment: string, prefix: string): boolean {
  return (
    segment === prefix ||
    segment.startsWith(`${prefix} `) ||
    segment.startsWith(`${prefix}\t`)
  );
}

function shapeMatches(segment: string, pattern: string): boolean {
  const prefixRule = /^([^*?]+)\*$/.exec(pattern);
  if (prefixRule) {
    return prefixShapeMatches(segment, prefixRule[1].trimEnd());
  }
  return globToRegExp(pattern).test(segment);
}

/**
 * True when the whole command is covered by the rule. A rule without a wildcard
 * names one exact command line, so it is compared as written; a rule with one has
 * to fit every command the call actually runs, with no redirection and no
 * embedded code riding along.
 */
export function bashCommandMatches(command: string, pattern: string): boolean {
  const trimmed = command.trim();
  if (!trimmed || !pattern) return false;

  if (!pattern.includes("*") && !pattern.includes("?")) {
    return trimmed === pattern;
  }

  const segments = commandSegments(trimmed);
  if (segments.length === 0) return false;
  if (segments.some(hasEmbeddedCode)) return false;
  if (segments.some(hasRedirection)) return false;
  // A shape rule stops here: see NEVER_BY_SHAPE for why these need the exact line.
  if (segments.some(isCommandRiskyAlone)) return false;

  return segments.every((segment) => shapeMatches(segment, pattern));
}

/**
 * Restrictive matching for ask/exclude rules: the rule fires when ANY
 * segment matches its shape, including never-by-shape commands — a deny
 * written as `Bash(rm*)` must catch `rm x`, `ls && rm x`, `/bin/rm x`,
 * `FOO=1 rm x`, `env rm x`, `bash -c 'rm x'` and `echo "$(rm x)"`,
 * which the allow matcher deliberately refuses to cover by shape.
 */
export function bashCommandMatchesAnySegment(
  command: string,
  pattern: string,
): boolean {
  const trimmed = command.trim();
  if (!trimmed || !pattern) return false;
  if (!pattern.includes("*") && !pattern.includes("?")) {
    if (trimmed === pattern) return true;
    // Exact deny for `rm -rf x` also fires on its normalized spellings.
    return denyCandidates(trimmed).some((candidate) => candidate === pattern);
  }
  return denyCandidates(trimmed).some((candidate) =>
    shapeMatches(candidate, pattern),
  );
}
