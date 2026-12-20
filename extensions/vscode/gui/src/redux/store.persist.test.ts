import { describe, expect, it } from "vitest";
import { setTabs } from "./slices/tabsSlice";
import { store } from "./store";

describe("persisted store", () => {
  it("flushes the throttled write on pagehide", async () => {
    // Wait for the initial rehydration to settle.
    await new Promise((resolve) => setTimeout(resolve, 0));
    store.dispatch(
      setTabs([
        {
          id: "tab-pagehide",
          title: "Pagehide tab",
          isActive: true,
          sessionId: "session-pagehide",
        },
      ]),
    );
    window.dispatchEvent(new Event("pagehide"));
    // Let the flush's storage write settle without waiting out the
    // throttle; the persisted subset must already hold the new tab.
    await new Promise((resolve) => setTimeout(resolve, 10));
    expect(localStorage.getItem("persist:root")).toContain("Pagehide tab");
  });
});
