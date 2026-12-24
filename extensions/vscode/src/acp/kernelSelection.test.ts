import { execFileSync } from "child_process";
import fs from "fs";
import os from "os";
import path from "path";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import {
  checkKernelUpdate,
  chooseKernelCandidate,
  discoverSharedKernels,
  installKernelTarball,
  installedCliKernel,
  kernelAssetName,
  kernelReleaseUrl,
  listSharedKernelVersions,
  pathKernel,
  readKernelVersion,
  selectKernelLaunch,
} from "./kernelSelection";

let root: string;
let globalDir: string;

function writeKernel(packageDir: string, version: string): string {
  fs.mkdirSync(path.join(packageDir, "dist"), { recursive: true });
  fs.writeFileSync(
    path.join(packageDir, "package.json"),
    JSON.stringify({ name: "@tnt/cli", version }),
  );
  const entry = path.join(packageDir, "dist", "tnt.js");
  fs.writeFileSync(entry, "// kernel\n");
  return entry;
}

function bundledLaunch(version: string, dir: string) {
  const entry = writeKernel(path.join(dir, "package"), version);
  return {
    command: process.execPath,
    args: [entry, "--acp"],
    env: { ELECTRON_RUN_AS_NODE: "1" },
    entry,
    extractedTo: path.join(dir, "package"),
    version,
  };
}

beforeEach(() => {
  root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-kernel-select-"));
  globalDir = path.join(root, "tnt-home");
  fs.mkdirSync(globalDir, { recursive: true });
});

afterEach(() => {
  fs.rmSync(root, { recursive: true, force: true });
});

describe("kernel version resolution", () => {
  it("prefers a higher installed or cached kernel over the bundled copy", () => {
    const bundled = bundledLaunch("0.0.7", path.join(root, "ext"));
    writeKernel(path.join(globalDir, "kernel", "0.0.8", "package"), "0.0.8");
    writeKernel(path.join(globalDir, "cli", "package"), "0.0.9");
    const selection = selectKernelLaunch({ globalDir, bundled });
    expect(selection?.version).toBe("0.0.9");
    expect(selection?.source).toBe("installed");
    expect(selection?.launch.fallback?.version).toBe("0.0.7");
    expect(selection?.launch.fallback?.source).toBe("bundled");
  });

  it("falls back to the bundled copy when nothing newer exists", () => {
    const bundled = bundledLaunch("0.0.7", path.join(root, "ext"));
    writeKernel(path.join(globalDir, "kernel", "0.0.6", "package"), "0.0.6");
    const selection = selectKernelLaunch({ globalDir, bundled });
    expect(selection?.source).toBe("bundled");
    expect(selection?.launch.fallback).toBeUndefined();
  });

  it("lets a pinned version override the newest one", () => {
    const bundled = bundledLaunch("0.0.7", path.join(root, "ext"));
    writeKernel(path.join(globalDir, "kernel", "0.0.8", "package"), "0.0.8");
    writeKernel(path.join(globalDir, "kernel", "0.0.9", "package"), "0.0.9");
    const selection = selectKernelLaunch({
      globalDir,
      bundled,
      pinnedVersion: "0.0.8",
    });
    expect(selection?.version).toBe("0.0.8");
    expect(listSharedKernelVersions(globalDir)).toEqual(["0.0.9", "0.0.8"]);
  });

  it("discovers an installed CLI and a tnt on PATH", () => {
    const cliEntry = writeKernel(
      path.join(globalDir, "cli", "package"),
      "0.0.9",
    );
    expect(installedCliKernel(globalDir)?.version).toBe("0.0.9");
    expect(readKernelVersion(path.dirname(path.dirname(cliEntry)))).toBe(
      "0.0.9",
    );

    const bin = path.join(root, "bin");
    fs.mkdirSync(bin, { recursive: true });
    const entry = writeKernel(path.join(root, "path-pkg", "package"), "0.1.0");
    fs.symlinkSync(entry, path.join(bin, "tnt"));
    const found = pathKernel({ PATH: bin }, "linux");
    expect(found?.version).toBe("0.1.0");
    expect(found?.source).toBe("path");
  });

  it("decides versions the same way for tie-breaking on bundled", () => {
    const bundled = bundledLaunch("0.0.7", path.join(root, "ext"));
    writeKernel(path.join(globalDir, "kernel", "0.0.7", "package"), "0.0.7");
    const chosen = chooseKernelCandidate([
      ...discoverSharedKernels(globalDir),
      {
        source: "bundled",
        version: "0.0.7",
        entry: bundled.entry,
        command: bundled.command,
        args: bundled.args,
        env: bundled.env,
      },
    ]);
    expect(chosen?.source).toBe("bundled");
  });
});

describe("kernel update channel", () => {
  it("reports an available update against the shared release feed", async () => {
    expect(
      (await checkKernelUpdate("0.0.7", async () => "0.0.9")).updateAvailable,
    ).toBe(true);
    expect(
      (await checkKernelUpdate("0.0.9", async () => "0.0.9")).updateAvailable,
    ).toBe(false);
    expect(
      (await checkKernelUpdate("0.0.9", async () => null)).updateAvailable,
    ).toBe(false);
  });

  it("builds the same release asset URL as the CLI tarball", () => {
    expect(kernelAssetName("0.0.9", "linux", "x64")).toBe(
      "tnt-cli-v0.0.9-linux-x64.tar.gz",
    );
    expect(kernelReleaseUrl("v0.0.9", "linux", "x64")).toBe(
      "https://github.com/linanwanttodo/TNT/releases/download/v0.0.9/tnt-cli-v0.0.9-linux-x64.tar.gz",
    );
  });

  it("installs a kernel tarball into the shared directory and keeps old ones", () => {
    const source = path.join(root, "source");
    writeKernel(path.join(source, "package"), "0.0.8");
    const archive = path.join(root, "kernel.tar.gz");
    execFileSync("tar", ["-czf", archive, "-C", source, "package"]);
    const candidate = installKernelTarball(globalDir, "0.0.8", archive);
    expect(candidate.source).toBe("shared");
    expect(candidate.version).toBe("0.0.8");
    expect(fs.existsSync(candidate.entry)).toBe(true);
    expect(listSharedKernelVersions(globalDir)).toEqual(["0.0.8"]);
  });

  it("rejects a kernel tarball without the CLI entry", () => {
    const source = path.join(root, "bad");
    fs.mkdirSync(path.join(source, "package"), { recursive: true });
    fs.writeFileSync(
      path.join(source, "package", "package.json"),
      JSON.stringify({ version: "0.0.8" }),
    );
    const archive = path.join(root, "bad.tar.gz");
    execFileSync("tar", ["-czf", archive, "-C", source, "package"]);
    expect(() => installKernelTarball(globalDir, "0.0.8", archive)).toThrow(
      /invalid/,
    );
  });
});
