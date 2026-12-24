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
  locale?: string;
  localTranscribe?: (
    wavBase64: string,
    model: string,
    locale?: string,
  ) => Promise<string>;
  localModelDownloaded?: (model: string) => boolean;
  /** Injectable for tests. */
  voiceIsSilent?: (wav: Buffer) => Promise<boolean>;
  timeoutMs?: number;
  maxBytes?: number;
}

/** Whisper-compatible endpoints cap uploads around 25 MB. */
export const MAX_TRANSCRIPTION_BYTES = 25 * 1024 * 1024;
export const TRANSCRIPTION_TIMEOUT_MS = 60_000;

const DEFAULT_LOCAL_MODEL = "Xenova/whisper-base";
// Mirrors the GUI host's set (composerSideCalls) so the same model
// config transcribes in both surfaces.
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
  "llama.cpp",
  "vllm",
  "sglang",
]);

export const VOICE_NOT_CONFIGURED =
  "Voice transcription is not configured. Set TNT_TRANSCRIPTION_API_BASE/TNT_TRANSCRIPTION_API_KEY, TNT_VOICE_LOCAL_MODEL for on-device Whisper, or use an OpenAI-compatible chat model.";

async function defaultLocalTranscribe(
  wavBase64: string,
  model: string,
  locale?: string,
): Promise<string> {
  const voice = await import("core/util/voice.js");
  const result = await voice.transcribeAudio({
    wavBase64,
    sampleRate: 16000,
    model,
    locale,
  });
  return result.text;
}

async function defaultVoiceIsSilent(wav: Buffer): Promise<boolean> {
  try {
    const voice = await import("core/util/voice.js");
    const stats = voice.wavSpeechStats(wav.toString("base64"));
    // Undecodable audio is not our call to drop; let the backend report it.
    return stats ? voice.isLikelySilent(stats) : false;
  } catch {
    return false;
  }
}

async function defaultLocalDownloaded(model: string): Promise<boolean> {
  try {
    const voice = await import("core/util/voice.js");
    return voice.listVoiceModels().some((m) => m.id === model && m.downloaded);
  } catch {
    return false;
  }
}

async function resolveLocalModel(
  deps: VoiceTranscribeDeps,
  env: NodeJS.ProcessEnv,
): Promise<string | undefined> {
  const explicit = env.TNT_VOICE_LOCAL_MODEL;
  const downloaded = deps.localModelDownloaded
    ? deps.localModelDownloaded(DEFAULT_LOCAL_MODEL)
    : await defaultLocalDownloaded(DEFAULT_LOCAL_MODEL);
  return explicit || (downloaded ? DEFAULT_LOCAL_MODEL : undefined);
}

function withTimeout<T>(
  promise: Promise<T>,
  timeoutMs: number,
  message: string,
): Promise<T> {
  return Promise.race([
    promise,
    new Promise<never>((_, reject) =>
      setTimeout(() => reject(new Error(message)), timeoutMs),
    ),
  ]);
}

async function transcribeLocally(
  deps: VoiceTranscribeDeps,
  wavBase64: string,
  model: string,
  locale: string | undefined,
  timeoutMs: number,
): Promise<{ text?: string; error?: string }> {
  try {
    const run = deps.localTranscribe ?? defaultLocalTranscribe;
    return {
      text: await withTimeout(
        run(wavBase64, model, locale),
        timeoutMs,
        `Local transcription timed out after ${timeoutMs}ms`,
      ),
    };
  } catch (e) {
    return {
      error: `Local transcription failed: ${e instanceof Error ? e.message : String(e)}`,
    };
  }
}

function resolveApiBase(
  deps: VoiceTranscribeDeps,
  env: NodeJS.ProcessEnv,
  provider: string | undefined,
): string | undefined {
  const apiBase = (
    env.TNT_TRANSCRIPTION_API_BASE ||
    (provider && OPENAI_COMPATIBLE.has(provider)
      ? deps.chatModel?.apiBase
      : undefined) ||
    (provider === "openai" && deps.chatModel?.apiKey
      ? "https://api.openai.com/v1"
      : undefined) ||
    (provider === "groq" && deps.chatModel?.apiKey
      ? "https://api.groq.com/openai/v1"
      : undefined)
  )?.replace(/\/$/, "");
  return apiBase;
}

// The chat model's key may only be reused when the endpoint is the
// chat model's own. An explicit transcription base is a different
// origin: sending the chat credential there would leak it to a
// third-party/local endpoint the user never gave that key to.
function resolveApiKey(
  deps: VoiceTranscribeDeps,
  env: NodeJS.ProcessEnv,
): string | undefined {
  return (
    env.TNT_TRANSCRIPTION_API_KEY ||
    (env.TNT_TRANSCRIPTION_API_BASE ? undefined : deps.chatModel?.apiKey)
  );
}

function resolveTranscriptionModel(
  env: NodeJS.ProcessEnv,
  provider: string | undefined,
): string {
  return (
    env.TNT_TRANSCRIPTION_MODEL ||
    (provider === "groq" && !env.TNT_TRANSCRIPTION_API_BASE
      ? "whisper-large-v3-turbo"
      : "whisper-1")
  );
}

function buildTranscriptionForm(
  wav: Buffer,
  env: NodeJS.ProcessEnv,
  provider: string | undefined,
): FormData {
  const form = new FormData();
  form.append(
    "file",
    new Blob([new Uint8Array(wav)], { type: "audio/wav" }),
    "voice.wav",
  );
  form.append("model", resolveTranscriptionModel(env, provider));
  form.append("response_format", "json");
  return form;
}

async function transcribeRemote(
  deps: VoiceTranscribeDeps,
  wav: Buffer,
  env: NodeJS.ProcessEnv,
  provider: string | undefined,
  timeoutMs: number,
): Promise<{ text?: string; error?: string }> {
  const apiBase = resolveApiBase(deps, env, provider);
  const apiKey = resolveApiKey(deps, env);
  if (!apiBase) {
    return { error: VOICE_NOT_CONFIGURED };
  }
  const fetchFn = deps.fetchFn ?? fetch;
  const form = buildTranscriptionForm(wav, env, provider);
  try {
    const response = await fetchFn(`${apiBase}/audio/transcriptions`, {
      method: "POST",
      headers: apiKey ? { Authorization: `Bearer ${apiKey}` } : undefined,
      body: form,
      signal: AbortSignal.timeout(timeoutMs),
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

export async function transcribeWav(
  deps: VoiceTranscribeDeps,
  wav: Buffer,
): Promise<{ text?: string; error?: string }> {
  if (wav.length === 0) {
    return { text: "" };
  }
  const maxBytes = deps.maxBytes ?? MAX_TRANSCRIPTION_BYTES;
  if (wav.length > maxBytes) {
    return {
      error: `Recording is too large to transcribe (limit ${Math.round(maxBytes / (1024 * 1024))} MB). Record a shorter segment.`,
    };
  }
  const timeoutMs = deps.timeoutMs ?? TRANSCRIPTION_TIMEOUT_MS;
  const env = deps.env ?? process.env;
  const silenceCheck = deps.voiceIsSilent ?? defaultVoiceIsSilent;
  if (await silenceCheck(wav)) {
    return { text: "" };
  }
  const wavBase64 = wav.toString("base64");
  const provider = deps.chatModel?.provider?.toLowerCase();

  if (!env.TNT_TRANSCRIPTION_API_BASE) {
    const model = await resolveLocalModel(deps, env);
    if (model) {
      const local = await transcribeLocally(
        deps,
        wavBase64,
        model,
        deps.locale,
        timeoutMs,
      );
      if (!local.error) {
        return local;
      }
      // Local runtime trouble should not lose the recording when a
      // Whisper-compatible endpoint is already configured.
      const remote = await transcribeRemote(
        deps,
        wav,
        env,
        provider,
        timeoutMs,
      );
      return remote.error ? local : remote;
    }
  }

  return transcribeRemote(deps, wav, env, provider, timeoutMs);
}
