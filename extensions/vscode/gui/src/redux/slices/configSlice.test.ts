import { describe, expect, it } from "vitest";
import { configSlice } from "./configSlice";

describe("configSlice", () => {
  it("stores and clears fatal config errors", () => {
    const withError = configSlice.reducer(
      undefined,
      configSlice.actions.setConfigError([
        { fatal: true, message: "config failed to load" },
      ]),
    );
    expect(withError.configError?.[0].message).toBe("config failed to load");

    const cleared = configSlice.reducer(
      withError,
      configSlice.actions.setConfigError(undefined),
    );
    expect(cleared.configError).toBeUndefined();
  });
});
