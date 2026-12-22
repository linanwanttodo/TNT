import * as fs from "fs";
import * as os from "os";
import * as path from "path";

import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { newestSourceMtime } from "./ensure-fresh-deps.mjs";

describe("ensure-fresh-deps source timestamp", () => {
  let root: string;

  beforeEach(() => {
    root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-deps-"));
  });

  afterEach(() => {
    fs.rmSync(root, { recursive: true, force: true });
  });

  function write(relative: string, mtimeMs: number): void {
    const full = path.join(root, relative);
    fs.mkdirSync(path.dirname(full), { recursive: true });
    fs.writeFileSync(full, "");
    fs.utimesSync(full, mtimeMs / 1000, mtimeMs / 1000);
  }

  it("measures core sources directly under the package root", () => {
    write("core/core.ts", 200_000);
    write("core/config/index.ts", 150_000);
    // Files in dist must not mask a source edit or appear as a source.
    write("core/dist/index.js", 900_000);

    expect(
      newestSourceMtime(path.join(root, "core"), {
        name: "core",
        dir: "core",
        packageRootSources: true,
      }),
    ).toBe(200_000);
  });

  it("keeps measuring src/ for other packages", () => {
    write("packages/fetch/src/index.ts", 200_000);
    write("packages/fetch/index.ts", 900_000);

    expect(
      newestSourceMtime(path.join(root, "packages/fetch"), {
        name: "fetch",
        dir: "packages/fetch",
      }),
    ).toBe(200_000);
  });
});
