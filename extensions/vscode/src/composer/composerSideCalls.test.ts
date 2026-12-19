import { describe, expect, it, vi } from "vitest";

vi.mock("../engine/VsCodeEngineHost", () => ({
  llmApiFor: () => {
    throw new Error("not used in these tests");
  },
}));
vi.mock("core/util/voice", () => ({
  listVoiceModels: () => [],
  transcribeAudio: async () => ({ text: "" }),
}));
import {
  resolveTranscriptionEndpoint,
  transcribeSegment,
  TRANSCRIPTION_NOT_CONFIGURED,
  type ComposerSideCallDeps,
} from "./composerSideCalls";

function deps(partial: Partial<ComposerSideCallDeps>): ComposerSideCallDeps {
  return { selectedModelByRole: {}, env: {}, ...partial };
}

const wavBase64 = Buffer.from("fake-wav").toString("base64");

describe("transcribeSegment degradation", () => {
  it("errors clearly when nothing is configured", async () => {
    const result = await transcribeSegment(
      deps({ localModelDownloaded: () => false }),
      wavBase64,
      "audio/wav",
    );
    expect(result.error).toBe(TRANSCRIPTION_NOT_CONFIGURED);
  });

  it("uses the local model when already downloaded", async () => {
    const localTranscribe = vi.fn(async () => "你好世界");
    const result = await transcribeSegment(
      deps({ localModelDownloaded: () => true, localTranscribe }),
      wavBase64,
      "audio/wav",
    );
    expect(result.text).toBe("你好世界");
    expect(localTranscribe).toHaveBeenCalledWith(
      wavBase64,
      "Xenova/whisper-base",
    );
  });

  it("explicit env endpoint wins over local", async () => {
    const fetchFn = vi.fn(async () =>
      Response.json({ text: "hello" }),
    ) as unknown as typeof fetch;
    const result = await transcribeSegment(
      deps({
        env: {
          TNT_TRANSCRIPTION_API_BASE: "https://example.test/v1/",
          TNT_TRANSCRIPTION_API_KEY: "k",
        },
        fetchFn,
        localModelDownloaded: () => true,
        localTranscribe: async () => "local",
      }),
      wavBase64,
      "audio/wav",
    );
    expect(result.text).toBe("hello");
    expect(fetchFn).toHaveBeenCalledWith(
      "https://example.test/v1/audio/transcriptions",
      expect.objectContaining({ method: "POST" }),
    );
  });

  it("surfaces endpoint HTTP errors instead of swallowing them", async () => {
    const fetchFn = vi.fn(
      async () => new Response("nope", { status: 401 }),
    ) as unknown as typeof fetch;
    const result = await transcribeSegment(
      deps({
        env: { TNT_TRANSCRIPTION_API_BASE: "https://example.test/v1" },
        fetchFn,
      }),
      wavBase64,
      "audio/wav",
    );
    expect(result.error).toContain("401");
  });
});

describe("resolveTranscriptionEndpoint", () => {
  it("reuses an OpenAI-compatible chat model endpoint", () => {
    const endpoint = resolveTranscriptionEndpoint(
      deps({
        selectedModelByRole: {
          chat: {
            providerName: "deepseek",
            apiBase: "https://api.deepseek.com/v1/",
            apiKey: "k",
          } as never,
        },
      }),
    );
    expect(endpoint?.url).toBe(
      "https://api.deepseek.com/v1/audio/transcriptions",
    );
  });

  it("uses the Groq Whisper model even when the chat model has an apiBase", () => {
    const endpoint = resolveTranscriptionEndpoint(
      deps({
        selectedModelByRole: {
          chat: {
            providerName: "groq",
            apiBase: "https://api.groq.com/openai/v1",
            apiKey: "k",
          } as never,
        },
      }),
    );
    expect(endpoint?.url).toBe(
      "https://api.groq.com/openai/v1/audio/transcriptions",
    );
    expect(endpoint?.model).toBe("whisper-large-v3-turbo");
  });

  it("does not invent an endpoint for Anthropic models", () => {
    const endpoint = resolveTranscriptionEndpoint(
      deps({
        selectedModelByRole: {
          chat: { providerName: "anthropic", apiKey: "k" } as never,
        },
      }),
    );
    expect(endpoint).toBeUndefined();
  });
  it("rejects oversize audio before decoding or calling out", async () => {
    const fetchFn = vi.fn() as unknown as typeof fetch;
    const result = await transcribeSegment(
      deps({
        env: { TNT_TRANSCRIPTION_API_BASE: "https://example.test/v1" },
        fetchFn,
        maxTranscriptionBytes: 4,
      }),
      Buffer.from("much more than four bytes").toString("base64"),
      "audio/wav",
    );
    expect(result.error).toContain("too large");
    expect(fetchFn).not.toHaveBeenCalled();
  });

  it("times out a hung local transcription", async () => {
    const result = await transcribeSegment(
      deps({
        localModelDownloaded: () => true,
        localTranscribe: () => new Promise<string>(() => {}),
        transcriptionTimeoutMs: 20,
      }),
      wavBase64,
      "audio/wav",
    );
    expect(result.error).toContain("timed out");
  });
});
