import path from "path";

import { storageVoiceModelsDir } from "../storage/layout.js";
import { getTntGlobalPath } from "./paths";

/**
 * Local speech-to-text for the composer's voice input, orca-style: a selectable
 * Whisper-family model runs through the vendored transformers.js runtime, so
 * transcription never leaves the machine.
 *
 * Models live under `~/.tnt/models/voice/<id>` and are fetched on first
 * use, mirroring how the embeddings provider loads its local model.
 */

export interface VoiceModelView {
  id: string;
  label: string;
  quality: "poor" | "fair" | "good" | "excellent";
  sizeMb: number;
  recommended?: boolean;
  /** Whether the model files are already on disk. */
  downloaded: boolean;
}

interface VoiceModelDef {
  id: string;
  label: string;
  quality: "poor" | "fair" | "good" | "excellent";
  sizeMb: number;
  recommended?: boolean;
  /** HuggingFace repo backing the model. */
  repo: string;
}

const VOICE_MODELS: VoiceModelDef[] = [
  {
    id: "Xenova/whisper-tiny",
    label: "Whisper Tiny",
    quality: "poor",
    sizeMb: 46,
    repo: "Xenova/whisper-tiny",
  },
  {
    id: "Xenova/whisper-base",
    label: "Whisper Base",
    quality: "fair",
    sizeMb: 253,
    recommended: true,
    repo: "Xenova/whisper-base",
  },
  {
    id: "Xenova/whisper-small",
    label: "Whisper Small",
    quality: "good",
    sizeMb: 751,
    repo: "Xenova/whisper-small",
  },
  {
    id: "Xenova/whisper-large-v3-turbo",
    label: "Whisper Large v3 Turbo",
    quality: "excellent",
    sizeMb: 886,
    repo: "Xenova/whisper-large-v3-turbo",
  },
];

function voiceModelsDir(): string {
  return storageVoiceModelsDir(getTntGlobalPath(), { forRead: true });
}

export function listVoiceModels(): VoiceModelView[] {
  const fs = require("fs") as typeof import("fs");
  const root = voiceModelsDir();
  return VOICE_MODELS.map((model) => ({
    id: model.id,
    label: model.label,
    quality: model.quality,
    sizeMb: model.sizeMb,
    recommended: model.recommended,
    downloaded: fs.existsSync(path.join(root, model.id)),
  }));
}

let transcriberPromise: Promise<any> | null = null;
let transcriberModel: string | null = null;

/**
 * Load (and cache) the speech-recognition pipeline for one model. The first
 * call for a given model pays the download; later calls reuse the instance.
 */
async function getTranscriber(modelId: string): Promise<any> {
  if (transcriberPromise && transcriberModel === modelId) {
    return transcriberPromise;
  }
  transcriberModel = modelId;
  transcriberPromise = (async () => {
    // @ts-ignore
    // prettier-ignore
    const { env, pipeline } = await import("../vendor/modules/@xenova/transformers/src/transformers.js");
    env.allowLocalModels = true;
    env.allowRemoteModels = true;
    env.localModelPath = path.join(voiceModelsDir(), modelId);
    return pipeline("automatic-speech-recognition", modelId, {
      // The vendored transformers types predate the dtype option; the runtime
      // accepts it, so the object is cast rather than the types patched.
      ...({
        dtype: {
          encoder_model: "fp32",
          decoder_model_merged: "q4",
        },
      } as Record<string, unknown>),
    });
  })();
  return transcriberPromise;
}

/**
 * Transcribe one WAV recording. `wavBase64` is the raw WAV bytes the webview
 * captured; transformers.js decodes it and the Whisper pipeline returns text.
 */
export async function transcribeAudio(options: {
  wavBase64: string;
  sampleRate: number;
  model: string;
  locale?: string;
}): Promise<{ text: string }> {
  const decoded = decodeWav(options.wavBase64);
  const pcm = decoded?.samples ?? decodeLegacyWav(options.wavBase64);
  const rate = decoded?.sampleRate ?? options.sampleRate;
  if (isLikelySilent(speechStats(pcm, rate))) {
    // Whisper hallucinates sentences on silence; never run the model on it.
    return { text: "" };
  }
  const def =
    VOICE_MODELS.find((m) => m.id === options.model) ?? VOICE_MODELS[0];
  const transcriber = await getTranscriber(def.repo);

  const result = await transcriber(pcm, {
    sampling_rate: decoded?.sampleRate ?? options.sampleRate,
    language: localeToWhisperCode(options.locale),
    task: "transcribe",
    return_timestamps: false,
    // Recordings can run past Whisper's 30s window; without these the
    // tail is silently dropped from the transcript.
    chunk_length_s: 30,
    stride_length_s: 5,
  });
  const text =
    typeof result === "string"
      ? result
      : ((result?.text as string | undefined) ?? "");
  return { text: text.replace(/\s+/g, " ").trim() };
}

const SUPPORTED_LANGUAGES = new Set(["zh", "en", "ja", "ko", "es", "fr", "de"]);

function localeToWhisperCode(locale?: string): string | undefined {
  // Locales arrive as "zh-CN", "en-US", "auto", ...; Whisper wants the
  // primary subtag.
  const primary = locale?.split(/[-_]/)[0]?.toLowerCase();
  return primary && SUPPORTED_LANGUAGES.has(primary) ? primary : undefined;
}

export interface WavDecoded {
  samples: Float32Array;
  sampleRate: number;
}

/**
 * Decode a 16-bit PCM WAV from base64 by walking its RIFF chunks, so
 * encoders that add LIST/fact chunks before or after `data` still work.
 */
export function decodeWav(wavBase64: string): WavDecoded | null {
  const bytes = Buffer.from(wavBase64, "base64");
  if (
    bytes.length < 44 ||
    bytes.toString("ascii", 0, 4) !== "RIFF" ||
    bytes.toString("ascii", 8, 12) !== "WAVE"
  ) {
    return null;
  }
  let sampleRate = 0;
  let channels = 1;
  let bits = 16;
  let dataOffset = -1;
  let dataLength = 0;
  let offset = 12;
  while (offset + 8 <= bytes.length) {
    const id = bytes.toString("ascii", offset, offset + 4);
    const size = bytes.readUInt32LE(offset + 4);
    const body = offset + 8;
    if (id === "fmt " && body + 16 <= bytes.length) {
      channels = bytes.readUInt16LE(body + 2);
      sampleRate = bytes.readUInt32LE(body + 4);
      bits = bytes.readUInt16LE(body + 14);
    } else if (id === "data") {
      dataOffset = body;
      dataLength = Math.min(size, bytes.length - body);
      break;
    }
    if (size > bytes.length - body) {
      // A declared chunk longer than the file is a truncated recording;
      // walking past the end would read out of bounds on the next header.
      break;
    }
    const next = body + size + (size % 2);
    if (next <= offset) break;
    offset = next;
  }
  if (dataOffset < 0 || bits !== 16 || channels < 1) {
    return null;
  }
  const frameCount = Math.floor(dataLength / (2 * channels));
  const samples = new Float32Array(frameCount);
  for (let i = 0; i < frameCount; i += 1) {
    // Mix down to mono when an encoder ignored the channel request.
    let sum = 0;
    for (let c = 0; c < channels; c += 1) {
      sum += bytes.readInt16LE(dataOffset + (i * channels + c) * 2);
    }
    samples[i] = sum / (channels * 32768);
  }
  return { samples, sampleRate: sampleRate || 16000 };
}

/** Last-resort decode for headerless-ish WAVs the chunk parser rejects. */
function decodeLegacyWav(wavBase64: string): Float32Array {
  const binary = Buffer.from(wavBase64, "base64");
  const sampleCount = Math.max(0, Math.floor((binary.length - 44) / 2));
  const out = new Float32Array(sampleCount);
  for (let i = 0; i < sampleCount; i += 1) {
    out[i] = binary.readInt16LE(44 + i * 2) / 32768;
  }
  return out;
}

export interface SpeechStats {
  durationSeconds: number;
  rms: number;
}

export function speechStats(
  samples: Float32Array,
  sampleRate = 16000,
): SpeechStats {
  if (samples.length === 0) {
    return { durationSeconds: 0, rms: 0 };
  }
  let sum = 0;
  for (let i = 0; i < samples.length; i += 1) {
    sum += samples[i] * samples[i];
  }
  return {
    durationSeconds: samples.length / sampleRate,
    rms: Math.sqrt(sum / samples.length),
  };
}

export const SILENCE_RMS_THRESHOLD = 0.001;
export const SILENCE_MIN_DURATION_SECONDS = 0.2;

/**
 * A recording below the noise floor: sending it to Whisper or a cloud
 * endpoint wastes a request and tends to produce invented text.
 */
export function isLikelySilent(stats: SpeechStats): boolean {
  return (
    stats.durationSeconds < SILENCE_MIN_DURATION_SECONDS ||
    stats.rms < SILENCE_RMS_THRESHOLD
  );
}

export function wavSpeechStats(wavBase64: string): SpeechStats | null {
  const decoded = decodeWav(wavBase64);
  if (!decoded) {
    return null;
  }
  return speechStats(decoded.samples, decoded.sampleRate);
}
