/* eslint-disable max-lines -- one transport object owns socket, arguments and channel lifecycle */
import { spawn, spawnSync } from "child_process";
import { createHash } from "crypto";
import fs from "fs";
import os from "os";
import path from "path";
import { StringDecoder } from "string_decoder";

import {
  SshDestinationError,
  SshMasterError,
  type SshErrorCategory,
} from "./errors.js";

export {
  SshDestinationError,
  SshMasterError,
  type SshErrorCategory,
} from "./errors.js";

/**
 * Connection reuse for one SSH destination through a ControlMaster.
 *
 * Every command, file operation and shell channel to the same destination
 * shares one authenticated TCP connection. The control socket is a credential
 * in its own right, so it only ever lives in a directory owned by the current
 * user with mode 0700, and the destination string is validated before it can
 * become an ssh option.
 */

export const DEFAULT_CONTROL_PERSIST_SECONDS = 600;
export const SOCKET_PATH_BUDGET = 102;

export interface SocketLocation {
  dir: string;
  socketPath: string;
}

export interface ChooseSocketOptions {
  destination: string;
  uid?: number;
  env?: NodeJS.ProcessEnv;
  platform?: NodeJS.Platform;
}

export function supportsControlMaster(platform: NodeJS.Platform): boolean {
  return platform !== "win32";
}

/**
 * The destination is an ssh argument, so anything that could look like an
 * option or smuggle a control character through is refused instead of escaped.
 */
export function validateDestination(destination: string): string {
  if (destination.length === 0) {
    throw new SshDestinationError("SSH destination is empty.");
  }
  if (destination.startsWith("-")) {
    throw new SshDestinationError(
      `Invalid SSH destination: ${destination} (must not start with '-').`,
    );
  }
  if (/[\s\u0000-\u001f\u007f]/.test(destination)) {
    throw new SshDestinationError(
      "Invalid SSH destination: whitespace and control characters are not allowed.",
    );
  }
  return destination;
}

export function destinationSlug(destination: string): string {
  return destination.replace(/[^A-Za-z0-9._-]/g, "_");
}

export function destinationHash(destination: string, uid: number): string {
  return createHash("sha256")
    .update(`${uid}\0${destination}`)
    .digest("hex")
    .slice(0, 12);
}

/**
 * OpenSSH appends a temporary suffix next to the socket while binding, so the
 * chosen path must keep room for it under the tightest sun_path limit (macOS).
 */
export function socketPathFits(dir: string, fileName: string): boolean {
  const full = `${dir}/${fileName}`;
  return Buffer.byteLength(full, "utf8") + 1 + 16 < SOCKET_PATH_BUDGET;
}

export function socketDirCandidates(
  env: NodeJS.ProcessEnv,
  uid: number,
): string[] {
  const dirs: string[] = [];
  if (env.XDG_RUNTIME_DIR) {
    dirs.push(path.join(env.XDG_RUNTIME_DIR, "tnt", "ssh"));
  }
  const home = env.HOME || os.homedir();
  const tntHome = env.TNT_HOME || path.join(home, ".tnt");
  dirs.push(path.join(tntHome, "run", "ssh"));
  dirs.push(path.join(os.tmpdir(), `tnt-ssh-${uid}`));
  return dirs;
}

export function chooseSocketLocation(
  options: ChooseSocketOptions,
): SocketLocation {
  const uid = options.uid ?? currentUid();
  const env = options.env ?? process.env;
  const fileName = `${destinationSlug(options.destination)}-${destinationHash(
    options.destination,
    uid,
  )}.sock`;
  for (const dir of socketDirCandidates(env, uid)) {
    if (socketPathFits(dir, fileName)) {
      return { dir, socketPath: path.join(dir, fileName) };
    }
  }
  throw new SshMasterError(
    "unknown",
    "No directory short enough for the SSH control socket; set XDG_RUNTIME_DIR or TNT_HOME to a shorter path.",
  );
}

function currentUid(): number {
  return typeof process.getuid === "function" ? process.getuid() : 0;
}

/**
 * Creates the socket directory with 0700 and refuses one that is a symlink,
 * owned by someone else, or group/world accessible.
 */
export function preparePrivateDir(dir: string, uid = currentUid()): void {
  try {
    fs.mkdirSync(dir, { recursive: true, mode: 0o700 });
  } catch (error) {
    throw new SshMasterError(
      "unknown",
      `Could not create SSH socket directory ${dir}: ${
        error instanceof Error ? error.message : String(error)
      }`,
    );
  }
  let stats: fs.Stats;
  try {
    stats = fs.lstatSync(dir);
  } catch (error) {
    throw new SshMasterError(
      "unknown",
      `Could not inspect SSH socket directory ${dir}: ${
        error instanceof Error ? error.message : String(error)
      }`,
    );
  }
  if (!stats.isDirectory() || stats.isSymbolicLink()) {
    throw new SshMasterError(
      "unknown",
      `SSH socket directory ${dir} is not a real directory.`,
    );
  }
  if (typeof process.getuid === "function" && stats.uid !== uid) {
    throw new SshMasterError(
      "unknown",
      `SSH socket directory ${dir} is not owned by the current user.`,
    );
  }
  if ((stats.mode & 0o077) !== 0) {
    throw new SshMasterError(
      "unknown",
      `SSH socket directory ${dir} must be private (mode 0700).`,
    );
  }
}

export function normalizeForwardSpec(spec: string): string {
  if (
    spec.length === 0 ||
    /[\s\u0000-\u001f\u007f]/.test(spec) ||
    spec.startsWith("-")
  ) {
    throw new SshDestinationError(`Invalid port forward: ${spec}`);
  }
  if (spec.startsWith("[")) return spec;
  const parts = spec.split(":");
  if (parts.length === 3 && /^\d+$/.test(parts[0]!)) {
    return `127.0.0.1:${spec}`;
  }
  return spec;
}

export function quotePosix(value: string): string {
  if (/[\u0000-\u001f\u007f]/.test(value)) {
    throw new SshDestinationError(
      "Paths with control characters are not allowed.",
    );
  }
  return `'${value.replace(/'/g, `'\\''`)}'`;
}

export function sanitizeSshOutput(text: string, maxChars = 500): string {
  return text
    .split(/\r?\n/)
    .filter((line) => !/password|passphrase|token/i.test(line))
    .join("\n")
    .trim()
    .slice(0, maxChars);
}

export interface ClassifiedSshFailure {
  category: SshErrorCategory;
  message: string;
  detail: string;
}

export function classifySshFailure(
  stderr: string,
  destination: string,
): ClassifiedSshFailure {
  const detail = sanitizeSshOutput(stderr);
  if (/Permission denied|No more authentication methods/i.test(detail)) {
    return {
      category: "auth",
      detail,
      message: `SSH authentication to ${destination} failed. Run 'ssh ${destination}' once in your terminal to log in, or add your key to ssh-agent.`,
    };
  }
  if (
    /Host key verification failed|REMOTE HOST IDENTIFICATION HAS CHANGED/i.test(
      detail,
    )
  ) {
    return {
      category: "host-key",
      detail,
      message: `SSH host key verification failed for ${destination}:\n${detail}`,
    };
  }
  if (/ControlSocket .*already exists/i.test(detail)) {
    return {
      category: "already-exists",
      detail,
      message: `SSH control socket for ${destination} already exists.`,
    };
  }
  if (
    /Connection timed out|Could not resolve hostname|Connection refused|No route to host|Network is unreachable|Operation timed out/i.test(
      detail,
    )
  ) {
    return {
      category: "network",
      detail,
      message: `Could not connect to ${destination}: ${detail}`,
    };
  }
  return {
    category: "unknown",
    detail,
    message: detail
      ? `SSH connection to ${destination} failed: ${detail}`
      : `SSH connection to ${destination} failed.`,
  };
}

export interface SshMasterOptions {
  destination: string;
  platform?: NodeJS.Platform;
  env?: NodeJS.ProcessEnv;
  uid?: number;
  sshBinary?: string;
  localForwards?: string[];
  remoteForwards?: string[];
  controlPersistSeconds?: number;
  connectTimeoutSeconds?: number;
  ensureTimeoutMs?: number;
  strictHostKeyChecking?: "accept-new" | "yes";
}

export interface SshRunResult {
  code: number | null;
  stdout: string;
  stderr: string;
  timedOut: boolean;
  stdoutTruncated: boolean;
  stderrTruncated: boolean;
}

class ByteLimitedOutput {
  private readonly chunks: Buffer[] = [];
  private bytes = 0;
  truncated = false;

  constructor(private readonly maxBytes: number) {}

  push(chunk: Buffer): void {
    if (chunk.length === 0) return;
    if (this.bytes >= this.maxBytes) {
      this.truncated = true;
      return;
    }
    const room = this.maxBytes - this.bytes;
    if (chunk.length > room) {
      this.chunks.push(chunk.subarray(0, room));
      this.bytes += room;
      this.truncated = true;
    } else {
      this.chunks.push(chunk);
      this.bytes += chunk.length;
    }
  }

  text(): string {
    // Decoding only complete buffers keeps truncated multi-byte sequences from
    // turning into replacement characters at the cut.
    const decoder = new StringDecoder("utf8");
    return decoder.write(Buffer.concat(this.chunks));
  }
}

function sleep(ms: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

export interface SshChannelOptions {
  timeoutMs?: number;
  input?: string | Buffer;
  maxBytes?: number;
}

export class SshMaster {
  readonly destination: string;
  readonly controlMaster: boolean;
  readonly socketPath?: string;
  private readonly socketDir?: string;
  private readonly platform: NodeJS.Platform;
  private readonly env: NodeJS.ProcessEnv;
  private readonly uid: number;
  readonly sshBinary: string;
  private readonly localForwards: string[];
  private readonly remoteForwards: string[];
  private readonly controlPersistSeconds: number;
  private readonly connectTimeoutSeconds: number;
  private readonly ensureTimeoutMs: number;
  private readonly strictHostKeyChecking: "accept-new" | "yes";
  private ensuring: Promise<void> | undefined;

  constructor(options: SshMasterOptions) {
    this.destination = validateDestination(options.destination);
    this.platform = options.platform ?? process.platform;
    this.env = options.env ?? process.env;
    this.uid = options.uid ?? currentUid();
    this.sshBinary = options.sshBinary ?? "ssh";
    this.controlMaster = supportsControlMaster(this.platform);
    this.localForwards = (options.localForwards ?? []).map(
      normalizeForwardSpec,
    );
    this.remoteForwards = (options.remoteForwards ?? []).map(
      normalizeForwardSpec,
    );
    this.controlPersistSeconds =
      options.controlPersistSeconds ?? DEFAULT_CONTROL_PERSIST_SECONDS;
    this.connectTimeoutSeconds = options.connectTimeoutSeconds ?? 10;
    this.ensureTimeoutMs = options.ensureTimeoutMs ?? 15_000;
    this.strictHostKeyChecking = options.strictHostKeyChecking ?? "accept-new";
    if (this.controlMaster) {
      const location = chooseSocketLocation({
        destination: this.destination,
        uid: this.uid,
        env: this.env,
        platform: this.platform,
      });
      this.socketDir = location.dir;
      this.socketPath = location.socketPath;
    }
  }

  private baseArgs(controlMasterMode: "auto" | "yes"): string[] {
    const args: string[] = [];
    if (this.controlMaster && this.socketPath) {
      args.push("-o", `ControlMaster=${controlMasterMode}`);
      args.push("-o", `ControlPath=${this.socketPath}`);
      args.push("-o", `ControlPersist=${this.controlPersistSeconds}`);
    }
    args.push(
      "-o",
      "BatchMode=yes",
      "-o",
      `ConnectTimeout=${this.connectTimeoutSeconds}`,
      "-o",
      "ServerAliveInterval=30",
      "-o",
      "ServerAliveCountMax=3",
      "-o",
      `StrictHostKeyChecking=${this.strictHostKeyChecking}`,
      "-o",
      "LogLevel=ERROR",
    );
    return args;
  }

  private addForwardArgs(args: string[]): void {
    for (const forward of this.localForwards) args.push("-L", forward);
    for (const forward of this.remoteForwards) args.push("-R", forward);
  }

  /** Arguments for one channel through the shared connection. */
  channelArgs(remoteCommand: string): string[] {
    const args = ["-T", ...this.baseArgs("auto")];
    // The multiplexed master already owns the forwardings; only a standalone
    // connection (no ControlMaster) has to carry them itself.
    if (!this.controlMaster) this.addForwardArgs(args);
    args.push(this.destination, remoteCommand);
    return args;
  }

  private masterArgs(): string[] {
    const args = ["-fN", ...this.baseArgs("yes")];
    args.push("-o", "ExitOnForwardFailure=yes");
    this.addForwardArgs(args);
    args.push(this.destination);
    return args;
  }

  private async runSsh(
    args: string[],
    timeoutMs: number,
  ): Promise<SshRunResult> {
    return new Promise((resolve) => {
      const stdout = new ByteLimitedOutput(64_000);
      const stderr = new ByteLimitedOutput(64_000);
      let settled = false;
      let timedOut = false;
      const child = spawn(this.sshBinary, args, {
        env: this.env,
        stdio: ["ignore", "pipe", "pipe"],
      });
      const finish = (code: number | null) => {
        if (settled) return;
        settled = true;
        clearTimeout(timer);
        resolve({
          code,
          stdout: stdout.text(),
          stderr: stderr.text(),
          timedOut,
          stdoutTruncated: stdout.truncated,
          stderrTruncated: stderr.truncated,
        });
      };
      const timer = setTimeout(() => {
        timedOut = true;
        try {
          child.kill("SIGKILL");
        } catch {
          // The process is already gone.
        }
      }, timeoutMs);
      timer.unref();
      child.stdout?.on("data", (chunk: Buffer) => stdout.push(chunk));
      child.stderr?.on("data", (chunk: Buffer) => stderr.push(chunk));
      child.on("error", (error) => {
        stderr.push(Buffer.from(error.message, "utf8"));
        finish(null);
      });
      child.on("close", (code) => finish(code));
    });
  }

  /**
   * Runs one short-lived channel on the shared connection and collects its
   * output. The remote command is passed as a single argument string, so
   * callers build it with POSIX quoting.
   */
  async channel(
    remoteCommand: string,
    options: SshChannelOptions = {},
  ): Promise<SshRunResult> {
    const maxBytes = options.maxBytes ?? 4 * 1024 * 1024;
    const timeoutMs = options.timeoutMs ?? 30_000;
    return new Promise((resolve) => {
      const stdout = new ByteLimitedOutput(maxBytes);
      const stderr = new ByteLimitedOutput(64_000);
      let settled = false;
      let timedOut = false;
      const child = spawn(this.sshBinary, this.channelArgs(remoteCommand), {
        env: this.env,
        stdio: ["pipe", "pipe", "pipe"],
      });
      const finish = (code: number | null) => {
        if (settled) return;
        settled = true;
        clearTimeout(timer);
        resolve({
          code,
          stdout: stdout.text(),
          stderr: stderr.text(),
          timedOut,
          stdoutTruncated: stdout.truncated,
          stderrTruncated: stderr.truncated,
        });
      };
      const timer = setTimeout(() => {
        timedOut = true;
        try {
          child.kill("SIGKILL");
        } catch {
          // The process is already gone.
        }
      }, timeoutMs);
      timer.unref();
      child.stdout?.on("data", (chunk: Buffer) => stdout.push(chunk));
      child.stderr?.on("data", (chunk: Buffer) => stderr.push(chunk));
      child.stdin?.on("error", () => {
        // A command that exits before reading stdin closes the pipe; its exit
        // status still tells the caller what happened.
      });
      child.on("error", (error) => {
        stderr.push(Buffer.from(error.message, "utf8"));
        finish(null);
      });
      child.on("close", (code) => finish(code));
      if (options.input === undefined) child.stdin?.end();
      else child.stdin?.end(options.input);
    });
  }

  private async probe(): Promise<{ alive: boolean; timedOut: boolean }> {
    if (!this.controlMaster || !this.socketPath) {
      return { alive: false, timedOut: false };
    }
    const result = await this.runSsh(
      [
        "-O",
        "check",
        "-o",
        `ControlPath=${this.socketPath}`,
        "-o",
        "BatchMode=yes",
        "-o",
        "LogLevel=ERROR",
        this.destination,
      ],
      5_000,
    );
    return {
      alive: result.code === 0,
      timedOut: result.timedOut && result.code !== 0,
    };
  }

  /** Read-only liveness probe: never starts a connection. */
  async check(): Promise<boolean> {
    return (await this.probe()).alive;
  }

  /**
   * Serializes master startup for one socket path across processes, so two TNT
   * instances cannot delete each other's freshly created control socket.
   */
  private async acquireSocketLock(): Promise<() => void> {
    if (!this.socketPath) return () => {};
    const lockPath = `${this.socketPath}.lock`;
    const deadline = Date.now() + this.ensureTimeoutMs;
    for (;;) {
      try {
        const fd = fs.openSync(lockPath, "wx", 0o600);
        try {
          fs.writeSync(fd, String(process.pid));
        } finally {
          fs.closeSync(fd);
        }
        return () => {
          try {
            fs.unlinkSync(lockPath);
          } catch {
            // Another process already cleared it.
          }
        };
      } catch (error) {
        if ((error as NodeJS.ErrnoException).code !== "EEXIST") {
          throw new SshMasterError(
            "unknown",
            `Could not lock SSH control socket ${this.socketPath}: ${
              error instanceof Error ? error.message : String(error)
            }`,
          );
        }
      }
      try {
        const stats = fs.statSync(lockPath);
        if (Date.now() - stats.mtimeMs > this.ensureTimeoutMs * 2) {
          fs.unlinkSync(lockPath);
          continue;
        }
      } catch {
        // The holder released the lock between open and stat; retry.
        continue;
      }
      if (Date.now() >= deadline) {
        throw new SshMasterError(
          "unknown",
          `Timed out waiting for another process to start the SSH connection to ${this.destination}.`,
        );
      }
      await sleep(50);
    }
  }

  private cleanupStaleSocket(): void {
    if (!this.socketPath) return;
    let stats: fs.Stats;
    try {
      stats = fs.lstatSync(this.socketPath);
    } catch {
      return;
    }
    if (!stats.isSocket()) {
      throw new SshMasterError(
        "unknown",
        `Refusing to remove ${this.socketPath}: it is not an SSH control socket.`,
      );
    }
    if (typeof process.getuid === "function" && stats.uid !== this.uid) {
      throw new SshMasterError(
        "unknown",
        `Refusing to remove ${this.socketPath}: it is not owned by the current user.`,
      );
    }
    try {
      fs.unlinkSync(this.socketPath);
    } catch (error) {
      throw new SshMasterError(
        "unknown",
        `Could not remove stale SSH control socket ${this.socketPath}: ${
          error instanceof Error ? error.message : String(error)
        }`,
      );
    }
  }

  /**
   * Makes sure a master is reachable. Concurrent callers share one attempt;
   * a failed attempt is not cached, so a later call can retry.
   */
  async ensure(): Promise<void> {
    if (!this.controlMaster) return;
    if (this.ensuring) return this.ensuring;
    this.ensuring = this.doEnsure().finally(() => {
      this.ensuring = undefined;
    });
    return this.ensuring;
  }

  private async doEnsure(): Promise<void> {
    if (await this.check()) return;
    if (this.socketDir) preparePrivateDir(this.socketDir, this.uid);
    const release = await this.acquireSocketLock();
    try {
      const probe = await this.probe();
      if (probe.alive) return;
      if (probe.timedOut) {
        throw new SshMasterError(
          "network",
          `Timed out checking the SSH control socket for ${this.destination}.`,
        );
      }
      this.cleanupStaleSocket();
      const result = await this.runSsh(this.masterArgs(), this.ensureTimeoutMs);
      if (result.code === 0) return;
      if (/ControlSocket .*already exists/i.test(result.stderr)) {
        if (await this.check()) return;
      }
      if (result.timedOut) {
        throw new SshMasterError(
          "network",
          `Timed out starting the SSH connection to ${this.destination}.`,
        );
      }
      const classified = classifySshFailure(result.stderr, this.destination);
      throw new SshMasterError(classified.category, classified.message);
    } finally {
      release();
    }
  }

  private controlCommand(command: "exit"): string[] {
    return [
      "-O",
      command,
      "-o",
      `ControlPath=${this.socketPath}`,
      "-o",
      "BatchMode=yes",
      "-o",
      "LogLevel=ERROR",
      this.destination,
    ];
  }

  /** Closes the master. Failures are ignored: the socket may be gone already. */
  async exit(): Promise<void> {
    if (!this.controlMaster || !this.socketPath) return;
    await this.runSsh(this.controlCommand("exit"), 5_000);
  }

  /** Synchronous variant for process exit handlers. */
  exitSync(): void {
    if (!this.controlMaster || !this.socketPath) return;
    try {
      spawnSync(this.sshBinary, this.controlCommand("exit"), {
        env: this.env,
        stdio: "ignore",
        timeout: 5_000,
      });
    } catch {
      // The master is already gone.
    }
  }
}
