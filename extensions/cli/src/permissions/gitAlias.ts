/**
 * Recognizes a git invocation whose effect is decided outside the command
 * line: an alias, an external `git-<name>` program, or an inline config
 * override that can install one of those.
 *
 * A shape rule such as `Bash(git*)` or `Bash(git wipe*)` names only the words
 * the model typed. `git wipe` can expand through repository or user config
 * to `clean -fdx`, to a shell command (`!...`), or to any program named
 * `git-wipe` on the path, and that expansion can change after the rule is
 * written. The same holds for `git -c alias.wipe=... wipe`, where the
 * definition rides in the line but a shape rule still cannot see what the
 * alias name will mean next time.
 *
 * The test is therefore by exclusion: a subcommand git itself ships cannot
 * be shadowed by an alias, so it is judged by its own name; anything else
 * after `git` is treated as config-defined until a human reads this call.
 * Reading the live config instead would race the execution (the config can
 * change between the check and the run, and the command may point git at
 * another repository with `-C`), so no expansion is ever trusted here.
 */

/**
 * Subcommands shipped with git. An alias cannot shadow one of these names,
 * which is the property the exclusion test relies on. The list is generous
 * across git versions: naming a builtin this build lacks only means an
 * unknown-name error from git, while missing one costs an extra prompt.
 */
const GIT_BUILTIN_SUBCOMMANDS = new Set([
  "add",
  "am",
  "annotate",
  "apply",
  "archive",
  "backfill",
  "bisect",
  "blame",
  "branch",
  "bugreport",
  "bundle",
  "cat-file",
  "check-attr",
  "check-ignore",
  "check-mailmap",
  "check-ref-format",
  "checkout",
  "checkout-index",
  "cherry",
  "cherry-pick",
  "clean",
  "clone",
  "column",
  "commit",
  "commit-graph",
  "commit-tree",
  "config",
  "count-objects",
  "credential",
  "credential-cache",
  "credential-store",
  "describe",
  "diagnose",
  "diff",
  "diff-files",
  "diff-index",
  "diff-tree",
  "difftool",
  "fast-export",
  "fast-import",
  "fetch",
  "fetch-pack",
  "fmt-merge-msg",
  "for-each-ref",
  "for-each-repo",
  "format-patch",
  "fsck",
  "fsck-objects",
  "gc",
  "get-tar-commit-id",
  "grep",
  "hash-object",
  "help",
  "hook",
  "index-pack",
  "init",
  "init-db",
  "interpret-trailers",
  "log",
  "ls-files",
  "ls-remote",
  "ls-tree",
  "mailinfo",
  "mailsplit",
  "maintenance",
  "merge",
  "merge-base",
  "merge-file",
  "merge-index",
  "merge-ours",
  "merge-recursive",
  "merge-subtree",
  "merge-tree",
  "mktag",
  "mktree",
  "multi-pack-index",
  "mv",
  "name-rev",
  "notes",
  "pack-objects",
  "pack-redundant",
  "pack-refs",
  "patch-id",
  "pickaxe",
  "prune",
  "prune-packed",
  "pull",
  "push",
  "range-diff",
  "read-tree",
  "rebase",
  "receive-pack",
  "reflog",
  "remote",
  "repack",
  "replace",
  "rerere",
  "reset",
  "restore",
  "rev-list",
  "rev-parse",
  "revert",
  "rm",
  "scalar",
  "send-pack",
  "shortlog",
  "show",
  "show-branch",
  "show-index",
  "show-ref",
  "sparse-checkout",
  "stage",
  "stash",
  "status",
  "stripspace",
  "switch",
  "symbolic-ref",
  "tag",
  "unpack-file",
  "unpack-objects",
  "update-index",
  "update-ref",
  "update-server-info",
  "upload-archive",
  "upload-pack",
  "var",
  "verify-commit",
  "verify-pack",
  "verify-tag",
  "version",
  "whatchanged",
  "worktree",
  "write-tree",
]);

/**
 * Config keys whose value is a command, a hook directory, or another config
 * file. Setting one inline (`-c`, `--config-env`) makes the line's effect
 * depend on material a shape rule cannot read, the same problem an alias
 * poses. Ordinary keys (`user.name`, `color.ui`) stay shape-coverable.
 */
const COMMAND_CONFIG_KEY =
  /^(alias\.|core\.(pager|fsmonitor|hookspath|sshcommand|gitproxy|askpass|editor)|credential(\..*)?\.helper|protocol\..*\.allow|include(if\..*)?\.path|pager\.|diff\.external|merge\..*\.driver|filter\..*\.(clean|smudge|process)|uploadpack\.packobjectshook|sequence\.editor|gpg(\..*)?\.program|signingkey)/i;

/**
 * Environment assignments that hand git a config file, a config value, or a
 * helper command. `GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=alias.wipe ...` is
 * the inline-alias spelling that never shows the word alias near `git`.
 */
const COMMAND_ENV_NAME =
  /^GIT_(CONFIG(_COUNT|_KEY_\d+|_VALUE_\d+|_GLOBAL|_SYSTEM|_NOSYSTEM)?|EXTERNAL_DIFF|PAGER|SSH|SSH_COMMAND|ASKPASS|EDITOR|SEQUENCE_EDITOR|GIT_PROXY_COMMAND)$/;

/** Global git options that take their value as the following word. */
const GIT_OPTIONS_WITH_VALUE = new Set([
  "-C",
  "--git-dir",
  "--work-tree",
  "--namespace",
  "--exec-path",
  "--super-prefix",
]);

function stripQuotes(word: string): string {
  return word.replace(/^["']|["']$/g, "");
}

function programName(word: string): string {
  const parts = stripQuotes(word).split(/[\\/]/);
  return (parts[parts.length - 1] ?? word).replace(/\.exe$/i, "").toLowerCase();
}

interface LeadingCommand {
  program: string;
  args: string[];
  /** True when a leading assignment hands the program a helper or config. */
  commandEnv: boolean;
}

/**
 * The program a segment actually starts, looking through leading assignments
 * and the wrappers that only pass their arguments through (`env`, `command`,
 * `exec`, `nohup`, `timeout`, `nice`). Without this, `env git wipe` would
 * walk around every check written for `git wipe`.
 */
function leadingCommand(segment: string): LeadingCommand | null {
  const words = segment
    .trim()
    .split(/[\s\t]+/)
    .filter(Boolean);
  let index = 0;
  let commandEnv = false;

  const takeAssignments = (): void => {
    while (index < words.length) {
      const match = /^([A-Za-z_][A-Za-z0-9_]*)=/.exec(words[index]);
      if (!match) return;
      if (COMMAND_ENV_NAME.test(match[1])) commandEnv = true;
      index += 1;
    }
  };

  takeAssignments();
  while (index < words.length) {
    const program = programName(words[index]);
    if (program === "env") {
      index += 1;
      while (index < words.length && words[index].startsWith("-")) {
        // `-u NAME` and `--unset NAME` carry the name as the next word.
        index += words[index] === "-u" || words[index] === "--unset" ? 2 : 1;
      }
      takeAssignments();
      continue;
    }
    if (program === "command" || program === "exec" || program === "nohup") {
      index += 1;
      while (index < words.length && words[index].startsWith("-")) {
        // `exec -a name` carries the name as the next word.
        index += words[index] === "-a" ? 2 : 1;
      }
      takeAssignments();
      continue;
    }
    if (program === "timeout" || program === "nice") {
      index += 1;
      while (index < words.length && words[index].startsWith("-")) {
        index +=
          words[index] === "-k" ||
          words[index] === "-s" ||
          words[index] === "-n" ||
          words[index] === "--signal" ||
          words[index] === "--kill-after"
            ? 2
            : 1;
      }
      // `timeout` takes a duration before the command; `nice` does not.
      if (program === "timeout" && index < words.length) index += 1;
      takeAssignments();
      continue;
    }
    return { program, args: words.slice(index + 1), commandEnv };
  }
  return null;
}

export interface GitSegmentShape {
  /** The subcommand word, when the segment is a git call that names one. */
  subcommand?: string;
  /**
   * True when what runs is decided outside the line: an alias or external
   * subcommand, an inline alias or command-valued config, or a config
   * handed over through the environment.
   */
  configDefined: boolean;
}

/**
 * The shape of one command segment, or null when the segment is not a git
 * call at all.
 */
export function gitSegmentShape(segment: string): GitSegmentShape | null {
  const leading = leadingCommand(segment);
  if (!leading || leading.program !== "git") return null;

  let configDefined = leading.commandEnv;
  const args = leading.args;
  for (let index = 0; index < args.length; index += 1) {
    const arg = stripQuotes(args[index]);
    if (arg === "-c" || arg === "--config-env") {
      const value = args[index + 1] ?? "";
      if (COMMAND_CONFIG_KEY.test(stripQuotes(value))) configDefined = true;
      index += 1;
      continue;
    }
    if (arg.startsWith("-c") && arg.length > 2) {
      if (COMMAND_CONFIG_KEY.test(arg.slice(2))) configDefined = true;
      continue;
    }
    if (arg.startsWith("--config-env=")) {
      if (COMMAND_CONFIG_KEY.test(arg.slice("--config-env=".length))) {
        configDefined = true;
      }
      continue;
    }
    if (GIT_OPTIONS_WITH_VALUE.has(arg)) {
      index += 1;
      continue;
    }
    if (arg.startsWith("-")) {
      // A bare global flag (`--no-pager`, `--bare`, `--version`, ...). The
      // value-taking spellings with `=` land here too and name no command.
      continue;
    }
    const subcommand = arg.toLowerCase();
    return {
      subcommand,
      configDefined: configDefined || !GIT_BUILTIN_SUBCOMMANDS.has(subcommand),
    };
  }
  // No subcommand: `git`, `git --version`. Nothing config-defined runs,
  // unless the environment already handed git a helper.
  return { configDefined };
}

/** True when one segment is a git call whose effect config decides. */
export function isConfigDefinedGitSegment(segment: string): boolean {
  return gitSegmentShape(segment)?.configDefined === true;
}
