import { readPermissionAudit } from "core/permissions/auditLog.js";
import { describe, expect, it } from "vitest";

import {
  runWithEngineServices,
  type EngineServices,
} from "../engine/context.js";

import { recordAutomaticPermissionDecision } from "core/permissions/auditTrail.js";

/**
 * A host that serves two conversations in one process: each turn names the
 * conversation it belongs to.
 */
function hostedServices(sessionId: string): EngineServices {
  return {
    session: {
      sessionId,
      promptCacheKey: () => sessionId,
      current: () => ({ history: [] }),
      historyGeneration: () => 0,
      replaceHistoryIfGeneration: () => false,
    },
  } as unknown as EngineServices;
}

describe("the permission trail of one session", () => {
  it("keeps a hosted session's decisions out of another session's filter", () => {
    runWithEngineServices(hostedServices("audit-session-a"), () => {
      recordAutomaticPermissionDecision({
        toolName: "Bash",
        decision: "approved",
        source: "auto",
      });
    });
    runWithEngineServices(hostedServices("audit-session-b"), () => {
      recordAutomaticPermissionDecision({
        toolName: "Write",
        decision: "denied",
        source: "auto",
      });
    });

    const forA = readPermissionAudit({ sessionId: "audit-session-a" });
    const forB = readPermissionAudit({ sessionId: "audit-session-b" });

    expect(forA).toHaveLength(1);
    expect(forA[0]).toMatchObject({
      sessionId: "audit-session-a",
      toolName: "Bash",
      decision: "approved",
    });
    expect(forB).toHaveLength(1);
    expect(forB[0]).toMatchObject({
      sessionId: "audit-session-b",
      toolName: "Write",
      decision: "denied",
    });
  });
});
