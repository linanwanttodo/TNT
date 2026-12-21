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
