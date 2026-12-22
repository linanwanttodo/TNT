import { AsyncLocalStorage } from "node:async_hooks";

/**
 * The conversation a piece of running work belongs to.
 *
 * A host that serves several conversations in one process (the IDE extension
 * host) names the conversation for the turn it is running, so every store
 * keyed by session id can tell the conversations apart. The CLI serves one
 * conversation per process and names it from its session singleton instead.
 */
export interface HostedSession {
  /** The conversation's id. */
  sessionId: string;
  /** The prompt cache key the conversation's requests go out under. */
  promptCacheKey?: string;
}

const scope = new AsyncLocalStorage<HostedSession>();

/** Run work against a named conversation. */
export function runWithHostedSession<T>(
  hosted: HostedSession,
  run: () => T,
): T {
  return scope.run(hosted, run);
}

/** The conversation the running work belongs to, if a host named one. */
export function currentHostedSession(): HostedSession | undefined {
  return scope.getStore();
}
