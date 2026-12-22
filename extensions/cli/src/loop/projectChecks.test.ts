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

  it("uses Cargo.toml when no package checks are declared", () => {
    const dir = tempDir();
    fs.writeFileSync(path.join(dir, "Cargo.toml"), '[package]\nname = "x"\n');

    expect(loadProjectChecks(dir)).toEqual([
      {
        id: "cargo:test",
        kind: "test",
        command: "cargo test",
        required: true,
      },
    ]);
  });

  it("finds a test target in a justfile", () => {
    const dir = tempDir();
    fs.writeFileSync(
      path.join(dir, "justfile"),
      "build:\n  cargo build\ntest:\n  cargo test\n",
    );

    expect(loadProjectChecks(dir).map((check) => check.id)).toEqual([
      "just:test",
    ]);
  });

  it("finds a test target in a Makefile", () => {
    const dir = tempDir();
    fs.writeFileSync(
      path.join(dir, "Makefile"),
      "test-unit:\n\techo unit\n\ntest: test-unit\n\techo all\n",
    );

    expect(loadProjectChecks(dir).map((check) => check.id)).toEqual([
      "make:test",
    ]);
  });

  it("ignores Makefiles and justfiles without a test target", () => {
    const dir = tempDir();
    fs.writeFileSync(path.join(dir, "Makefile"), "build:\n\techo build\n");
    fs.writeFileSync(path.join(dir, "justfile"), "check:\n  echo check\n");

    expect(loadProjectChecks(dir)).toEqual([]);
  });

  it("prefers package scripts over other manifests", () => {
    const dir = tempDir();
    fs.writeFileSync(
      path.join(dir, "package.json"),
      JSON.stringify({ scripts: { test: "vitest run" } }),
    );
    fs.writeFileSync(path.join(dir, "Cargo.toml"), "[package]\n");
    fs.writeFileSync(path.join(dir, "Makefile"), "test:\n\techo test\n");

    expect(loadProjectChecks(dir).map((check) => check.id)).toEqual([
      "npm:test",
    ]);
  });

  it("falls back when package.json declares no recognized scripts", () => {
    const dir = tempDir();
    fs.writeFileSync(
      path.join(dir, "package.json"),
      JSON.stringify({ scripts: { dev: "vite" } }),
    );
    fs.writeFileSync(path.join(dir, "Makefile"), "test:\n\techo test\n");

    expect(loadProjectChecks(dir).map((check) => check.id)).toEqual([
      "make:test",
    ]);
  });

  it("treats a missing or broken manifest as no checks", () => {
    const missing = tempDir();
    const broken = tempDir();
    fs.writeFileSync(path.join(broken, "package.json"), "{not json");
    fs.writeFileSync(path.join(broken, "Makefile"), "test:\n\techo test\n");

    expect(loadProjectChecks(missing)).toEqual([]);
    expect(loadProjectChecks(broken)).toEqual([]);
  });
});
