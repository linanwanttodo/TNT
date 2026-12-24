const WAVE_GLYPHS = " .:-=+*#@";

/** Map live input levels to a short ASCII meter. */
export function waveformBars(levels: number[], width = 12): string {
  const recent = levels.slice(-width);
  const padded = [
    ...Array(Math.max(0, width - recent.length)).fill(0),
    ...recent,
  ];
  return padded
    .map((level) => {
      const clamped = Math.max(0, Math.min(1, level));
      return WAVE_GLYPHS[
        Math.min(
          WAVE_GLYPHS.length - 1,
          Math.floor(clamped * WAVE_GLYPHS.length),
        )
      ];
    })
    .join("");
}

/** Recording clock in the 0:07 shape the desktop composer shows. */
export function formatVoiceElapsed(seconds: number): string {
  const whole = Math.max(0, Math.floor(seconds));
  const minutes = Math.floor(whole / 60);
  return `${minutes}:${String(whole % 60).padStart(2, "0")}`;
}
