/**
 * Composer voice capture.
 *
 * The webview records raw PCM through getUserMedia + AudioContext and
 * slices it into short WAV segments. Each segment is sent to the host
 * for Whisper-compatible transcription as soon as it is complete, so
 * text appears in the composer while the user is still speaking
 * (near-realtime), instead of one long wait after stopping.
 */

export const VOICE_SEGMENT_MS = 4000;
export const VOICE_TARGET_SAMPLE_RATE = 16000;

export function downsample(
  samples: Float32Array,
  fromRate: number,
  toRate: number,
): Float32Array {
  if (toRate >= fromRate) {
    return samples;
  }
  const ratio = fromRate / toRate;
  const length = Math.floor(samples.length / ratio);
  const out = new Float32Array(length);
  for (let i = 0; i < length; i++) {
    const start = Math.floor(i * ratio);
    const end = Math.min(samples.length, Math.floor((i + 1) * ratio));
    let sum = 0;
    for (let j = start; j < end; j++) {
      sum += samples[j];
    }
    out[i] = sum / Math.max(1, end - start);
  }
  return out;
}

/** Encode mono Float32 samples as a 16-bit PCM WAV file. */
export function encodeWav(samples: Float32Array, sampleRate: number): Blob {
  const bytesPerSample = 2;
  const dataLength = samples.length * bytesPerSample;
  const buffer = new ArrayBuffer(44 + dataLength);
  const view = new DataView(buffer);
  const writeString = (offset: number, text: string) => {
    for (let i = 0; i < text.length; i++) {
      view.setUint8(offset + i, text.charCodeAt(i));
    }
  };
  writeString(0, "RIFF");
  view.setUint32(4, 36 + dataLength, true);
  writeString(8, "WAVE");
  writeString(12, "fmt ");
  view.setUint32(16, 16, true);
  view.setUint16(20, 1, true); // PCM
  view.setUint16(22, 1, true); // mono
  view.setUint32(24, sampleRate, true);
  view.setUint32(28, sampleRate * bytesPerSample, true);
  view.setUint16(32, bytesPerSample, true);
  view.setUint16(34, 16, true);
  writeString(36, "data");
  view.setUint32(40, dataLength, true);
  for (let i = 0; i < samples.length; i++) {
    const clamped = Math.max(-1, Math.min(1, samples[i]));
    view.setInt16(44 + i * 2, clamped * 0x7fff, true);
  }
  return new Blob([buffer], { type: "audio/wav" });
}

export async function blobToBase64(blob: Blob): Promise<string> {
  const buffer =
    typeof blob.arrayBuffer === "function"
      ? await blob.arrayBuffer()
      : await new Promise<ArrayBuffer>((resolve, reject) => {
          const reader = new FileReader();
          reader.onload = () => resolve(reader.result as ArrayBuffer);
          reader.onerror = () => reject(reader.error);
          reader.readAsArrayBuffer(blob);
        });
  const bytes = new Uint8Array(buffer);
  let binary = "";
  const chunk = 0x8000;
  for (let i = 0; i < bytes.length; i += chunk) {
    binary += String.fromCharCode(...bytes.subarray(i, i + chunk));
  }
  return btoa(binary);
}

export function rmsLevel(samples: Float32Array): number {
  if (samples.length === 0) {
    return 0;
  }
  let sum = 0;
  for (const sample of samples) {
    sum += sample * sample;
  }
  return Math.min(1, Math.sqrt(sum / samples.length) * 3);
}

export interface VoiceRecorderCallbacks {
  /** A finished segment, ready to transcribe. */
  onSegment: (wav: Blob) => void;
  /** Live input level 0..1 for the waveform. */
  onLevel: (level: number) => void;
  onError: (error: Error) => void;
}

/**
 * Microphone capture with segment slicing. Throws synchronously from
 * start() when getUserMedia is unavailable or permission is denied, so
 * the caller can show a degradation hint.
 */
export class VoiceRecorder {
  private stream: MediaStream | undefined;
  private context: AudioContext | undefined;
  private processor: ScriptProcessorNode | undefined;
  private source: MediaStreamAudioSourceNode | undefined;
  private chunks: Float32Array[] = [];
  private chunkSamples = 0;
  private startedAt = 0;
  private disposed = false;

  constructor(private readonly callbacks: VoiceRecorderCallbacks) {}

  get elapsedMs(): number {
    return this.startedAt ? Date.now() - this.startedAt : 0;
  }

  async start(): Promise<void> {
    if (!navigator.mediaDevices?.getUserMedia) {
      throw new Error(
        "Microphone capture is not available in this webview. Check VS Code microphone permission for the app.",
      );
    }
    const stream = await navigator.mediaDevices.getUserMedia({
      audio: { echoCancellation: true, noiseSuppression: true },
    });
    if (this.disposed) {
      // stop() ran while the permission prompt was up (unmount or a
      // second click path): release the just-granted microphone instead
      // of starting capture nobody can stop.
      stream.getTracks().forEach((track) => track.stop());
      throw new Error("Voice recording was cancelled before it started.");
    }
    this.stream = stream;
    try {
      this.context = new AudioContext();
      this.source = this.context.createMediaStreamSource(this.stream);
      // ScriptProcessor is deprecated but is the only capture path that
      // works inside the VS Code webview without a worklet module URL.
      this.processor = this.context.createScriptProcessor(4096, 1, 1);
    } catch (error) {
      // Capture never started; a live microphone left behind would keep the
      // recording indicator on with nothing to stop it from.
      stream.getTracks().forEach((track) => track.stop());
      this.stream = undefined;
      this.context = undefined;
      this.source = undefined;
      this.processor = undefined;
      throw error;
    }
    this.processor.onaudioprocess = (event) => {
      const input = event.inputBuffer.getChannelData(0);
      const copy = new Float32Array(input);
      this.chunks.push(copy);
      this.chunkSamples += copy.length;
      this.callbacks.onLevel(rmsLevel(copy));
      const segmentSamples =
        (this.context!.sampleRate * VOICE_SEGMENT_MS) / 1000;
      if (this.chunkSamples >= segmentSamples) {
        this.flushSegment();
      }
    };
    this.source.connect(this.processor);
    this.processor.connect(this.context.destination);
    this.startedAt = Date.now();
  }

  private flushSegment(): void {
    if (!this.context || this.chunkSamples === 0) {
      return;
    }
    const merged = new Float32Array(this.chunkSamples);
    let offset = 0;
    for (const chunk of this.chunks) {
      merged.set(chunk, offset);
      offset += chunk.length;
    }
    this.chunks = [];
    this.chunkSamples = 0;
    const downsampled = downsample(
      merged,
      this.context.sampleRate,
      VOICE_TARGET_SAMPLE_RATE,
    );
    this.callbacks.onSegment(encodeWav(downsampled, VOICE_TARGET_SAMPLE_RATE));
  }

  /** Stop capture and flush the final partial segment. */
  stop(): void {
    this.disposed = true;
    this.flushSegment();
    this.processor?.disconnect();
    this.source?.disconnect();
    this.stream?.getTracks().forEach((track) => track.stop());
    void this.context?.close().catch(() => undefined);
    this.processor = undefined;
    this.source = undefined;
    this.stream = undefined;
    this.context = undefined;
    this.startedAt = 0;
  }
}
