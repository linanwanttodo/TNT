import { execFileSync } from "child_process";
import fs from "fs";
import os from "os";
import path from "path";

import { afterEach, beforeEach, describe, expect, it } from "vitest";

import {
  bundledAgentArchivePath,
  BundledAgentError,
  prepareBundledAgent,
} from "./bundled";
import { AcpClient } from "./client";

const MOCK_AGENT = path.join(__dirname, "mockAgent.mjs");

let root: string;
let extensionPath: string;
let storageDir: string;

function buildArchive(files: Record<string, string>): string {
  const source = fs.mkdtempSync(path.join(root, "archive-src-"));
  for (const [relative, content] of Object.entries(files)) {
    const target = path.join(source, relative);
    fs.mkdirSync(path.dirname(target), { recursive: true });
    fs.writeFileSync(target, content, "utf8");
  }
  const archive = bundledAgentArchivePath(extensionPath);
  fs.mkdirSync(path.dirname(archive), { recursive: true });
  execFileSync("tar", ["-czf", archive, "-C", source, "package"]);
  return archive;
}

function makeValidArchive(): string {
  return buildArchive({
    "package/package.json": JSON.stringify({
      name: "@tnt/cli",
      version: "0.0.7",
    }),
    "package/dist/tnt.js": fs.readFileSync(MOCK_AGENT, "utf8"),
  });
}

beforeEach(() => {
  root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-bundled-"));
  extensionPath = path.join(root, "extension");
  storageDir = path.join(root, "storage");
  fs.mkdirSync(extensionPath, { recursive: true });
});

afterEach(() => {
  fs.rmSync(root, { recursive: true, force: true });
});

describe("prepareBundledAgent", () => {
  it("extracts the archive and plans an Electron-as-Node stdio launch", () => {
    makeValidArchive();
    const launch = prepareBundledAgent({
      extensionPath,
      storageDir,
      extensionVersion: "0.0.7",
    });
    expect(launch.command).toBe(process.execPath);
    expect(launch.args).toEqual([launch.entry, "--acp"]);
    expect(launch.env).toEqual({ ELECTRON_RUN_AS_NODE: "1" });
    expect(fs.existsSync(launch.entry)).toBe(true);
    expect(launch.extractedTo.startsWith(storageDir)).toBe(true);

    const again = prepareBundledAgent({
      extensionPath,
      storageDir,
      extensionVersion: "0.0.7",
    });
    expect(again.entry).toBe(launch.entry);
  });

  it("reports a missing archive with the expected path", () => {
    expect(() =>
      prepareBundledAgent({
        extensionPath,
        storageDir,
        extensionVersion: "0.0.7",
      }),
    ).toThrowError(BundledAgentError);
    expect(() =>
      prepareBundledAgent({
        extensionPath,
        storageDir,
        extensionVersion: "0.0.7",
      }),
    ).toThrow(/Reinstall the extension/);
  });

  it("reports an unreadable archive instead of leaving a broken agent", () => {
    const archive = bundledAgentArchivePath(extensionPath);
    fs.mkdirSync(path.dirname(archive), { recursive: true });
    fs.writeFileSync(archive, "not a tar archive");
    expect(() =>
      prepareBundledAgent({
        extensionPath,
        storageDir,
        extensionVersion: "0.0.7",
      }),
    ).toThrow(/Could not extract the bundled TNT agent archive/);
  });

  it("rejects an archive that lacks the CLI entry", () => {
    buildArchive({ "package/package.json": "{}" });
    expect(() =>
      prepareBundledAgent({
        extensionPath,
        storageDir,
        extensionVersion: "0.0.7",
      }),
    ).toThrow(/does not contain package\/dist\/tnt\.js/);
  });

  it("rejects an archive that expands past the extraction limit and cleans up", () => {
    buildArchive({
      "package/dist/tnt.js": "x".repeat(4096),
    });
    expect(() =>
      prepareBundledAgent({
        extensionPath,
        storageDir,
        extensionVersion: "0.0.7",
        maxExtractedBytes: 1024,
      }),
    ).toThrow(/over the 1024 byte limit/);
    const root = path.join(storageDir, "bundled-agent");
    const leftovers = fs
      .readdirSync(root)
      .filter((name) => name.startsWith(".staging-"));
    expect(leftovers).toEqual([]);
  });

  it("leaves a concurrent window's fresh staging directory alone", () => {
    makeValidArchive();
    const staging = path.join(storageDir, "bundled-agent", ".staging-other");
    fs.mkdirSync(staging, { recursive: true });
    const stale = path.join(storageDir, "bundled-agent", ".staging-old");
    fs.mkdirSync(stale, { recursive: true });
    const past = new Date(Date.now() - 2 * 60 * 60 * 1000);
    fs.utimesSync(stale, past, past);
    prepareBundledAgent({
      extensionPath,
      storageDir,
      extensionVersion: "0.0.7",
    });
    expect(fs.existsSync(staging)).toBe(true);
    expect(fs.existsSync(stale)).toBe(false);
  });

  it("drops previously extracted versions", () => {
    makeValidArchive();
    const old = path.join(storageDir, "bundled-agent", "v0.0.6");
    fs.mkdirSync(old, { recursive: true });
    prepareBundledAgent({
      extensionPath,
      storageDir,
      extensionVersion: "0.0.7",
    });
    expect(fs.existsSync(old)).toBe(false);
  });

  it("starts the extracted agent over stdio ACP", async () => {
    makeValidArchive();
    const launch = prepareBundledAgent({
      extensionPath,
      storageDir,
      extensionVersion: "0.0.7",
    });
    const client = new AcpClient({
      command: launch.command,
      args: launch.args,
      env: launch.env,
      cwd: root,
      onNotification: () => undefined,
      onRequest: async () => ({}),
    });
    try {
      const result = await client.initialize();
      expect(result.protocolVersion).toBe(1);
      expect(result.agentInfo?.name).toBe("mock-acp-agent");
    } finally {
      client.dispose();
    }
  });
});
