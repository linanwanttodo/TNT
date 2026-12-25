import fs from "node:fs";
import os from "node:os";
import path from "node:path";

import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { walkFiles } from "./walk.js";

describe("walkFiles deniedGlobs", () => {
  let root: string;

  beforeEach(() => {
    root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-walk-"));
    fs.mkdirSync(path.join(root, ".secrets"), { recursive: true });
    fs.writeFileSync(path.join(root, ".secrets", "key.txt"), "secret");
    fs.mkdirSync(path.join(root, "src"), { recursive: true });
    fs.writeFileSync(path.join(root, "src", "a.ts"), "export const a = 1;");
  });

  afterEach(() => {
    fs.rmSync(root, { recursive: true, force: true });
  });

  it("prunes a denied directory for slash-containing globs", () => {
    const files = walkFiles({
      root,
      includeHiddenDirs: true,
      deniedGlobs: ["**/.secrets"],
    }).map((file) => file.relative);
    expect(files).toContain("src/a.ts");
    expect(files).not.toContain(".secrets/key.txt");
  });

  it("prunes a denied directory for bare-name globs", () => {
    const files = walkFiles({
      root,
      includeHiddenDirs: true,
      deniedGlobs: [".secrets"],
    }).map((file) => file.relative);
    expect(files).not.toContain(".secrets/key.txt");
  });

  it("keeps the directory when only its children are denied", () => {
    const files = walkFiles({
      root,
      includeHiddenDirs: true,
      deniedGlobs: [".secrets/*"],
    }).map((file) => file.relative);
    expect(files).not.toContain(".secrets/key.txt");
    expect(files).toContain("src/a.ts");
  });
});
