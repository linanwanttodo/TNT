import * as path from "path";

/**
 * Recognizes shell commands that only read.
 *
 * Plan mode promises that the project is not modified, so a command is
 * accepted there only when this module can show it cannot write. The list is
 * deliberately narrow: an unrecognized command is treated as a writer, which
 * costs a denial the model can recover from by asking the user to switch
 * modes, while the opposite mistake would silently edit the working tree.
 *
 * A command that reaches a shell operator is rejected outright. Every operator
 * either writes (`>`, `>>`), pipes into another program, or chains a second
 * command whose own arguments were never inspected, so analyzing the first
 * word would prove nothing about the whole line. Command substitution is
 * rejected inside double quotes too (`echo "$(rm x)"` runs rm — audit #16);
 * only single quotes are literal. Wrapper programs that execute their
 * arguments (`env`, `xargs`, `timeout`, pagers with shell escapes, ...)
 * are not read-only no matter what follows them.
 */

const READ_ONLY_COMMANDS = new Set([
  "base64",
  "cat",
  "cloc",
  "cut",
  "date",
  "df",
  "diff",
  "du",
  "echo",
  "fd",
  "file",
  "find",
  "grep",
  "head",
  "hostname",
  "id",
  "jq",
  "ls",
  "md5sum",
  "printenv",
  "printf",
  "pwd",
  "rg",
  "sed",
  "sha256sum",
  "sort",
  "stat",
  "tail",
  "tokei",
  "tree",
  "type",
  "uname",
  "uniq",
  "wc",
  "which",
  "whoami",
]);

/**
 * Long flags that turn a reading command into a writer or an executor:
 * output files, in-place edits, and "run this helper" hooks such as
 * `rg --pre <cmd>`, `fd --exec`, `git grep --open-files-in-pager`.
 */
const WRITE_OR_EXEC_FLAGS: Record<string, string[]> = {
  base64: ["--output"],
  cloc: ["--out", "--report-file"],
  date: ["--set"],
  fd: ["--exec", "--exec-batch"],
  file: ["--compile"],
  find: [
    "-delete",
    "-exec",
    "-execdir",
    "-fls",
    "-fprint",
    "-fprint0",
    "-fprintf",
    "-ok",
    "-okdir",
  ],
  git: [
    "--output",
    "--open-files-in-pager",
    "--ext-diff",
    "--textconv",
    "--edit",
    // Transport helpers git runs as commands, and config injection
    // that can point a pager/fsmonitor/alias at arbitrary code.
    "--upload-pack",
    "--receive-pack",
    "--exec",
    "--config-env",
    "--lost-found",
  ],
  rg: ["--pre", "--pre-glob", "--search-zip", "--hostname-bin"],
  sed: ["--in-place", "--file"],
  sort: ["--output", "--compress-program"],
  tokei: ["--output"],
  tree: ["--output"],
};

/**
 * Short flags with the same effect, matched inside clusters too
 * (`fd -tx`, `rg -z`, `tree -o file`, `sed -i`, `git grep -O<cmd>`).
 * Only listed where the letter is not a harmless flag for that program
 * (`grep -o` is --only-matching and stays allowed).
 */
const WRITE_OR_EXEC_SHORT_FLAGS: Record<string, string> = {
  base64: "o",
  date: "s",
  fd: "xX",
  file: "C",
  git: "O",
  rg: "z",
  sed: "if",
  sort: "o",
  tree: "o",
};

const GIT_READ_ONLY_SUBCOMMANDS = new Set([
  "blame",
  "cat-file",
  "describe",
  "diff",
  "grep",
  "log",
  "ls-files",
  "ls-remote",
  "name-rev",
  "rev-parse",
  "shortlog",
  "show",
  "show-ref",
  "status",
]);

/**
 * Subcommands whose first argument decides whether they write. The
 * read verb must come first: `git stash push -m list` contains the
 * word `list` as a message, and judging by "some argument matches"
 * called it a read (external audit #16).
 */
const GIT_CONDITIONAL_SUBCOMMANDS: Record<string, string[]> = {
  bisect: ["log"],
  bundle: ["list-heads", "verify"],
  notes: ["get-ref", "list", "show"],
  "sparse-checkout": ["list"],
  stash: ["list", "show"],
  submodule: ["status"],
  worktree: ["list"],
};

/** Conditional subcommands that also read when given no verb at all. */
const GIT_BARE_READ_SUBCOMMANDS = new Set([
  "notes",
  "reflog",
  "remote",
  "replace",
  "submodule",
]);

/**
 * `git branch` / `git tag` list only with list-shaped flags; `-D`, `-d`,
 * `-m`, `-f`, `-a` etc. create, rename or delete refs, so the flag set
 * is an allowlist rather than "any flag".
 */
const GIT_LIST_ONLY_FLAGS: Record<string, RegExp> = {
  branch:
    /^(-a|-r|-v|-vv|--all|--remotes|--verbose|--list|--show-current|--contains(=.+)?|--no-contains(=.+)?|--merged(=.+)?|--no-merged(=.+)?|--points-at(=.+)?|--sort=.+|--format=.+)$/,
  tag: /^(-l|-n\d*|--list|--sort=.+|--format=.+|--contains(=.+)?|--no-contains(=.+)?|--merged(=.+)?|--no-merged(=.+)?|--points-at(=.+)?)$/,
};

const PACKAGE_MANAGERS = new Set(["npm", "pnpm", "yarn"]);
const PACKAGE_MANAGER_READ_ONLY_SUBCOMMANDS = new Set([
  "--version",
  "-v",
  "info",
  "list",
  "ls",
  "outdated",
  "view",
  "why",
]);

/**
 * Leading `NAME=value` assignments are fine only for inert names.
 * Loader/interpreter/pager variables turn the "read-only" program into
 * arbitrary code (`LD_PRELOAD=evil.so ls`, `PAGER=evil git log`), and
 * config-location variables point it at attacker config carrying exec
 * hooks (`RIPGREP_CONFIG_PATH=evil rg x` runs the config's `--pre`
 * script; `HOME=`/`XDG_CONFIG_HOME=` relocate git/rg config the same
 * way — audit round2). HOME/XDG overrides downgrade even a harmless
 * `ls` to ask: the rare legit override costs one prompt, the opposite
 * mistake executes repo-supplied config in plan mode.
 */
const DANGEROUS_ENV_NAME =
  /^(LD_|DYLD_|GIT_|XDG_|RIPGREP_|OPENSSL_|PATH$|HOME$|IFS$|ENV$|BASH_ENV$|ZDOTDIR$|PAGER$|MANPAGER$|LESS$|LESSOPEN$|LESSCLOSE$|EDITOR$|VISUAL$|BROWSER$|INPUTRC$|PROMPT_COMMAND$|SHELLOPTS$|BASHOPTS$|PS4$|GLOBIGNORE$|NODE_OPTIONS$|NODE_PATH$|PYTHONSTARTUP$|PYTHONPATH$|PYTHONHOME$|RUBYOPT$|RUBYLIB$|GEM_HOME$|GEM_PATH$|PERL5OPT$|PERL5LIB$|PERLLIB$|SSLKEYLOGFILE$|GNUPGHOME$|SSH_ASKPASS$)/;

/** Directories a slash-qualified program may live in and still be trusted. */
/** True for a `NAME=value` word whose name can hijack loading/paging. */
export function isDangerousEnvAssignment(word: string): boolean {
  const assignment = /^([A-Za-z_][A-Za-z0-9_]*)=/.exec(word);
  return assignment !== null && DANGEROUS_ENV_NAME.test(assignment[1]);
}

const TRUSTED_PROGRAM_DIRS = new Set([
  "/bin",
  "/usr/bin",
  "/usr/local/bin",
  "/opt/homebrew/bin",
  "/home/linuxbrew/.linuxbrew/bin",
]);

/**
 * Scan for shell operators and substitutions, quote-aware. Single quotes
 * are literal; inside double quotes `$(...)`, backticks and `${...}`
 * still execute/expand, so they reject. Redirection (`>`, `>>`, `<`,
 * `2>`, `&>`) anywhere outside single quotes rejects: a read-only
 * command never needs to redirect.
 */
function hasShellOperator(command: string): boolean {
  let quote: string | null = null;

  for (let i = 0; i < command.length; i += 1) {
    const character = command[i];
    if (quote === "'") {
      if (character === "'") quote = null;
      continue;
    }
    if (quote === '"') {
      if (character === '"') {
        quote = null;
        continue;
      }
      if (character === "`") return true;
      if (
        character === "$" &&
        (command[i + 1] === "(" || command[i + 1] === "{")
      ) {
        return true;
      }
      if (character === "\\") i += 1; // escaped char inside double quotes
      continue;
    }
    if (character === '"' || character === "'") {
      quote = character;
      continue;
    }
    if (character === "\\") return true; // escapes hide the real word
    if ("<>|;&()`\n".includes(character)) return true;
    if (
      character === "$" &&
      (command[i + 1] === "(" || command[i + 1] === "{")
    ) {
      return true;
    }
  }
  // Unterminated quote: the shell would keep reading; not provably safe.
  return quote !== null;
}

/** Split into words honoring quotes (quotes removed, contents kept). */
function tokenize(command: string): string[] {
  const tokens: string[] = [];
  let current = "";
  let quote: string | null = null;
  let hasCurrent = false;
  for (let i = 0; i < command.length; i += 1) {
    const character = command[i];
    if (quote) {
      if (character === quote) {
        quote = null;
      } else if (
        character === "\\" &&
        quote === '"' &&
        i + 1 < command.length
      ) {
        i += 1;
        current += command[i];
      } else {
        current += character;
      }
      continue;
    }
    if (character === '"' || character === "'") {
      quote = character;
      hasCurrent = true;
      continue;
    }
    if (/\s/.test(character)) {
      if (hasCurrent || current.length > 0) tokens.push(current);
      current = "";
      hasCurrent = false;
      continue;
    }
    current += character;
    hasCurrent = true;
  }
  if (hasCurrent || current.length > 0) tokens.push(current);
  return tokens;
}

/**
 * A flag that turns a reading command into a writer/executor, matched in
 * the forms a shell accepts: `--output=file`, `-o file`, `-ofile`,
 * clusters (`-tx`), and the BSD spelling `-i.bak`. Long flags also
 * match by abbreviation — GNU getopt accepts any unambiguous prefix,
 * so `sort --out=/tmp/x` and even `sort --o=/tmp/x` write the file
 * (external audit #16). A longer name that merely starts with a
 * dangerous flag (`--output-indicator-new`) is a different flag and
 * stays allowed.
 */
export function hasWriteOrExecFlag(
  program: string,
  args: readonly string[],
): boolean {
  const longFlags = WRITE_OR_EXEC_FLAGS[program] ?? [];
  const shortFlags = WRITE_OR_EXEC_SHORT_FLAGS[program] ?? "";
  return args.some((arg) => {
    // Single-dash long predicates (`find -exec`, `-fprint`) match as
    // written; they have no abbreviation form.
    if (
      longFlags.some(
        (flag) =>
          !flag.startsWith("--") &&
          (arg === flag || arg.startsWith(`${flag}=`)),
      )
    ) {
      return true;
    }
    if (arg.startsWith("--") && arg.length > 2) {
      const name = arg.slice(2).split("=")[0];
      if (
        longFlags.some((flag) => {
          if (!flag.startsWith("--")) return false;
          const flagName = flag.slice(2);
          return name === flagName || flagName.startsWith(name);
        })
      ) {
        return true;
      }
    }
    if (
      shortFlags &&
      /^-[A-Za-z]/.test(arg) &&
      [...arg.slice(1)].some((letter) => shortFlags.includes(letter))
    ) {
      return true;
    }
    return false;
  });
}

/**
 * sed is read-only only for a whitelist of script commands (audit
 * round2). The previous blacklist regex missed negated addresses
 * (`1!e echo hi`, `1!w file`) and flag order (`s/a/b/eg`), and sed's
 * grammar has too many spellings to blacklist reliably. Only commands
 * that print/delete/rearrange the pattern space are allowed; `e`, `w`,
 * `r`, `a`, `i`, `c` and friends reject, as does any flag on `s///`
 * outside print/global/occurrence/case (`s///e`, `s///w` execute/write).
 * A false positive costs a denial the model can reword.
 */
interface SedScriptCursor {
  index: number;
}

function skipSedWhitespace(script: string, cursor: SedScriptCursor): void {
  while (
    cursor.index < script.length &&
    (script[cursor.index] === " " || script[cursor.index] === "\t")
  ) {
    cursor.index += 1;
  }
}

function parseSedDelimited(
  script: string,
  cursor: SedScriptCursor,
  delimiter: string,
): boolean {
  cursor.index += 1;
  while (cursor.index < script.length) {
    if (script[cursor.index] === "\\") {
      cursor.index += 2;
      continue;
    }
    if (script[cursor.index] === delimiter) {
      cursor.index += 1;
      return true;
    }
    if (script[cursor.index] === "\n") return false;
    cursor.index += 1;
  }
  return false;
}

function parseSedAddress(script: string, cursor: SedScriptCursor): boolean {
  skipSedWhitespace(script, cursor);
  const atDigit = () =>
    cursor.index < script.length && /[0-9]/.test(script[cursor.index]);
  if (atDigit()) {
    while (atDigit()) cursor.index += 1;
    if (script[cursor.index] === "~") {
      // first~step address
      cursor.index += 1;
      if (!atDigit()) return false;
      while (atDigit()) cursor.index += 1;
    }
    return true;
  }
  if (script[cursor.index] === "$") {
    cursor.index += 1;
    return true;
  }
  if (script[cursor.index] === "/") {
    if (!parseSedDelimited(script, cursor, "/")) return false;
    while (cursor.index < script.length && "IM".includes(script[cursor.index]))
      cursor.index += 1; // GNU addr modifiers
    return true;
  }
  if (
    script[cursor.index] === "\\" &&
    cursor.index + 1 < script.length &&
    !/[A-Za-z0-9]/.test(script[cursor.index + 1])
  ) {
    // \cregexc address form
    const delimiter = script[cursor.index + 1];
    cursor.index += 1;
    if (!parseSedDelimited(script, cursor, delimiter)) return false;
    while (cursor.index < script.length && "IM".includes(script[cursor.index]))
      cursor.index += 1;
    return true;
  }
  return false;
}

/** Parse one sed command after its address/negation, from the command letter. */
function parseSedCommand(script: string, cursor: SedScriptCursor): boolean {
  const command = script[cursor.index];
  cursor.index += 1;
  if ("pd=nNhHgGx".includes(command)) {
    // print/delete/pattern-and-hold-space shuffling only
    return true;
  }
  if (command === "q" || command === "Q" || command === "l") {
    while (cursor.index < script.length && /[0-9]/.test(script[cursor.index]))
      cursor.index += 1; // exit code / width
    return true;
  }
  if (command === "s" || command === "y") {
    const delimiter = script[cursor.index];
    if (!delimiter || /[A-Za-z0-9\\ \t]/.test(delimiter)) return false;
    if (!parseSedDelimited(script, cursor, delimiter)) return false;
    if (!parseSedDelimited(script, cursor, delimiter)) return false;
    if (command === "s") {
      // Only occurrence/print/global/case flags; e and w reject via
      // the separator check in the caller.
      while (
        cursor.index < script.length &&
        /[0-9gpimMI]/.test(script[cursor.index])
      ) {
        cursor.index += 1;
      }
    }
    return true;
  }
  if ("btT".includes(command)) {
    skipSedWhitespace(script, cursor);
    while (
      cursor.index < script.length &&
      /[A-Za-z0-9_]/.test(script[cursor.index])
    ) {
      cursor.index += 1;
    }
    return true;
  }
  return false;
}

function isReadOnlySedScript(script: string): boolean {
  const cursor: SedScriptCursor = { index: 0 };
  const n = script.length;

  for (;;) {
    skipSedWhitespace(script, cursor);
    if (cursor.index >= n) return true;
    const character = script[cursor.index];
    if (character === ";" || character === "\n" || character === "}") {
      cursor.index += 1;
      continue;
    }
    if (character === "#") {
      while (cursor.index < n && script[cursor.index] !== "\n")
        cursor.index += 1;
      continue;
    }
    if (character === ":") {
      // Label definition; no address may precede it (checked by caller
      // shape: an address would have consumed into the command slot).
      cursor.index += 1;
      skipSedWhitespace(script, cursor);
      while (cursor.index < n && /[A-Za-z0-9_]/.test(script[cursor.index]))
        cursor.index += 1;
    } else {
      if (parseSedAddress(script, cursor)) {
        skipSedWhitespace(script, cursor);
        if (script[cursor.index] === ",") {
          cursor.index += 1;
          skipSedWhitespace(script, cursor);
          if (script[cursor.index] === "+" || script[cursor.index] === "~") {
            cursor.index += 1;
            if (!(cursor.index < n && /[0-9]/.test(script[cursor.index])))
              return false;
            while (cursor.index < n && /[0-9]/.test(script[cursor.index]))
              cursor.index += 1;
          } else if (!parseSedAddress(script, cursor)) {
            return false;
          }
        }
        skipSedWhitespace(script, cursor);
        if (script[cursor.index] === "!") {
          cursor.index += 1;
          skipSedWhitespace(script, cursor);
        }
      }
      if (cursor.index >= n) return false; // dangling address
      if (script[cursor.index] === "{") {
        cursor.index += 1;
        continue; // group body is validated command by command
      }
      if (!parseSedCommand(script, cursor)) return false;
    }
    skipSedWhitespace(script, cursor);
    if (cursor.index < n && !";}\n#".includes(script[cursor.index]))
      return false;
  }
}

/**
 * Parse sed's own arguments: known inert flags, `-e` scripts, then the
 * first operand is the script (when no `-e` was given) and the rest are
 * input files. `-i`/`-f` and unknown flags reject.
 */
/** Exported for allow-shape screening: a `sed*` rule covers only read-only scripts. */
export function isReadOnlySedArguments(args: readonly string[]): boolean {
  const scripts: string[] = [];
  let operandsOnly = false;
  for (let i = 0; i < args.length; i += 1) {
    const arg = args[i];
    if (!operandsOnly && arg === "--") {
      operandsOnly = true;
      continue;
    }
    if (!operandsOnly && arg.startsWith("--")) {
      if (
        [
          "--quiet",
          "--silent",
          "--regexp-extended",
          "--posix",
          "--null-data",
          "--separate",
          "--unbuffered",
          "--sandbox",
          "--debug",
          "--help",
          "--version",
        ].includes(arg)
      ) {
        continue;
      }
      if (arg === "--expression") {
        if (args[i + 1] === undefined) return false;
        scripts.push(args[i + 1]);
        i += 1;
        continue;
      }
      if (arg.startsWith("--expression=")) {
        scripts.push(arg.slice("--expression=".length));
        continue;
      }
      return false; // --in-place, --file, anything unknown
    }
    if (!operandsOnly && /^-[A-Za-z]/.test(arg)) {
      let consumedNext = false;
      for (let j = 1; j < arg.length; j += 1) {
        const letter = arg[j];
        if ("nErzsubl".includes(letter)) continue;
        if (letter === "e") {
          const attached = arg.slice(j + 1);
          if (attached) {
            scripts.push(attached);
          } else if (args[i + 1] !== undefined) {
            scripts.push(args[i + 1]);
            consumedNext = true;
          } else {
            return false;
          }
          break;
        }
        return false; // -i, -f, anything unknown
      }
      if (consumedNext) i += 1;
      continue;
    }
    if (scripts.length === 0) {
      scripts.push(arg); // first operand is the script
    }
    // Remaining operands are input files.
  }
  return scripts.length > 0 && scripts.every(isReadOnlySedScript);
}

/**
 * `uniq in out` writes the second operand. Operands are counted the way
 * uniq counts them: everything after `--` is an operand and `-` alone
 * is stdin, so `uniq -- - out` and `uniq - out` both write (audit
 * round2). Flags that take a value (`-f 2`) do not eat an operand slot.
 */
/** Exported for allow-shape screening: `uniq in out` writes its second operand. */
export function isReadOnlyUniqArguments(args: readonly string[]): boolean {
  let operands = 0;
  let operandsOnly = false;
  for (let i = 0; i < args.length; i += 1) {
    const arg = args[i];
    if (!operandsOnly && arg === "--") {
      operandsOnly = true;
      continue;
    }
    if (!operandsOnly && arg.startsWith("--")) {
      const equals = arg.indexOf("=");
      const name = equals >= 0 ? arg.slice(0, equals) : arg;
      if (
        equals < 0 &&
        [
          "--count",
          "--repeated",
          "--unique",
          "--ignore-case",
          "--zero-terminated",
          "--help",
          "--version",
        ].includes(name)
      ) {
        continue;
      }
      if (name === "--all-repeated" || name === "--group") continue;
      if (["--skip-fields", "--skip-chars", "--check-chars"].includes(name)) {
        if (equals < 0) {
          i += 1;
          if (i >= args.length) return false;
        }
        continue;
      }
      return false;
    }
    if (!operandsOnly && /^-[A-Za-z]/.test(arg)) {
      for (let j = 1; j < arg.length; j += 1) {
        const letter = arg[j];
        if ("cduizD".includes(letter)) continue;
        if ("fsw".includes(letter)) {
          // Value is the rest of the cluster or the next argument.
          if (j === arg.length - 1) {
            i += 1;
            if (i >= args.length) return false;
          }
          break;
        }
        return false;
      }
      continue;
    }
    operands += 1;
    if (operands > 1) return false;
  }
  return true;
}

/**
 * Bare `hostname` and its display flags read; an operand, `-F/--file`
 * (including the attached `-F/etc/hostname` spelling, audit round2)
 * and `-b/--boot` set the hostname.
 */
/** Exported for allow-shape screening: a `hostname` operand sets the hostname. */
export function isReadOnlyHostnameArguments(args: readonly string[]): boolean {
  let operandsOnly = false;
  for (const arg of args) {
    if (!operandsOnly && arg === "--") {
      operandsOnly = true;
      continue;
    }
    if (operandsOnly) return false;
    if (arg.startsWith("--")) {
      if (
        [
          "--alias",
          "--all-fqdns",
          "--domain",
          "--fqdn",
          "--ip-address",
          "--all-ip-addresses",
          "--short",
          "--yp",
          "--nis",
          "--verbose",
          "--help",
          "--version",
        ].includes(arg)
      ) {
        continue;
      }
      return false;
    }
    if (/^-[A-Za-z]/.test(arg)) {
      if ([...arg.slice(1)].every((letter) => "aAdfiIsyv".includes(letter))) {
        continue;
      }
      return false;
    }
    return false; // operand (including "-") sets the hostname
  }
  return true;
}

/**
 * `git config` reads only when a get/list verb leads (after scope
 * flags): `git config user.name evil` writes, and a `--get` trailing
 * a write form does not turn it back into a read.
 */
function isReadOnlyGitConfig(args: readonly string[]): boolean {
  let index = 0;
  while (index < args.length) {
    const arg = args[index];
    if (["--global", "--local", "--system", "--worktree"].includes(arg)) {
      index += 1;
      continue;
    }
    if (arg === "-f" || arg === "--file" || arg === "--blob") {
      index += 2;
      continue;
    }
    if (arg.startsWith("--file=") || arg.startsWith("--blob=")) {
      index += 1;
      continue;
    }
    break;
  }
  const verb = args[index];
  if (
    verb === undefined ||
    ![
      "--get",
      "--get-all",
      "--get-regexp",
      "--get-urlmatch",
      "-l",
      "--list",
    ].includes(verb)
  ) {
    return false;
  }
  // A get verb takes at most a name (and an optional value pattern for
  // --get-regexp); more operands are a write form wearing a read verb.
  const operands = args.slice(index + 1).filter((arg) => !arg.startsWith("-"));
  return operands.length <= (verb === "--get-regexp" ? 2 : 1);
}

/**
 * Whether a git subcommand invocation only reads. Exported for
 * allow-shape screening, where a mixed read/write subcommand
 * (`stash`, `worktree`, `branch`, ...) may be covered by a shape
 * rule only in its read form.
 */
export function isReadOnlyGitArguments(
  subcommand: string,
  args: readonly string[],
): boolean {
  const listOnly = GIT_LIST_ONLY_FLAGS[subcommand];
  if (listOnly) {
    return args.every((arg) => listOnly.test(arg));
  }
  if (subcommand === "config") {
    return isReadOnlyGitConfig(args);
  }
  if (subcommand === "remote") {
    // Bare `git remote` / `git remote -v` list; add/remove/set-url write.
    return args.every((arg) => arg === "-v" || arg === "--verbose");
  }
  if (subcommand === "reflog") {
    // Bare `git reflog` and `git reflog show` read; expire/delete write.
    return (
      args.length === 0 ||
      args[0] === "show" ||
      args.every((arg) => arg.startsWith("-"))
    );
  }
  if (subcommand === "replace") {
    // Bare `git replace` / `-l` list replacements; other forms create
    // or delete them.
    return (
      args.length === 0 || args.every((arg) => arg === "-l" || arg === "--list")
    );
  }
  if (subcommand === "symbolic-ref") {
    // One operand reads the ref; two operands or -d/-m rewrite it.
    const operands = args.filter((arg) => !arg.startsWith("-"));
    return (
      operands.length <= 1 &&
      !args.some(
        (arg) =>
          arg === "-d" ||
          arg === "--delete" ||
          arg === "-m" ||
          arg === "--message" ||
          arg.startsWith("--message="),
      )
    );
  }
  if (GIT_READ_ONLY_SUBCOMMANDS.has(subcommand)) {
    return true;
  }
  const conditional = GIT_CONDITIONAL_SUBCOMMANDS[subcommand];
  if (!conditional) {
    return false;
  }
  if (args.length === 0) {
    return GIT_BARE_READ_SUBCOMMANDS.has(subcommand);
  }
  return conditional.includes(args[0]);
}

function isReadOnlyGit(subcommand: string, args: string[]): boolean {
  return isReadOnlyGitArguments(subcommand, args);
}

/**
 * True when the command is known to only read from the working tree.
 */
export function isReadOnlyCommand(command: string | undefined | null): boolean {
  if (typeof command !== "string") {
    return false;
  }

  const trimmed = command.trim();
  if (!trimmed || hasShellOperator(trimmed)) {
    return false;
  }

  const tokens = tokenize(trimmed);

  // Leading assignments only set the environment for this call — unless
  // the name is one that hijacks loading/paging (LD_PRELOAD, PAGER...).
  let index = 0;
  while (index < tokens.length) {
    const assignment = /^([A-Za-z_][A-Za-z0-9_]*)=/.exec(tokens[index]);
    if (!assignment) break;
    if (DANGEROUS_ENV_NAME.test(assignment[1])) return false;
    index += 1;
  }
  if (index >= tokens.length) {
    return false;
  }

  const programToken = tokens[index];
  // A slash-qualified program must live in a system bin dir: `./ls` or
  // `/tmp/ls` is a repo-supplied binary wearing a read-only name.
  if (programToken.includes("/")) {
    if (!TRUSTED_PROGRAM_DIRS.has(path.dirname(programToken))) {
      return false;
    }
  }
  const program = path.basename(programToken);
  const args = tokens.slice(index + 1);

  if (hasWriteOrExecFlag(program, args)) {
    return false;
  }

  if (program === "git") {
    return args.length > 0 && isReadOnlyGit(args[0], args.slice(1));
  }

  if (PACKAGE_MANAGERS.has(program)) {
    // `npm ls --depth=0` reads; `npm install` and `npm exec` do not. A bare
    // invocation prints the help text, which reads nothing.
    return (
      args.length === 0 || PACKAGE_MANAGER_READ_ONLY_SUBCOMMANDS.has(args[0])
    );
  }

  if (!READ_ONLY_COMMANDS.has(program)) {
    return false;
  }

  // Operand-shaped writers hiding in read-only clothing.
  if (program === "sed" && !isReadOnlySedArguments(args)) return false;
  if (program === "uniq" && !isReadOnlyUniqArguments(args)) return false;
  if (program === "hostname" && !isReadOnlyHostnameArguments(args))
    return false;
  if (program === "date") {
    // An operand sets the system date; a +FORMAT operand only prints.
    if (args.some((arg) => !arg.startsWith("-") && !arg.startsWith("+"))) {
      return false;
    }
  }

  return true;
}
