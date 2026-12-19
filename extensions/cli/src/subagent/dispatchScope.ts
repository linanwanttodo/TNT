import { AsyncLocalStorage } from "async_hooks";

import { ROOT_REALM } from "../realm/realmTree.js";
import { runInRealmScope } from "../realm/scope.js";
import { runInWorkspaceScope } from "../utils/workspaceScope.js";

import { acquireSubagentSlot } from "./memberLimiter.js";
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
