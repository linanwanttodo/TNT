/**
 * CLI voice transcription. Local models are the default: the selected
 * sherpa-onnx model (SenseVoice for zh/en, or Whisper) runs on the
 * machine. A user-configured Whisper-compatible endpoint
 * (TNT_TRANSCRIPTION_API_BASE / TNT_TRANSCRIPTION_API_KEY) is used only
 * when explicitly set; the chat model's credentials are never reused.
 */
import {
  getSelectedModelId,
  isModelDownloaded,
  LOCAL_VOICE_MODELS,
} from "./catalog.js";
import { transcribeLocal } from "./sherpa.js";

export interface VoiceTranscribeDeps {
  env?: NodeJS.ProcessEnv;
  fetchFn?: typeof fetch;
  locale?: string;
  localTranscribe?: (
    wav: Buffer,
    options: { modelId: string; locale?: string },
  ) => Promise<{ text?: string; error?: string }>;
  modelDownloaded?: (modelId: string) => boolean;
  /** Injectable for tests. */
  voiceIsSilent?: (wav: Buffer) => Promise<boolean>;
  timeoutMs?: number;
  maxBytes?: number;
}

/** Whisper-compatible endpoints cap uploads around 25 MB. */
export const MAX_TRANSCRIPTION_BYTES = 25 * 1024 * 1024;
export const TRANSCRIPTION_TIMEOUT_MS = 60_000;

export function voiceLocalHint(): string {
  const recommended = LOCAL_VOICE_MODELS.find((m) => m.recommended);
  return `Local voice input is not set up. Download a model first: tnt voice download ${recommended?.id ?? "sensevoice-small-int8"} (${recommended?.sizeMb ?? 239} MB). Run \`tnt voice list\` for smaller options.`;
}

async function defaultLocalTranscribe(
  wav: Buffer,
  options: { modelId: string; locale?: string },
): Promise<{ text?: string; error?: string }> {
  return transcribeLocal(wav, options);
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

function withTimeout<T>(
  promise: Promise<T>,
  timeoutMs: number,
  message: string,
): Promise<T> {
  let timer: NodeJS.Timeout | undefined;
  const timeout = new Promise<never>((_, reject) => {
    timer = setTimeout(() => reject(new Error(message)), timeoutMs);
    timer.unref?.();
  });
  return Promise.race([promise, timeout]).finally(() => {
    if (timer) clearTimeout(timer);
  });
}

async function transcribeLocally(
  deps: VoiceTranscribeDeps,
  wav: Buffer,
  env: NodeJS.ProcessEnv,
  timeoutMs: number,
): Promise<{ text?: string; error?: string }> {
  const modelId = getSelectedModelId(env);
  const downloaded = deps.modelDownloaded ?? isModelDownloaded;
  if (!downloaded(modelId)) {
    return { error: voiceLocalHint() };
  }
  const run = deps.localTranscribe ?? defaultLocalTranscribe;
  try {
    return await withTimeout(
      run(wav, { modelId, locale: deps.locale ?? env.TNT_VOICE_LOCALE }),
      timeoutMs,
      `Local transcription timed out after ${timeoutMs}ms`,
    );
  } catch (e) {
    return {
      error: `Local transcription failed: ${e instanceof Error ? e.message : String(e)}`,
    };
  }
}

function buildTranscriptionForm(wav: Buffer, env: NodeJS.ProcessEnv): FormData {
  const form = new FormData();
  form.append(
    "file",
    new Blob([new Uint8Array(wav)], { type: "audio/wav" }),
    "voice.wav",
  );
  form.append(
    "model",
    env.TNT_TRANSCRIPTION_MODEL ||
      (/\bgroq\b/i.test(env.TNT_TRANSCRIPTION_API_BASE ?? "")
        ? "whisper-large-v3-turbo"
        : "whisper-1"),
  );
  form.append("response_format", "json");
  return form;
}

async function transcribeRemote(
  deps: VoiceTranscribeDeps,
  wav: Buffer,
  env: NodeJS.ProcessEnv,
  timeoutMs: number,
): Promise<{ text?: string; error?: string }> {
  const apiBase = env.TNT_TRANSCRIPTION_API_BASE?.trim().replace(/\/$/, "");
  if (!apiBase) {
    return { error: voiceLocalHint() };
  }
  const apiKey = env.TNT_TRANSCRIPTION_API_KEY;
  const fetchFn = deps.fetchFn ?? fetch;
  try {
    const response = await fetchFn(`${apiBase}/audio/transcriptions`, {
      method: "POST",
      headers: apiKey ? { Authorization: `Bearer ${apiKey}` } : undefined,
      body: buildTranscriptionForm(wav, env),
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
  // Explicit BYO endpoint wins; otherwise always transcribe locally.
  if (env.TNT_TRANSCRIPTION_API_BASE?.trim()) {
    return transcribeRemote(deps, wav, env, timeoutMs);
  }
  return transcribeLocally(deps, wav, env, timeoutMs);
}
