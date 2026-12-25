/**
 * The TNT agent bundled into the extension package. The vsix carries the CLI
 * release tarball under `agent/tnt-cli.tar.gz`; on first use it is extracted
 * into the extension's global storage and launched as a child process through
 * VS Code's own Electron binary (`ELECTRON_RUN_AS_NODE=1`), so users do not
 * need a separate Node install or a PATH `tnt`.
 */

import { execFileSync } from "child_process";
import crypto from "crypto";
import fs from "fs";
import path from "path";

export const BUNDLED_AGENT_DIR = "agent";
export const BUNDLED_AGENT_TARBALL = "tnt-cli.tar.gz";
/** Extracted archive ceiling; a corrupt or hostile vsix fails instead of filling the disk. */
export const MAX_BUNDLED_AGENT_BYTES = 512 * 1024 * 1024;
/** Another window's staging directory younger than this is still being extracted into. */
const STAGING_STALE_MS = 60 * 60 * 1000;
const BUNDLED_AGENT_ENTRY = path.join("package", "dist", "tnt.js");

/** A launchable built-in agent: enough for `AcpClient` to spawn it. */
export interface BundledAgentLaunch {
  command: string;
  args: string[];
  env: Record<string, string>;
  /** Absolute path of the extracted `dist/tnt.js` entry. */
  entry: string;
  /** Directory the archive was extracted into. */
  extractedTo: string;
  /** Kernel version reported by this copy. */
  version?: string;
  /** Where this copy came from when resolution picked a newer kernel. */
  source?: "shared" | "installed" | "path" | "bundled";
  /** The bundled copy to fall back to when this kernel is incompatible. */
  fallback?: BundledAgentLaunch;
}

export class BundledAgentError extends Error {
  constructor(message: string) {
    super(message);
    this.name = "BundledAgentError";
  }
}

export function bundledAgentArchivePath(extensionPath: string): string {
  return path.join(extensionPath, BUNDLED_AGENT_DIR, BUNDLED_AGENT_TARBALL);
}

export interface PrepareBundledAgentOptions {
  extensionPath: string;
  /** Extension global storage directory (writable). */
  storageDir: string;
  /** Extension version; a new version re-extracts the archive once. */
  extensionVersion: string;
  /** Override for tests; defaults to the current process binary. */
  execPath?: string;
  /** Override for tests; defaults to MAX_BUNDLED_AGENT_BYTES. */
  maxExtractedBytes?: number;
}

/**
 * Resolves the bundled agent archive, extracting it when needed, and returns
 * the spawn plan for the ACP supervisor. Throws `BundledAgentError` with an
 * actionable message when the archive is missing or unusable.
 */
export function prepareBundledAgent(
  options: PrepareBundledAgentOptions,
): BundledAgentLaunch {
  const archive = bundledAgentArchivePath(options.extensionPath);
  let stat: fs.Stats;
  try {
    stat = fs.statSync(archive);
  } catch {
    throw new BundledAgentError(
      `The bundled TNT agent is missing from this extension (expected ` +
        `${archive}). Reinstall the extension to restore it.`,
    );
  }
  if (!stat.isFile() || stat.size === 0) {
    throw new BundledAgentError(
      `The bundled TNT agent archive at ${archive} is empty. Reinstall the ` +
        `extension to restore it.`,
    );
  }

  const root = path.join(options.storageDir, "bundled-agent");
  const versionTag = options.extensionVersion.replace(/[^\w.-]+/g, "_");
  const target = path.join(root, `v${versionTag}`);
  const marker = `${options.extensionVersion}:${stat.size}:${Math.round(stat.mtimeMs)}`;
  const markerFile = path.join(target, ".ready");
  const entry = path.join(target, BUNDLED_AGENT_ENTRY);

  let ready = false;
  try {
    ready =
      fs.readFileSync(markerFile, "utf8").trim() === marker &&
      fs.existsSync(entry);
  } catch {
    ready = false;
  }
  if (!ready) {
    extractInto(
      archive,
      root,
      target,
      marker,
      markerFile,
      options.maxExtractedBytes ?? MAX_BUNDLED_AGENT_BYTES,
    );
  }

  return {
    command: options.execPath ?? process.execPath,
    args: [entry, "--acp"],
    env: { ELECTRON_RUN_AS_NODE: "1" },
    entry,
    extractedTo: target,
  };
}

function extractInto(
  archive: string,
  root: string,
  target: string,
  marker: string,
  markerFile: string,
  maxBytes: number,
): void {
  fs.mkdirSync(root, { recursive: true });
  const staging = path.join(
    root,
    `.staging-${process.pid}-${crypto.randomBytes(4).toString("hex")}`,
  );
  fs.mkdirSync(staging, { recursive: true });
  try {
    extractArchive(archive, staging);
    const extractedBytes = directorySize(staging);
    if (extractedBytes > maxBytes) {
      throw new BundledAgentError(
        `The bundled TNT agent archive at ${archive} expands to ` +
          `${extractedBytes} bytes, over the ${maxBytes} byte limit. ` +
          `Reinstall the extension.`,
      );
    }
    const entry = path.join(staging, BUNDLED_AGENT_ENTRY);
    if (!fs.existsSync(entry)) {
      throw new BundledAgentError(
        `The bundled TNT agent archive at ${archive} is invalid: it does not ` +
          `contain ${BUNDLED_AGENT_ENTRY}. Reinstall the extension.`,
      );
    }
    fs.rmSync(target, { recursive: true, force: true });
    fs.renameSync(staging, target);
    fs.writeFileSync(markerFile, marker, "utf8");
  } catch (error) {
    fs.rmSync(staging, { recursive: true, force: true });
    throw error;
  }
  removeOtherVersions(root, path.basename(target));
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
    const reason =
      stderr ||
      (error instanceof Error ? error.message : String(error)) ||
      "tar failed";
    throw new BundledAgentError(
      `Could not extract the bundled TNT agent archive at ${archive}: ` +
        `${reason}. Reinstall the extension, or check that the system ` +
        `"tar" command is available.`,
    );
  }
}

function directorySize(dir: string): number {
  let total = 0;
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) {
      total += directorySize(full);
    } else if (entry.isFile()) {
      total += fs.statSync(full).size;
    }
  }
  return total;
}

function removeOtherVersions(root: string, keep: string): void {
  let entries: fs.Dirent[];
  try {
    entries = fs.readdirSync(root, { withFileTypes: true });
  } catch {
    return;
  }
  const now = Date.now();
  for (const entry of entries) {
    if (!entry.isDirectory() || entry.name === keep) {
      continue;
    }
    const full = path.join(root, entry.name);
    if (entry.name.startsWith(".staging-")) {
      // A concurrent window may still be extracting into its own staging
      // directory; only clear ones old enough to be abandoned.
      try {
        if (now - fs.statSync(full).mtimeMs < STAGING_STALE_MS) {
          continue;
        }
      } catch {
        continue;
      }
      fs.rmSync(full, { recursive: true, force: true });
      continue;
    }
    if (entry.name.startsWith("v")) {
      fs.rmSync(full, { recursive: true, force: true });
    }
  }
}
