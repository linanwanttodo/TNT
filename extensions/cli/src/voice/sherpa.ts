import path from "node:path";

import { decodeWav } from "core/util/voice.js";

import {
  isModelDownloaded,
  LOCAL_VOICE_MODELS,
  modelDir,
  type LocalVoiceModel,
} from "./catalog.js";

/**
 * Local speech-to-text through sherpa-onnx. The native addon and the
 * selected model are only loaded on the first transcription, so a CLI
 * session that never uses voice pays nothing.
 */

function primaryLanguage(locale: string | undefined): string | undefined {
  return locale?.split(/[-_]/)[0]?.toLowerCase();
}

function pickLanguage(
  model: LocalVoiceModel,
  locale: string | undefined,
): string {
  const primary = primaryLanguage(locale);
  if (model.engine === "sensevoice") {
    return primary && model.languages.includes(primary) ? primary : "auto";
  }
  // sherpa's Whisper decoder rejects "auto"; it needs a concrete language.
  return primary && model.languages.includes(primary) ? primary : "en";
}

type Recognizer = {
  createStream(): {
    acceptWaveform(input: { sampleRate: number; samples: Float32Array }): void;
  };
  decode(stream: unknown): void;
  getResult(stream: unknown): { text?: string };
};

const recognizers = new Map<string, Recognizer>();

async function loadSherpa(): Promise<any> {
  try {
    const loaded = await import("sherpa-onnx-node" as string);
    return loaded?.OfflineRecognizer ? loaded : (loaded?.default ?? loaded);
  } catch {
    const message =
      "Local voice transcription needs the sherpa-onnx-node package. Run npm install in the TNT CLI install directory.";
    throw new Error(message);
  }
}

async function getRecognizer(
  model: LocalVoiceModel,
  language: string,
): Promise<Recognizer> {
  const key = `${model.id}:${language}`;
  const cached = recognizers.get(key);
  if (cached) {
    return cached;
  }
  const sherpa = await loadSherpa();
  const dir = modelDir(model.id);
  const tokens = path.join(
    dir,
    model.files.find((f) => f.name.endsWith("tokens.txt"))?.name ??
      "tokens.txt",
  );
  const file = (suffix: string) =>
    path.join(
      dir,
      model.files.find((f) => f.name.endsWith(suffix))?.name ?? suffix,
    );
  const modelConfig =
    model.engine === "sensevoice"
      ? {
          senseVoice: {
            model: file(".onnx"),
            language,
            useInverseTextNormalization: 1,
          },
          tokens,
          numThreads: 1,
          provider: "cpu",
          debug: 0,
        }
      : {
          whisper: {
            encoder: file("encoder.int8.onnx"),
            decoder: file("decoder.int8.onnx"),
            language,
            task: "transcribe",
          },
          tokens,
          numThreads: 1,
          provider: "cpu",
          debug: 0,
        };
  const recognizer = new sherpa.OfflineRecognizer({
    featConfig: { sampleRate: 16000, featureDim: 80 },
    modelConfig,
  }) as Recognizer;
  recognizers.set(key, recognizer);
  return recognizer;
}

export async function transcribeLocal(
  wav: Buffer,
  options: { modelId: string; locale?: string },
): Promise<{ text?: string; error?: string }> {
  const model = LOCAL_VOICE_MODELS.find((m) => m.id === options.modelId);
  if (!model) {
    return {
      error: `Unknown local voice model: ${options.modelId}. Available: ${LOCAL_VOICE_MODELS.map((m) => m.id).join(", ")}`,
    };
  }
  if (!isModelDownloaded(model.id)) {
    return {
      error: `Local voice model ${model.id} (${model.sizeMb} MB) is not downloaded. Run: tnt voice download ${model.id}`,
    };
  }
  const decoded = decodeWav(wav.toString("base64"));
  if (!decoded) {
    return { error: "Could not decode the recorded audio." };
  }
  try {
    const language = pickLanguage(model, options.locale);
    const recognizer = await getRecognizer(model, language);
    const stream = recognizer.createStream();
    stream.acceptWaveform({
      sampleRate: decoded.sampleRate,
      samples: decoded.samples,
    });
    recognizer.decode(stream);
    const text = (recognizer.getResult(stream).text ?? "").trim();
    return { text };
  } catch (e) {
    return {
      error: `Local transcription failed: ${e instanceof Error ? e.message : String(e)}`,
    };
  }
}

export function resetRecognizerCache(): void {
  recognizers.clear();
}
