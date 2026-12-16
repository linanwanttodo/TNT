import { AsyncLocalStorage } from "node:async_hooks";

/**
 * The scope a turn runs in: the engine-facing services and, when a host
 * supplies one, the full runtime service set. Keeping the store in this module
 * (which imports nothing) lets both the engine context and the service
 * registry read it without a cycle.
 */
export interface RuntimeScope {
  engine: unknown;
  services?: unknown;
}

const storage = new AsyncLocalStorage<RuntimeScope>();

export function runWithScope<T>(scope: RuntimeScope, run: () => T): T {
  return storage.run(scope, run);
}

export function currentScope(): RuntimeScope | undefined {
  return storage.getStore();
}
