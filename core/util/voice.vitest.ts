import { describe, expect, it } from "vitest";

import {
  decodeWav,
  isLikelySilent,
  listVoiceModels,
  wavSpeechStats,
} from "./voice";

function base64(bytes: Buffer): string {
  return bytes.toString("base64");
}

/** 16kHz mono 16-bit WAV with an extra LIST chunk before `data`. */
function makeWav(samples: number[]): Buffer {
  const data = Buffer.alloc(samples.length * 2);
  samples.forEach((value, i) => {
    data.writeInt16LE(
      Math.max(-32768, Math.min(32767, Math.round(value * 32767))),
      i * 2,
    );
  });
  const list = Buffer.from("LIST\x04\x00\x00\x00INFO", "binary");
  const fmt = Buffer.alloc(24);
  fmt.write("fmt ", 0, "ascii");
  fmt.writeUInt32LE(16, 4);
  fmt.writeUInt16LE(1, 8);
  fmt.writeUInt16LE(1, 10);
  fmt.writeUInt32LE(16000, 12);
  fmt.writeUInt32LE(32000, 16);
  fmt.writeUInt16LE(2, 20);
  fmt.writeUInt16LE(16, 22);
  const header = Buffer.alloc(12);
  header.write("RIFF", 0, "ascii");
  header.writeUInt32LE(4 + fmt.length + list.length + 8 + data.length, 4);
  header.write("WAVE", 8, "ascii");
  const dataHeader = Buffer.alloc(8);
  dataHeader.write("data", 0, "ascii");
  dataHeader.writeUInt32LE(data.length, 4);
  return Buffer.concat([header, fmt, list, dataHeader, data]);
}

describe("decodeWav", () => {
  it("reads 16-bit mono PCM past a non-standard chunk", () => {
    const wav = makeWav([0, 0.5, -0.5, 0.25]);
    const decoded = decodeWav(base64(wav));
    expect(decoded?.sampleRate).toBe(16000);
    expect(decoded?.samples.length).toBe(4);
    expect(decoded?.samples[1]).toBeCloseTo(0.5, 3);
  });

  it("survives a truncated chunk header without reading past the end", () => {
    const wav = makeWav([0, 0.5, -0.5, 0.25]);
    // A LIST chunk that claims far more bytes than the file holds.
    wav.writeUInt32LE(0x7fffffff, 36 + 4);
    expect(() => decodeWav(base64(wav))).not.toThrow();
    expect(decodeWav(base64(wav))).toBeNull();
  });

  it("returns null for non-WAV input", () => {
    expect(decodeWav(Buffer.from("fake").toString("base64"))).toBeNull();
    expect(wavSpeechStats(Buffer.from("fake").toString("base64"))).toBeNull();
  });
});

describe("silence detection", () => {
  it("flags digital silence and sub-threshold noise", () => {
    const silent = wavSpeechStats(base64(makeWav(new Array(16000).fill(0))));
    expect(silent).not.toBeNull();
    expect(isLikelySilent(silent!)).toBe(true);
    const quiet = wavSpeechStats(
      base64(makeWav(new Array(16000).fill(0.0005))),
    );
    expect(isLikelySilent(quiet!)).toBe(true);
  });

  it("keeps speech-level audio", () => {
    const tone = Array.from(
      { length: 16000 },
      (_, i) => 0.1 * Math.sin((2 * Math.PI * 440 * i) / 16000),
    );
    const stats = wavSpeechStats(base64(makeWav(tone)));
    expect(stats?.durationSeconds).toBeCloseTo(1, 2);
    expect(isLikelySilent(stats!)).toBe(false);
  });

  it("flags clips shorter than the minimum duration", () => {
    expect(isLikelySilent({ durationSeconds: 0.1, rms: 0.2 })).toBe(true);
  });
});

describe("model catalog", () => {
  it("labels each entry with its real model family", () => {
    const models = listVoiceModels();
    expect(models.map((m) => m.label)).not.toContain("SenseVoice");
    expect(models.map((m) => m.label)).not.toContain("Nemotron 3.5");
    expect(models.find((m) => m.recommended)?.id).toBe("Xenova/whisper-base");
  });
});
