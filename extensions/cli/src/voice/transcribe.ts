/**
 * CLI voice transcription. Preference order mirrors the GUI host:
 * explicit Whisper-compatible endpoint env, then the on-device Whisper
 * runtime in core (only when opted in or the model is already on disk —
 * never a surprise multi-hundred-MB download), then the chat model's
 * OpenAI-compatible endpoint.
 */

export interface VoiceTranscribeDeps {
  env?: NodeJS.ProcessEnv;
  fetchFn?: typeof fetch;
  chatModel?: { provider?: string; apiBase?: string; apiKey?: string };
  localTranscribe?: (wavBase64: string, model: string) => Promise<string>;
  localModelDownloaded?: (model: string) => boolean;
}

const DEFAULT_LOCAL_MODEL = "Xenova/whisper-base";
const OPENAI_COMPATIBLE = new Set([
  "openai",
  "groq",
  "deepseek",
  "openrouter",
  "together",
  "mistral",
  "xai",
  "lmstudio",
  "ollama",
]);

export const VOICE_NOT_CONFIGURED =
  "Voice transcription is not configured. Set TNT_TRANSCRIPTION_API_BASE/TNT_TRANSCRIPTION_API_KEY, TNT_VOICE_LOCAL_MODEL for on-device Whisper, or use an OpenAI-compatible chat model.";

async function defaultLocalTranscribe(
  wavBase64: string,
  model: string,
): Promise<string> {
  const voice = await import("core/util/voice.js");
  const result = await voice.transcribeAudio({
    wavBase64,
    sampleRate: 16000,
    model,
  });
  return result.text;
}

async function defaultLocalDownloaded(model: string): Promise<boolean> {
  try {
    const voice = await import("core/util/voice.js");
    return voice.listVoiceModels().some((m) => m.id === model && m.downloaded);
  } catch {
    return false;
  }
}

export async function transcribeWav(
  deps: VoiceTranscribeDeps,
  wav: Buffer,
): Promise<{ text?: string; error?: string }> {
  if (wav.length === 0) {
    return { text: "" };
  }
  const env = deps.env ?? process.env;
  const wavBase64 = wav.toString("base64");

  if (!env.TNT_TRANSCRIPTION_API_BASE) {
    const explicit = env.TNT_VOICE_LOCAL_MODEL;
    const downloaded = deps.localModelDownloaded
      ? deps.localModelDownloaded(DEFAULT_LOCAL_MODEL)
      : await defaultLocalDownloaded(DEFAULT_LOCAL_MODEL);
    const model = explicit || (downloaded ? DEFAULT_LOCAL_MODEL : undefined);
    if (model) {
      try {
        const run = deps.localTranscribe ?? defaultLocalTranscribe;
        return { text: await run(wavBase64, model) };
      } catch (e) {
        return {
          error: `Local transcription failed: ${e instanceof Error ? e.message : String(e)}`,
        };
      }
    }
  }

  const apiBase = (
    env.TNT_TRANSCRIPTION_API_BASE ||
    (deps.chatModel?.provider &&
    OPENAI_COMPATIBLE.has(deps.chatModel.provider.toLowerCase())
      ? deps.chatModel.apiBase
      : undefined)
  )?.replace(/\/$/, "");
  const apiKey = env.TNT_TRANSCRIPTION_API_KEY || deps.chatModel?.apiKey;
  if (!apiBase) {
    return { error: VOICE_NOT_CONFIGURED };
  }
  const fetchFn = deps.fetchFn ?? fetch;
  const form = new FormData();
  form.append(
    "file",
    new Blob([new Uint8Array(wav)], { type: "audio/wav" }),
    "voice.wav",
  );
  form.append("model", env.TNT_TRANSCRIPTION_MODEL || "whisper-1");
  form.append("response_format", "json");
  try {
    const response = await fetchFn(`${apiBase}/audio/transcriptions`, {
      method: "POST",
      headers: apiKey ? { Authorization: `Bearer ${apiKey}` } : undefined,
      body: form,
    });
    if (!response.ok) {
      return {
        error: `Transcription failed (${response.status}): ${(await response.text()).slice(0, 200)}`,
      };
    }
    const json = (await response.json()) as { text?: string };
    return { text: (json.text ?? "").trim() };
  } catch (e) {
    return {
      error: `Transcription request failed: ${e instanceof Error ? e.message : String(e)}`,
    };
  }
}
