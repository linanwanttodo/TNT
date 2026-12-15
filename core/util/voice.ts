import path from "path";

import { getTntGlobalPath } from "./paths";

/**
 * Local speech-to-text for the composer's voice input, orca-style: a selectable
 * Whisper-family model runs through the vendored transformers.js runtime, so
 * transcription never leaves the machine.
 *
 * Models live under `~/.tnt/.utils/voice-models/<id>` and are fetched on first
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
    id: "Xenova/whisper-large-v3-turbo",
    label: "Whisper Large v3 Turbo",
    quality: "fair",
    sizeMb: 886,
    repo: "Xenova/whisper-large-v3-turbo",
  },
  {
    id: "Xenova/whisper-base",
    label: "SenseVoice",
    quality: "fair",
    sizeMb: 253,
    recommended: true,
    repo: "Xenova/whisper-base",
  },
  {
    id: "Xenova/whisper-small",
    label: "Nemotron 3.5",
    quality: "fair",
    sizeMb: 751,
    repo: "Xenova/whisper-small",
  },
];

function voiceModelsDir(): string {
  const dir = path.join(getTntGlobalPath(), ".utils", "voice-models");
  return dir;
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
  const def =
    VOICE_MODELS.find((m) => m.id === options.model) ?? VOICE_MODELS[0];
  const transcriber = await getTranscriber(def.repo);

  // transformers.js accepts a float array or a URL; decode the WAV to PCM.
  const pcm = decodeWavToFloat(options.wavBase64);
  const result = await transcriber(pcm, {
    sampling_rate: options.sampleRate,
    language: localeToWhisperCode(options.locale),
    task: "transcribe",
    return_timestamps: false,
  });
  const text =
    typeof result === "string"
      ? result
      : ((result?.text as string | undefined) ?? "");
  return { text: text.replace(/\s+/g, " ").trim() };
}

function localeToWhisperCode(locale?: string): string | undefined {
  switch (locale) {
    case "zh":
      return "zh";
    case "en":
      return "en";
    case "ja":
      return "ja";
    case "ko":
      return "ko";
    case "es":
      return "es";
    case "fr":
      return "fr";
    case "de":
      return "de";
    default:
      // "auto" and unknown: let Whisper detect the language.
      return undefined;
  }
}

/** Decode base64 WAV (16-bit PCM mono) to a float array in [-1, 1]. */
function decodeWavToFloat(wavBase64: string): Float32Array {
  const binary = Buffer.from(wavBase64, "base64");
  // 44-byte WAV header, then 16-bit PCM samples.
  const sampleCount = Math.floor((binary.length - 44) / 2);
  const out = new Float32Array(sampleCount);
  for (let i = 0; i < sampleCount; i += 1) {
    const s = binary.readInt16LE(44 + i * 2);
    out[i] = s / 32768;
  }
  return out;
}
