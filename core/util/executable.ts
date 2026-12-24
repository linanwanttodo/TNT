import fs from "node:fs";
import path from "node:path";

const WINDOWS_EXTENSIONS = [".exe", ".cmd", ".bat", ".com"];

function isExecutable(file: string, platform: NodeJS.Platform): boolean {
  try {
    if (!fs.statSync(file).isFile()) return false;
    if (platform === "win32") return true;
    fs.accessSync(file, fs.constants.X_OK);
    return true;
  } catch {
    return false;
  }
}

/**
 * Resolve a command the way a shell would: an explicit path is checked in
 * place, a bare name is looked up across PATH (with the usual Windows
 * extensions). Returns the absolute path or null when nothing matches.
 */
export function findExecutable(
  command: string,
  pathEnv: string = process.env.PATH ?? "",
  platform: NodeJS.Platform = process.platform,
): string | null {
  if (!command) return null;
  if (command.includes("/") || command.includes("\\")) {
    const resolved = path.resolve(command);
    return isExecutable(resolved, platform) ? resolved : null;
  }
  const suffixes =
    platform === "win32"
      ? [path.extname(command) ? "" : WINDOWS_EXTENSIONS].flat().concat("")
      : [""];
  for (const dir of pathEnv.split(path.delimiter)) {
    if (!dir) continue;
    for (const suffix of suffixes) {
      const candidate = path.join(dir, `${command}${suffix}`);
      if (isExecutable(candidate, platform)) return candidate;
    }
  }
  return null;
}
