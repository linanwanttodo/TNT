import { describe, expect, it } from "vitest";
import { blobToBase64, downsample, encodeWav, rmsLevel } from "./composerAudio";
import {
  composerButtonMode,
  ghostKeyAction,
  shouldShowGhost,
} from "./composerState";

describe("composerAudio", () => {
  it("encodes a valid 16-bit PCM WAV header and samples", async () => {
    const blob = encodeWav(new Float32Array([0, 0.5, -0.5, 1]), 16000);
    const buffer = new Uint8Array(
      await new Promise<ArrayBuffer>((resolve, reject) => {
        const reader = new FileReader();
        reader.onload = () => resolve(reader.result as ArrayBuffer);
        reader.onerror = () => reject(reader.error);
        reader.readAsArrayBuffer(blob);
      }),
    );
    expect(String.fromCharCode(...buffer.subarray(0, 4))).toBe("RIFF");
    expect(String.fromCharCode(...buffer.subarray(8, 12))).toBe("WAVE");
    expect(buffer.length).toBe(44 + 8);
    const view = new DataView(buffer.buffer);
    expect(view.getUint32(24, true)).toBe(16000);
    expect(view.getInt16(44 + 2, true)).toBeGreaterThan(16000);
    expect(view.getInt16(44 + 4, true)).toBeLessThan(-16000);
  });

  it("downsamples by averaging and base64 round-trips", async () => {
    const samples = new Float32Array([1, 1, 1, -1, -1, -1]);
    expect([...downsample(samples, 48000, 16000)]).toEqual([1, -1]);
    const base64 = await blobToBase64(new Blob(["hello"]));
    expect(atob(base64)).toBe("hello");
  });

  it("reports rms level in 0..1", () => {
    expect(rmsLevel(new Float32Array(0))).toBe(0);
    expect(rmsLevel(new Float32Array([0, 0]))).toBe(0);
    expect(rmsLevel(new Float32Array([1, -1]))).toBe(1);
  });
});

describe("composerButtonMode", () => {
  it("empty main composer shows the voice button", () => {
    expect(
      composerButtonMode({
        editorEmpty: true,
        recording: false,
        isMainInput: true,
      }),
    ).toBe("voice");
  });

  it("content shows send, recording shows stop", () => {
    expect(
      composerButtonMode({
        editorEmpty: false,
        recording: false,
        isMainInput: true,
      }),
    ).toBe("send");
    expect(
      composerButtonMode({
        editorEmpty: true,
        recording: true,
        isMainInput: true,
      }),
    ).toBe("stop-recording");
    expect(
      composerButtonMode({
        editorEmpty: true,
        recording: false,
        isMainInput: false,
      }),
    ).toBe("send");
  });
});

describe("ghost suggestion", () => {
  it("shows only when enabled, empty and not streaming", () => {
    const base = {
      suggestion: "Run tests",
      editorEmpty: true,
      isStreaming: false,
      enabled: true,
    };
    expect(shouldShowGhost(base)).toBe(true);
    expect(shouldShowGhost({ ...base, editorEmpty: false })).toBe(false);
    expect(shouldShowGhost({ ...base, isStreaming: true })).toBe(false);
    expect(shouldShowGhost({ ...base, enabled: false })).toBe(false);
    expect(shouldShowGhost({ ...base, suggestion: undefined })).toBe(false);
  });

  it("Tab accepts and Escape dismisses only while showing", () => {
    expect(ghostKeyAction("Tab", true)).toBe("accept");
    expect(ghostKeyAction("Escape", true)).toBe("dismiss");
    expect(ghostKeyAction("a", true)).toBe("none");
    expect(ghostKeyAction("Tab", false)).toBe("none");
  });
});
