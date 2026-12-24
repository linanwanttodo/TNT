import fs from "fs";
import os from "os";
import path from "path";

import { formatStorageBytes, listStorageFiles } from "./usage.js";

/**
 * Uninstall planning and execution for the CLI. Default removes only the
 * installed program (so a later reinstall keeps settings and history);
 * `purge` removes the whole state directory, configuration included.
 */

export interface UninstallOptions {
  /** State directory (`~/.tnt` by default). */
  root?: string;
  home?: string;
  platform?: NodeJS.Platform;
  env?: Record<string, string | undefined>;
  purge?: boolean;
}

export interface UninstallPlan {
  root: string;
  purge: boolean;
  installDirs: { path: string; exists: boolean }[];
  binLinks: { path: string; exists: boolean }[];
  dataRoot: string;
  dataBytes: number;
  dataFileCount: number;
}

export interface UninstallResult {
  removed: { path: string; kind: "install" | "bin" | "data" }[];
  keptDataBytes: number;
  errors: { path: string; message: string }[];
}

function pathExists(target: string): boolean {
  try {
    fs.lstatSync(target);
    return true;
  } catch {
    return false;
  }
}

export function planUninstall(options: UninstallOptions): UninstallPlan {
  const home = options.home ?? os.homedir();
  const root = options.root ?? path.join(home, ".tnt");
  const platform = options.platform ?? process.platform;
  const env = options.env ?? process.env;
  const binDir = env.TNT_CLI_BIN_DIR || path.join(home, ".local", "bin");
  const installDirs: string[] = [];
  if (platform === "win32") {
    const localAppData =
      env.LOCALAPPDATA || path.join(home, "AppData", "Local");
    installDirs.push(
      env.TNT_CLI_HOME
        ? env.TNT_CLI_HOME
        : path.join(localAppData, "tnt", "cli"),
    );
  } else {
    installDirs.push(
      env.TNT_CLI_HOME ? env.TNT_CLI_HOME : path.join(root, "cli"),
    );
    installDirs.push(path.join(home, ".local", "share", "tnt-cli"));
  }
  const uniqueInstallDirs = [...new Set(installDirs)].filter(
    (installDir) => path.resolve(installDir) !== path.resolve(root),
  );
  const binLinks =
    platform === "win32"
      ? uniqueInstallDirs.map((installDir) => path.join(installDir, "tnt.cmd"))
      : [path.join(binDir, "tnt")];
  const dataFiles = listStorageFiles(root).filter(
    (file) => file.category !== "install",
  );
  return {
    root,
    purge: Boolean(options.purge),
    installDirs: uniqueInstallDirs.map((installDir) => ({
      path: installDir,
      exists: pathExists(installDir),
    })),
    binLinks: [...new Set(binLinks)].map((link) => ({
      path: link,
      exists: pathExists(link),
    })),
    dataRoot: root,
    dataBytes: dataFiles.reduce((sum, file) => sum + file.sizeBytes, 0),
    dataFileCount: dataFiles.length,
  };
}

function assertSafeDataRoot(root: string): void {
  const resolved = path.resolve(root);
  const home = path.resolve(os.homedir());
  if (
    resolved === path.parse(resolved).root ||
    resolved === home ||
    resolved.length < 4
  ) {
    throw new Error(`refusing to remove unsafe state directory: ${resolved}`);
  }
}

export function runUninstall(
  plan: UninstallPlan,
  options: { dryRun?: boolean } = {},
): UninstallResult {
  const dryRun = options.dryRun ?? false;
  const result: UninstallResult = {
    removed: [],
    keptDataBytes: 0,
    errors: [],
  };
  const remove = (target: string, kind: "install" | "bin" | "data"): void => {
    if (dryRun) {
      result.removed.push({ path: target, kind });
      return;
    }
    try {
      fs.rmSync(target, { recursive: true, force: true });
      result.removed.push({ path: target, kind });
    } catch (error) {
      result.errors.push({
        path: target,
        message: error instanceof Error ? error.message : String(error),
      });
    }
  };

  for (const link of plan.binLinks) {
    if (link.exists) remove(link.path, "bin");
  }
  for (const installDir of plan.installDirs) {
    if (installDir.exists) remove(installDir.path, "install");
  }

  if (plan.purge) {
    try {
      assertSafeDataRoot(plan.root);
      if (pathExists(plan.root)) remove(plan.root, "data");
    } catch (error) {
      result.errors.push({
        path: plan.root,
        message: error instanceof Error ? error.message : String(error),
      });
    }
  } else {
    result.keptDataBytes = plan.dataBytes;
  }
  return result;
}

export function formatUninstallPlan(plan: UninstallPlan): string {
  const lines: string[] = [];
  lines.push(`State directory: ${plan.root}`);
  lines.push(
    plan.purge
      ? "Mode: uninstall and purge all local data (--purge)"
      : "Mode: uninstall the program only; settings, sessions and index are kept",
  );
  lines.push("Will remove:");
  const installDirs = plan.installDirs.filter((entry) => entry.exists);
  const binLinks = plan.binLinks.filter((entry) => entry.exists);
  if (installDirs.length === 0 && binLinks.length === 0) {
    lines.push("  (no installed CLI program found)");
  }
  for (const installDir of installDirs) {
    lines.push(`  install  ${installDir.path}`);
  }
  for (const link of binLinks) {
    lines.push(`  command  ${link.path}`);
  }
  if (plan.purge) {
    lines.push(
      `  data     ${plan.dataRoot} (${plan.dataFileCount} files, ${formatStorageBytes(plan.dataBytes)})`,
    );
  } else {
    lines.push(
      `Kept: ${plan.dataRoot} (${plan.dataFileCount} files, ${formatStorageBytes(plan.dataBytes)})`,
    );
    lines.push(
      "Run `tnt uninstall --purge` to delete configuration and every stored session.",
    );
  }
  return lines.join("\n");
}
