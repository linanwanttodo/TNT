/**
 * CLI side of the external kernel registry: `acp.kernels` in the user
 * settings file, overridden per-id by the project settings file. The
 * entry shape matches the editor setting `tnt.acp.kernels`, so a kernel
 * configured once is the same kernel on both surfaces.
 */

import fs from "fs";
import path from "path";

import {
  parseKernelRegistry,
  type KernelConfig,
} from "core/meeting/node/index.js";

import { globalDir } from "../config/globalDir.js";

function readKernelsFrom(file: string): {
  kernels: KernelConfig[];
  errors: string[];
} {
  let parsed: unknown;
  try {
    parsed = JSON.parse(fs.readFileSync(file, "utf8"));
  } catch {
    return { kernels: [], errors: [] }; // No file, no kernels; not an error.
  }
  const acp = (parsed as { acp?: { kernels?: unknown } })?.acp;
  return parseKernelRegistry(acp?.kernels);
}

export function loadMeetingKernels(cwd: string = process.cwd()): {
  kernels: KernelConfig[];
  errors: string[];
} {
  const user = readKernelsFrom(path.join(globalDir(), "settings.json"));
  const project = readKernelsFrom(path.join(cwd, ".tnt", "settings.json"));
  const byId = new Map<string, KernelConfig>();
  for (const kernel of [...user.kernels, ...project.kernels]) {
    byId.set(kernel.id, kernel);
  }
  return {
    kernels: [...byId.values()],
    errors: [...user.errors, ...project.errors],
  };
}
