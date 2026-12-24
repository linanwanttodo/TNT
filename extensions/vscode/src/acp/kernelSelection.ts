/**
 * The TNT kernel is shared between the CLI and the VS Code extension: the
 * extension ships a baseline copy, but a newer kernel installed or cached on
 * the machine wins. Candidates are discovered from the shared kernel directory
 * (`$TNT_GLOBAL_DIR/kernel/<version>/package`), an installed CLI
 * (`$TNT_GLOBAL_DIR/cli/package`) and a `tnt` command on PATH; the highest
 * version is selected, with the bundled copy winning ties.
 *
 * This module avoids `vscode` imports so it can be unit tested.
 */

import { execFileSync } from "child_process";
import fs from "fs";
import os from "os";
import path from "path";

import { compareVersions } from "core/startup/version";

import type { BundledAgentLaunch } from "./bundled";

export type KernelSource = "shared" | "installed" | "path" | "bundled";

export interface KernelCandidate {
  source: KernelSource;
  version: string;
  entry: string;
  command: string;
  args: string[];
  env: Record<string, string>;
}

export interface KernelSelectionOptions {
  globalDir: string;
  bundled: BundledAgentLaunch & { version?: string };
  /** A version pinned by the user; takes precedence when present. */
  pinnedVersion?: string;
  env?: NodeJS.ProcessEnv;
  platform?: NodeJS.Platform;
}

const EXTRACTED_PACKAGE = path.join("package", "package.json");

export function readKernelVersion(packageDir: string): string | null {
  try {
    const parsed = JSON.parse(
      fs.readFileSync(path.join(packageDir, "package.json"), "utf8"),
    ) as { version?: unknown };
    return typeof parsed.version === "string" && parsed.version.trim()
      ? parsed.version.trim()
      : null;
  } catch {
    return null;
  }
}

function packageDirOfEntry(entry: string): string {
  // <package>/dist/tnt.js -> <package>
  return path.dirname(path.dirname(entry));
}

function candidateFromPackageDir(
  packageDir: string,
  source: KernelSource,
): KernelCandidate | null {
  const entry = path.join(packageDir, "dist", "tnt.js");
  if (!fs.existsSync(entry)) {
    return null;
  }
  const version = readKernelVersion(packageDir);
  if (!version) {
    return null;
  }
  return {
    source,
    version,
    entry,
    command: process.execPath,
    args: [entry, "--acp"],
    env: { ELECTRON_RUN_AS_NODE: "1" },
  };
}

/** Cached kernels under `<globalDir>/kernel/<version>/package`. */
export function discoverSharedKernels(globalDir: string): KernelCandidate[] {
  const root = path.join(globalDir, "kernel");
  let names: string[];
  try {
    names = fs.readdirSync(root);
  } catch {
    return [];
  }
  const found: KernelCandidate[] = [];
  for (const name of names) {
    if (name.startsWith(".")) {
      continue;
    }
    const candidate = candidateFromPackageDir(
      path.join(root, name, "package"),
      "shared",
    );
    if (candidate) {
      found.push(candidate);
    }
  }
  return found;
}

/** The CLI installed by `install.sh` (`$TNT_GLOBAL_DIR/cli/package`). */
export function installedCliKernel(globalDir: string): KernelCandidate | null {
  return candidateFromPackageDir(
    path.join(globalDir, "cli", "package"),
    "installed",
  );
}

/** A `tnt` on PATH, resolved through symlinks to its package. */
export function pathKernel(
  env: NodeJS.ProcessEnv = process.env,
  platform: NodeJS.Platform = process.platform,
): KernelCandidate | null {
  const names = platform === "win32" ? ["tnt.cmd", "tnt.exe", "tnt"] : ["tnt"];
  const dirs = (env.PATH ?? "").split(path.delimiter).filter(Boolean);
  for (const dir of dirs) {
    for (const name of names) {
      let resolved: string;
      try {
        resolved = fs.realpathSync(path.join(dir, name));
      } catch {
        continue;
      }
      let cursor = path.dirname(resolved);
      for (let depth = 0; depth < 4; depth++) {
        const candidate = candidateFromPackageDir(cursor, "path");
        if (candidate) {
          return candidate;
        }
        const parent = path.dirname(cursor);
        if (parent === cursor) {
          break;
        }
        cursor = parent;
      }
    }
  }
  return null;
}

export function bundledKernelCandidate(
  bundled: BundledAgentLaunch & { version?: string },
): KernelCandidate | null {
  const version =
    bundled.version ?? readKernelVersion(packageDirOfEntry(bundled.entry));
  if (!version) {
    return null;
  }
  return {
    source: "bundled",
    version,
    entry: bundled.entry,
    command: bundled.command,
    args: bundled.args,
    env: bundled.env,
  };
}

export function chooseKernelCandidate(
  candidates: KernelCandidate[],
  pinnedVersion?: string,
): KernelCandidate | null {
  if (pinnedVersion) {
    const pinned = candidates.find(
      (candidate) => candidate.version === pinnedVersion,
    );
    if (pinned) {
      return pinned;
    }
  }
  let best: KernelCandidate | null = null;
  for (const candidate of candidates) {
    if (!best) {
      best = candidate;
      continue;
    }
    const comparison = compareVersions(best.version, candidate.version);
    if (comparison === "older") {
      best = candidate;
    } else if (
      comparison === "same" &&
      candidate.source === "bundled" &&
      best.source !== "bundled"
    ) {
      best = candidate;
    }
  }
  return best;
}

/**
 * Discovers every kernel copy on this machine and selects the one to launch.
 * The returned `fallback` is always the bundled kernel (when a different
 * candidate won), so an incompatible newer kernel can fall back with a notice.
 */
export function selectKernelLaunch(options: KernelSelectionOptions): {
  launch: BundledAgentLaunch;
  version: string;
  source: KernelSource;
} | null {
  const bundled = bundledKernelCandidate(options.bundled);
  const candidates = [
    ...discoverSharedKernels(options.globalDir),
    ...(installedCliKernel(options.globalDir)
      ? [installedCliKernel(options.globalDir)!]
      : []),
    ...(pathKernel(options.env, options.platform)
      ? [pathKernel(options.env, options.platform)!]
      : []),
    ...(bundled ? [bundled] : []),
  ];
  const chosen = chooseKernelCandidate(candidates, options.pinnedVersion);
  if (!chosen) {
    return null;
  }
  const launch: BundledAgentLaunch = {
    command: chosen.command,
    args: chosen.args,
    env: chosen.env,
    entry: chosen.entry,
    extractedTo: packageDirOfEntry(chosen.entry),
    version: chosen.version,
    source: chosen.source,
    ...(bundled && chosen.source !== "bundled"
      ? {
          fallback: {
            command: bundled.command,
            args: bundled.args,
            env: bundled.env,
            entry: bundled.entry,
            extractedTo: packageDirOfEntry(bundled.entry),
            version: bundled.version,
            source: "bundled",
          },
        }
      : {}),
  };
  return { launch, version: chosen.version, source: chosen.source };
}

/** Shared-kernel versions present on disk, newest first (for rollback). */
export function listSharedKernelVersions(globalDir: string): string[] {
  return discoverSharedKernels(globalDir)
    .map((candidate) => candidate.version)
    .sort((a, b) => (compareVersions(a, b) === "older" ? 1 : -1));
}

export interface KernelUpdateCheck {
  updateAvailable: boolean;
  latest: string | null;
}

/** Same release feed the CLI's update check uses. */
export function checkKernelUpdate(
  currentVersion: string,
  fetchLatest: () => Promise<string | null>,
): Promise<KernelUpdateCheck> {
  return fetchLatest().then((latest) => ({
    updateAvailable:
      Boolean(latest) &&
      compareVersions(currentVersion, latest as string) === "older",
    latest: latest ?? null,
  }));
}

export function kernelAssetName(
  version: string,
  platform: NodeJS.Platform = process.platform,
  arch: string = process.arch,
): string {
  const normalized = version.replace(/^v/, "");
  return `tnt-cli-v${normalized}-${platform}-${arch}.tar.gz`;
}

export function kernelReleaseUrl(
  version: string,
  platform: NodeJS.Platform = process.platform,
  arch: string = process.arch,
): string {
  const normalized = version.replace(/^v/, "");
  return (
    `https://github.com/linanwanttodo/TNT/releases/download/v${normalized}/` +
    kernelAssetName(normalized, platform, arch)
  );
}

function extractArchive(archive: string, destination: string): void {
  try {
    execFileSync("tar", ["-xzf", archive, "-C", destination], {
      stdio: ["ignore", "ignore", "pipe"],
    });
  } catch (error) {
    const stderr = (error as { stderr?: Uint8Array } | undefined)?.stderr
      ?.toString()
      ?.trim();
    throw new Error(
      `Could not extract the TNT kernel archive ${archive}: ` +
        `${stderr || (error instanceof Error ? error.message : String(error))}`,
    );
  }
}

/**
 * Installs a downloaded kernel tarball into the shared kernel directory,
 * keeping earlier versions on disk so a newer kernel can be rolled back.
 */
export function installKernelTarball(
  globalDir: string,
  version: string,
  tarballPath: string,
): KernelCandidate {
  const normalized = version.replace(/^v/, "");
  if (!/^[0-9A-Za-z][0-9A-Za-z._+-]*$/.test(normalized)) {
    throw new Error(`Invalid kernel version "${version}".`);
  }
  const root = path.join(globalDir, "kernel");
  const target = path.join(root, normalized);
  const staging = path.join(
    root,
    `.staging-${process.pid}-${Date.now().toString(36)}`,
  );
  fs.mkdirSync(staging, { recursive: true });
  try {
    extractArchive(tarballPath, staging);
    const candidate = candidateFromPackageDir(
      path.join(staging, "package"),
      "shared",
    );
    if (!candidate) {
      throw new Error(
        `The kernel archive is invalid: it does not contain package/dist/tnt.js and a version.`,
      );
    }
    fs.rmSync(target, { recursive: true, force: true });
    fs.renameSync(staging, target);
    const entry = path.join(target, "package", "dist", "tnt.js");
    return {
      ...candidate,
      version: normalized,
      entry,
      args: [entry, "--acp"],
    };
  } catch (error) {
    fs.rmSync(staging, { recursive: true, force: true });
    throw error;
  }
}

/**
 * Downloads and installs a kernel release into the shared kernel directory.
 * The downloader is injectable for tests.
 */
export async function installKernelUpdate(
  globalDir: string,
  version: string,
  options: {
    platform?: NodeJS.Platform;
    arch?: string;
    download?: (url: string, destination: string) => Promise<void>;
    tmpDir?: string;
  } = {},
): Promise<KernelCandidate> {
  const url = kernelReleaseUrl(
    version,
    options.platform ?? process.platform,
    options.arch ?? process.arch,
  );
  const dir =
    options.tmpDir ?? fs.mkdtempSync(path.join(os.tmpdir(), "tnt-kernel-"));
  const file = path.join(
    dir,
    kernelAssetName(
      version,
      options.platform ?? process.platform,
      options.arch ?? process.arch,
    ),
  );
  fs.mkdirSync(dir, { recursive: true });
  try {
    if (options.download) {
      await options.download(url, file);
    } else {
      const response = await fetch(url);
      if (!response.ok) {
        throw new Error(
          `Kernel download failed (${response.status}) for ${url}.`,
        );
      }
      fs.writeFileSync(file, Buffer.from(await response.arrayBuffer()));
    }
    return installKernelTarball(globalDir, version, file);
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
}
