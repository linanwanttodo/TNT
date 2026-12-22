import {
  AutoDenialTracker,
  classifyAutoAction,
  AUTO_SAFE_TOOLS,
  type AutoClassifierContext,
  type AutoClassifierVerdict,
} from "./autoMode";
import {
  ACCEPT_EDITS_MODE_POLICIES,
  BYPASS_PERMISSIONS_POLICIES,
  DONT_ASK_MODE_POLICIES,
  PLAN_MODE_POLICIES,
} from "./defaultPolicies";
import { isDestructiveCall } from "./destructiveCommands";
import {
  checkToolPermission,
  type PermissionCheckContext,
} from "./permissionChecker";
import { ToolPermissionManager } from "./permissionManager";
import { generatePolicyRule, resolvePermissionPrecedence } from "./rules";
import { SessionApprovalStore } from "./sessionApprovals";
import type { RuleRepository } from "./settingsRules";
import {
  isAbsolutePolicyMode,
  type PermissionCheckResult,
  type PermissionMode,
  type PermissionRequestResult,
  type ToolCallRequest,
  type ToolPermissionPolicy,
  type ToolPermissions,
} from "./types";
import {
  defaultWorkspaceBoundary,
  type WorkspaceBoundary,
} from "./workspacePath";

/**
 * The permission engine: one instance per session/run, holding mode,
 * flag overrides, agent policies, the session approval store, the auto
 * denial tracker and the prompt manager as instance state. Hosts inject
 * ports (rule repository, tool catalog, classifier, prompter) and render
 * prompts; every verdict is computed here, identically on both surfaces.
 *
 * State is inputs only — mode, overrides, agent policies — and every
 * switch or reload re-resolves the policy table from those inputs plus
 * the rule repository. There is no snapshot to go stale: external
 * settings edits and "always" rules are picked up on the next resolve,
 * and flag overrides survive reloads because they are stored, not
 * spliced into a table and forgotten.
 */

export interface PermissionFlagOverrides {
  allow?: string[];
  ask?: string[];
  exclude?: string[];
}

export interface PermissionEngineOptions {
  mode?: PermissionMode;
  sessionId?: string;
  boundary?: WorkspaceBoundary;
  ruleRepository?: RuleRepository;
  /** Tool catalog + patch extraction for the checker. */
  checkContext?: PermissionCheckContext;
  flagOverrides?: PermissionFlagOverrides;
  agentPolicies?: ToolPermissionPolicy[];
  /** Agent-file runs: agent policies are the whole table. */
  agentPoliciesExclusive?: boolean;
  /**
   * Host overlay policies (e.g. GUI tool settings). Applied only in
   * non-absolute modes: plan/bypass/dontAsk/acceptEdits tables are the
   * whole answer and an overlay must not widen or narrow them.
   */
  overlayPolicies?: ToolPermissionPolicy[];
  isHeadless?: boolean;
  /** Prompt surface; defaults to the engine's own manager events. */
  prompter?: (
    toolCall: ToolCallRequest,
    options: { signal?: AbortSignal; timeoutMs?: number },
  ) => Promise<PermissionRequestResult>;
  /** Auto-mode classifier; absent means auto falls back to prompting. */
  classifier?: (
    context: Omit<AutoClassifierContext, "llmApi" | "model"> & {
      signal: AbortSignal;
    },
  ) => Promise<AutoClassifierVerdict>;
  logger?: { warn(message: string, meta?: unknown): void };
  /** Host-owned approval store (CLI shares its session store). */
  approvals?: SessionApprovalStore;
  /** Host-owned prompt manager (CLI shares its global manager). */
  manager?: ToolPermissionManager;
  denialTracker?: AutoDenialTracker;
}

export interface PermissionEngineState {
  permissions: ToolPermissions;
  currentMode: PermissionMode;
  isHeadless: boolean;
}

export function modePolicies(mode: PermissionMode): ToolPermissionPolicy[] {
  switch (mode) {
    case "plan":
      return [...PLAN_MODE_POLICIES];
    case "acceptEdits":
      return [...ACCEPT_EDITS_MODE_POLICIES];
    case "bypassPermissions":
      return [...BYPASS_PERMISSIONS_POLICIES];
    case "dontAsk":
      return [...DONT_ASK_MODE_POLICIES];
    case "auto":
    case "default":
    default:
      // Auto keeps the user's own rules and layers the classifier on top
      // of the asks, so its policy base is the normal one.
      return [];
  }
}

export class PermissionEngine {
  readonly boundary: WorkspaceBoundary;
  readonly approvals: SessionApprovalStore;
  readonly denialTracker: AutoDenialTracker;
  readonly manager: ToolPermissionManager;

  private mode: PermissionMode;
  private flagOverrides: PermissionFlagOverrides;
  private agentPolicies: ToolPermissionPolicy[];
  private overlayPolicies: ToolPermissionPolicy[];
  private readonly isHeadless: boolean;
  private policies: ToolPermissionPolicy[] = [];
  /**
   * Every policy table this engine has issued. A caller holding an
   * older table (captured before an "always" grant re-resolved the
   * engine) is still holding this engine's table, not a delegated
   * caller table, so it must be judged by the current table.
   */
  private readonly issuedPolicyTables = new WeakSet<ToolPermissionPolicy[]>();
  private unwatch?: () => void;

  constructor(private readonly options: PermissionEngineOptions = {}) {
    this.mode = options.mode ?? "auto";
    this.boundary =
      options.boundary ??
      options.checkContext?.boundary ??
      defaultWorkspaceBoundary;
    this.approvals =
      options.approvals ??
      new SessionApprovalStore({
        sessionIdProvider: () => options.sessionId ?? "default",
        boundary: this.boundary,
      });
    this.denialTracker = options.denialTracker ?? new AutoDenialTracker();
    this.manager =
      options.manager ??
      new ToolPermissionManager({
        sessionIdProvider: () => options.sessionId ?? "default",
      });
    this.flagOverrides = options.flagOverrides ?? {};
    this.agentPolicies = options.agentPolicies ?? [];
    this.overlayPolicies = options.overlayPolicies ?? [];
    this.isHeadless = options.isHeadless ?? false;
    this.resolve();
    // External settings edits (the other surface, a hand edit) reload
    // the table; flag overrides are inputs, so they survive.
    this.unwatch = options.ruleRepository?.watch?.(() => this.resolve());
  }

  dispose(): void {
    this.unwatch?.();
    this.manager.cancelAll();
  }

  get currentMode(): PermissionMode {
    return this.mode;
  }

  get state(): PermissionEngineState {
    return {
      permissions: { policies: this.policies },
      currentMode: this.mode,
      isHeadless: this.isHeadless,
    };
  }

  /** Re-resolve the policy table from current inputs + rule repository. */
  resolve(): ToolPermissionPolicy[] {
    if (isAbsolutePolicyMode(this.mode)) {
      // Absolute modes answer from their own table for allow/ask, but
      // deny rules survive every mode (audit #16): a settings deny, a
      // flag exclude, or a GUI-disabled tool must not silently stop
      // applying in acceptEdits/plan/dontAsk — or bypassPermissions,
      // where the deny is the user's explicit standing instruction and
      // bypass only waives prompting. Settings allow/ask rules and
      // overlay widenings are still dropped in absolute modes.
      //
      // An exclusive agent-file table narrows this table; it must never
      // widen an absolute mode. Its non-allow rules (the generated
      // excludes for tools outside the agent's list, plus any agent asks)
      // are prepended, while its allows leave the mode table in charge.
      const agentNarrowing = this.options.agentPoliciesExclusive
        ? this.agentPolicies.filter((policy) => policy.permission !== "allow")
        : [];
      this.policies = [
        ...this.denyPolicies(),
        ...agentNarrowing,
        ...modePolicies(this.mode),
      ];
    } else if (
      this.options.agentPoliciesExclusive &&
      this.agentPolicies.length > 0
    ) {
      // Even an exclusive agent table does not override the user's deny
      // rules (audit #16).
      this.policies = [...this.denyPolicies(), ...this.agentPolicies];
    } else {
      this.policies = resolvePermissionPrecedence({
        commandLineFlags: this.flagOverrides,
        agentPolicies: this.agentPolicies,
        settingsPolicies:
          this.options.ruleRepository?.loadPolicies() ?? undefined,
      });
      if (this.overlayPolicies.length > 0) {
        this.policies = applyOverlayPolicies(
          this.policies,
          this.overlayPolicies,
        );
      }
    }
    this.issuedPolicyTables.add(this.policies);
    return this.policies;
  }

  /**
   * True when `policies` is a table this engine issued, current or
   * superseded. Callers use it to tell their own stale snapshot of
   * the engine's table apart from a genuinely delegated table: the
   * stale snapshot must not resurrect the pre-grant rules after an
   * "always" answer re-resolved the engine (external audit #16).
   */
  ownsPolicyTable(policies: ToolPermissionPolicy[]): boolean {
    return this.issuedPolicyTables.has(policies);
  }

  /**
   * Every deny/exclude that must survive mode tables and overlays:
   * flag excludes, settings deny rules, and GUI overlay disables.
   */
  private denyPolicies(): ToolPermissionPolicy[] {
    const bans = resolvePermissionPrecedence({
      commandLineFlags: { exclude: this.flagOverrides.exclude },
      useDefaults: false,
    });
    const settingsDeny = (
      this.options.ruleRepository?.loadPolicies() ?? []
    ).filter((policy) => policy.permission === "exclude");
    const overlayDeny = this.overlayPolicies.filter(
      (policy) => policy.permission === "exclude",
    );
    return [...bans, ...settingsDeny, ...overlayDeny];
  }

  /**
   * Switch mode mid-turn: the table re-resolves immediately (the next
   * tool call is judged under the new mode) and the auto denial streak
   * resets, matching the CLI's Shift+Tab semantics.
   */
  switchMode(mode: PermissionMode): PermissionEngineState {
    this.mode = mode;
    this.denialTracker.reset();
    this.resolve();
    return this.state;
  }

  /** Reload rules from the repository, keeping flag/agent inputs. */
  reload(): PermissionEngineState {
    this.resolve();
    return this.state;
  }

  setFlagOverrides(overrides: PermissionFlagOverrides): void {
    this.flagOverrides = overrides;
    this.resolve();
  }

  setAgentPolicies(policies: ToolPermissionPolicy[], exclusive = false): void {
    this.agentPolicies = policies;
    this.options.agentPoliciesExclusive = exclusive;
    this.resolve();
  }

  /** Hosts whose model changes per turn rebind the classifier here. */
  setClassifier(classifier: PermissionEngineOptions["classifier"]): void {
    this.options.classifier = classifier;
  }

  setOverlayPolicies(policies: ToolPermissionPolicy[]): void {
    this.overlayPolicies = policies;
    this.resolve();
  }

  /**
   * Persist an "always" grant through this engine's own rule
   * repository (the workspace it was created for, not process.cwd())
   * and re-resolve so the rule applies to the next call.
   */
  async persistAllowRule(toolName: string, args: unknown): Promise<void> {
    if (!this.options.ruleRepository) return;
    const rule = generatePolicyRule(toolName, args);
    if (!rule) return;
    await this.options.ruleRepository.appendAllowRule(rule);
    this.resolve();
  }

  check(toolCall: ToolCallRequest): PermissionCheckResult {
    return checkToolPermission(
      toolCall,
      { policies: this.policies },
      { ...this.options.checkContext, boundary: this.boundary },
    );
  }

  /**
   * The full gate for one call: policy check, session approvals, auto
   * classification, then the human. Returns the verdict the host acts
   * on; `always` persists a rule through the repository before
   * resolving, so the grant is durable even if the turn then dies.
   */
  async authorize(
    toolCall: ToolCallRequest,
    options: {
      signal?: AbortSignal;
      timeoutMs?: number;
      history?: AutoClassifierContext["history"];
      actionIndex?: number;
    } = {},
  ): Promise<PermissionRequestResult & { check: PermissionCheckResult }> {
    const check = this.check(toolCall);
    if (check.permission === "allow") {
      return { approved: true, decision: "once", check };
    }
    if (check.permission === "exclude") {
      return { approved: false, decision: "deny", check };
    }

    const destructive = isDestructiveCall(
      toolCall.name,
      toolCall.arguments,
      this.boundary,
    );
    if (
      (this.approvals.hasFullAccess() && !destructive) ||
      this.approvals.has(toolCall.name, toolCall.arguments)
    ) {
      return { approved: true, decision: "session", check };
    }

    if (this.mode === "auto" && !this.isHeadless) {
      const verdict = await this.classify(toolCall, options);
      if (verdict?.outcome === "allow") {
        const latest = this.check(toolCall);
        if (latest.permission === "exclude") {
          return { approved: false, decision: "deny", check: latest };
        }
        this.denialTracker.noteSuccess();
        return { approved: true, decision: "once", check: latest };
      }
      if (verdict?.outcome === "block") {
        this.denialTracker.noteDenial();
        if (!this.denialTracker.shouldPrompt()) {
          return {
            approved: false,
            decision: "deny",
            check: { ...check, reason: verdict.reason },
          };
        }
        // Circuit breaker tripped: the human takes over from here.
      }
    }

    if (this.isHeadless) {
      return { approved: false, decision: "deny", check };
    }

    const result = this.options.prompter
      ? await this.options.prompter(toolCall, options)
      : await this.manager.requestPermission(toolCall, options.timeoutMs, {
          signal: options.signal,
        });

    if (result.approved) {
      // A mode switch or rule reload while the prompt/classifier was in
      // flight re-resolves the table. A call the current table now excludes
      // must not run on the strength of the old answer.
      const latest = this.check(toolCall);
      if (latest.permission === "exclude") {
        return { approved: false, decision: "deny", check: latest };
      }
      const decision =
        result.decision ?? (result.remember ? "session" : "once");
      if (decision === "session" || decision === "always") {
        this.approvals.remember(toolCall.name, toolCall.arguments);
      }
      if (decision === "always") {
        try {
          await this.persistAllowRule(toolCall.name, toolCall.arguments);
        } catch (error) {
          this.options.logger?.warn("Failed to persist permission rule", error);
        }
      }
      return { ...result, decision, check };
    }
    return { ...result, check };
  }

  private async classify(
    toolCall: ToolCallRequest,
    options: {
      signal?: AbortSignal;
      history?: AutoClassifierContext["history"];
      actionIndex?: number;
    },
  ): Promise<AutoClassifierVerdict | undefined> {
    if (AUTO_SAFE_TOOLS.has(toolCall.name)) {
      return { outcome: "allow", reason: "Read-only tool." };
    }
    if (this.denialTracker.shouldPrompt()) {
      return undefined;
    }
    if (!this.options.classifier) {
      return undefined;
    }
    const timeout = AbortSignal.timeout(30_000);
    const signal = options.signal
      ? AbortSignal.any([options.signal, timeout])
      : timeout;
    try {
      return await this.options.classifier({
        toolName: toolCall.name,
        toolArgs: toolCall.arguments,
        history: options.history ?? [],
        actionIndex: options.actionIndex ?? options.history?.length ?? 0,
        signal,
      });
    } catch {
      return { outcome: "unavailable", reason: "Classifier unavailable." };
    }
  }
}

/**
 * Splice host overlay policies over the resolved table (audit #16):
 *
 * - An overlay *disable* (exclude) is inserted before the first
 *   non-exclude entry for that tool, so it beats settings allows and
 *   the default read-only-allow Bash entry. Disabling a tool in the GUI
 *   must actually disable it, including for `ls`.
 * - An overlay allow/ask replaces the bare base entry for the tool
 *   (keeping its narrowing flags unless restated) but never replaces
 *   or jumps ahead of an exclude entry: a settings bare deny for the
 *   tool stays in front and wins, and shape denies (`Bash(rm*)`)
 *   earlier in the table keep firing.
 * - New tools append before the catch-all.
 */
export function applyOverlayPolicies(
  base: ToolPermissionPolicy[],
  overlay: ToolPermissionPolicy[],
): ToolPermissionPolicy[] {
  const result = [...base];
  const matchesTool = (policy: ToolPermissionPolicy, tool: string) =>
    policy.subject !== undefined ||
    policy.tool === tool ||
    policy.tool.startsWith(`${tool}(`);
  const isCatchAll = (policy: ToolPermissionPolicy) =>
    policy.tool === "*" && !policy.subject;
  for (const entry of overlay) {
    if (entry.permission === "exclude") {
      const { readOnlyAllow, readOnlyOnly, ...rest } = entry;
      void readOnlyAllow;
      void readOnlyOnly;
      const index = result.findIndex(
        (policy) =>
          matchesTool(policy, entry.tool) && policy.permission !== "exclude",
      );
      if (index >= 0) {
        result.splice(index, 0, rest);
      } else {
        // No entry for this tool yet: insert before the wildcard fallback,
        // never after it (first-match would otherwise never reach it).
        const catchAll = result.findIndex(isCatchAll);
        if (catchAll >= 0) result.splice(catchAll, 0, rest);
        else result.push(rest);
      }
      continue;
    }
    const index = result.findIndex(
      (policy) =>
        !policy.subject &&
        policy.tool === entry.tool &&
        policy.permission !== "exclude",
    );
    if (index >= 0) {
      result[index] = { ...result[index], ...entry };
    } else if (
      result.some(
        (policy) =>
          !policy.subject &&
          policy.tool === entry.tool &&
          policy.permission === "exclude",
      )
    ) {
      // A bare deny for this tool exists; the overlay widening goes
      // after it and therefore never answers first.
      const denyIndex = result.findIndex(
        (policy) =>
          !policy.subject &&
          policy.tool === entry.tool &&
          policy.permission === "exclude",
      );
      result.splice(denyIndex + 1, 0, entry);
    } else {
      const catchAll = result.findIndex(isCatchAll);
      if (catchAll >= 0) result.splice(catchAll, 0, entry);
      else result.push(entry);
    }
  }
  return result;
}

/**
 * Bound a host's per-session engine map (audit #16: it only grew).
 * Evicts oldest-first (Map insertion order) down to `max`, skipping
 * sessions the host marks active, and disposes evicted engines so
 * their watchers/prompts do not leak. Returns the evicted session ids.
 */
export function evictStalePermissionEngines(
  engines: Map<string, PermissionEngine>,
  max: number,
  isActive: (sessionId: string) => boolean = () => false,
): string[] {
  const evicted: string[] = [];
  for (const sessionId of [...engines.keys()]) {
    if (engines.size <= max) break;
    if (isActive(sessionId)) continue;
    engines.get(sessionId)?.dispose();
    engines.delete(sessionId);
    evicted.push(sessionId);
  }
  return evicted;
}

export { classifyAutoAction };
