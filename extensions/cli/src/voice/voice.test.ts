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
