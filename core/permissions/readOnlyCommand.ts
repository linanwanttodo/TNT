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

/** Subcommands whose arguments decide whether they write. */
const GIT_CONDITIONAL_SUBCOMMANDS: Record<string, string[]> = {
  config: ["--get", "--get-all", "--get-regexp", "-l", "--list"],
  reflog: ["show"],
  remote: ["-v", "--verbose"],
  stash: ["list", "show"],
  worktree: ["list"],
};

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
 * arbitrary code (`LD_PRELOAD=evil.so ls`, `PAGER=evil git log`).
 */
const DANGEROUS_ENV_NAME =
  /^(LD_|DYLD_|GIT_|PATH$|IFS$|ENV$|BASH_ENV$|ZDOTDIR$|PAGER$|MANPAGER$|LESS$|LESSOPEN$|LESSCLOSE$|EDITOR$|VISUAL$|SHELLOPTS$|BASHOPTS$|PS4$|GLOBIGNORE$|NODE_OPTIONS$|PYTHONSTARTUP$|RUBYOPT$|PERL5OPT$)/;

/** Directories a slash-qualified program may live in and still be trusted. */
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
 * clusters (`-tx`), and the BSD spelling `-i.bak`.
 */
function hasWriteOrExecFlag(program: string, args: readonly string[]): boolean {
  const longFlags = WRITE_OR_EXEC_FLAGS[program] ?? [];
  const shortFlags = WRITE_OR_EXEC_SHORT_FLAGS[program] ?? "";
  return args.some((arg) => {
    if (longFlags.some((flag) => arg === flag || arg.startsWith(`${flag}=`))) {
      return true;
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
 * sed scripts that execute (`e` command, `s///e`) or write files (`w`
 * command, `s///w file`). Conservative: a false positive costs a denial
 * the model can reword, a false negative runs arbitrary code in plan
 * mode. `-f` script files are rejected by flag above.
 */
function sedScriptExecutesOrWrites(args: readonly string[]): boolean {
  const scripts: string[] = [];
  for (let i = 0; i < args.length; i += 1) {
    const arg = args[i];
    if (arg === "-e" || arg === "--expression") {
      if (args[i + 1] !== undefined) scripts.push(args[i + 1]);
      i += 1;
    } else if (arg.startsWith("--expression=")) {
      scripts.push(arg.slice("--expression=".length));
    } else if (!arg.startsWith("-") && scripts.length === 0) {
      scripts.push(arg); // first operand is the script
    }
  }
  return scripts.some(
    (script) =>
      // e/w as a command: at start, after ; { } or an address.
      /(^|[;{}])\s*[ew](\s|;|$)/.test(script) ||
      /[0-9$]\s*[ew](\s|;|$)/.test(script) ||
      /\/[^/]*\/\s*[ew](\s|;|$)/.test(script) ||
      // s///e and s///w flags (also with g/p/number combos).
      /s(.)(?:\\.|[^\\])*?\1(?:\\.|[^\\])*?\1[0-9gp]*[ew]\b/.test(script) ||
      /s(.)(?:\\.|[^\\])*?\1(?:\\.|[^\\])*?\1[0-9gp]*w\s/.test(script),
  );
}

function isReadOnlyGit(subcommand: string, args: string[]): boolean {
  const listOnly = GIT_LIST_ONLY_FLAGS[subcommand];
  if (listOnly) {
    return args.every((arg) => listOnly.test(arg));
  }
  if (subcommand === "remote") {
    // Bare `git remote` / `git remote -v` list; add/remove/set-url write.
    return args.every((arg) => arg === "-v" || arg === "--verbose");
  }
  if (GIT_READ_ONLY_SUBCOMMANDS.has(subcommand)) {
    return true;
  }
  const conditional = GIT_CONDITIONAL_SUBCOMMANDS[subcommand];
  if (!conditional) {
    return false;
  }
  return args.some((arg) => conditional.includes(arg));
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
  if (program === "sed" && sedScriptExecutesOrWrites(args)) return false;
  if (program === "uniq") {
    // `uniq in out` writes the second operand.
    const operands = args.filter((arg) => !arg.startsWith("-"));
    if (operands.length > 1) return false;
  }
  if (program === "hostname") {
    // An operand sets the hostname.
    if (args.some((arg) => !arg.startsWith("-"))) return false;
  }
  if (program === "date") {
    // An operand sets the system date; a +FORMAT operand only prints.
    if (args.some((arg) => !arg.startsWith("-") && !arg.startsWith("+"))) {
      return false;
    }
  }

  return true;
}
