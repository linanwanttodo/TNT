import { spawn } from "node:child_process";
import { randomUUID } from "node:crypto";
import { mkdirSync, mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";

/**
 * Putting selected text on the clipboard.
 *
 * Two channels are tried for every copy, because they answer different
 * questions. OSC 52 asks the *terminal* to set the clipboard, which is the only
 * route that survives SSH and containers where no desktop clipboard is
 * reachable. A platform helper writes the clipboard of the machine TNT runs
 * on, so GUI applications and the terminal's own paste see the text even though
 * the terminal swallowed the request and no reply came back.
 *
 * When neither works the text still has to be usable: it is written to a file
 * and the path is reported, so a copy over a terminal without OSC 52 support is
 * a detour, not a loss.
 */

/** Terminals that honour OSC 52 cap how much they accept; stay under it. */
export const OSC52_MAX_PAYLOAD = 100_000;

export type CopyChannel = "osc52" | "native" | "file";

export interface CopyOutcome {
  channels: CopyChannel[];
  /** Where the text landed when no clipboard could be reached. */
  file?: string;
}

interface Command {
  command: string;
  args: readonly string[];
}

/**
 * The OSC 52 sequence that copies `text`, or undefined when it is too large for
 * the terminal to accept.
 *
 * Inside tmux and screen the sequence has to be wrapped in that multiplexer's
 * passthrough form; tmux also requires every ESC inside the payload to be
 * doubled. Terminals discard an unknown OSC, so an unsupported one costs a few
 * bytes and nothing else.
 */
export function osc52Sequence(
  text: string,
  env: NodeJS.ProcessEnv = process.env,
): string | undefined {
  const payload = Buffer.from(text, "utf8").toString("base64");
  if (payload.length > OSC52_MAX_PAYLOAD) return undefined;

  const sequence = `\x1b]52;c;${payload}\x07`;
  if (env.TMUX) {
    return `\x1bPtmux;\x1b${sequence.replaceAll("\x1b", "\x1b\x1b")}\x1b\\`;
  }
  if (env.STY) {
    return `\x1bP${sequence}\x1b\\`;
  }
  return sequence;
}

/** The platform clipboard writers to try, most specific first. */
export function nativeClipboardCommands(
  env: NodeJS.ProcessEnv = process.env,
  platform: NodeJS.Platform = process.platform,
): Command[] {
  if (platform === "darwin") return [{ command: "pbcopy", args: [] }];
  if (platform === "win32") return [{ command: "clip", args: [] }];
  if (platform !== "linux") return [];

  const commands: Command[] = [];
  if (env.WAYLAND_DISPLAY) commands.push({ command: "wl-copy", args: [] });
  if (env.DISPLAY) {
    commands.push({ command: "xclip", args: ["-selection", "clipboard"] });
  }
  commands.push({ command: "xsel", args: ["--clipboard", "--input"] });
  return commands;
}

function writeClipboardCommand(
  { command, args }: Command,
  text: string,
  timeoutMs = 2000,
): Promise<boolean> {
  return new Promise((resolve) => {
    let child;
    try {
      child = spawn(command, args, {
        stdio: ["pipe", "ignore", "ignore"],
        windowsHide: true,
      });
    } catch {
      resolve(false);
      return;
    }

    let settled = false;
    const finish = (result: boolean): void => {
      if (settled) return;
      settled = true;
      clearTimeout(timer);
      resolve(result);
    };
    const timer = setTimeout(() => {
      child.kill("SIGKILL");
      finish(false);
    }, timeoutMs);

    child.on("error", () => finish(false));
    child.on("close", (code) => finish(code === 0 && !child.killed));
    child.stdin?.on("error", () => finish(false));
    child.stdin?.end(text);
  });
}

function writeFallbackFile(text: string, directory?: string): string {
  const target = directory ?? mkdtempSync(path.join(tmpdir(), "tnt-copy-"));
  mkdirSync(target, { recursive: true, mode: 0o700 });
  const file = path.join(target, `selection-${randomUUID()}.txt`);
  writeFileSync(file, text, { encoding: "utf8", mode: 0o600, flag: "wx" });
  return file;
}

export interface CopyOptions {
  env?: NodeJS.ProcessEnv;
  platform?: NodeJS.Platform;
  /** Where text is written when neither clipboard answers. */
  fallbackDirectory?: string;
  /** Writes the OSC 52 request; replaced in tests. */
  write?: (data: string) => void;
  /** Runs one native helper; replaced in tests. */
  run?: (command: Command, text: string) => Promise<boolean>;
}

/**
 * Copy `text` through every channel that can work here, and report which ones
 * took it. A channel that fails is silent by design: the caller turns the
 * outcome into one line of feedback, and a clipboard write must never throw
 * into a keypress handler.
 */
export async function copyText(
  text: string,
  options: CopyOptions = {},
): Promise<CopyOutcome> {
  const env = options.env ?? process.env;
  const platform = options.platform ?? process.platform;
  const run = options.run ?? writeClipboardCommand;
  const write = options.write ?? ((data: string) => process.stdout.write(data));
  const channels: CopyChannel[] = [];

  const sequence =
    env.TNT_OSC_CLIPBOARD === "0" ? undefined : osc52Sequence(text, env);
  if (sequence) {
    try {
      write(sequence);
      channels.push("osc52");
    } catch {
      // A closed stdout means the app is going away; the file fallback covers it.
    }
  }

  for (const command of nativeClipboardCommands(env, platform)) {
    if (await run(command, text)) {
      channels.push("native");
      break;
    }
  }

  if (channels.length > 0) return { channels };

  const file = writeFallbackFile(text, options.fallbackDirectory);
  return { channels: ["file"], file };
}

/** The platform clipboard readers to try, most specific first. */
export function nativeClipboardReadCommands(
  env: NodeJS.ProcessEnv = process.env,
  platform: NodeJS.Platform = process.platform,
): Command[] {
  if (platform === "darwin") return [{ command: "pbpaste", args: [] }];
  if (platform === "win32") {
    return [
      {
        command: "powershell",
        args: ["-NoProfile", "-Command", "Get-Clipboard"],
      },
    ];
  }
  if (platform !== "linux") return [];

  const commands: Command[] = [];
  if (env.WAYLAND_DISPLAY) {
    commands.push({ command: "wl-paste", args: ["--no-newline"] });
  }
  if (env.DISPLAY) {
    commands.push({
      command: "xclip",
      args: ["-selection", "clipboard", "-o"],
    });
  }
  commands.push({ command: "xsel", args: ["--clipboard", "--output"] });
  return commands;
}

function readClipboardCommand(
  { command, args }: Command,
  timeoutMs = 2000,
): Promise<string | null> {
  return new Promise((resolve) => {
    let child;
    try {
      child = spawn(command, args, {
        stdio: ["ignore", "pipe", "ignore"],
        windowsHide: true,
      });
    } catch {
      resolve(null);
      return;
    }

    let output = "";
    let settled = false;
    const finish = (result: string | null): void => {
      if (settled) return;
      settled = true;
      clearTimeout(timer);
      resolve(result);
    };
    const timer = setTimeout(() => {
      child.kill("SIGKILL");
      finish(null);
    }, timeoutMs);

    child.on("error", () => finish(null));
    child.stdout?.on("data", (chunk: Buffer | string) => {
      output += typeof chunk === "string" ? chunk : chunk.toString("utf8");
    });
    child.on("close", (code) => {
      finish(code === 0 && !child.killed ? output : null);
    });
  });
}

export interface ReadClipboardOptions {
  env?: NodeJS.ProcessEnv;
  platform?: NodeJS.Platform;
  /** Reads one helper's stdout; replaced in tests. */
  run?: (command: Command) => Promise<string | null>;
}

/** Read plain text from the platform clipboard, or null when none answers. */
export async function readClipboardText(
  options: ReadClipboardOptions = {},
): Promise<string | null> {
  const env = options.env ?? process.env;
  const platform = options.platform ?? process.platform;
  const run = options.run ?? readClipboardCommand;
  for (const command of nativeClipboardReadCommands(env, platform)) {
    const text = await run(command);
    if (text !== null && text !== "") return text;
  }
  return null;
}
