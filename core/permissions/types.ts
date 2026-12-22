/**
 * The single source of truth for permission modes and policy shapes.
 *
 * CLI, VS Code host and GUI all reference these definitions; surfaces
 * decide which subset they present (the GUI hides `dontAsk`, ACP may
 * offer all six). Do not re-declare the mode union anywhere else.
 */

export type PermissionPolicy = "allow" | "ask" | "exclude";

export type PermissionMode =
  "default" | "acceptEdits" | "plan" | "auto" | "bypassPermissions" | "dontAsk";

/** Every value `--permission-mode` and settings `defaultMode` accept. */
export const PERMISSION_MODES: readonly PermissionMode[] = [
  "default",
  "acceptEdits",
  "plan",
  "auto",
  "bypassPermissions",
  "dontAsk",
];

/** Modes a graphical surface presents; `dontAsk` is CLI/ACP only. */
export const GUI_PERMISSION_MODES: readonly PermissionMode[] = [
  "auto",
  "default",
  "acceptEdits",
  "plan",
  "bypassPermissions",
];

/**
 * The order mode cycling walks on every surface (CLI Shift+Tab, GUI
 * shortcut). One list so the two cannot drift apart.
 */
export const PERMISSION_MODE_CYCLE: readonly PermissionMode[] = [
  "default",
  "acceptEdits",
  "plan",
  "auto",
  "bypassPermissions",
];

export function isPermissionMode(value: unknown): value is PermissionMode {
  return (
    typeof value === "string" &&
    (PERMISSION_MODES as readonly string[]).includes(value)
  );
}

/**
 * Modes whose own policy table replaces the configuration layers.
 * `default` and `auto` keep the user's rules.
 */
export const ABSOLUTE_POLICY_MODES: readonly PermissionMode[] = [
  "acceptEdits",
  "plan",
  "bypassPermissions",
  "dontAsk",
];

export function isAbsolutePolicyMode(mode: PermissionMode): boolean {
  return ABSOLUTE_POLICY_MODES.includes(mode);
}

/** A preview fragment a tool renders ahead of a permission prompt. */
export interface ToolCallPreview {
  type: "text" | "diff" | "checklist";
  content: string;
  color?: string;
  paddingLeft?: number;
}

export interface ToolPermissionPolicy {
  /** The tool name to match against */
  tool: string;
  /** The permission to apply */
  permission: PermissionPolicy;
  /** Optional argument matching patterns. If not specified, applies to all calls to this tool */
  argumentMatches?: Record<string, any>;
  /**
   * A typed rule (`command:`, `path:`, `domain:`) names a subject instead of a
   * tool, so one rule can answer for every tool that takes that subject.
   * `tool` is `"*"` for these rules.
   */
  subject?: "command" | "path" | "domain";
  /** The glob the subject must match. */
  subjectPattern?: string;
  /**
   * Only commands that cannot write may run. Set by read-only modes for
   * terminal tools, where the arguments decide whether the call is safe.
   */
  readOnlyOnly?: boolean;
  /**
   * On an ask policy: a command the classifier proves non-writing is allowed,
   * and every other command keeps the ask. This is the default-mode Bash rule.
   */
  readOnlyAllow?: boolean;
  /**
   * Only documentation files may be modified. Set by planning modes, which
   * are allowed to produce plans and notes but must not touch code. The
   * arguments decide whether the call is safe.
   */
  docsOnly?: boolean;
  /**
   * A write that lands outside the workspace is escalated to the human even
   * where the policy allows the tool, because writing into another project or
   * into a home directory is a different decision than editing this one. A run
   * that cannot ask refuses it. The arguments decide where the bytes land.
   */
  workspaceOnly?: boolean;
  /**
   * This rule is the explicit override: it answers for the call even where the
   * tool's own analysis would narrow it. Only the bypass table sets it, so an
   * allow rule that merely names a tool still lets the safety analysis put the
   * human back in front of a command that can run arbitrary code.
   */
  allowUnsafeCalls?: boolean;
}

export interface ToolPermissions {
  /** Array of permission policies that are evaluated in order */
  policies: ToolPermissionPolicy[];
}

/**
 * The basis a request's tool list is advertised under, kept separate from the
 * permissions a run executes under. A delegated run narrows what it may do,
 * but advertises the family's tool list unchanged so the bytes it sends share
 * the provider's cached prefix with the run that spawned it; the narrowing is
 * enforced at call time instead.
 */
export interface AdvertiseBasis {
  readonly permissions: ToolPermissions;
  readonly isHeadless: boolean;
  readonly mode: PermissionMode;
}

/**
 * The dynamic-policy verdict vocabulary tools answer with. Kept in the shared
 * types so a call request can carry its own tool without depending on the
 * checker module.
 */
export type ToolPolicyVerdict =
  "allowedWithoutPermission" | "allowedWithPermission" | "disabled";

/** What the checker needs to know about a tool, injected by the host. */
export interface PermissionToolInfo {
  readonly?: boolean;
  evaluateToolCallPolicy?: (
    basePolicy: ToolPolicyVerdict,
    args: Record<string, any>,
  ) => ToolPolicyVerdict;
}

export interface ToolCallRequest {
  name: string;
  arguments: Record<string, any>;
  /**
   * The tool that will run this call, when the caller has it (MCP, plugin and
   * other dynamically described tools are absent from the built-in catalog).
   * The checker prefers it over the catalog lookup for dynamic policies.
   */
  tool?: PermissionToolInfo;
  preview?: ToolCallPreview[];
  /**
   * The stream's tool call id, when the request comes from one. Surfaces pair
   * an answer with its request by request id; the engine pairs the request
   * with the call it belongs to by this id.
   */
  toolCallId?: string;
  /**
   * Why this call escalated to a prompt (hook reason, classifier verdict,
   * narrowed allow). Surfaces show it above the preview; it also rides the
   * preview list as a leading text entry for surfaces that only render that.
   */
  escalationReason?: string;
}

export interface PermissionCheckResult {
  permission: PermissionPolicy;
  /** The policy that matched this tool call */
  matchedPolicy?: ToolPermissionPolicy;
  /** Why the call was refused, when the decision needs explaining. */
  reason?: string;
}

/**
 * How a human answered a permission prompt. One vocabulary on every
 * surface: `once` approves this call, `session` approves matching calls
 * for the rest of the session, `always` additionally persists a rule to
 * the user settings layer, `deny` refuses this call and lets the turn
 * continue, `denyStop` refuses and stops the turn. Timeout and abort
 * settle as refusals that are neither: they carry their own flags so a
 * surface can tell "the user said no" from "nobody answered".
 */
export type PermissionDecision =
  "once" | "session" | "always" | "deny" | "denyStop";

export interface PermissionRequestResult {
  approved: boolean;
  decision?: PermissionDecision;
  /** Legacy spelling of session/always approval; kept for old callers. */
  remember?: boolean;
  /** Set when the request expired unanswered; a timeout never approves. */
  timedOut?: boolean;
  /** Set when the turn was aborted while the prompt was pending. */
  aborted?: boolean;
  /** True when the surface asked to stop the turn along with refusing. */
  stopStream?: boolean;
}
