import fs from "node:fs";
import os from "node:os";
import path from "node:path";

import { afterEach, describe, expect, it } from "vitest";

import {
  hasRootMarkers,
  localBinDirectories,
  parseLspServerDeclaration,
  resolveLspCommand,
} from "./config.js";

const dirs: string[] = [];

function tempDir(prefix: string): string {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), prefix));
  dirs.push(dir);
  return dir;
}

afterEach(() => {
  for (const dir of dirs.splice(0)) {
    fs.rmSync(dir, { recursive: true, force: true });
  }
});

describe("LSP server declarations", () => {
  it("parses the plugin fields and rejects an entry without a command", () => {
    const parsed = parseLspServerDeclaration({
      command: "pyright-langserver",
      args: ["--stdio"],
      extensionToLanguage: { ".py": "python" },
      rootMarkers: ["pyproject.toml"],
      installHint: "npm install -g pyright",
    });
    expect(parsed).toMatchObject({
      command: "pyright-langserver",
      args: ["--stdio"],
      extensionToLanguage: { ".py": "python" },
      rootMarkers: ["pyproject.toml"],
      installHint: "npm install -g pyright",
    });
    expect(parseLspServerDeclaration({ args: ["--stdio"] })).toBeNull();
  });

  it("matches root markers including one-level globs", () => {
    const dir = tempDir("tnt-lsp-markers-");
    fs.writeFileSync(path.join(dir, "Cargo.toml"), "");
    fs.writeFileSync(path.join(dir, "project.cabal"), "");
    expect(hasRootMarkers(dir, ["Cargo.toml"])).toBe(true);
    expect(hasRootMarkers(dir, ["*.cabal"])).toBe(true);
    expect(hasRootMarkers(dir, ["go.mod"])).toBe(false);
    expect(hasRootMarkers(dir, [])).toBe(false);
  });

  it("resolves a command from project-local bins and PATH", () => {
    const dir = tempDir("tnt-lsp-resolve-");
    const binDir = path.join(dir, "node_modules", ".bin");
    fs.mkdirSync(binDir, { recursive: true });
    fs.writeFileSync(path.join(dir, "package.json"), "{}");
    const local = path.join(binDir, "typescript-language-server");
    fs.writeFileSync(local, "#!/bin/sh\nexit 0\n");
    if (process.platform !== "win32") fs.chmodSync(local, 0o755);

    expect(localBinDirectories(dir)).toContain(binDir);
    const found = resolveLspCommand(
      "typescript-language-server",
      dir,
      "",
      process.platform,
    );
    if (process.platform !== "win32") expect(found).toBe(local);
    expect(resolveLspCommand("tnt-missing-server", dir, "")).toBeNull();
  });
});
