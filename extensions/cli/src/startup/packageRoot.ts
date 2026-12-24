import { existsSync, readFileSync } from "fs";
import { dirname, join } from "path";
import { fileURLToPath } from "url";

import { setVersionPackageRoot } from "core/startup/version.js";

function findCliPackageRoot(startDir: string): string | undefined {
  let dir = startDir;
  for (;;) {
    const candidate = join(dir, "package.json");
    if (existsSync(candidate)) {
      try {
        if (JSON.parse(readFileSync(candidate, "utf8")).name === "@tnt/cli") {
          return dir;
        }
      } catch {
        // Ignore a malformed package.json and keep walking up.
      }
    }
    const parent = dirname(dir);
    if (parent === dir) return undefined;
    dir = parent;
  }
}

setVersionPackageRoot(
  findCliPackageRoot(dirname(fileURLToPath(import.meta.url))),
);
