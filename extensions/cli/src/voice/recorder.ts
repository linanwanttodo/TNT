import { spawn, type ChildProcess } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";

/**
 * Terminal voice capture: spawn a system recorder writing 16kHz mono
 * WAV to a temp file. Toggle semantics (start/stop) because terminals
 * have no keyup event. No recorder installed -> a clear hint, nothing
 * else breaks.
 */

export interface RecorderCommand {
  command: string;
  args: (outputPath: string) => string[];
  /** How to ask the process to finish and flush the WAV header. */
  stop: "stdin-q" | "sigint" | "sigterm";
}

export function recorderCandidates(
  platform: NodeJS.Platform,
): RecorderCommand[] {
  const ffmpegInput =
    platform === "darwin"
      ? ["-f", "avfoundation", "-i", ":0"]
      : platform === "win32"
        ? ["-f", "dshow", "-i", "audio=default"]
        : ["-f", "pulse", "-i", "default"];
  const candidates: RecorderCommand[] = [
    {
      command: "ffmpeg",
      args: (out) => [
        "-hide_banner",
        "-loglevel",
        "error",
        ...ffmpegInput,
        "-ac",
        "1",
        "-ar",
        "16000",
        "-y",
        out,
      ],
      stop: "stdin-q",
    },
  ];
  if (platform !== "win32") {
    candidates.push(
      {
        command: "sox",
        args: (out) => ["-d", "-c", "1", "-r", "16000", out],
        stop: "sigint",
      },
      {
        command: "rec",
        args: (out) => ["-c", "1", "-r", "16000", out],
        stop: "sigint",
      },
    );
  }
  if (platform === "linux") {
    candidates.push(
      {
        command: "parecord",
        args: (out) => [
          "--channels=1",
          "--rate=16000",
          "--file-format=wav",
          out,
        ],
        stop: "sigterm",
      },
      {
        command: "arecord",
        args: (out) => ["-f", "S16_LE", "-c", "1", "-r", "16000", out],
        stop: "sigterm",
      },
    );
  }
  return candidates;
}

function commandExists(command: string): boolean {
  const dirs = (process.env.PATH ?? "").split(path.delimiter);
  const exts =
    process.platform === "win32" ? [".exe", ".cmd", ".bat", ""] : [""];
  return dirs.some((dir) =>
    exts.some((ext) => {
      try {
        fs.accessSync(path.join(dir, command + ext), fs.constants.X_OK);
        return true;
      } catch {
        return false;
      }
    }),
  );
}

/** Normalized RMS level (0..1) of 16-bit little-endian PCM bytes. */
export function pcmLevel(bytes: Buffer): number {
  const sampleCount = Math.floor(bytes.length / 2);
  if (sampleCount === 0) {
    return 0;
  }
  let sum = 0;
  for (let i = 0; i < sampleCount; i += 1) {
    const sample = bytes.readInt16LE(i * 2) / 32768;
    sum += sample * sample;
  }
  return Math.min(1, Math.sqrt(sum / sampleCount) * 3);
}

export interface RecorderEvents {
  /** The max-duration cap was hit; the recording is complete on disk. */
  onAutoStop?: () => void;
  /**
   * The recorder process exited before stop() was asked (device lost,
   * permission revoked, crash). Whatever was captured is still on disk;
   * the caller decides whether to transcribe it, but it must say so —
   * this used to be swallowed and the recording silently discarded.
   */
  onEarlyExit?: (info: { code: number | null; signal: string | null }) => void;
}

export class VoiceRecorderProcess {
  private child: ChildProcess | undefined;
  private outputPath: string | undefined;
  private candidate: RecorderCommand | undefined;
  private autoStopTimer: ReturnType<typeof setTimeout> | undefined;
  private stopRequested = false;
  private events: RecorderEvents = {};

  get recording(): boolean {
    return Boolean(this.child);
  }

  /**
   * Input level 0..1 from the most recent PCM frames the recorder has
   * flushed, so the composer meter reflects the microphone and not just
   * a timer. Recorders buffer writes, so this can lag by a moment.
   */
  readLevel(): number {
    if (!this.outputPath) {
      return 0;
    }
    try {
      const fd = fs.openSync(this.outputPath, "r");
      try {
        const size = fs.fstatSync(fd).size;
        if (size <= 44) {
          return 0;
        }
        const tailBytes = Math.min(4096, size - 44);
        const buffer = Buffer.alloc(tailBytes);
        fs.readSync(fd, buffer, 0, tailBytes, size - tailBytes);
        return pcmLevel(buffer);
      } finally {
        fs.closeSync(fd);
      }
    } catch {
      return 0;
    }
  }

  start(maxSeconds = 120, events: RecorderEvents = {}): { error?: string } {
    this.events = events;
    this.stopRequested = false;
    if (this.child) {
      return {};
    }
    const candidate = recorderCandidates(process.platform).find((c) =>
      commandExists(c.command),
    );
    if (!candidate) {
      return {
        error:
          "No audio recorder found. Install ffmpeg or sox to use voice input.",
      };
    }
    this.candidate = candidate;
    this.outputPath = path.join(
      os.tmpdir(),
      `tnt-voice-${process.pid}-${Date.now()}.wav`,
    );
    this.child = spawn(candidate.command, candidate.args(this.outputPath), {
      stdio: ["pipe", "ignore", "ignore"],
    });
    this.child.on("error", () => {
      const wasRecording = Boolean(this.child);
      this.child = undefined;
      if (wasRecording && !this.stopRequested) {
        this.events.onEarlyExit?.({ code: null, signal: null });
      }
    });
    this.child.on("exit", (code, signal) => {
      if (this.child && !this.stopRequested) {
        this.child = undefined;
        if (this.autoStopTimer) {
          clearTimeout(this.autoStopTimer);
          this.autoStopTimer = undefined;
        }
        this.events.onEarlyExit?.({ code, signal });
      }
    });
    this.autoStopTimer = setTimeout(() => {
      // Cap reached: notify so the caller transcribes and tells the
      // user, instead of the recording vanishing into a bare stop().
      this.events.onAutoStop?.();
    }, maxSeconds * 1000);
    this.autoStopTimer.unref?.();
    return {};
  }

  /** Stop recording and return the WAV bytes (empty when cancelled). */
  async stop(cancel = false): Promise<Buffer> {
    this.stopRequested = true;
    const child = this.child;
    const outputPath = this.outputPath;
    this.child = undefined;
    this.outputPath = undefined;
    if (this.autoStopTimer) {
      clearTimeout(this.autoStopTimer);
      this.autoStopTimer = undefined;
    }
    if (!outputPath) {
      return Buffer.alloc(0);
    }
    if (!child) {
      // Recorder already exited on its own (early exit / auto-stop path
      // raced us): the captured audio is still on disk.
      try {
        return cancel ? Buffer.alloc(0) : fs.readFileSync(outputPath);
      } catch {
        return Buffer.alloc(0);
      } finally {
        fs.rmSync(outputPath, { force: true });
      }
    }
    await new Promise<void>((resolve) => {
      const done = () => resolve();
      child.once("exit", done);
      child.once("error", done);
      try {
        if (this.candidate?.stop === "stdin-q") {
          child.stdin?.write("q");
          child.stdin?.end();
        } else if (this.candidate?.stop === "sigint") {
          child.kill("SIGINT");
        } else {
          child.kill("SIGTERM");
        }
      } catch {
        child.kill("SIGKILL");
      }
      setTimeout(() => {
        try {
          child.kill("SIGKILL");
        } catch {
          // Already gone.
        }
        resolve();
      }, 3000).unref?.();
    });
    try {
      const bytes = cancel ? Buffer.alloc(0) : fs.readFileSync(outputPath);
      return bytes;
    } catch {
      return Buffer.alloc(0);
    } finally {
      fs.rmSync(outputPath, { force: true });
    }
  }
}
