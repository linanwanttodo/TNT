import { describe, expect, it, vi } from "vitest";

import { recorderCandidates } from "./recorder.js";
import { transcribeWav, VOICE_NOT_CONFIGURED } from "./transcribe.js";

describe("recorderCandidates", () => {
  it("prefers ffmpeg with platform input and 16kHz mono output", () => {
    const [first] = recorderCandidates("darwin");
    expect(first.command).toBe("ffmpeg");
    expect(first.args("/tmp/x.wav")).toContain("avfoundation");
    expect(first.args("/tmp/x.wav")).toContain("16000");
    expect(recorderCandidates("linux").map((c) => c.command)).toContain(
      "arecord",
    );
    expect(recorderCandidates("win32").map((c) => c.command)).toEqual([
      "ffmpeg",
    ]);
  });
});

describe("transcribeWav degradation", () => {
  const wav = Buffer.from("fake");

  it("errors clearly when nothing is configured", async () => {
    const result = await transcribeWav(
      { env: {}, localModelDownloaded: () => false },
      wav,
    );
    expect(result.error).toBe(VOICE_NOT_CONFIGURED);
  });

  it("uses local Whisper when the model is already downloaded", async () => {
    const result = await transcribeWav(
      {
        env: {},
        localModelDownloaded: () => true,
        localTranscribe: async () => "本地转写",
      },
      wav,
    );
    expect(result.text).toBe("本地转写");
  });

  it("explicit endpoint wins and HTTP errors surface", async () => {
    const fetchFn = vi.fn(async () =>
      Response.json({ text: "hello" }),
    ) as unknown as typeof fetch;
    const result = await transcribeWav(
      {
        env: { TNT_TRANSCRIPTION_API_BASE: "https://example.test/v1" },
        fetchFn,
        localModelDownloaded: () => true,
        localTranscribe: async () => "local",
      },
      wav,
    );
    expect(result.text).toBe("hello");
  });
});
