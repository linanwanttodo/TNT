import { execFile } from "child_process";
import * as fs from "fs";
import * as os from "os";
import * as path from "path";
import { promisify } from "util";

// Resolved lazily: some test suites mock child_process without execFile,
// and importing this module must not fail there.

function rtkDisabled(env: NodeJS.ProcessEnv): boolean {
  return env.TNT_DISABLE_RTK === "1";
}

/**
 * Locates the rtk binary without spawning a shell: PATH first, then the
 * known install locations, mirroring the core resolver. Returns undefined
 * when rtk is absent or explicitly disabled.
 */
export function findRtkBinary(
  home: string = os.homedir(),
  env: NodeJS.ProcessEnv = process.env,
): string | undefined {
  if (rtkDisabled(env)) return undefined;
  const name = process.platform === "win32" ? "rtk.exe" : "rtk";
  const dirs = [
    ...(env.PATH ?? "").split(path.delimiter).filter(Boolean),
    path.join(home, ".local", "bin"),
    path.join(home, ".cargo", "bin"),
  ];
  for (const dir of dirs) {
    const candidate = path.join(dir, name);
    try {
      fs.accessSync(candidate, fs.constants.X_OK);
      if (fs.statSync(candidate).isFile()) return candidate;
    } catch {
      // Not here; keep looking.
    }
  }
  return undefined;
}

/**
 * Slim usage guidance injected when rtk is installed but no rule file
 * mentioned it, so the model knows the compact-output route exists. The
 * terminal tool also rewrites commands through rtk automatically; this
 * covers the cases the rewrite cannot reach.
 */
export const RTK_GUIDANCE = [
  "RTK is installed on this machine. It filters and compresses shell command output before it reaches the context window.",
  "Terminal commands are rewritten through it automatically when it knows a compact equivalent.",
  "For output-heavy shell work it does not rewrite, prefer `rtk <command>` (for example `rtk git status`, `rtk grep <pattern>`, `rtk read <file>`) over the raw command.",
  "When you need the unfiltered output, run the raw command and say why.",
].join("\n");

let cachedRtkBinary: string | null | undefined;

/**
 * Rewrites a shell command through rtk when it knows a more compact
 * equivalent. Returns null when rtk is missing, disabled, fails, or has no
 * rewrite, in which case the caller runs the command unchanged.
 */
export async function rewriteCommandWithRtk(
  command: string,
): Promise<string | null> {
  if (rtkDisabled(process.env)) return null;
  if (/^\s*rtk(\s|$)/.test(command)) return null;
  if (cachedRtkBinary === undefined) {
    cachedRtkBinary = findRtkBinary() ?? null;
  }
  if (!cachedRtkBinary) return null;
  try {
    const { stdout } = await promisify(execFile)(
      cachedRtkBinary,
      ["rewrite", command],
      { timeout: 5000, windowsHide: true },
    );
    const rewritten = stdout.trim();
    return rewritten.length > 0 && rewritten !== command ? rewritten : null;
  } catch (error: unknown) {
    // rtk rewrite exits 3 when it printed a rewrite that still needs the
    // host's normal approval, and exits 2 with a message when a deny rule
    // matched. Both carry stdout that must be handled, never dropped.
    const failure = error as {
      code?: number;
      stdout?: string;
      stderr?: string;
    };
    if (failure?.code === 2) {
      return null;
    }
    if (failure?.code === 3) {
      const stdout = typeof failure.stdout === "string" ? failure.stdout : "";
      const rewritten = stdout.trim();
      return rewritten.length > 0 && rewritten !== command ? rewritten : null;
    }
    return null;
  }
}

/** Test seam: forget the cached binary lookup. */
export function resetRtkBinaryCacheForTests(): void {
  cachedRtkBinary = undefined;
}
