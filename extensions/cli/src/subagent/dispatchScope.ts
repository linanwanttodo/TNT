import { AsyncLocalStorage } from "async_hooks";

import { t } from "core/i18n/index.js";
import {
  resolvePowerPolicy,
  type PowerPolicy,
  type PowerPolicyOptions,
} from "core/util/powerPolicy.js";
import { getPowerState, type PowerState } from "core/util/powerState.js";
import { runInWorkspaceScope } from "core/util/workspaceScope.js";

import { ROOT_REALM } from "../realm/realmTree.js";
import { runInRealmScope } from "../realm/scope.js";

import {
  acquireSubagentSlot,
  getSubagentBaseConcurrencyLimit,
  getTeamMemberBaseConcurrencyLimit,
  setSubagentConcurrencyCap,
  setTeamMemberConcurrencyCap,
} from "./memberLimiter.js";
import type { AgentRunContext } from "./runContext.js";
import type { SubagentRun } from "./runtime/spawner.js";

/**
 * The parent context a nested dispatch inherits.
 *
 * A tool call made inside a delegated run does not receive the run's context:
 * `runAgentTurn` and the tool executor were built around the caller's session,
 * not the child's. Without this scope a member dispatched by a summoned lead
 * would look like a top-level dispatch from the main session, which would put
 * it at depth 1 and let the depth limit be bypassed by nesting.
 *
 * `AsyncLocalStorage` rather than a module variable because sibling dispatches
 * run concurrently: each nested call reads the scope of the branch that
 * created it, so two parallel members cannot see each other's depth or run.
 */
export interface DispatchScope {
  readonly context: AgentRunContext;
  readonly maxDelegationDepth: number;
  readonly runtime?: SubagentRun;
}

const storage = new AsyncLocalStorage<DispatchScope>();

export function runInDispatchScope<T>(
  scope: DispatchScope,
  task: () => Promise<T>,
): Promise<T> {
  return runInRealmScope(scope.context.realmId ?? ROOT_REALM, () => {
    const run = () => storage.run(scope, task);
    return scope.context.workspaceRoot
      ? runInWorkspaceScope(scope.context.workspaceRoot, run)
      : run();
  });
}

export function currentDispatchScope(): DispatchScope | undefined {
  return storage.getStore();
}

/**
 * Whether this dispatch is nested inside another delegated run, as opposed
 * to an outermost dispatch from the main session (or a workflow host, whose
 * parallel `agent()` calls are each outermost).
 *
 * Both signals count: the ambient scope covers a tool call made inside a
 * run, and an explicit parent context below the root covers callers that
 * hand the parent over directly — the asynchronous executor does exactly
 * that, so a member dispatched in the background by a lead still reads as
 * nested even though it starts outside the lead's async context.
 */
export function isNestedDispatch(parentContext?: AgentRunContext): boolean {
  return (
    currentDispatchScope() !== undefined ||
    (parentContext?.delegationDepth ?? 0) > 0
  );
}

/** How long a sampled power state is reused before re-reading the OS. */
export const POWER_POLICY_CACHE_TTL_MS = 60_000;

/**
 * Injectable seams for the battery-policy sampling path. Production uses the
 * host OS reader, wall clock and `console.warn`; tests can replace any of
 * them or shorten the cache window.
 */
export interface PowerPolicyRuntimeDeps {
  getPowerState?: () => Promise<PowerState>;
  now?: () => number;
  warn?: (message: string) => void;
  cacheTtlMs?: number;
  policyOptions?: PowerPolicyOptions;
}

let runtimeDeps: PowerPolicyRuntimeDeps = {};
let cachedPowerPolicy: PowerPolicy = resolvePowerPolicy(null);
let lastPowerSampleAt: number | undefined;
let powerSampleInFlight: Promise<PowerPolicy> | undefined;
let warnedPowerLevel: "low" | "critical" | null = null;

function currentTime(): number {
  return (runtimeDeps.now ?? (() => Date.now()))();
}

function applyPowerPolicyToLimiters(policy: PowerPolicy): void {
  const teamBase = getTeamMemberBaseConcurrencyLimit();
  const teamCap = policy.effectiveConcurrency(teamBase);
  // A cap equal to the base is a no-op: keep the override cleared so the
  // limiter restores cleanly when power returns.
  setTeamMemberConcurrencyCap(teamCap < teamBase ? teamCap : null);

  const subagentBase = getSubagentBaseConcurrencyLimit();
  const subagentCap = policy.effectiveConcurrency(subagentBase);
  setSubagentConcurrencyCap(subagentCap < subagentBase ? subagentCap : null);
  cachedPowerPolicy = policy;
}

function emitPowerWarning(policy: PowerPolicy, percent: number | null): void {
  if (policy.level === "normal") {
    // Re-arm the one-time reminder for the next low-battery crossing.
    warnedPowerLevel = null;
    return;
  }
  if (policy.level !== "low" && policy.level !== "critical") {
    return;
  }
  if (warnedPowerLevel === policy.level) {
    return;
  }
  warnedPowerLevel = policy.level;
  const displayPercent = percent ?? "?";
  const message =
    policy.level === "critical"
      ? t("power.criticalBatteryWarning", { percent: displayPercent })
      : t("power.lowBatteryWarning", { percent: displayPercent });
  const warn = runtimeDeps.warn ?? ((line: string) => console.warn(line));
  try {
    warn(message);
  } catch {
    // A reminder must never break the dispatch that sampled power.
  }
}

async function samplePowerPolicy(): Promise<PowerPolicy> {
  let state: PowerState | null = null;
  try {
    state = await (runtimeDeps.getPowerState ?? (() => getPowerState()))();
  } catch {
    // An OS probe failure is unknown power: stay non-degraded.
    state = null;
  }
  const policy = resolvePowerPolicy(state, runtimeDeps.policyOptions);
  applyPowerPolicyToLimiters(policy);
  emitPowerWarning(policy, state?.percent ?? null);
  lastPowerSampleAt = currentTime();
  return policy;
}

/**
 * Samples the host power state at most once per cache window and applies the
 * resulting policy to both CLI concurrency limiters. Concurrent outermost
 * dispatches share the in-flight sample; failures resolve to a non-degraded
 * policy instead of blocking dispatch.
 */
export async function ensurePowerPolicyApplied(): Promise<PowerPolicy> {
  const now = currentTime();
  const ttl = runtimeDeps.cacheTtlMs ?? POWER_POLICY_CACHE_TTL_MS;
  if (
    lastPowerSampleAt !== undefined &&
    now >= lastPowerSampleAt &&
    now - lastPowerSampleAt < ttl
  ) {
    return cachedPowerPolicy;
  }
  if (!powerSampleInFlight) {
    const pending = samplePowerPolicy().finally(() => {
      if (powerSampleInFlight === pending) {
        powerSampleInFlight = undefined;
      }
    });
    powerSampleInFlight = pending;
  }
  try {
    return await powerSampleInFlight;
  } catch {
    return resolvePowerPolicy(null);
  }
}

/** The most recently sampled policy (or the non-degraded default). */
export function getCachedPowerPolicy(): PowerPolicy {
  return cachedPowerPolicy;
}

/**
 * Replaces the sampling dependencies and clears the cache and one-time
 * warning latch, restoring both limiters to their base limits.
 */
export function configurePowerPolicyRuntime(
  deps: PowerPolicyRuntimeDeps = {},
): void {
  runtimeDeps = { ...deps };
  lastPowerSampleAt = undefined;
  powerSampleInFlight = undefined;
  warnedPowerLevel = null;
  applyPowerPolicyToLimiters(resolvePowerPolicy(null));
}

/** Test seam: restore production sampling defaults and pristine limiters. */
export function resetPowerPolicyRuntime(): void {
  configurePowerPolicyRuntime();
}

/**
 * Samples and applies battery policy for an outermost dispatch before it
 * queues for a slot. Nested dispatches inherit the caps already applied by
 * their outermost ancestor, so they skip the OS probe. Callers invoke this
 * at dispatch entry; keeping it separate from the slot take preserves the
 * existing microtask timing of queued dispatch tests.
 */
export async function applyPowerPolicyBeforeDispatch(
  parentContext?: AgentRunContext,
): Promise<PowerPolicy | undefined> {
  if (isNestedDispatch(parentContext)) {
    return undefined;
  }
  return ensurePowerPolicyApplied();
}

/**
 * Take a global concurrency slot for an outermost dispatch; a nested
 * dispatch takes none and resolves immediately.
 *
 * This is the deadlock guard for the global ceiling: a team lead holds one
 * global slot for its whole run, so if its members also queued for global
 * slots, a full ceiling would park the members behind slots that only free
 * when leads finish — and the leads are waiting on the members. Members
 * stay bounded by the team member limiter instead. Returns whether a slot
 * was taken and therefore must be released.
 */
export async function acquireGlobalSlotForDispatch(
  parentContext: AgentRunContext | undefined,
  signal?: AbortSignal,
): Promise<boolean> {
  if (isNestedDispatch(parentContext)) {
    return false;
  }
  await acquireSubagentSlot(signal);
  return true;
}
