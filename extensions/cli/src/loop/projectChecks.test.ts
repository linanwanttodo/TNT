import fs from "node:fs";
import os from "node:os";
import path from "node:path";

import { afterEach, describe, expect, it } from "vitest";

import { loadProjectChecks } from "core/loop/projectChecks.js";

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

  it("reads a Go module's checks", () => {
    const dir = tempDir();
    fs.writeFileSync(path.join(dir, "go.mod"), "module example.com/x\n");

    expect(loadProjectChecks(dir)).toEqual([
      {
        id: "go:test",
        kind: "test",
        command: "go test ./...",
        required: true,
      },
      {
        id: "go:vet",
        kind: "lint",
        command: "go vet ./...",
        required: false,
      },
      {
        id: "go:build",
        kind: "build",
        command: "go build ./...",
        required: false,
      },
    ]);
  });

  it("reads a Gradle project's checks through its wrapper", () => {
    const dir = tempDir();
    fs.writeFileSync(path.join(dir, "build.gradle.kts"), "plugins {}\n");
    fs.writeFileSync(path.join(dir, "gradlew"), "#!/bin/sh\n");

    const checks = loadProjectChecks(dir);
    expect(checks.map((check) => check.id)).toEqual([
      "gradle:test",
      "gradle:build",
    ]);
    expect(checks[0].command).toContain("gradlew");
    expect(checks[0].command.endsWith("test")).toBe(true);
  });

  it("reads a Gradle project without a wrapper through gradle", () => {
    const dir = tempDir();
    fs.writeFileSync(path.join(dir, "build.gradle"), "plugins {}\n");

    expect(loadProjectChecks(dir).map((check) => check.command)).toEqual([
      "gradle test",
      "gradle build",
    ]);
  });

  it("reads a Python project that configures pytest", () => {
    const dir = tempDir();
    fs.writeFileSync(
      path.join(dir, "pyproject.toml"),
      "[project]\nname = 'x'\n\n[tool.pytest.ini_options]\naddopts = '-q'\n",
    );

    expect(loadProjectChecks(dir)).toEqual([
      {
        id: "pytest:test",
        kind: "test",
        command: "pytest",
        required: true,
      },
    ]);
  });

  it("reads the lint and typecheck tools a Python project configures", () => {
    const dir = tempDir();
    fs.writeFileSync(
      path.join(dir, "pyproject.toml"),
      "[tool.pytest]\n\n[tool.ruff]\nline-length = 88\n\n[tool.mypy]\nstrict = true\n",
    );

    expect(loadProjectChecks(dir).map((check) => check.id)).toEqual([
      "pytest:test",
      "ruff:lint",
      "mypy:typecheck",
    ]);
  });

  it("reads a Python project whose layout names pytest", () => {
    const dir = tempDir();
    fs.writeFileSync(
      path.join(dir, "setup.py"),
      "from setuptools import setup\n",
    );
    fs.writeFileSync(
      path.join(dir, "test_thing.py"),
      "def test_thing():\n    pass\n",
    );

    expect(loadProjectChecks(dir).map((check) => check.id)).toEqual([
      "pytest:test",
    ]);
  });

  it("declares no checks for a Python project without a test convention", () => {
    const dir = tempDir();
    fs.writeFileSync(path.join(dir, "requirements.txt"), "requests\n");

    expect(loadProjectChecks(dir)).toEqual([]);
  });

  it("prefers an explicit test target over the Python convention", () => {
    const dir = tempDir();
    fs.writeFileSync(path.join(dir, "pyproject.toml"), "[project]\n");
    fs.mkdirSync(path.join(dir, "tests"));
    fs.writeFileSync(path.join(dir, "Makefile"), "test:\n\techo test\n");

    expect(loadProjectChecks(dir).map((check) => check.id)).toEqual([
      "make:test",
    ]);
  });
});
