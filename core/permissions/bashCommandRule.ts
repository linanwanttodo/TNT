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
const LEADING_KEYWORDS = new Set(["!", "{", "(", "then", "do", "else"]);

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

function normalizeWords(words: readonly string[]): string[] {
  const extra: string[] = [];
  let index = 0;
  // Strip assignments, keywords and wrappers until a real program remains.
  for (;;) {
    while (
      index < words.length &&
      (ASSIGNMENT.test(words[index]) || LEADING_KEYWORDS.has(words[index]))
    ) {
      index += 1;
    }
    if (index >= words.length) return extra;
    const program = basename(words[index].replace(/^[( {!]+/, ""));
    const spec = WRAPPER_SPECS[program];
    if (!spec) break;
    const parsed = parseWrapperOptions(words, index + 1, spec);
    if (parsed.unknown) {
      return [...extra, ...suffixCandidates(words, index + 1)];
    }
    for (const payload of parsed.payloads) {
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
  if (index >= words.length) return extra;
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
      return [
        ...extra,
        ...commandSegments(rest[cIndex + 1]).flatMap(normalizeSegmentForDeny),
      ];
    }
    return [...extra, [program, ...rest].join(" ")];
  }
  if (program === "eval") {
    return [
      ...extra,
      ...commandSegments(rest.join(" ")).flatMap(normalizeSegmentForDeny),
    ];
  }
  const candidates = [...extra, [program, ...rest].join(" ")];
  if (program === "busybox" || program === "toybox") {
    // The applet name is the real program: `busybox rm x`.
    if (rest.length > 0) candidates.push(...normalizeWords(rest));
  }
  if (program === "find" || program === "fd") {
    // `find . -exec rm {} +` / `fd -x rm` run the words after the flag.
    const execFlags =
      program === "find"
        ? ["-exec", "-execdir", "-ok", "-okdir"]
        : ["-x", "-X", "--exec", "--exec-batch"];
    for (let k = 0; k < rest.length; k += 1) {
      if (!execFlags.includes(rest[k])) continue;
      const inner: string[] = [];
      for (let m = k + 1; m < rest.length; m += 1) {
        if ([";", "+", "\\"].includes(rest[m])) break;
        inner.push(rest[m]);
      }
      if (inner.length > 0) candidates.push(...normalizeWords(inner));
    }
  }
  if (program.includes("$")) {
    // `r${x}m` runs `rm` when x is empty; judge the stripped spelling.
    const stripped = program
      .replace(/\$\{[^}]*\}/g, "")
      .replace(/\$[A-Za-z_][A-Za-z0-9_]*/g, "")
      .replace(/\$/g, "");
    if (stripped && stripped !== program) {
      candidates.push([stripped, ...rest].join(" "));
    }
  }
  return candidates;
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
  // A backslash-newline is a line continuation, not a command boundary:
  // `r\<newline>m x` is one word.
  for (const segment of commandSegments(command.replace(/\\\n/g, ""))) {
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
