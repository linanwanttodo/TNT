/**
 * External agent kernel registry shared by every surface.
 *
 * The configuration shape is the one the shell uses: a list of
 * `{ id, name, command, args?, env? }` entries (the `tnt.acp.kernels`
 * editor setting, or `acp.kernels` in the CLI settings file). A meeting
 * member locks to one kernel id at creation; this module only resolves
 * that id to a launch command, it never picks a different kernel.
 *
 * Honesty rule: `installed` only means the launch command was found on
 * PATH. It says nothing about the agent being logged in or working;
 * that surfaces as an explicit member failure at run time.
 */

import fs from "fs";
import path from "path";

export interface KernelConfig {
  id: string;
  name: string;
  command: string;
  args?: string[];
  env?: Record<string, string>;
  /** Display label of the external tool this kernel was discovered from. */
  source?: string;
}

export interface KernelInfo {
  id: string;
  name: string;
  command: string;
  args: string[];
  installed: boolean;
  source?: string;
}

const KERNEL_ID_PATTERN = /^[a-zA-Z0-9][a-zA-Z0-9._-]*$/;

/** Validate one registry entry; throws with the reason when malformed. */
export function validateKernel(raw: unknown): KernelConfig {
  if (!raw || typeof raw !== "object") {
    throw new Error("Kernel definition is missing.");
  }
  const kernel = raw as Record<string, unknown>;
  const { id, name, command, args, env } = kernel;
  if (typeof id !== "string" || !KERNEL_ID_PATTERN.test(id)) {
    throw new Error(
      `Invalid kernel id "${String(id)}": use letters, digits, ".", "_" or "-".`,
    );
  }
  if (typeof name !== "string" || !name.trim()) {
    throw new Error(`Kernel "${id}" needs a non-empty name.`);
  }
  if (typeof command !== "string" || !command.trim()) {
    throw new Error(`Kernel "${id}" needs a non-empty command.`);
  }
  if (
    args !== undefined &&
    (!Array.isArray(args) || args.some((arg) => typeof arg !== "string"))
  ) {
    throw new Error(`Kernel "${id}" args must be an array of strings.`);
  }
  if (
    env !== undefined &&
    (typeof env !== "object" ||
      env === null ||
      Array.isArray(env) ||
      Object.values(env).some((value) => typeof value !== "string"))
  ) {
    throw new Error(`Kernel "${id}" env must be an object of string values.`);
  }
  return {
    id,
    name: name.trim(),
    command: command.trim(),
    ...(args && (args as string[]).length > 0
      ? { args: [...(args as string[])] }
      : {}),
    ...(env && Object.keys(env).length > 0
      ? { env: { ...(env as Record<string, string>) } }
      : {}),
  };
}

/**
 * Parse a registry value from settings. Malformed entries are reported in
 * `errors` and skipped, never silently repaired into a launchable kernel.
 * Later entries win on duplicate ids (project settings over user settings).
 */
export function parseKernelRegistry(raw: unknown): {
  kernels: KernelConfig[];
  errors: string[];
} {
  if (raw === undefined || raw === null) return { kernels: [], errors: [] };
  if (!Array.isArray(raw)) {
    return { kernels: [], errors: ["Kernel registry must be an array."] };
  }
  const byId = new Map<string, KernelConfig>();
  const errors: string[] = [];
  for (const entry of raw) {
    try {
      const kernel = validateKernel(entry);
      byId.set(kernel.id, kernel);
    } catch (error) {
      errors.push(error instanceof Error ? error.message : String(error));
    }
  }
  return { kernels: [...byId.values()], errors };
}

/** Whether `command` resolves to an executable on PATH (or by path). */
export function probeCommandOnPath(
  command: string,
  env: NodeJS.ProcessEnv = process.env,
  platform: NodeJS.Platform = process.platform,
): boolean {
  if (!command) return false;
  const extensions =
    platform === "win32"
      ? (env.PATHEXT ?? ".EXE;.CMD;.BAT;.COM").split(";").filter(Boolean)
      : [""];
  const isExecutable = (candidate: string): boolean => {
    try {
      fs.accessSync(candidate, fs.constants.X_OK);
      return fs.statSync(candidate).isFile();
    } catch {
      return false;
    }
  };
  if (command.includes("/") || command.includes(path.sep)) {
    return extensions.some((ext) => isExecutable(command + ext));
  }
  const dirs = (env.PATH ?? "").split(path.delimiter).filter(Boolean);
  return dirs.some((dir) =>
    extensions.some((ext) => isExecutable(path.join(dir, command + ext))),
  );
}

/** GUI/CLI-facing list. Env is stripped: it may hold secrets. */
export function listKernels(
  kernels: readonly KernelConfig[],
  probe: (command: string) => boolean = probeCommandOnPath,
): KernelInfo[] {
  return kernels.map((kernel) => ({
    id: kernel.id,
    name: kernel.name,
    command: kernel.command,
    args: kernel.args ?? [],
    installed: probe(kernel.command),
    ...(kernel.source ? { source: kernel.source } : {}),
  }));
}

/** Resolve a locked kernel id, or throw naming what is available. */
export function resolveKernel(
  kernels: readonly KernelConfig[],
  kernelId: string,
): KernelConfig {
  const kernel = kernels.find((candidate) => candidate.id === kernelId);
  if (!kernel) {
    const available = kernels.map((candidate) => candidate.id).join(", ");
    throw new Error(
      `Unknown agent kernel "${kernelId}". Configured kernels: ${available || "(none)"}. ` +
        "Add it to the kernel registry setting before starting the meeting.",
    );
  }
  return kernel;
}
