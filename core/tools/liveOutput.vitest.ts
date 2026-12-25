import { describe, expect, it } from "vitest";

import { LiveToolOutput, MAX_LIVE_OUTPUT_CHARS } from "./liveOutput.js";

describe("LiveToolOutput", () => {
  it("bounds the accumulated text and keeps the newest tail", () => {
    const live = new LiveToolOutput();
    live.append("a".repeat(MAX_LIVE_OUTPUT_CHARS + 25));
    live.append("tail");
    const text = (live as unknown as { text: string }).text;
    expect(text.length).toBe(MAX_LIVE_OUTPUT_CHARS);
    expect(text.endsWith("tail")).toBe(true);
  });
});
