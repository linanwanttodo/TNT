import { describe, expect, it } from "vitest";

import { updatePlanTool } from "./planMode.js";

describe("UpdatePlan input limits", () => {
  it("refuses plan content with control characters", async () => {
    const result = await updatePlanTool.run({
      action: "write",
      content: "plan\u0000with nul",
    });
    expect(result).toContain("control characters");
  });

  it("refuses oversized plan content", async () => {
    const result = await updatePlanTool.run({
      action: "write",
      content: "a".repeat(300 * 1024),
    });
    expect(result).toContain("larger than");
  });
});
