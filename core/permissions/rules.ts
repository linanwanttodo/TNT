import {
  commandSegments,
  hasRedirection,
  hasUnsafeShapeArguments,
  isCommandRiskyAlone,
} from "./bashCommandRule";
import { extractPatchPaths } from "./permissionChecker";
import { getDefaultToolPolicies } from "./defaultPolicies";
import type { PermissionPolicy, ToolPermissionPolicy } from "./types";

/**
 * The one rule representation every entry point shares.
 *
 * A rule string (`Bash(git status*)`, `Write(src/**)`, `Read`) enters
 * through CLI flags, settings layers, the legacy permissions.yaml, or a
 * GUI "always" answer, and must mean the same thing afterwards. Before
 * this module, flag rules kept the `Bash(...)` shape (segment-level
 * matching in the checker) while settings rules were decomposed into an
 * argument glob over the whole command string — so a rule the prompt
 * wrote to settings came back weaker than the rule the user approved:
 * `Bash(git status*)` approved `git status && rm -rf /`. Canonical form
 * keeps the Bash shape in the tool field, where the checker applies
 * segment matching, and maps path rules onto the argument key the tool
 * actually receives.
 */

/**
 * The argument key each tool really receives its scoped value under.
 * `Write`/`Read`/`Delete`/`NotebookEdit` take `filepath`, `Edit` and
 * `MultiEdit` take `file_path`; a rule mapped to the wrong key never
 * matches and fails silently, which is how `Write(src/**)` deny rules
 * used to be dead.
 */
export const TOOL_RULE_ARGUMENT_KEYS: Record<string, string> = {
  Write: "filepath",
  Edit: "file_path",
  MultiEdit: "file_path",
  Read: "filepath",
  Delete: "filepath",
  NotebookEdit: "filepath",
  // The paths live inside the patch text; the checker extracts and
  // matches each one (allow: all, restrictive: any).
  ApplyPatch: "patch",
  List: "dirpath",
  Search: "pattern",
  Fetch: "url",
  Diff: "path",
};

/**
 * Parse one rule string into its canonical policy. Throws on a rule with
 * no tool name; callers skip and log the single bad rule rather than
 * dropping the whole table.
 */
export function parseToolPattern(
  pattern: string,
  permission: PermissionPolicy,
): ToolPermissionPolicy {
  // Typed rules name the subject instead of the tool, so one line covers every
  // tool that takes it: `command:git status*`, `path:src/**`, `domain:api...`.
  const typed = pattern.trim().match(/^(command|path|domain):([\s\S]*)$/);
  if (typed) {
    const subjectPattern = typed[2].trim();
    if (subjectPattern === "") {
      throw new Error(`Invalid tool pattern: ${pattern}`);
    }
    return {
      tool: "*",
      permission,
      subject: typed[1] as "command" | "path" | "domain",
      subjectPattern,
    };
  }

  // The argument text is everything between the first "(" and the final
  // ")". It has to allow ")" inside: a Bash rule is the command line the
  // user read, and a shell command may contain a subshell.
  const match = pattern.match(/^([^(]+?)(?:\(([\s\S]*)\))?$/);
  if (!match || (pattern.includes("(") && !pattern.trimEnd().endsWith(")"))) {
    throw new Error(`Invalid tool pattern: ${pattern}`);
  }

  const [, toolName, args] = match;
  const normalizedName = toolName.trim();
  if (normalizedName === "") {
    throw new Error(`Invalid permission rule: ${pattern}`);
  }

  const trimmedArgs = args?.trim();
  if (!trimmedArgs) {
    return { tool: normalizedName, permission };
  }

  // Bash keeps its shape: the checker matches it segment by segment and
  // refuses embedded code and never-by-shape commands. Decomposing it
  // into a whole-string glob is the downgrade this module exists to fix.
  if (normalizedName === "Bash") {
    return { tool: `Bash(${trimmedArgs})`, permission };
  }

  const argKey = TOOL_RULE_ARGUMENT_KEYS[normalizedName] ?? "pattern";
  return {
    tool: normalizedName,
    permission,
    argumentMatches: { [argKey]: trimmedArgs },
  };
}

/** Parse a rule list, skipping (and reporting) unreadable entries. */
export function parseToolPatterns(
  patterns: readonly string[] | undefined,
  permission: PermissionPolicy,
  onSkip?: (pattern: string, error: unknown) => void,
): ToolPermissionPolicy[] {
  const policies: ToolPermissionPolicy[] = [];
  for (const pattern of patterns ?? []) {
    try {
      policies.push(parseToolPattern(pattern, permission));
    } catch (error) {
      onSkip?.(pattern, error);
    }
  }
  return policies;
}

export interface PermissionRuleLists {
  allow?: readonly string[];
  ask?: readonly string[];
  deny?: readonly string[];
  exclude?: readonly string[];
}

/**
 * Convert one layer's rule lists to policies. Order matters: more
 * restrictive first, so a deny in the same layer beats its allow.
 */
export function ruleListsToPolicies(
  lists: PermissionRuleLists,
  onSkip?: (pattern: string, error: unknown) => void,
): ToolPermissionPolicy[] {
  return [
    ...parseToolPatterns(lists.deny, "exclude", onSkip),
    ...parseToolPatterns(lists.exclude, "exclude", onSkip),
    ...parseToolPatterns(lists.ask, "ask", onSkip),
    ...parseToolPatterns(lists.allow, "allow", onSkip),
  ];
}

/**
 * Programs whose first word alone says nothing about what runs: an
 * "always" for `git -C repo status` must not become `Bash(git*)`, which
 * would also approve `git push --force` (audit #16). When the shape
 * would be a single such word, the exact line is written instead.
 */
const MULTI_COMMAND_PROGRAMS = new Set([
  "git",
  "npm",
  "npx",
  "yarn",
  "pnpm",
  "bun",
  "docker",
  "podman",
  "kubectl",
  "helm",
  "cargo",
  "go",
  "make",
  "systemctl",
  "service",
  "brew",
  "apt",
  "apt-get",
  "dnf",
  "yum",
  "pip",
  "pip3",
  "uv",
  "terraform",
  "aws",
  "gcloud",
  "az",
  "gh",
  "env",
  "xargs",
  "bash",
  "sh",
  "zsh",
  "python",
  "python3",
  "node",
  "ruby",
  "perl",
  // Reading programs whose arguments can execute or write: a shape
  // collapsing to the bare name (`Bash(sed*)`) is screened at match
  // time, but the exact line is the honest grant to write.
  "awk",
  "gawk",
  "mawk",
  "nawk",
  "find",
  "fd",
  "sed",
  "sort",
  "timeout",
  "watch",
]);

/** Tools an unscoped "always" may cover: reads and inert UI actions. */
const BARE_ALWAYS_TOOLS = new Set([
  "AskQuestion",
  "CheckBackgroundJob",
  "Checklist",
  "CodebaseSearch",
  "Completion",
  "Diagnostics",
  "EnterPlanMode",
  "Exit",
  "Glob",
  "ListSubagents",
  "Skills",
  "Status",
  "TaskGet",
  "TaskList",
  "TaskOutput",
  "Todo",
  "ToolSearch",
  "WebSearch",
]);

/**
 * The permanent rule an "always" answer writes for a tool call. For Bash
 * it is a command shape (`Bash(git status*)`); a chain, a redirection, a
 * risky command, or a shape that would collapse to a bare multi-command
 * program (`Bash(git*)`) is written as the exact line the user read, so
 * the grant cannot widen to commands never shown. For other tools the
 * rule is scoped to the argument the user approved (`Write(src/a.ts)`,
 * `Fetch(https://...)`) instead of the bare tool name, which would
 * approve every future call; only inert read/UI tools stay bare.
 *
 * Returns undefined when no safe permanent scope can be derived (an empty
 * Bash command, an unreadable patch, or an unscoped stateful tool): "always"
 * must not turn a single approval into a blanket permission.
 */
export function generatePolicyRule(
  toolName: string,
  toolArgs: any,
): string | undefined {
  if (toolName === "Bash" && toolArgs?.command) {
    const command = String(toolArgs.command).trim();
    const segments = commandSegments(command);
    if (segments.length === 0) {
      return undefined;
    }
    if (
      segments.length > 1 ||
      isCommandRiskyAlone(segments[0]) ||
      hasUnsafeShapeArguments(segments[0]) ||
      hasRedirection(segments[0]) ||
      /^[A-Za-z_][A-Za-z0-9_]*=/.test(segments[0])
    ) {
      return `Bash(${command})`;
    }
    const shapeWords: string[] = [];
    for (const word of segments[0].split(/\s+/)) {
      if (word.startsWith("-") || shapeWords.length === 2) break;
      shapeWords.push(word);
    }
    if (shapeWords.length === 0) {
      return `Bash(${command})`;
    }
    const program = shapeWords[0].split("/").pop() ?? shapeWords[0];
    if (shapeWords.length === 1 && MULTI_COMMAND_PROGRAMS.has(program)) {
      return `Bash(${command})`;
    }
    return `Bash(${shapeWords.join(" ")}*)`;
  }

  if (toolName === "ApplyPatch" && typeof toolArgs?.patch === "string") {
    // Scope the grant to the files the patch names, never the patch
    // text itself. One file is an exact path rule; several files
    // share their common directory glob, which the checker still
    // applies to every file a future patch names. A patch naming no
    // readable file gets no scoped rule form, so the bare name is
    // returned only as the documented last resort below.
    const paths = extractPatchPaths(toolArgs.patch);
    if (paths.length === 1) {
      return `ApplyPatch(${paths[0]})`;
    }
    if (paths.length > 1) {
      const directories = paths.map((file) =>
        file.replace(/\\/g, "/").split("/").slice(0, -1),
      );
      const common: string[] = [];
      for (let i = 0; ; i += 1) {
        const segment = directories[0][i];
        if (
          segment === undefined ||
          segment === ".." ||
          !directories.every((dir) => dir[i] === segment)
        ) {
          break;
        }
        common.push(segment);
      }
      if (common.length > 0) {
        return `ApplyPatch(${common.join("/")}/**)`;
      }
      return `ApplyPatch(${paths[0]})`;
    }
    // No readable paths: never embed the patch text in a rule.
    return undefined;
  }

  if (BARE_ALWAYS_TOOLS.has(toolName)) {
    return toolName;
  }
  const argKey = TOOL_RULE_ARGUMENT_KEYS[toolName];
  const scopedValue =
    (argKey ? toolArgs?.[argKey] : undefined) ??
    toolArgs?.filepath ??
    toolArgs?.file_path ??
    toolArgs?.path ??
    toolArgs?.dirpath ??
    toolArgs?.url ??
    toolArgs?.pattern ??
    toolArgs?.query;
  if (typeof scopedValue === "string" && scopedValue.trim() !== "") {
    return `${toolName}(${scopedValue.trim()})`;
  }
  // No safe scope could be derived. Returning a bare tool name here would
  // permanently approve every future call to a stateful/action tool (or an
  // MCP tool), so refuse to produce a persistable rule instead.
  return undefined;
}

export interface PermissionSources {
  /** Command line flags - highest precedence */
  commandLineFlags?: {
    allow?: string[];
    ask?: string[];
    exclude?: string[];
  };
  /**
   * Policies from the settings layers, already in precedence order
   * (highest layer first). The host loads them through its rule
   * repository; core only splices the layers together.
   */
  settingsPolicies?: ToolPermissionPolicy[];
  /** Agent-file / delegated-run policies, below flags, above settings. */
  agentPolicies?: ToolPermissionPolicy[];
  /** Default policies - lowest precedence */
  useDefaults?: boolean;
}

/**
 * Splice the policy layers in precedence order: flags, agent policies,
 * settings rules, defaults. First match wins in the checker, so earlier
 * layers answer before later ones.
 */
export function resolvePermissionPrecedence(
  sources: PermissionSources,
): ToolPermissionPolicy[] {
  const policies: ToolPermissionPolicy[] = [];

  if (sources.commandLineFlags) {
    policies.push(...ruleListsToPolicies(sources.commandLineFlags));
  }
  if (sources.agentPolicies) {
    policies.push(...sources.agentPolicies);
  }
  if (sources.settingsPolicies) {
    policies.push(...sources.settingsPolicies);
  }
  if (sources.useDefaults !== false) {
    policies.push(...getDefaultToolPolicies());
  }

  return policies;
}
