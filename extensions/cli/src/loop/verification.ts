/**
 * The verification phase: what a turn that changed files still owes before it
 * can call itself done.
 *
 * The model is asked to run the project's own checks after its edits. The
 * state here is pure - a projection of the scripts a project declares and the
 * results actually observed - so the loop, headless mode and tests all read
 * the same answer instead of each deciding what "verified" means.
 */

import type { ToolRunOutcome } from "core/tools/types.js";

export type CheckKind = "test" | "typecheck" | "lint" | "build" | "custom";

/** A package script a project declares as one of its checks. */
export interface ProjectScript {
  /** The script's name in the manifest. */
  name: string;
  /** The command the script runs. */
  body: string;
}

export interface ProjectCheck {
  id: string;
  kind: CheckKind;
  /** The command line the model should run. */
  command: string;
  /** The package script this check runs, when the project declares one. */
  script?: ProjectScript;
  /** Required checks block a verified turn; optional ones only report. */
  required: boolean;
}

export interface CheckResult {
  checkId: string;
  ok: boolean;
  /** A short tail of the output, for the failure message. */
  output?: string;
}

/** Scripts that describe a check, in the order a project usually runs them. */
const SCRIPT_CHECKS: Array<{
  name: string;
  kind: CheckKind;
  required: boolean;
}> = [
  { name: "typecheck", kind: "typecheck", required: true },
  { name: "lint", kind: "lint", required: true },
  { name: "test", kind: "test", required: true },
  { name: "build", kind: "build", required: false },
];

/** Splits a command line into the parts that run one after another. */
const COMMAND_SEPARATOR = /\s*(?:&&|\|\||[;|\n])\s*/;

/**
 * The command that runs a script, in the package manager the project uses.
 * A manifest that names no package manager is read as an npm project, which
 * is where the scripts came from.
 */
function scriptRunner(packageManager?: string): string {
  const name = packageManager?.split("@")[0]?.trim().toLowerCase();
  if (name === "pnpm") return "pnpm run";
  if (name === "yarn") return "yarn";
  if (name === "bun") return "bun run";
  return "npm run";
}

/**
 * The checks a project declares through its package scripts.
 *
 * A script that is only a sub-script (`test:unit`) is not a project-level
 * check: running it would verify less than `test`, and the model would report
 * success from the narrower one.
 */
export function projectChecksFromScripts(
  scripts: Record<string, string> | undefined,
  packageManager?: string,
): ProjectCheck[] {
  if (!scripts) return [];
  const runner = scriptRunner(packageManager);
  const checks: ProjectCheck[] = [];
  for (const { name, kind, required } of SCRIPT_CHECKS) {
    const body = scripts[name];
    if (typeof body !== "string" || body.trim() === "") continue;
    checks.push({
      id: `npm:${name}`,
      kind,
      command: `${runner} ${name}`,
      script: { name, body: body.trim() },
      required,
    });
  }
  return checks;
}

/**
 * The command to run, with the script it stands for.
 *
 * Both are named: the manifest says what the project runs, and the package
 * manager form is the one that works where the tool is only installed as a
 * dependency of the project.
 */
export function checkCommandLabel(check: ProjectCheck): string {
  if (!check.script) return check.command;
  const body = check.script.body.trim();
  if (body === "" || body.split(COMMAND_SEPARATOR).length > 1) {
    return check.command;
  }
  return `${body} (${check.command})`;
}

/** Whether a tool name or command looks like it edits project files. */
export function isProjectEditTool(toolName: string): boolean {
  return (
    toolName === "Edit" ||
    toolName === "MultiEdit" ||
    toolName === "Write" ||
    toolName === "ApplyPatch" ||
    toolName === "NotebookEdit" ||
    toolName === "Delete"
  );
}

export class VerificationState {
  private changed = false;
  private planned: ProjectCheck[] = [];
  private results = new Map<string, CheckResult>();

  /** A project file was changed this turn. */
  noteEdit(): void {
    this.changed = true;
    // A recorded result describes the tree as it was when that command ran;
    // a later edit can invalidate it, so the checks are owed again.
    this.results.clear();
  }

  get hasEdits(): boolean {
    return this.changed;
  }

  plan(checks: ProjectCheck[]): void {
    this.planned = [...checks];
    this.results.clear();
  }

  get checks(): readonly ProjectCheck[] {
    return this.planned;
  }

  record(result: CheckResult): void {
    this.results.set(result.checkId, result);
  }

  /** Required checks that have not reported a result yet. */
  get pending(): ProjectCheck[] {
    return this.planned.filter(
      (check) => check.required && !this.results.has(check.id),
    );
  }

  get failures(): CheckResult[] {
    return this.planned
      .filter((check) => check.required)
      .map((check) => this.results.get(check.id))
      .filter(
        (result): result is CheckResult => result !== undefined && !result.ok,
      );
  }

  /** True when a turn that edited files has no required check outstanding. */
  get satisfied(): boolean {
    return (
      !this.changed || (this.pending.length === 0 && this.failures.length === 0)
    );
  }

  /** The check a result names, for the retry prompt. */
  checkFor(checkId: string): ProjectCheck | undefined {
    return this.planned.find((check) => check.id === checkId);
  }

  /** The check command a failing result names, for the retry prompt. */
  commandFor(checkId: string): string | undefined {
    return this.checkFor(checkId)?.command;
  }

  reset(): void {
    this.changed = false;
    this.planned = [];
    this.results.clear();
  }
}

/**
 * The instruction that sends the model back to verification, or nothing when
 * the turn is already satisfied or the project declares no checks.
 */
export function verificationPrompt(
  state: VerificationState,
): string | undefined {
  if (!state.hasEdits) return undefined;
  if (state.checks.length === 0) return undefined;

  if (state.failures.length > 0) {
    const failed = state.failures
      .map((result) => {
        const check = state.checkFor(result.checkId);
        const command = check ? checkCommandLabel(check) : result.checkId;
        return `- ${command}${result.output ? `\n${result.output}` : ""}`;
      })
      .join("\n");
    return `Your changes do not pass the project's checks:\n${failed}\nFix the failures, then run the checks again before answering.`;
  }

  if (state.pending.length > 0) {
    const commands = state.pending
      .map((check) => `- ${checkCommandLabel(check)}`)
      .join("\n");
    return `You changed project files but have not verified them. Run these checks and fix any failure before answering:\n${commands}`;
  }

  return undefined;
}

/** Load the project's check list from a package.json-shaped object. */
export function projectChecksFromPackageJson(
  packageJson: unknown,
): ProjectCheck[] {
  if (!packageJson || typeof packageJson !== "object") return [];
  const manifest = packageJson as {
    scripts?: unknown;
    packageManager?: unknown;
  };
  if (!manifest.scripts || typeof manifest.scripts !== "object") return [];
  const packageManager =
    typeof manifest.packageManager === "string"
      ? manifest.packageManager
      : undefined;
  return projectChecksFromScripts(
    manifest.scripts as Record<string, string>,
    packageManager,
  );
}

const FLAGS_WITH_VALUE = new Set([
  "-f",
  "--file",
  "--makefile",
  "-C",
  "--directory",
  "-o",
  "--old-file",
  "--assume-old",
  "-W",
  "--what-if",
  "--new-file",
  "-I",
  "--include-dir",
  "-j",
  "--jobs",
  "--config",
  "-Z",
  "--justfile",
  "-d",
  "--working-directory",
  "--set",
  "--dotenv-path",
  "--shell",
  "--shell-arg",
  "--chooser",
  "--command",
  "--color",
]);

/**
 * Flags a package manager takes with a value, so the value behind them is
 * not read as the script's name.
 */
const PACKAGE_FLAGS_WITH_VALUE = new Set([
  "--prefix",
  "--workspace",
  "-w",
  "--registry",
  "--cache",
  "--tag",
  "--otp",
  "--loglevel",
  "--userconfig",
  "--globalconfig",
  "--filter",
  "-C",
  "--dir",
]);

/**
 * Runners that call a tool of the project itself. They say nothing about
 * which check ran, so they are dropped before a comparison.
 */
const RUNNER_PREFIXES: string[][] = [
  ["npx"],
  ["bunx"],
  ["pnpm", "exec"],
  ["npm", "exec"],
  ["pnpm", "dlx"],
  ["yarn", "dlx"],
];

function segmentTokens(segment: string): string[] {
  return segment
    .trim()
    .split(/\s+/)
    .filter(Boolean)
    .map((token) => token.replace(/^["']|["']$/g, ""));
}

function skipEnvAssignments(tokens: string[]): number {
  let index = 0;
  while (
    index < tokens.length &&
    /^[A-Za-z_][A-Za-z0-9_]*=/.test(tokens[index])
  ) {
    index += 1;
  }
  return index;
}

function normalizeBinary(token: string): string {
  return token
    .replace(/^.*[\\/]/, "")
    .replace(/\.(?:cmd|exe)$/i, "")
    .toLowerCase();
}

function nextPositional(tokens: string[], start: number): string | undefined {
  let index = start;
  while (index < tokens.length) {
    const token = tokens[index];
    if (!token.startsWith("-") && !token.startsWith("+")) return token;
    const hasInlineValue = token.includes("=");
    index += !hasInlineValue && FLAGS_WITH_VALUE.has(token) ? 2 : 1;
  }
  return undefined;
}

/**
 * The next token that names something, skipping flags and the values they
 * take. A flag written as `--flag=value` carries its value with it.
 */
function nextNamed(
  tokens: string[],
  start: number,
  flagsWithValue: Set<string>,
): { token?: string; next: number } {
  let index = start;
  while (index < tokens.length) {
    const token = tokens[index];
    if (!token.startsWith("-")) return { token, next: index + 1 };
    const hasInlineValue = token.includes("=");
    index += !hasInlineValue && flagsWithValue.has(token) ? 2 : 1;
  }
  return { next: index };
}

/** The tokens of a command without the runner that invoked it. */
function stripRunnerPrefix(tokens: string[]): string[] {
  let index = skipEnvAssignments(tokens);
  for (;;) {
    const prefix = RUNNER_PREFIXES.find((words) =>
      words.every(
        (word, offset) =>
          normalizeBinary(tokens[index + offset] ?? "") === word,
      ),
    );
    if (!prefix) break;
    index += prefix.length;
    // The flags a runner takes, and the separator it puts before the
    // command it runs.
    while (index < tokens.length && tokens[index].startsWith("-")) index += 1;
  }
  return tokens.slice(index);
}

/** The script a command runs, when the command runs one by name. */
function scriptNameRunInSegment(segment: string): string | undefined {
  const tokens = segmentTokens(segment);
  let index = skipEnvAssignments(tokens);
  const binary = normalizeBinary(tokens[index] ?? "");
  index += 1;
  if (binary === "npm") {
    const subcommand = nextNamed(tokens, index, PACKAGE_FLAGS_WITH_VALUE);
    index = subcommand.next;
    if (subcommand.token === "run" || subcommand.token === "run-script") {
      return nextNamed(tokens, index, PACKAGE_FLAGS_WITH_VALUE).token;
    }
    if (
      subcommand.token === "test" ||
      subcommand.token === "t" ||
      subcommand.token === "tst"
    ) {
      return "test";
    }
    return undefined;
  }
  if (binary === "pnpm" || binary === "yarn" || binary === "bun") {
    const subcommand = nextNamed(tokens, index, PACKAGE_FLAGS_WITH_VALUE);
    index = subcommand.next;
    if (subcommand.token === "run" || subcommand.token === "run-script") {
      return nextNamed(tokens, index, PACKAGE_FLAGS_WITH_VALUE).token;
    }
    return subcommand.token;
  }
  return undefined;
}

function segmentRunsCommand(segment: string, command: string): boolean {
  const expected = command.trim().split(/\s+/).filter(Boolean);
  if (expected.length === 0) return false;
  const tokens = segmentTokens(segment);
  const start = skipEnvAssignments(tokens);
  const binary = tokens[start];
  if (!binary) return false;
  if (normalizeBinary(binary) !== normalizeBinary(expected[0])) return false;
  // A check that names one tool is matched on that tool alone: `pytest` and
  // `pytest --cov` are the same check, and `pytest-x` is another tool.
  if (expected.length < 2) return true;
  return nextPositional(tokens, start + 1) === expected[1];
}

/**
 * Whether a segment runs one command of a script.
 *
 * The script's own words have to come first and in the same order; what
 * follows may only be flags. That keeps `vitest run unit` from passing for a
 * `vitest run` script, while `vitest run --coverage` still counts.
 */
function segmentRunsScriptBody(segment: string, body: string): boolean {
  const expected = stripRunnerPrefix(segmentTokens(body));
  if (expected.length === 0) return false;
  const actual = stripRunnerPrefix(segmentTokens(segment));
  if (actual.length < expected.length) return false;
  for (let index = 0; index < expected.length; index += 1) {
    const want = expected[index];
    const got = actual[index];
    if (index === 0) {
      if (normalizeBinary(got) !== normalizeBinary(want)) return false;
    } else if (got !== want) {
      return false;
    }
  }
  return actual.slice(expected.length).every((token) => token.startsWith("-"));
}

/**
 * Whether a command runs a script the project declares.
 *
 * A script that chains several commands runs all of them, so every part has
 * to be there: a script of `npm run test:unit && npm run test:e2e` is not
 * settled by running the first part alone.
 */
function commandRunsScriptBody(segments: string[], body: string): boolean {
  const parts = body
    .split(COMMAND_SEPARATOR)
    .map((part) => part.trim())
    .filter(Boolean);
  if (parts.length === 0) return false;
  return parts.every((part) =>
    segments.some((segment) => segmentRunsScriptBody(segment, part)),
  );
}

/** The planned checks a shell command actually ran. */
export function matchProjectChecks(
  command: string,
  checks: readonly ProjectCheck[],
): ProjectCheck[] {
  if (command.trim() === "" || checks.length === 0) return [];
  const matched = new Set<string>();
  const segments = command
    .split(COMMAND_SEPARATOR)
    .map((segment) => segment.trim())
    .filter(Boolean);
  for (const check of checks) {
    if (!check.script) continue;
    if (commandRunsScriptBody(segments, check.script.body)) {
      matched.add(check.id);
    }
  }
  for (const segment of segments) {
    const script = scriptNameRunInSegment(segment);
    if (script) matched.add(`npm:${script}`);
    for (const check of checks) {
      if (!check.script && segmentRunsCommand(segment, check.command)) {
        matched.add(check.id);
      }
    }
  }
  return checks.filter((check) => matched.has(check.id));
}

/** The prefix the terminal tool puts on the output of a failed command. */
const EXIT_CODE_PREFIX = /^Exit code [1-9]\d*(?:\r?\n|$)/;

/**
 * The markers the terminal tool leaves when a command did not finish.
 *
 * The tool appends them to the output it returns, so they sit at its end.
 */
const FAILED_OUTPUT_MARKERS: Array<{ pattern: RegExp; reason: string }> = [
  {
    pattern: /^\[Command timed out after .*\]$/,
    reason: "the command timed out before it reported a result",
  },
  {
    pattern: /^\[Command stopped: .*\]$/,
    reason: "the command was stopped before it reported a result",
  },
  {
    pattern: /^\[Command not started: .*\]$/,
    reason: "the command did not start",
  },
  {
    pattern: /^Terminated by signal \S+\.$/,
    reason: "the command was terminated by a signal",
  },
  {
    pattern: /^\[Shell session closed\.\]$/,
    reason: "the shell session closed before the command reported a result",
  },
  {
    pattern: /^\[Shell session ended: .*\]$/,
    reason: "the shell session ended before the command reported a result",
  },
  {
    pattern: /^Not executed: .*$/,
    reason: "the command did not run",
  },
];

/** The messages a command that was moved to the background starts with. */
const BACKGROUND_OUTPUT_MARKERS = [
  /^Command started in background\. Job ID: /,
  /^Command moved to background\. Job ID: /,
  /^Failed to move to background \(job limit reached\)\./,
];

/** The notes the tool appends after the output it truncated. */
const TRAILING_NOTES = [
  /^\[Output truncated: .*\]$/,
  /^\(Note: output limit reduced due to \d+ parallel tool calls\..*\)$/,
];

/** The last line of the output that carries meaning. */
function lastOutputLine(output: string): string | undefined {
  const lines = output.trim().split(/\r?\n/);
  while (lines.length > 0) {
    const line = lines[lines.length - 1].trim();
    if (line === "" || TRAILING_NOTES.some((note) => note.test(line))) {
      lines.pop();
      continue;
    }
    return line;
  }
  return undefined;
}

/** Whether the output says the command is still running in the background. */
function backgroundOutput(output: string): boolean {
  const first = output.trimStart().split(/\r?\n/, 1)[0]?.trim() ?? "";
  return BACKGROUND_OUTPUT_MARKERS.some((marker) => marker.test(first));
}

/**
 * What a terminal command's result says about the check it ran.
 *
 * A command that times out or is stopped still resolves, with text that reads
 * like a normal result, so the tool reports how the run ended. The text is
 * read as well, for a caller that has no report to read.
 */
export type CommandResult =
  | { kind: "pass" }
  | { kind: "fail"; reason?: string }
  | { kind: "pending"; reason?: string };

/**
 * The persistent shell reports a non-zero exit as an output prefix while the
 * tool itself resolves successfully; the prefix is what turns that output into
 * a failed check.
 */
export function bashOutputFailed(output: string | undefined): boolean {
  return commandResult(output, undefined).kind === "fail";
}

/** Read the result of a terminal command from its report and its output. */
export function commandResult(
  output: string | undefined,
  outcome: ToolRunOutcome | undefined,
): CommandResult {
  if (outcome) {
    if (outcome.status === "background") {
      return { kind: "pending", reason: outcome.reason };
    }
    return { kind: "fail", reason: outcome.reason };
  }
  const text = output ?? "";
  if (backgroundOutput(text)) {
    return {
      kind: "pending",
      reason:
        "the command was started in the background and has not reported a result yet",
    };
  }
  if (typeof output === "string" && EXIT_CODE_PREFIX.test(output)) {
    return { kind: "fail" };
  }
  const line = lastOutputLine(text);
  if (line) {
    const marker = FAILED_OUTPUT_MARKERS.find((entry) =>
      entry.pattern.test(line),
    );
    if (marker) return { kind: "fail", reason: marker.reason };
  }
  return { kind: "pass" };
}

/** Keep a check failure readable in the retry prompt. */
export function checkOutputExcerpt(
  output: string | undefined,
  maxChars = 800,
): string | undefined {
  const text = output?.trim();
  if (!text) return undefined;
  if (text.length <= maxChars) return text;
  return `...${text.slice(-maxChars)}`;
}

/**
 * The failure a retry prompt shows: the reason first, then the tail of the
 * output the reason came from.
 */
export function failureOutput(
  output: string | undefined,
  reason?: string,
): string | undefined {
  const excerpt = checkOutputExcerpt(output);
  if (!reason) return excerpt;
  if (!excerpt) return reason;
  return `${reason}\n${excerpt}`;
}
