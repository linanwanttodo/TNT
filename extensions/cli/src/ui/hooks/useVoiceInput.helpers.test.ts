import { describe, expect, it } from "vitest";

import { formatVoiceElapsed, waveformBars } from "../../voice/format.js";

describe("waveformBars", () => {
  it("pads the meter to a fixed width and scales levels", () => {
    const bars = waveformBars([0, 0.5, 1]);
    expect(bars).toHaveLength(12);
    expect(bars.endsWith("@")).toBe(true);
    expect(bars[0]).toBe(" ");
  });

  it("keeps only the most recent levels", () => {
    const bars = waveformBars([1, 1, 1, 1], 2);
    expect(bars).toBe("@@");
  });
});

describe("formatVoiceElapsed", () => {
  it("formats the recording clock as m:ss", () => {
    expect(formatVoiceElapsed(7)).toBe("0:07");
    expect(formatVoiceElapsed(67)).toBe("1:07");
    expect(formatVoiceElapsed(0)).toBe("0:00");
  });
});
