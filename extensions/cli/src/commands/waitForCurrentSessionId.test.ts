import { describe, expect, it } from "vitest";

import { waitForCurrentSessionId } from "./waitForCurrentSessionId.js";

describe("waitForCurrentSessionId", () => {
  it("returns immediately when a session already exists", async () => {
    await expect(
      waitForCurrentSessionId(() => "current", { intervalMs: 1 }),
    ).resolves.toBe("current");
  });

  it("waits for the session to appear instead of protecting nothing", async () => {
    // The automatic pass is scheduled before chat() creates/resumes a
    // session; reading the id on the first tick found none.
    let polls = 0;
    const appeared = await waitForCurrentSessionId(
      () => (++polls >= 3 ? "current" : undefined),
      { timeoutMs: 1_000, intervalMs: 1 },
    );
    expect(appeared).toBe("current");
    expect(polls).toBe(3);
  });

  it("gives up cleanly when no session ever appears", async () => {
    await expect(
      waitForCurrentSessionId(() => undefined, {
        timeoutMs: 5,
        intervalMs: 1,
      }),
    ).resolves.toBeUndefined();
  });
});
