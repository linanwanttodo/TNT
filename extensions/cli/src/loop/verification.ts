/**
 * The verification phase: what a turn that changed files still owes before it
 * can call itself done.
 *
 * The model is asked to run the project's own checks after its edits. The
 * state here is pure - a projection of the scripts a project declares and the
 * results actually observed - so the loop, headless mode and tests all read the
 * same answer instead of each deciding what "verified" means.
 */

export type CheckKind = "test" | "typecheck" | "lint" | "build" | "custom";

export interface ProjectCheck {
  id: string;
  kind: CheckKind;
  /** The command line the model should run. */
  command: string;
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

/**
 * The checks a project declares through its package scripts.
 *
 * A script that is only a sub-script (`test:unit`) is not a project-level
 * check: running it would verify less than `test`, and the model would report
 * success from the narrower one.
 */
export function projectChecksFromScripts(
  scripts: Record<string, string> | undefined,
): ProjectCheck[] {
  if (!scripts) return [];
  const checks: ProjectCheck[] = [];
  for (const { name, kind, required } of SCRIPT_CHECKS) {
    if (typeof scripts[name] === "string" && scripts[name].trim() !== "") {
      checks.push({
        id: `npm:${name}`,
        kind,
        command: `npm run ${name}`,
        required,
      });
    }
  }
  return checks;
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

  /** The check command a failing result names, for the retry prompt. */
  commandFor(checkId: string): string | undefined {
    return this.planned.find((check) => check.id === checkId)?.command;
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
        const command = state.commandFor(result.checkId) ?? result.checkId;
        return `- ${command}${result.output ? `\n${result.output}` : ""}`;
      })
      .join("\n");
    return `Your changes do not pass the project's checks:\n${failed}\nFix the failures, then run the checks again before answering.`;
  }

  if (state.pending.length > 0) {
    const commands = state.pending
      .map((check) => `- ${check.command}`)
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
  const scripts = (packageJson as { scripts?: unknown }).scripts;
  if (!scripts || typeof scripts !== "object") return [];
  return projectChecksFromScripts(scripts as Record<string, string>);
}

const COMMAND_SEPARATOR = /\s*(?:&&|\|\||[;|\n])\s*/;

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

function scriptNameRunInSegment(segment: string): string | undefined {
  const tokens = segmentTokens(segment);
  let index = skipEnvAssignments(tokens);
  const binary = normalizeBinary(tokens[index] ?? "");
  index += 1;
  const nextNonFlag = (): string | undefined => {
    while (index < tokens.length && tokens[index].startsWith("-")) {
      index += 1;
    }
    const token = tokens[index];
    index += 1;
    return token;
  };
  if (binary === "npm") {
    const subcommand = nextNonFlag();
    if (subcommand === "run" || subcommand === "run-script") {
      return nextNonFlag();
    }
    if (subcommand === "test" || subcommand === "t" || subcommand === "tst") {
      return "test";
    }
    return undefined;
  }
  if (binary === "pnpm" || binary === "yarn" || binary === "bun") {
    const subcommand = nextNonFlag();
    if (subcommand === "run" || subcommand === "run-script") {
      return nextNonFlag();
    }
    return subcommand;
  }
  return undefined;
}

function segmentRunsCommand(segment: string, command: string): boolean {
  const expected = command.trim().split(/\s+/).filter(Boolean);
  if (expected.length < 2) return false;
  const tokens = segmentTokens(segment);
  const start = skipEnvAssignments(tokens);
  const binary = tokens[start];
  if (!binary) return false;
  if (normalizeBinary(binary) !== normalizeBinary(expected[0])) return false;
  return nextPositional(tokens, start + 1) === expected[1];
}

/** The planned checks a shell command actually ran. */
export function matchProjectChecks(
  command: string,
  checks: readonly ProjectCheck[],
): ProjectCheck[] {
  if (command.trim() === "" || checks.length === 0) return [];
  const matched = new Set<string>();
  for (const segment of command.split(COMMAND_SEPARATOR)) {
    const script = scriptNameRunInSegment(segment);
    if (script) matched.add(`npm:${script}`);
    for (const check of checks) {
      if (
        !check.id.startsWith("npm:") &&
        segmentRunsCommand(segment, check.command)
      ) {
        matched.add(check.id);
      }
    }
  }
  return checks.filter((check) => matched.has(check.id));
}

/**
 * The persistent shell reports a non-zero exit as an output prefix while the
 * tool itself resolves successfully; the prefix is what turns that output into
 * a failed check.
 */
export function bashOutputFailed(output: string | undefined): boolean {
  return (
    typeof output === "string" && /^Exit code [1-9]\d*(?:\r?\n|$)/.test(output)
  );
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
