import fs from "node:fs";
import path from "node:path";

import { storageVoiceModelsDir } from "core/storage/layout.js";
import { getTntGlobalPath } from "core/util/paths.js";

export type LocalVoiceEngine = "sensevoice" | "whisper";

export interface VoiceModelFile {
  name: string;
  url: string;
  bytes: number;
}

export interface LocalVoiceModel {
  id: string;
  label: string;
  engine: LocalVoiceEngine;
  languages: string[];
  /** Approximate download size, shown before anything is downloaded. */
  sizeMb: number;
  recommended?: boolean;
  files: VoiceModelFile[];
}

const HF = "https://huggingface.co/csukuangfj";

export const LOCAL_VOICE_MODELS: LocalVoiceModel[] = [
  {
    id: "sensevoice-small-int8",
    label: "SenseVoice Small int8 (zh/en/ja/ko/yue, punctuation)",
    engine: "sensevoice",
    languages: ["zh", "en", "ja", "ko", "yue"],
    sizeMb: 239,
    recommended: true,
    files: [
      {
        name: "model.int8.onnx",
        url: `${HF}/sherpa-onnx-sense-voice-zh-en-ja-ko-yue-2024-07-17/resolve/main/model.int8.onnx`,
        bytes: 239_233_841,
      },
      {
        name: "tokens.txt",
        url: `${HF}/sherpa-onnx-sense-voice-zh-en-ja-ko-yue-2024-07-17/resolve/main/tokens.txt`,
        bytes: 315_894,
      },
    ],
  },
  {
    id: "whisper-base-int8",
    label: "Whisper Base int8 (multilingual, lighter)",
    engine: "whisper",
    languages: ["zh", "en"],
    sizeMb: 161,
    files: [
      {
        name: "base-encoder.int8.onnx",
        url: `${HF}/sherpa-onnx-whisper-base/resolve/main/base-encoder.int8.onnx`,
        bytes: 29_120_534,
      },
      {
        name: "base-decoder.int8.onnx",
        url: `${HF}/sherpa-onnx-whisper-base/resolve/main/base-decoder.int8.onnx`,
        bytes: 130_672_026,
      },
      {
        name: "base-tokens.txt",
        url: `${HF}/sherpa-onnx-whisper-base/resolve/main/base-tokens.txt`,
        bytes: 816_730,
      },
    ],
  },
  {
    id: "whisper-tiny-int8",
    label: "Whisper Tiny int8 (multilingual, smallest)",
    engine: "whisper",
    languages: ["zh", "en"],
    sizeMb: 104,
    files: [
      {
        name: "tiny-encoder.int8.onnx",
        url: `${HF}/sherpa-onnx-whisper-tiny/resolve/main/tiny-encoder.int8.onnx`,
        bytes: 12_937_772,
      },
      {
        name: "tiny-decoder.int8.onnx",
        url: `${HF}/sherpa-onnx-whisper-tiny/resolve/main/tiny-decoder.int8.onnx`,
        bytes: 89_855_401,
      },
      {
        name: "tiny-tokens.txt",
        url: `${HF}/sherpa-onnx-whisper-tiny/resolve/main/tiny-tokens.txt`,
        bytes: 816_730,
      },
    ],
  },
];

export const DEFAULT_VOICE_MODEL = "sensevoice-small-int8";

export function voiceModelsDir(): string {
  return storageVoiceModelsDir(getTntGlobalPath(), { forRead: true });
}

export function modelDir(id: string): string {
  return path.join(voiceModelsDir(), id);
}

export function isModelDownloaded(id: string): boolean {
  const model = LOCAL_VOICE_MODELS.find((m) => m.id === id);
  if (!model) {
    return false;
  }
  return model.files.every((file) =>
    fs.existsSync(path.join(modelDir(id), file.name)),
  );
}

function selectionPath(): string {
  return path.join(voiceModelsDir(), "selected.json");
}

export function getSelectedModelId(
  env: NodeJS.ProcessEnv = process.env,
): string {
  const fromEnv = env.TNT_VOICE_MODEL?.trim();
  if (fromEnv) {
    return fromEnv;
  }
  try {
    const parsed = JSON.parse(fs.readFileSync(selectionPath(), "utf8")) as {
      model?: string;
    };
    if (parsed.model && isModelDownloaded(parsed.model)) {
      return parsed.model;
    }
  } catch {
    // No selection yet.
  }
  for (const model of LOCAL_VOICE_MODELS) {
    if (isModelDownloaded(model.id)) {
      return model.id;
    }
  }
  return DEFAULT_VOICE_MODEL;
}

export function setSelectedModelId(id: string): void {
  if (!LOCAL_VOICE_MODELS.some((m) => m.id === id)) {
    const message = `Unknown voice model: ${id}`;
    throw new Error(message);
  }
  if (!isModelDownloaded(id)) {
    const message = `Voice model ${id} is not downloaded. Run: tnt voice download ${id}`;
    throw new Error(message);
  }
  fs.mkdirSync(voiceModelsDir(), { recursive: true });
  fs.writeFileSync(selectionPath(), JSON.stringify({ model: id }, null, 2));
}

export interface DownloadProgress {
  file: string;
  receivedBytes: number;
  totalBytes: number;
}

export async function downloadVoiceModel(
  id: string,
  options: {
    fetchFn?: typeof fetch;
    onProgress?: (progress: DownloadProgress) => void;
  } = {},
): Promise<void> {
  const model = LOCAL_VOICE_MODELS.find((m) => m.id === id);
  if (!model) {
    const message = `Unknown voice model: ${id}. Available: ${LOCAL_VOICE_MODELS.map((m) => m.id).join(", ")}`;
    throw new Error(message);
  }
  const dir = modelDir(id);
  fs.mkdirSync(dir, { recursive: true });
  const fetchFn = options.fetchFn ?? fetch;
  for (const file of model.files) {
    const target = path.join(dir, file.name);
    if (fs.existsSync(target)) {
      continue;
    }
    const part = `${target}.part`;
    const response = await fetchFn(file.url);
    if (!response.ok || !response.body) {
      const message = `Failed to download ${file.name} (${response.status}). Check your network and retry.`;
      throw new Error(message);
    }
    const out = fs.createWriteStream(part);
    let received = 0;
    const reader = response.body.getReader();
    try {
      for (;;) {
        const { done, value } = await reader.read();
        if (done) {
          break;
        }
        received += value.byteLength;
        options.onProgress?.({
          file: file.name,
          receivedBytes: received,
          totalBytes: file.bytes,
        });
        if (!out.write(value)) {
          await new Promise<void>((resolve) => out.once("drain", resolve));
        }
      }
    } finally {
      out.end();
      await new Promise<void>((resolve) => out.once("close", resolve));
    }
    if (received !== file.bytes) {
      fs.rmSync(part, { force: true });
      const message = `Downloaded ${file.name} has ${received} bytes, expected ${file.bytes}. Retry.`;
      throw new Error(message);
    }
    fs.renameSync(part, target);
  }
  setSelectedModelId(id);
}

export function deleteVoiceModel(id: string): boolean {
  // The id is user input on a recursive delete, so it must name a catalogued
  // model; anything else (including `../../x`) is refused. Containment is
  // checked again on the resolved path in case the models directory is a
  // symlink or the id carried a separator.
  if (!LOCAL_VOICE_MODELS.some((model) => model.id === id)) {
    return false;
  }
  const dir = modelDir(id);
  if (!fs.existsSync(dir)) {
    return false;
  }
  let resolved: string;
  try {
    resolved = fs.realpathSync(dir);
    if (resolved !== path.join(fs.realpathSync(voiceModelsDir()), id)) {
      return false;
    }
  } catch {
    return false;
  }
  fs.rmSync(resolved, { recursive: true, force: true });
  return true;
}
