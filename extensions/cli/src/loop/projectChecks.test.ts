import fs from "node:fs";
import os from "node:os";
import path from "node:path";

import { afterEach, describe, expect, it } from "vitest";

import { loadProjectChecks } from "./projectChecks.js";

const dirs: string[] = [];

function tempDir(): string {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-checks-"));
  dirs.push(dir);
  return dir;
}

afterEach(() => {
  for (const dir of dirs.splice(0)) {
    fs.rmSync(dir, { recursive: true, force: true });
  }
});

describe("loadProjectChecks", () => {
  it("reads the scripts a project declares", () => {
    const dir = tempDir();
    fs.writeFileSync(
      path.join(dir, "package.json"),
      JSON.stringify({ scripts: { test: "vitest run", build: "tsup" } }),
    );

    expect(loadProjectChecks(dir).map((check) => check.id)).toEqual([
      "npm:test",
      "npm:build",
    ]);
  });

  it("treats a missing or broken manifest as no checks", () => {
    const missing = tempDir();
    const broken = tempDir();
    fs.writeFileSync(path.join(broken, "package.json"), "{not json");

    expect(loadProjectChecks(missing)).toEqual([]);
    expect(loadProjectChecks(broken)).toEqual([]);
  });
});
