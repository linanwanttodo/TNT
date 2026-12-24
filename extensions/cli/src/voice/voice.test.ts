import { describe, expect, it, vi } from "vitest";

import { pcmLevel, recorderCandidates } from "./recorder.js";
import { transcribeWav, voiceLocalHint } from "./transcribe.js";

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

describe("pcmLevel", () => {
  it("reports zero for silence and a higher level for louder PCM", () => {
    const silence = Buffer.alloc(400);
    expect(pcmLevel(silence)).toBe(0);
    const loud = Buffer.alloc(400);
    for (let i = 0; i < 200; i += 1) {
      loud.writeInt16LE(16000, i * 2);
    }
    expect(pcmLevel(loud)).toBeGreaterThan(0.5);
  });
});

describe("transcribeWav local-first", () => {
  const wav = Buffer.from("fake");

  it("points to the download command when no local model exists", async () => {
    const result = await transcribeWav(
      { env: {}, modelDownloaded: () => false },
      wav,
    );
    expect(result.error).toBe(voiceLocalHint());
    expect(result.error).toContain("tnt voice download sensevoice-small-int8");
    expect(result.error).toContain("239 MB");
  });

  it("runs the selected local model with the UI locale", async () => {
    const localTranscribe = vi.fn(async () => ({ text: "本地转写" }));
    const result = await transcribeWav(
      {
        env: { TNT_VOICE_MODEL: "whisper-tiny-int8" },
        locale: "zh-CN",
        modelDownloaded: () => true,
        localTranscribe,
      },
      wav,
    );
    expect(result.text).toBe("本地转写");
    expect(localTranscribe).toHaveBeenCalledWith(wav, {
      modelId: "whisper-tiny-int8",
      locale: "zh-CN",
    });
  });

  it("skips the backend when the recording is silent", async () => {
    const fetchFn = vi.fn(async () =>
      Response.json({ text: "should not be called" }),
    ) as unknown as typeof fetch;
    const localTranscribe = vi.fn(async () => ({ text: "local" }));
    const result = await transcribeWav(
      {
        env: {},
        fetchFn,
        localTranscribe,
        voiceIsSilent: async () => true,
      },
      wav,
    );
    expect(result.text).toBe("");
    expect(fetchFn).not.toHaveBeenCalled();
    expect(localTranscribe).not.toHaveBeenCalled();
  });

  it("never calls the cloud endpoint unless it is configured", async () => {
    const fetchFn = vi.fn(async () =>
      Response.json({ text: "hello" }),
    ) as unknown as typeof fetch;
    const result = await transcribeWav(
      {
        env: {},
        fetchFn,
        modelDownloaded: () => true,
        localTranscribe: async () => ({ text: "local" }),
      },
      wav,
    );
    expect(result.text).toBe("local");
    expect(fetchFn).not.toHaveBeenCalled();
  });

  it("uses a user-configured BYO endpoint with its own key only", async () => {
    let seenHeaders: Record<string, string> | undefined;
    let seenUrl: string | undefined;
    const fetchFn = vi.fn(async (url: string, init: RequestInit) => {
      seenUrl = url;
      seenHeaders = init.headers as Record<string, string> | undefined;
      return Response.json({ text: "hello" });
    }) as unknown as typeof fetch;
    const result = await transcribeWav(
      {
        env: {
          TNT_TRANSCRIPTION_API_BASE: "https://stt.example.test/v1",
          TNT_TRANSCRIPTION_API_KEY: "byo-secret",
        },
        fetchFn,
        modelDownloaded: () => false,
      },
      wav,
    );
    expect(result.text).toBe("hello");
    expect(seenUrl).toBe("https://stt.example.test/v1/audio/transcriptions");
    expect(seenHeaders?.Authorization).toBe("Bearer byo-secret");
  });

  it("rejects oversize recordings with a clear error", async () => {
    const result = await transcribeWav(
      { env: {}, modelDownloaded: () => false, maxBytes: 3 },
      wav,
    );
    expect(result.error).toContain("too large");
  });

  it("times out a hung local transcription instead of hanging forever", async () => {
    const result = await transcribeWav(
      {
        env: {},
        modelDownloaded: () => true,
        localTranscribe: () => new Promise(() => {}),
        timeoutMs: 20,
      },
      wav,
    );
    expect(result.error).toContain("timed out");
  });

  it("surfaces a local transcription failure instead of falling back to the cloud", async () => {
    const fetchFn = vi.fn(async () =>
      Response.json({ text: "cloud" }),
    ) as unknown as typeof fetch;
    const result = await transcribeWav(
      {
        env: {},
        fetchFn,
        modelDownloaded: () => true,
        localTranscribe: async () => {
          throw new Error("model load failed");
        },
      },
      wav,
    );
    expect(result.error).toContain("Local transcription failed");
    expect(fetchFn).not.toHaveBeenCalled();
  });

  it("passes an abort signal (timeout) to the BYO transcription endpoint", async () => {
    let seenSignal: AbortSignal | undefined;
    const fetchFn = vi.fn(async (_url: string, init: RequestInit) => {
      seenSignal = init.signal as AbortSignal;
      return Response.json({ text: "hello" });
    }) as unknown as typeof fetch;
    const result = await transcribeWav(
      {
        env: { TNT_TRANSCRIPTION_API_BASE: "https://example.test/v1" },
        fetchFn,
      },
      wav,
    );
    expect(result.text).toBe("hello");
    expect(seenSignal).toBeInstanceOf(AbortSignal);
  });
});
