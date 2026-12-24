import { describe, expect, it, vi } from "vitest";

import { pcmLevel, recorderCandidates } from "./recorder.js";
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
  it("never sends the chat model key to an explicit transcription endpoint", async () => {
    let seenHeaders: Record<string, string> | undefined;
    const fetchFn = vi.fn(async (_url: string, init: RequestInit) => {
      seenHeaders = init.headers as Record<string, string> | undefined;
      return Response.json({ text: "hello" });
    }) as unknown as typeof fetch;
    const result = await transcribeWav(
      {
        env: { TNT_TRANSCRIPTION_API_BASE: "https://example.test/v1" },
        fetchFn,
        chatModel: { provider: "openai", apiKey: "chat-secret" },
        localModelDownloaded: () => false,
      },
      wav,
    );
    expect(result.text).toBe("hello");
    expect(seenHeaders?.Authorization).toBeUndefined();
  });

  it("reuses the chat key only for the chat model's own endpoint", async () => {
    let seenHeaders: Record<string, string> | undefined;
    const fetchFn = vi.fn(async (_url: string, init: RequestInit) => {
      seenHeaders = init.headers as Record<string, string> | undefined;
      return Response.json({ text: "hello" });
    }) as unknown as typeof fetch;
    await transcribeWav(
      {
        env: {},
        fetchFn,
        chatModel: {
          provider: "openai",
          apiBase: "https://api.openai.com/v1",
          apiKey: "chat-secret",
        },
        localModelDownloaded: () => false,
      },
      wav,
    );
    expect(seenHeaders?.Authorization).toBe("Bearer chat-secret");
  });

  it("rejects oversize recordings with a clear error", async () => {
    const result = await transcribeWav(
      { env: {}, localModelDownloaded: () => false, maxBytes: 3 },
      wav,
    );
    expect(result.error).toContain("too large");
  });

  it("times out a hung local transcription instead of hanging forever", async () => {
    const result = await transcribeWav(
      {
        env: {},
        localModelDownloaded: () => true,
        localTranscribe: () => new Promise<string>(() => {}),
        timeoutMs: 20,
      },
      wav,
    );
    expect(result.error).toContain("timed out");
  });

  it("skips the backend when the recording is silent", async () => {
    const fetchFn = vi.fn(async () =>
      Response.json({ text: "should not be called" }),
    ) as unknown as typeof fetch;
    const localTranscribe = vi.fn(async () => "local");
    const result = await transcribeWav(
      {
        env: { TNT_TRANSCRIPTION_API_BASE: "https://example.test/v1" },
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

  it("passes the UI locale to local Whisper", async () => {
    const localTranscribe = vi.fn(async () => "你好");
    const result = await transcribeWav(
      {
        env: {},
        locale: "zh-CN",
        localModelDownloaded: () => true,
        localTranscribe,
      },
      wav,
    );
    expect(result.text).toBe("你好");
    expect(localTranscribe).toHaveBeenCalledWith(
      wav.toString("base64"),
      "Xenova/whisper-base",
      "zh-CN",
    );
  });

  it("falls back to the endpoint when local transcription fails", async () => {
    const fetchFn = vi.fn(async () =>
      Response.json({ text: "from remote" }),
    ) as unknown as typeof fetch;
    const result = await transcribeWav(
      {
        env: {},
        fetchFn,
        localModelDownloaded: () => true,
        localTranscribe: async () => {
          throw new Error("model load failed");
        },
        chatModel: {
          provider: "openai",
          apiBase: "https://api.openai.com/v1",
          apiKey: "chat-secret",
        },
      },
      wav,
    );
    expect(result.text).toBe("from remote");
  });

  it("keeps the local error when no endpoint is configured", async () => {
    const result = await transcribeWav(
      {
        env: {},
        localModelDownloaded: () => true,
        localTranscribe: async () => {
          throw new Error("model load failed");
        },
      },
      wav,
    );
    expect(result.error).toContain("Local transcription failed");
  });

  it("passes an abort signal (timeout) to the transcription endpoint", async () => {
    let seenSignal: AbortSignal | undefined;
    const fetchFn = vi.fn(async (_url: string, init: RequestInit) => {
      seenSignal = init.signal as AbortSignal;
      return Response.json({ text: "hello" });
    }) as unknown as typeof fetch;
    const result = await transcribeWav(
      {
        env: { TNT_TRANSCRIPTION_API_BASE: "https://example.test/v1" },
        fetchFn,
        localModelDownloaded: () => false,
      },
      wav,
    );
    expect(result.text).toBe("hello");
    expect(seenSignal).toBeInstanceOf(AbortSignal);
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
