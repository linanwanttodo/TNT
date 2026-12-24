import { readPermissionAudit } from "core/permissions/auditLog.js";
import { describe, expect, it } from "vitest";

import {
  runWithEngineServices,
  type EngineServices,
} from "../engine/context.js";

import { recordAutomaticPermissionDecision } from "core/permissions/auditTrail.js";
import {
  clearSessionApprovals,
  clearSessionFullAccess,
  grantSessionFullAccess,
  hasSessionApproval,
  hasSessionFullAccess,
  rememberSessionApproval,
} from "core/permissions/sessionApprovalBindings.js";

/**
 * A host that names the conversation its work belongs to. A delegated run is
 * a session of its own whose work still answers for the conversation that
 * spawned it.
 */
function hostedServices(
  sessionId: string,
  conversationId?: string,
): EngineServices {
  return {
    session: {
      sessionId,
      ...(conversationId ? { conversationId } : {}),
      promptCacheKey: () => sessionId,
      current: () => ({ history: [] }),
      historyGeneration: () => 0,
      replaceHistoryIfGeneration: () => false,
    },
  } as unknown as EngineServices;
}

const CALL = { command: "echo approved-command" };

describe("a delegated run works for the conversation that spawned it", () => {
  it("keeps the parent's session approvals and full access reachable", () => {
    const parent = "delegated-parent-1";
    const child = "delegated-child-1";
    clearSessionApprovals(parent);
    clearSessionFullAccess(parent);
    try {
      runWithEngineServices(hostedServices(parent), () => {
        expect(rememberSessionApproval("Bash", CALL)).toBeDefined();
        grantSessionFullAccess();
      });

      runWithEngineServices(hostedServices(child, parent), () => {
        expect(hasSessionApproval("Bash", CALL)).toBe(true);
        expect(hasSessionFullAccess()).toBe(true);
      });

      runWithEngineServices(hostedServices("delegated-other"), () => {
        expect(hasSessionApproval("Bash", CALL)).toBe(false);
        expect(hasSessionFullAccess()).toBe(false);
      });
    } finally {
      clearSessionApprovals(parent);
      clearSessionFullAccess(parent);
    }
  });

  it("files a delegated run's decisions under the parent's trail", () => {
    const parent = "delegated-parent-trail";
    const child = "delegated-child-trail";
    runWithEngineServices(hostedServices(child, parent), () => {
      recordAutomaticPermissionDecision({
        toolName: "Read",
        decision: "approved",
        source: "policy",
      });
    });

    const trail = readPermissionAudit({ sessionId: parent });
    expect(trail.some((entry) => entry.toolName === "Read")).toBe(true);
  });
});
