import { describe, expect, it } from "vitest";

import { automationOutcomeForTurnEvent } from "core/services/automationStore.js";

describe("automationOutcomeForTurnEvent", () => {
  it("does not read an interrupt as the schedule failing", () => {
    // Stopping the current turn must not count toward the failure streak
    // or move the next occurrence; only a failed turn backs off.
    expect(automationOutcomeForTurnEvent("turn.interrupted")).toBe(
      "interrupted",
    );
    expect(automationOutcomeForTurnEvent("turn.failed")).toBe("failed");
    expect(automationOutcomeForTurnEvent("turn.completed")).toBe("succeeded");
    expect(automationOutcomeForTurnEvent("turn.started")).toBeNull();
  });
});
