import { commandSegments, isCommandRiskyAlone } from "./bashCommandRule";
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
 * The permanent rule an "always" answer writes for a tool call. For Bash
 * it is a command shape (`Bash(git status*)`); a chain or a command that
 * can do more than its name says is written as the exact line the user
 * read, so the grant cannot widen to commands never shown.
 */
export function generatePolicyRule(toolName: string, toolArgs: any): string {
  if (toolName === "Bash" && toolArgs?.command) {
    const command = String(toolArgs.command).trim();
    const segments = commandSegments(command);
    if (segments.length === 0) {
      return toolName;
    }
    if (segments.length > 1) {
      return `Bash(${command})`;
    }
    if (isCommandRiskyAlone(segments[0])) {
      return `Bash(${command})`;
    }
    const shapeWords: string[] = [];
    for (const word of segments[0].split(/\s+/)) {
      if (word.startsWith("-") || shapeWords.length === 2) break;
      shapeWords.push(word);
    }
    return `Bash(${shapeWords.join(" ")}*)`;
  }

  return toolName;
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
