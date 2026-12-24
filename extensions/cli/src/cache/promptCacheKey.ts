import type { Session } from "core/index.js";

import { getCurrentSession } from "../session/index.js";
import { currentHostedSession } from "core/session/sessionScope.js";
import { logger } from "../utils/logger.js";

/**
 * Pins one conversation to a single prompt cache.
 *
 * The key follows the conversation rather than the request, so every turn of a
 * session keeps reusing the same cached prefix instead of being routed to a
 * cold one. A delegated run reports the session it was spawned from, so the
 * system prompt and tool schema shared with the parent stay cached and the
 * child stops evicting the parent's entry on every call.
 */
export function promptCacheKeyForSession(
  session: Pick<Session, "sessionId" | "parentSessionId">,
): string {
  return `tnt-${session.parentSessionId ?? session.sessionId}`;
}

/**
 * Cache key for the conversation this process is working on, or undefined when
 * no session exists yet (startup probes can issue requests before one is open).
 *
 * A host that serves several conversations in one process names the key of the
 * conversation the turn belongs to, so the cached prefix and the measured
 * numbers that go with it stay with that conversation.
 */
export function currentPromptCacheKey(): string | undefined {
  const hosted = currentHostedSession()?.promptCacheKey;
  if (hosted) {
    return hosted;
  }
  try {
    return promptCacheKeyForSession(getCurrentSession());
  } catch (error) {
    logger.debug("No session available to derive a prompt cache key", {
      error,
    });
    return undefined;
  }
}
