import fs from "fs";
import path from "path";
import { fileURLToPath } from "url";

const here = path.dirname(fileURLToPath(import.meta.url));
const repoRoot = path.resolve(here, "../../..");
const engineSrc = path.join(repoRoot, "packages/engine/src");

const SHIM = /^export \* from "@tnt\/engine\/([^"]+)";\s*$/m;

/**
 * The CLI keeps a re-export shim at every path the engine source used to live
 * under. Guards that read source text (docs accuracy, naming, version) have to
 * follow the shim to the real file or they would inspect one export line.
 */
export function resolveSourceFile(file: string): string {
  let content: string;
  try {
    content = fs.readFileSync(file, "utf8");
  } catch {
    return file;
  }
  const match = SHIM.exec(content);
  if (!match) return file;
  const relative = match[1].replace(/\.js$/, "");
  for (const candidate of [
    path.join(engineSrc, `${relative}.ts`),
    path.join(engineSrc, `${relative}.tsx`),
    path.join(engineSrc, `${relative}.js`),
  ]) {
    if (fs.existsSync(candidate)) return candidate;
  }
  return file;
}

export function readSource(file: string): string {
  return fs.readFileSync(resolveSourceFile(file), "utf8");
}
