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
 *
 * Every judgment below runs on a quote/escape-aware scan of the line,
 * not on raw characters (external audit #16): `git status \" > /tmp/x`
 * hides its redirection behind an escaped quote that a naive quote
 * toggle reads as opening a string, and `cat <(rm x)` runs `rm`
 * inside a process substitution a `$(...)`-only extractor never sees.
 * Single quotes and ANSI-C `$'...'` are literal, double quotes still
 * execute `$(...)`/backticks, backslash escapes the next character
 * (including a newline continuation), and `#` at a word boundary
 * comments out the rest of the line.
 */

import { isConfigDefinedGitSegment } from "./gitAlias";
import {
  hasWriteOrExecFlag,
  isDangerousEnvAssignment,
  isReadOnlyGitArguments,
  isReadOnlyHostnameArguments,
  isReadOnlySedArguments,
  isReadOnlyUniqArguments,
} from "./readOnlyCommand";

interface ShellScan {
  /** An unquoted `>`/`<` that is not a process substitution. */
  redirection: boolean;
  /** Inner command lines of `$(...)`, backticks and `<(...)`/`>(...)`. */
  embedded: string[];
  /** A quote or substitution never closed: the line is not provably safe. */
  unterminated: boolean;
}

/** Scan a single-quoted body starting just after its opening quote. */
function scanSingleQuoted(
  text: string,
  start: number,
  scan: ShellScan,
): number {
  const end = text.indexOf("'", start);
  if (end < 0) {
    scan.unterminated = true;
    return text.length;
  }
  return end + 1;
}

/**
 * Scan an ANSI-C quoted body starting just after `$'`. Backslash escapes
 * inside, so $'\'' is one word and $'\x3e' is a literal `>` character,
 * not a redirection.
 */
function scanAnsiCQuoted(text: string, start: number, scan: ShellScan): number {
  let i = start;
  let closed = false;
  while (i < text.length) {
    if (text[i] === "\\") {
      i += 2;
      continue;
    }
    if (text[i] === "'") {
      closed = true;
      i += 1;
      break;
    }
    i += 1;
  }
  if (!closed) scan.unterminated = true;
  return i;
}

/** Scan a double-quoted body starting just after its opening quote. */
function scanDoubleQuoted(
  text: string,
  start: number,
  scan: ShellScan,
): number {
  let i = start;
  let closed = false;
  while (i < text.length) {
    const inner = text[i];
    if (inner === '"') {
      closed = true;
      i += 1;
      break;
    }
    if (
      inner === "\\" &&
      i + 1 < text.length &&
      '$`"\\\n'.includes(text[i + 1])
    ) {
      i += 2;
      continue;
    }
    if (inner === "$" && text[i + 1] === "(") {
      i = scanSubstitution(text, i + 2, scan);
      continue;
    }
    if (inner === "`") {
      i = scanBacktick(text, i, scan);
      continue;
    }
    i += 1;
  }
  if (!closed) scan.unterminated = true;
  return i;
}

/**
 * Scan `text` from `start`. With `stopAtParen`, stop at the `)` that
 * closes the substitution the caller opened (nested plain parens from
 * subshells/case patterns are depth-counted, nested substitutions
 * recurse). Returns the index scanning stopped at.
 */
function scanRegion(
  text: string,
  start: number,
  stopAtParen: boolean,
  scan: ShellScan,
): number {
  let i = start;
  let parenDepth = 0;
  let wordStart = true;
  while (i < text.length) {
    const character = text[i];
    const next = text[i + 1];

    if (character === ")" && stopAtParen) {
      if (parenDepth === 0) return i;
      parenDepth -= 1;
      i += 1;
      wordStart = true;
      continue;
    }
    if (character === "(") {
      parenDepth += 1;
      i += 1;
      wordStart = true;
      continue;
    }
    if (character === "\\") {
      // An escaped character is literal, quote and operator alike;
      // backslash-newline is a line continuation, not a boundary.
      if (next === undefined) scan.unterminated = true;
      i += 2;
      wordStart = false;
      continue;
    }
    if (character === "'") {
      i = scanSingleQuoted(text, i + 1, scan);
      wordStart = false;
      continue;
    }
    if (character === "$" && next === "'") {
      i = scanAnsiCQuoted(text, i + 2, scan);
      wordStart = false;
      continue;
    }
    if (character === '"' || (character === "$" && next === '"')) {
      i = scanDoubleQuoted(text, i + (character === "$" ? 2 : 1), scan);
      wordStart = false;
      continue;
    }
    if (character === "`") {
      i = scanBacktick(text, i, scan);
      wordStart = false;
      continue;
    }
    if (character === "$" && next === "(") {
      i = scanSubstitution(text, i + 2, scan);
      wordStart = false;
      continue;
    }
    if ((character === "<" || character === ">") && next === "(") {
      // Process substitution runs its contents as a command; it is
      // embedded code, not a plain redirection.
      i = scanSubstitution(text, i + 2, scan);
      wordStart = false;
      continue;
    }
    if (character === ">" || character === "<") {
      scan.redirection = true;
      i += 1;
      wordStart = true;
      continue;
    }
    if (character === "#" && wordStart) {
      const newline = text.indexOf("\n", i);
      i = newline < 0 ? text.length : newline;
      continue;
    }
    if (/\s/.test(character) || ";&|".includes(character)) {
      wordStart = true;
      i += 1;
      continue;
    }
    wordStart = false;
    i += 1;
  }
  if (stopAtParen) scan.unterminated = true;
  return i;
}

/** Scan a `$(...)`/`<(...)` body starting just after the opening paren. */
function scanSubstitution(
  text: string,
  bodyStart: number,
  scan: ShellScan,
): number {
  const end = scanRegion(text, bodyStart, true, scan);
  scan.embedded.push(text.slice(bodyStart, end));
  // Consume the closing paren when there is one.
  return text[end] === ")" ? end + 1 : end;
}

/** Scan a backtick substitution starting at the opening backtick. */
function scanBacktick(text: string, start: number, scan: ShellScan): number {
  let i = start + 1;
  while (i < text.length) {
    if (
      text[i] === "\\" &&
      i + 1 < text.length &&
      "$`\\".includes(text[i + 1])
    ) {
      i += 2;
      continue;
    }
    if (text[i] === "`") {
      scan.embedded.push(text.slice(start + 1, i));
      return i + 1;
    }
    i += 1;
  }
  scan.unterminated = true;
  scan.embedded.push(text.slice(start + 1));
  return text.length;
}

function scanShell(text: string): ShellScan {
  const scan: ShellScan = {
    redirection: false,
    embedded: [],
    unterminated: false,
  };
  scanRegion(text, 0, false, scan);
  return scan;
}

/** Consume a single-quoted string in `command` starting after its quote. */
function skipSingleQuotedText(command: string, start: number): number {
  const end = command.indexOf("'", start);
  return end < 0 ? command.length : end + 1;
}

/** Consume an ANSI-C quoted string in `command` starting after `$'`. */
function skipAnsiCQuotedText(command: string, start: number): number {
  let j = start;
  while (j < command.length) {
    if (command[j] === "\\") {
      j += 2;
      continue;
    }
    if (command[j] === "'") {
      j += 1;
      break;
    }
    j += 1;
  }
  return j;
}

/** Consume a double-quoted string in `command` starting after its quote. */
function skipDoubleQuotedText(command: string, start: number): number {
  let j = start;
  while (j < command.length) {
    if (
      command[j] === "\\" &&
      j + 1 < command.length &&
      '$`"\\\n'.includes(command[j + 1])
    ) {
      j += 2;
      continue;
    }
    if (command[j] === "$" && command[j + 1] === "(") {
      // A substitution inside double quotes still runs, and its
      // separators belong to the inner command, not this line.
      const scan: ShellScan = {
        redirection: false,
        embedded: [],
        unterminated: false,
      };
      const end = scanRegion(command, j + 2, true, scan);
      j = command[end] === ")" ? end + 1 : end;
      continue;
    }
    if (command[j] === "`") {
      const scan: ShellScan = {
        redirection: false,
        embedded: [],
        unterminated: false,
      };
      j = scanBacktick(command, j, scan);
      continue;
    }
    if (command[j] === '"') {
      j += 1;
      break;
    }
    j += 1;
  }
  return j;
}

/**
 * Index just past a top-level command separator at `start`, or undefined
 * when the character is not one (including `&>`/`>&`/`<&` redirections).
 */
function separatorEnd(
  command: string,
  start: number,
  current: string,
): number | undefined {
  const character = command[start];
  const next = command[start + 1];
  if (character === "&" && next === "&") return start + 2;
  if (character === "|" && (next === "|" || next === "&")) return start + 2;
  if (character === ";") {
    let i = start + 1;
    // Case terminators (;;, ;&, ;;&) are one boundary.
    while (command[i] === ";" || command[i] === "&") i += 1;
    return i;
  }
  if (character === "|") return start + 1;
  if (character === "&") {
    // `&>` and `>&`/`<&` are redirections, not backgrounding.
    const previous = current.trimEnd().slice(-1);
    if (next !== ">" && previous !== ">" && previous !== "<") {
      return start + 1;
    }
    return undefined;
  }
  if (character === "\n") return start + 1;
  return undefined;
}

/**
 * Split a command line at the operators that start another command
 * (`&&`, `||`, `;`, `&`, `|`, newline), honoring quotes, escapes,
 * comments and substitution nesting: `echo "a; b"` is one segment,
 * `cat <(rm x; ls)` is one segment whose embedded command is judged
 * separately, and `2>&1` is a redirection, not a background operator.
 */
export function commandSegments(command: string): string[] {
  const segments: string[] = [];
  let current = "";
  let substitutionDepth = 0;
  let wordStart = true;
  const flush = () => {
    const segment = current.trim();
    if (segment !== "") segments.push(segment);
    current = "";
    wordStart = true;
  };

  let i = 0;
  while (i < command.length) {
    const character = command[i];
    const next = command[i + 1];

    // Quoted and escaped text rides along verbatim; it cannot split.
    if (character === "\\") {
      current += command.slice(i, i + 2);
      i += 2;
      wordStart = false;
      continue;
    }
    if (character === "'") {
      const stop = skipSingleQuotedText(command, i + 1);
      current += command.slice(i, stop);
      i = stop;
      wordStart = false;
      continue;
    }
    if (character === "$" && next === "'") {
      const stop = skipAnsiCQuotedText(command, i + 2);
      current += command.slice(i, stop);
      i = stop;
      wordStart = false;
      continue;
    }
    if (character === '"' || (character === "$" && next === '"')) {
      const stop = skipDoubleQuotedText(
        command,
        i + (character === "$" ? 2 : 1),
      );
      current += command.slice(i, stop);
      i = stop;
      wordStart = false;
      continue;
    }
    if (character === "`") {
      const scan: ShellScan = {
        redirection: false,
        embedded: [],
        unterminated: false,
      };
      const stop = scanBacktick(command, i, scan);
      current += command.slice(i, stop);
      i = stop;
      wordStart = false;
      continue;
    }
    if (
      (character === "$" && next === "(") ||
      ((character === "<" || character === ">") && next === "(")
    ) {
      substitutionDepth += 1;
      current += command.slice(i, i + 2);
      i += 2;
      wordStart = true;
      continue;
    }
    if (character === "(" && substitutionDepth > 0) {
      substitutionDepth += 1;
      current += character;
      i += 1;
      wordStart = true;
      continue;
    }
    if (character === ")" && substitutionDepth > 0) {
      substitutionDepth -= 1;
      current += character;
      i += 1;
      wordStart = false;
      continue;
    }
    if (character === "#" && wordStart && substitutionDepth === 0) {
      const newline = command.indexOf("\n", i);
      i = newline < 0 ? command.length : newline;
      continue;
    }

    if (substitutionDepth === 0) {
      const nextIndex = separatorEnd(command, i, current);
      if (nextIndex !== undefined) {
        flush();
        i = nextIndex;
        continue;
      }
    }

    current += character;
    wordStart = /\s/.test(character) || ";&|()<>".includes(character);
    i += 1;
  }
  flush();
  return segments;
}

function hasEmbeddedCode(segment: string): boolean {
  return scanShell(segment).embedded.length > 0;
}

/**
 * Unquoted redirection (`>`, `>>`, `<`, `2>`, `&>`, `>|`). An allow shape
 * never covers it: the rule approved reading a command's output, not
 * choosing where that output lands. Quoted or escaped `>` is just text;
 * an unterminated quote fails closed, because the shell would keep
 * reading and the shape cannot prove what the line does.
 */
export function hasRedirection(segment: string): boolean {
  const scan = scanShell(segment);
  return scan.redirection || scan.unterminated;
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
  // A script argument decides everything: `awk 'BEGIN{system(...)}'`
  // and `awk '{print > "file"}'` hide execution/write in the program
  // text, so no shape over the program name can answer for it.
  ["awk"],
  ["gawk"],
  ["mawk"],
  ["nawk"],
];

/**
 * Split a segment into shell words, honoring quotes (quotes removed)
 * and backslash escapes: `\rm`, `r\m`, `'rm'` and `$'rm'` are all the
 * word `rm` to the shell, so they are here too (audit round2).
 */
function shellWords(segment: string): string[] {
  const words: string[] = [];
  let current = "";
  let quote: string | null = null;
  let hasCurrent = false;
  for (let i = 0; i < segment.length; i += 1) {
    const character = segment[i];
    if (quote === "'") {
      if (character === "'") quote = null;
      else current += character;
      continue;
    }
    if (quote === '"') {
      if (character === '"') {
        quote = null;
      } else if (
        character === "\\" &&
        i + 1 < segment.length &&
        '$`"\\\n'.includes(segment[i + 1])
      ) {
        i += 1;
        if (segment[i] !== "\n") current += segment[i];
      } else {
        current += character;
      }
      continue;
    }
    if (character === "$" && segment[i + 1] === "'") {
      // ANSI-C quoting: $'rm', $'\x72m' — decode the common escapes.
      hasCurrent = true;
      i += 2;
      while (i < segment.length && segment[i] !== "'") {
        if (segment[i] === "\\" && i + 1 < segment.length) {
          const escaped = segment[i + 1];
          const simple: Record<string, string> = {
            n: "\n",
            t: "\t",
            r: "\r",
            a: "\x07",
            b: "\b",
            e: "\x1b",
            f: "\f",
            v: "\v",
          };
          if (
            escaped === "x" &&
            /^[0-9A-Fa-f]{1,2}/.test(segment.slice(i + 2))
          ) {
            const hex = /^[0-9A-Fa-f]{1,2}/.exec(segment.slice(i + 2))![0];
            current += String.fromCharCode(parseInt(hex, 16));
            i += 2 + hex.length;
            continue;
          }
          current += simple[escaped] ?? escaped;
          i += 2;
          continue;
        }
        current += segment[i];
        i += 1;
      }
      continue;
    }
    if (character === "$" && segment[i + 1] === '"') {
      quote = '"'; // $"..." locale string: same word contents
      hasCurrent = true;
      i += 1;
      continue;
    }
    if (character === '"' || character === "'") {
      quote = character;
      hasCurrent = true;
      continue;
    }
    if (character === "\\" && i + 1 < segment.length) {
      i += 1;
      if (segment[i] !== "\n") current += segment[i];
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

/**
 * `rm${IFS}-rf` is `rm -rf`: an unquoted IFS expansion is a word
 * separator. Rewrite it to a space before word splitting (quoted IFS
 * is literal text inside one word and stays).
 */
function expandUnquotedIfs(segment: string): string {
  let out = "";
  let quote: string | null = null;
  for (let i = 0; i < segment.length; i += 1) {
    const character = segment[i];
    if (quote) {
      out += character;
      if (character === quote) quote = null;
      else if (character === "\\" && quote === '"' && i + 1 < segment.length) {
        out += segment[i + 1];
        i += 1;
      }
      continue;
    }
    if (character === '"' || character === "'") {
      quote = character;
      out += character;
      continue;
    }
    if (character === "\\" && i + 1 < segment.length) {
      out += character + segment[i + 1];
      i += 1;
      continue;
    }
    const braced = /^\$\{IFS[^}]*\}/.exec(segment.slice(i));
    if (braced) {
      out += " ";
      i += braced[0].length - 1;
      continue;
    }
    if (
      segment.startsWith("$IFS", i) &&
      !/[A-Za-z0-9_]/.test(segment[i + 4] ?? "")
    ) {
      out += " ";
      i += 3;
      continue;
    }
    out += character;
  }
  return out;
}

function basename(word: string): string {
  const slash = word.lastIndexOf("/");
  return slash >= 0 ? word.slice(slash + 1) : word;
}

const ASSIGNMENT = /^[A-Za-z_][A-Za-z0-9_]*=/;

const SHELL_PROGRAMS = new Set(["bash", "sh", "zsh", "dash", "ksh", "fish"]);

/**
 * Wrappers that execute the command that follows them, with the options
 * each one takes. Knowing which options consume a value is the whole
 * point (audit round2): `env -u X rm`, `nice -n 5 rm` and
 * `sudo -u user rm` used to normalize to `X rm` / `5 rm` / `user rm`,
 * so a deny on `rm` never fired. Long options also match by unique
 * prefix (GNU getopt abbreviation, `env --uns X rm`).
 */
interface WrapperSpec {
  shortFlags: string;
  shortWithArg: string;
  /** Short options whose value is optional and only attached (`xargs -i{}`). */
  shortOptionalAttached?: string;
  longFlags: string[];
  longWithArg: string[];
  /** Long options whose value is optional and only via `=` (`xargs --eof`). */
  longOptionalArg?: string[];
  /** `NAME=value` words may appear among the options (env, sudo). */
  allowAssignments?: boolean;
  /** Option values that are themselves command lines (`env -S`, `flock -c`). */
  payloadShort?: string;
  payloadLong?: string;
  /** Operands to skip before the command (`timeout DURATION rm`). */
  skipOperands?: number;
  /** Skip an operand unless this option was given (`taskset -c 0 rm` vs `taskset 0x1 rm`). */
  skipOperandUnless?: { short: string; long: string };
  /** Legacy `nice -5` adjustment operand. */
  legacyAdjustment?: boolean;
  /** Bare `-` is an option (`env -` means `-i`). */
  dashIsOption?: boolean;
}

const WRAPPER_SPECS: Record<string, WrapperSpec> = {
  env: {
    shortFlags: "i0v",
    shortWithArg: "uCS",
    longFlags: ["ignore-environment", "null", "debug", "help", "version"],
    longWithArg: ["unset", "chdir", "split-string"],
    longOptionalArg: ["block-signal", "default-signal", "ignore-signal"],
    allowAssignments: true,
    payloadShort: "S",
    payloadLong: "split-string",
    dashIsOption: true,
  },
  nice: {
    shortFlags: "",
    shortWithArg: "n",
    longFlags: ["help", "version"],
    longWithArg: ["adjustment"],
    legacyAdjustment: true,
  },
  sudo: {
    shortFlags: "AbEeHikKlnPSsvV",
    shortWithArg: "aCDghpRrTtUu",
    longFlags: [
      "askpass",
      "background",
      "edit",
      "set-home",
      "login",
      "reset-timestamp",
      "remove-timestamp",
      "list",
      "non-interactive",
      "preserve-groups",
      "stdin",
      "shell",
      "validate",
      "version",
      "help",
    ],
    longWithArg: [
      "auth-type",
      "close-from",
      "chdir",
      "group",
      "host",
      "prompt",
      "chroot",
      "role",
      "command-timeout",
      "type",
      "other-user",
      "user",
    ],
    longOptionalArg: ["preserve-env"],
    allowAssignments: true,
  },
  doas: {
    shortFlags: "Lns",
    shortWithArg: "Cu",
    longFlags: ["help", "version"],
    longWithArg: [],
  },
  command: {
    shortFlags: "pvV",
    shortWithArg: "",
    longFlags: [],
    longWithArg: [],
  },
  builtin: { shortFlags: "", shortWithArg: "", longFlags: [], longWithArg: [] },
  exec: { shortFlags: "cl", shortWithArg: "a", longFlags: [], longWithArg: [] },
  nohup: {
    shortFlags: "",
    shortWithArg: "",
    longFlags: ["help", "version"],
    longWithArg: [],
  },
  setsid: {
    shortFlags: "cw",
    shortWithArg: "",
    longFlags: ["ctty", "wait", "help", "version"],
    longWithArg: [],
  },
  stdbuf: {
    shortFlags: "",
    shortWithArg: "ioe",
    longFlags: ["help", "version"],
    longWithArg: ["input", "output", "error"],
  },
  time: {
    shortFlags: "apv",
    shortWithArg: "fo",
    longFlags: ["append", "portability", "verbose", "help", "version"],
    longWithArg: ["format", "output"],
  },
  timeout: {
    shortFlags: "v",
    shortWithArg: "ks",
    longFlags: ["foreground", "preserve-status", "verbose", "help", "version"],
    longWithArg: ["kill-after", "signal"],
    skipOperands: 1, // DURATION
  },
  xargs: {
    shortFlags: "0oprtx",
    shortWithArg: "adEIJLnPs",
    shortOptionalAttached: "il",
    longFlags: [
      "null",
      "open-tty",
      "interactive",
      "no-run-if-empty",
      "verbose",
      "exit",
      "show-limits",
      "help",
      "version",
    ],
    longWithArg: [
      "arg-file",
      "delimiter",
      "max-args",
      "max-procs",
      "max-chars",
      "process-slot-var",
    ],
    longOptionalArg: ["eof", "replace", "max-lines"],
  },
  watch: {
    shortFlags: "bcdegptx",
    shortWithArg: "n",
    longFlags: [
      "beep",
      "color",
      "differences",
      "errexit",
      "chgexit",
      "precise",
      "no-title",
      "exec",
      "help",
      "version",
    ],
    longWithArg: ["interval"],
  },
  ionice: {
    shortFlags: "t",
    shortWithArg: "cnpPu",
    longFlags: ["terse", "help", "version"],
    longWithArg: ["class", "level", "pid", "pgid", "uid"],
  },
  taskset: {
    shortFlags: "ap",
    shortWithArg: "c",
    longFlags: ["all-tasks", "pid", "help", "version"],
    longWithArg: ["cpu-list"],
    skipOperandUnless: { short: "c", long: "cpu-list" },
  },
  chrt: {
    shortFlags: "abdifoprR",
    shortWithArg: "T",
    longFlags: [
      "batch",
      "deadline",
      "fifo",
      "idle",
      "other",
      "pid",
      "reset-on-fork",
      "round-robin",
      "help",
      "version",
    ],
    longWithArg: ["sched-runtime", "sched-deadline", "sched-period"],
    skipOperands: 1, // priority
  },
  flock: {
    shortFlags: "Fnosuvx",
    shortWithArg: "cEw",
    longFlags: [
      "shared",
      "exclusive",
      "unlock",
      "nonblock",
      "close",
      "verbose",
      "help",
      "version",
    ],
    longWithArg: ["command", "conflict-exit-code", "timeout"],
    payloadShort: "c",
    payloadLong: "command",
    skipOperandUnless: { short: "c", long: "command" },
  },
  unshare: {
    shortFlags: "CfimnpUru",
    shortWithArg: "",
    longFlags: [
      "mount",
      "uts",
      "ipc",
      "net",
      "pid",
      "user",
      "cgroup",
      "fork",
      "map-root-user",
      "keep-caps",
      "help",
      "version",
    ],
    longWithArg: ["setuid", "setgid", "propagation", "map-users", "map-groups"],
    longOptionalArg: ["mount-proc", "map-user", "map-group"],
  },
  nsenter: {
    shortFlags: "CimnpUu",
    shortWithArg: "t",
    longFlags: ["preserve-credentials", "help", "version"],
    longWithArg: ["target", "setuid", "setgid"],
    longOptionalArg: ["mount", "uts", "ipc", "net", "pid", "user", "cgroup"],
  },
};

interface WrapperParse {
  index: number;
  /** An option we do not know: the caller falls back to suffix candidates. */
  unknown: boolean;
  payloads: string[];
  sawShort: Set<string>;
  sawLong: Set<string>;
}

/** Consume a wrapper's options starting at `index` in `words`. */
function parseWrapperOptions(
  words: readonly string[],
  index: number,
  spec: WrapperSpec,
): WrapperParse {
  const payloads: string[] = [];
  const sawShort = new Set<string>();
  const sawLong = new Set<string>();
  const done = (unknown: boolean): WrapperParse => ({
    index,
    unknown,
    payloads,
    sawShort,
    sawLong,
  });

  while (index < words.length) {
    const arg = words[index];
    if (arg === "--") {
      index += 1;
      return done(false);
    }
    if (spec.allowAssignments && ASSIGNMENT.test(arg)) {
      index += 1;
      continue;
    }
    if (spec.legacyAdjustment && /^[-+][0-9]+$/.test(arg)) {
      index += 1;
      continue;
    }
    if (arg === "-" && spec.dashIsOption) {
      index += 1;
      continue;
    }
    if (arg.startsWith("--") && arg.length > 2) {
      const equals = arg.indexOf("=");
      const name = equals >= 0 ? arg.slice(2, equals) : arg.slice(2);
      const inlineValue = equals >= 0 ? arg.slice(equals + 1) : undefined;
      const allLong = [
        ...spec.longFlags,
        ...spec.longWithArg,
        ...(spec.longOptionalArg ?? []),
      ];
      const matches = allLong.filter(
        (option) => option === name || option.startsWith(name),
      );
      if (matches.length !== 1) return done(true);
      const option = matches[0];
      sawLong.add(option);
      if (spec.longFlags.includes(option)) {
        if (inlineValue !== undefined) return done(true);
        index += 1;
      } else if (spec.longWithArg.includes(option)) {
        const value = inlineValue ?? words[index + 1];
        if (value === undefined) return done(true);
        if (option === spec.payloadLong) payloads.push(value);
        index += inlineValue === undefined ? 2 : 1;
      } else {
        index += 1; // optional value only via =
      }
      continue;
    }
    if (/^-[A-Za-z0-9]/.test(arg)) {
      let consumedNext = false;
      for (let j = 1; j < arg.length; j += 1) {
        const letter = arg[j];
        if (spec.shortFlags.includes(letter)) {
          sawShort.add(letter);
          continue;
        }
        if ((spec.shortOptionalAttached ?? "").includes(letter)) {
          sawShort.add(letter);
          break; // rest of the cluster is the optional value
        }
        if (spec.shortWithArg.includes(letter)) {
          sawShort.add(letter);
          const attached = arg.slice(j + 1);
          const value = attached || words[index + 1];
          if (value === undefined) return done(true);
          if (letter === spec.payloadShort) payloads.push(value);
          consumedNext = !attached;
          break;
        }
        return done(true);
      }
      index += consumedNext ? 2 : 1;
      continue;
    }
    break; // first operand: the real command starts here
  }
  return done(false);
}

/** Words that may precede the real program inside a segment. */
const LEADING_KEYWORDS = new Set([
  "!",
  "{",
  "(",
  "then",
  "do",
  "else",
  "if",
  "elif",
  "while",
  "until",
  "coproc",
]);

/**
 * Every suffix of `words` from `from`, normalized. Used when a wrapper
 * carries an option we do not know: rather than guess which word is
 * the program, judge each candidate position, so a deny still fires
 * wherever the real program sits. Only reachable on unknown options,
 * where the conservative false positive is the right trade.
 */
function suffixCandidates(words: readonly string[], from: number): string[] {
  const candidates: string[] = [];
  for (let k = from; k < words.length; k += 1) {
    if (words[k].startsWith("-")) continue;
    candidates.push(...normalizeWords(words.slice(k)));
  }
  return candidates;
}

interface NormalizedWords {
  candidates: string[];
  /**
   * Command lines unwrapped from quoted payloads (`bash -c '...'`,
   * `eval ...`, `env -S '...'`). These are command lines by
   * construction, so substitutions inside them are real; a plain
   * normalized candidate is not, because word splitting already
   * dropped the quotes that made `echo '<(rm x)'` inert text.
   */
  innerTexts: string[];
}

function normalizeWords(words: readonly string[]): string[] {
  return normalizeWordsDetailed(words).candidates;
}

/** Normalized candidates for `find`/`fd` execution predicates. */
function findExecWordCandidates(
  program: string,
  rest: readonly string[],
): string[] {
  if (program !== "find" && program !== "fd") return [];
  const execFlags =
    program === "find"
      ? ["-exec", "-execdir", "-ok", "-okdir"]
      : ["-x", "-X", "--exec", "--exec-batch"];
  const candidates: string[] = [];
  for (let k = 0; k < rest.length; k += 1) {
    if (!execFlags.includes(rest[k])) continue;
    const inner: string[] = [];
    for (let m = k + 1; m < rest.length; m += 1) {
      if ([";", "+", "\\"].includes(rest[m])) break;
      inner.push(rest[m]);
    }
    if (inner.length > 0) candidates.push(...normalizeWords(inner));
  }
  return candidates;
}

/** The `$`-stripped spelling of a program word, when variables were used. */
function strippedVariableProgram(program: string): string | undefined {
  if (!program.includes("$")) return undefined;
  // `r${x}m` runs `rm` when x is empty; judge the stripped spelling.
  const stripped = program
    .replace(/\$\{[^}]*\}/g, "")
    .replace(/\$[A-Za-z_][A-Za-z0-9_]*/g, "")
    .replace(/\$/g, "");
  return stripped && stripped !== program ? stripped : undefined;
}

/**
 * A redirection operator, with any fd number and whether its target is glued
 * to it (`>/tmp/x`, `2>/dev/null`) or a separate word (`> out.txt`). Process
 * substitution (`<(cmd)`) is not a redirection and returns null, or a word
 * that carries a substitution would be dropped before the rule sees it.
 */
function redirectionOperator(word: string): { targetInline: boolean } | null {
  const match = /^(?:[0-9]+)?(?:&>>?|&>|>>?|<<?|<>|>&|<&|>\|)(.*)$/.exec(word);
  if (!match) return null;
  const rest = match[1] ?? "";
  if (rest.startsWith("(")) return null;
  return { targetInline: rest.length > 0 };
}

/**
 * Walk past redirections written before the program. The shell applies them
 * and runs the next word, so `>/tmp/x rm -rf /` runs `rm`: without this the
 * program reads as `>out` and every deny/ask rule misses.
 */
function skipLeadingRedirections(
  words: readonly string[],
  start: number,
): number {
  let index = start;
  for (;;) {
    let advanced = false;
    while (index < words.length) {
      const operator = redirectionOperator(words[index] ?? "");
      if (!operator) break;
      index += operator.targetInline ? 1 : 2;
      advanced = true;
    }
    if (!advanced) return index;
    // Assignments may follow a redirection (`>out FOO=1 rm x`).
    while (index < words.length && ASSIGNMENT.test(words[index] ?? "")) {
      index += 1;
    }
  }
}

function normalizeWordsDetailed(words: readonly string[]): NormalizedWords {
  const extra: string[] = [];
  const innerTexts: string[] = [];
  let index = 0;
  // Strip assignments, keywords and wrappers until a real program remains.
  for (;;) {
    while (
      index < words.length &&
      (ASSIGNMENT.test(words[index]) || LEADING_KEYWORDS.has(words[index]))
    ) {
      index += 1;
    }
    // Redirections may be written before the program, with assignments
    // between them and the command; skip both so the real program is judged.
    index = skipLeadingRedirections(words, index);
    // A function definition body runs its commands when called, and
    // the definition itself is where a deny must see them:
    // `f() { rm x; }` and `function f { rm x; }`.
    if (
      index < words.length &&
      /^[A-Za-z_][A-Za-z0-9_]*\(\)$/.test(words[index])
    ) {
      index += 1;
      continue;
    }
    if (words[index] === "function" && index + 1 < words.length) {
      index += 2;
      continue;
    }
    if (index >= words.length) return { candidates: extra, innerTexts };
    const program = basename(words[index].replace(/^[( {!]+/, ""));
    const spec = WRAPPER_SPECS[program];
    if (!spec) break;
    const parsed = parseWrapperOptions(words, index + 1, spec);
    if (parsed.unknown) {
      return {
        candidates: [...extra, ...suffixCandidates(words, index + 1)],
        innerTexts,
      };
    }
    for (const payload of parsed.payloads) {
      innerTexts.push(payload);
      extra.push(...commandSegments(payload).flatMap(normalizeSegmentForDeny));
    }
    index = parsed.index;
    let skip = spec.skipOperands ?? 0;
    if (
      spec.skipOperandUnless &&
      !parsed.sawShort.has(spec.skipOperandUnless.short) &&
      !parsed.sawLong.has(spec.skipOperandUnless.long)
    ) {
      skip += 1;
    }
    index += skip;
  }
  if (index >= words.length) return { candidates: extra, innerTexts };
  const program = basename(words[index].replace(/^[( {!]+/, ""));
  const rest = words.slice(index + 1);
  // A closing paren/brace from `(rm x)` / `{ rm x; }` rides on the
  // last word; it is not part of the argument.
  if (rest.length > 0) {
    const last = rest[rest.length - 1].replace(/[)}]+$/, "");
    if (last) rest[rest.length - 1] = last;
    else rest.pop();
  }

  if (SHELL_PROGRAMS.has(program)) {
    const cIndex = rest.findIndex(
      (word) => word === "-c" || /^-[A-Za-z]*c[A-Za-z]*$/.test(word),
    );
    if (cIndex >= 0 && rest[cIndex + 1] !== undefined) {
      // The -c payload is a command line of its own; judge its segments.
      innerTexts.push(rest[cIndex + 1]);
      return {
        candidates: [
          ...extra,
          ...commandSegments(rest[cIndex + 1]).flatMap(normalizeSegmentForDeny),
        ],
        innerTexts,
      };
    }
    return {
      candidates: [...extra, [program, ...rest].join(" ")],
      innerTexts,
    };
  }
  if (program === "eval") {
    innerTexts.push(rest.join(" "));
    return {
      candidates: [
        ...extra,
        ...commandSegments(rest.join(" ")).flatMap(normalizeSegmentForDeny),
      ],
      innerTexts,
    };
  }
  const candidates = [...extra, [program, ...rest].join(" ")];
  if (program === "busybox" || program === "toybox") {
    // The applet name is the real program: `busybox rm x`.
    if (rest.length > 0) candidates.push(...normalizeWords(rest));
  }
  candidates.push(...findExecWordCandidates(program, rest));
  const stripped = strippedVariableProgram(program);
  if (stripped) {
    candidates.push([stripped, ...rest].join(" "));
  }
  return { candidates, innerTexts };
}

function normalizeSegmentDetailed(segment: string): NormalizedWords {
  const cleaned = expandUnquotedIfs(segment.replace(/\\\n/g, ""));
  return normalizeWordsDetailed(shellWords(cleaned.trim()));
}

/**
 * Normalize one segment for restrictive matching: strip leading
 * assignments and wrapper programs (with their options/assignments),
 * unescape the program word, and reduce it to its basename.
 * `FOO=1 /bin/rm x`, `env -u X rm x`, `sudo -u user rm x`, `\rm x` and
 * `rm${IFS}x` all normalize to a candidate starting `rm`. Returns the
 * normalized segment plus any inner commands (`bash -c '...'`,
 * `eval ...`, `env -S '...'`) judged as segments of their own.
 */
export function normalizeSegmentForDeny(segment: string): string[] {
  const cleaned = expandUnquotedIfs(segment.replace(/\\\n/g, ""));
  return normalizeWords(shellWords(cleaned.trim()));
}

/**
 * Inner commands of every substitution in a segment: `$(...)`,
 * backticks, and process substitutions `<(...)`/`>(...)`, which the
 * previous extractor missed — `cat <(rm x)` and `tee >(rm x)` ran
 * `rm` where no deny rule could see it (external audit #16). Quoted
 * text is not a substitution: `echo '<(rm x)'` runs nothing.
 */
function embeddedCommands(segment: string): string[] {
  return scanShell(segment).embedded;
}

/**
 * Every spelling of a command a restrictive rule must consider: each
 * segment normalized, plus embedded substitution commands normalized,
 * recursively — `cat <(cat <(rm x))` and `bash -c 'cat <(rm x)'`
 * (whose inner line only appears after normalization) both reach the
 * innermost command.
 */
function denyCandidates(command: string): string[] {
  const candidates: string[] = [];
  const seen = new Set<string>();
  const collect = (text: string, depth: number): void => {
    if (depth > 10 || seen.has(text)) return;
    seen.add(text);
    // A backslash-newline is a line continuation, not a command
    // boundary: `r\<newline>m x` is one word.
    for (const segment of commandSegments(text.replace(/\\\n/g, ""))) {
      const normalized = normalizeSegmentDetailed(segment);
      candidates.push(segment, ...normalized.candidates);
      // Substitutions are extracted from the segment as written
      // (quotes intact) and from unwrapped payload command lines,
      // never from a plain normalized candidate: word splitting has
      // already dropped the quotes that made `echo '<(rm x)'` inert.
      for (const inner of embeddedCommands(segment)) {
        collect(inner, depth + 1);
      }
      for (const innerText of normalized.innerTexts) {
        collect(innerText, depth + 1);
      }
    }
  };
  collect(command, 0);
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
    if (
      NEVER_BY_SHAPE.some((entry) =>
        entry.every((word, index) => words[index] === word),
      )
    ) {
      return true;
    }
    // An alias or external git subcommand is the same shape problem with the
    // expansion kept in config: `Bash(git*)` written for `git status` would
    // also cover `git wipe` on a machine where that alias cleans the tree.
    return isConfigDefinedGitSegment(candidate);
  });
}

/**
 * True when any segment is a git call whose effect config decides. Unlike
 * the table above, an exact rule does not settle these either: the line the
 * user read does not contain the expansion, and the config behind it can
 * change after the rule is written.
 */
export function hasConfigDefinedGitCommand(command: unknown): boolean {
  if (typeof command !== "string") return false;
  return commandSegments(command).some(isConfigDefinedGitSegment);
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
 * Programs a shape rule can never answer for, because their arguments
 * are a program of their own: interpreters, shells, wrappers that run
 * what follows, and pagers with shell escapes. The checker also
 * narrows several of these to an ask; screening them here keeps the
 * matcher itself honest for every caller (external audit #16).
 */
const NEVER_BY_SHAPE_PROGRAMS = new Set([
  "awk",
  "gawk",
  "mawk",
  "nawk",
  "perl",
  "python",
  "python2",
  "python3",
  "node",
  "nodejs",
  "deno",
  "bun",
  "tsx",
  "ts-node",
  "ruby",
  "php",
  "lua",
  "Rscript",
  "osascript",
  "bash",
  "sh",
  "zsh",
  "dash",
  "ksh",
  "fish",
  "csh",
  "tcsh",
  "powershell",
  "pwsh",
  "cmd",
  "eval",
  "exec",
  "xargs",
  "env",
  "timeout",
  "watch",
  "script",
  "busybox",
  "toybox",
  "less",
  "more",
  "most",
  "man",
]);

/** find predicates that execute a command or write a file. */
const FIND_WRITE_OR_EXEC_PREDICATES = [
  "-delete",
  "-exec",
  "-execdir",
  "-fls",
  "-fprint",
  "-fprint0",
  "-fprintf",
  "-ok",
  "-okdir",
];

/** tar options that run a helper program. */
const TAR_EXEC_FLAGS = [
  "checkpoint-action",
  "info-script",
  "new-volume-script",
  "rsh-command",
  "to-command",
  "use-compress-program",
];

/**
 * Git subcommands that mix read and write forms under one name. A
 * shape written for the read form (`git stash*` from approving
 * `git stash list`) must not cover the write form, so these pass a
 * shape only in their read form (see isReadOnlyGitArguments).
 */
const GIT_MIXED_SUBCOMMANDS = new Set([
  "bisect",
  "branch",
  "bundle",
  "config",
  "notes",
  "reflog",
  "remote",
  "replace",
  "sparse-checkout",
  "stash",
  "submodule",
  "symbolic-ref",
  "tag",
  "worktree",
]);

/** Git subcommands whose whole purpose is running another program. */
const GIT_EXEC_SUBCOMMANDS = new Set([
  "credential",
  "daemon",
  "hook",
  "instaweb",
  "maintenance",
  "send-email",
]);

/** Long-flag match including GNU abbreviation (`--out` for `--output`). */
function matchesLongFlag(arg: string, flagNames: readonly string[]): boolean {
  if (!arg.startsWith("--") || arg.length <= 2) return false;
  const name = arg.slice(2).split("=")[0];
  return flagNames.some((flag) => name === flag || flag.startsWith(name));
}

/** A short-flag cluster containing any of `letters` (`sort -ro out`). */
function shortClusterHas(arg: string, letters: string): boolean {
  return (
    /^-[A-Za-z]/.test(arg) &&
    [...arg.slice(1)].some((letter) => letters.includes(letter))
  );
}

/**
 * Screen one git invocation's arguments. Global `-c`/`--config-env`
 * inject config that can point pagers, fsmonitors and aliases at
 * arbitrary code; transport flags (`--upload-pack` and friends) name
 * a command git runs; `--output` turns a read into a file write.
 * Unknown global options fail closed rather than guess.
 */
function gitArgumentsUnsafe(args: readonly string[]): boolean {
  let index = 0;
  while (index < args.length) {
    const arg = args[index];
    if (arg === "--") {
      index += 1;
      break;
    }
    if (!arg.startsWith("-") || arg === "-") break;
    if (
      arg === "-c" ||
      arg.startsWith("-c") ||
      matchesLongFlag(arg, ["config-env", "exec-path"])
    ) {
      return true;
    }
    if (
      [
        "-C",
        "--git-dir",
        "--work-tree",
        "--namespace",
        "--super-prefix",
        "--attr-source",
      ].includes(arg)
    ) {
      index += 2;
      continue;
    }
    if (
      /^--(git-dir|work-tree|namespace|super-prefix|attr-source)=/.test(arg) ||
      [
        "-p",
        "--paginate",
        "--no-pager",
        "--bare",
        "--literal-pathspecs",
        "--glob-pathspecs",
        "--noglob-pathspecs",
        "--icase-pathspecs",
        "--no-optional-locks",
        "--no-replace-objects",
        "--version",
        "--help",
        "-h",
      ].includes(arg)
    ) {
      index += 1;
      continue;
    }
    return true; // unknown global option: not provably inert
  }
  const subcommand = args[index];
  if (subcommand === undefined) return false;
  const rest = args.slice(index + 1);
  if (GIT_EXEC_SUBCOMMANDS.has(subcommand)) return true;
  if (hasWriteOrExecFlag("git", rest)) return true;
  if (
    rest.some(
      (arg) =>
        matchesLongFlag(arg, [
          "upload-pack",
          "receive-pack",
          "exec",
          "output",
          "open-files-in-pager",
          "ext-diff",
          "textconv",
          "config-env",
          "lost-found",
        ]) || arg.startsWith("ext::"),
    )
  ) {
    return true;
  }
  // `git grep -O<cmd>` opens matches in a pager command.
  if (subcommand === "grep" && rest.some((arg) => shortClusterHas(arg, "O"))) {
    return true;
  }
  if (
    subcommand === "archive" &&
    rest.some((arg) => matchesLongFlag(arg, ["remote"]))
  ) {
    return true;
  }
  if (GIT_MIXED_SUBCOMMANDS.has(subcommand)) {
    return !isReadOnlyGitArguments(subcommand, rest);
  }
  return false;
}

/** Screen one parsed command (program + arguments) for shape safety. */
function commandArgumentsUnsafe(words: readonly string[]): boolean {
  let index = 0;
  while (index < words.length && ASSIGNMENT.test(words[index])) {
    if (isDangerousEnvAssignment(words[index])) return true;
    index += 1;
  }
  while (index < words.length && LEADING_KEYWORDS.has(words[index])) {
    index += 1;
  }
  if (index >= words.length) return false;
  const program = basename(words[index].replace(/^[( {!]+/, ""));
  const args = words.slice(index + 1);

  if (NEVER_BY_SHAPE_PROGRAMS.has(program)) return true;
  if (hasWriteOrExecFlag(program, args)) return true;

  switch (program) {
    case "find":
      return args.some((arg) =>
        FIND_WRITE_OR_EXEC_PREDICATES.some(
          (predicate) => arg === predicate || arg.startsWith(predicate),
        ),
      );
    case "fd":
      return args.some(
        (arg) =>
          matchesLongFlag(arg, ["exec", "exec-batch"]) ||
          shortClusterHas(arg, "xX"),
      );
    case "sort":
      return args.some(
        (arg) =>
          matchesLongFlag(arg, ["output", "compress-program"]) ||
          shortClusterHas(arg, "o"),
      );
    case "sed":
      // Only a provably read-only script passes a shape: `1w file`
      // and `1e cmd` write/execute from inside the script text.
      return !isReadOnlySedArguments(args);
    case "uniq":
      return !isReadOnlyUniqArguments(args);
    case "hostname":
      return !isReadOnlyHostnameArguments(args);
    case "date":
      // An operand sets the system date; a +FORMAT operand prints.
      return args.some((arg) => !arg.startsWith("-") && !arg.startsWith("+"));
    case "rg":
      return args.some(
        (arg) =>
          matchesLongFlag(arg, [
            "pre",
            "pre-glob",
            "hostname-bin",
            "search-zip",
          ]) || shortClusterHas(arg, "z"),
      );
    case "tar":
      return args.some(
        (arg) =>
          matchesLongFlag(arg, TAR_EXEC_FLAGS) || shortClusterHas(arg, "IF"),
      );
    case "git":
      return gitArgumentsUnsafe(args);
    default:
      return false;
  }
}

/**
 * True when a segment's arguments carry an execution or write side
 * effect a shape rule cannot answer for, however the pattern is
 * written: `find . -exec ...`, `sed -n '1w /tmp/x'`, `sort --out=/tmp/x`,
 * `fd -x ...`, `git stash push`, `git log --upload-pack=...`. The
 * segment is screened as written and in its normalized spellings, so
 * `env find . -exec ...` and `/usr/bin/find . -exec ...` count too.
 * Only an exact-line rule (the line the user read) covers these.
 */
export function hasUnsafeShapeArguments(segment: string): boolean {
  const cleaned = expandUnquotedIfs(segment.replace(/\\\n/g, ""));
  if (commandArgumentsUnsafe(shellWords(cleaned.trim()))) return true;
  return normalizeSegmentForDeny(segment).some((candidate) =>
    commandArgumentsUnsafe(shellWords(candidate)),
  );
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
  // Arguments can turn a reading program into an executor/writer
  // (`find -exec`, `sed '1w file'`, `git stash push`); a shape over
  // the program name cannot answer for those either.
  if (segments.some(hasUnsafeShapeArguments)) return false;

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
