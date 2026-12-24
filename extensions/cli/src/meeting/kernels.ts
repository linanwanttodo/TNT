/**
 * CLI side of the external kernel registry: `acp.kernels` in the user
 * settings file, overridden per-id by the project settings file. The
 * entry shape matches the editor setting `tnt.acp.kernels`, so a kernel
 * configured once is the same kernel on both surfaces.
 *
 * Unless `acp.discoverExternal` is false, ACP agents configured in Zed,
 * JetBrains Air, `~/.jetbrains/acp.json` and Android Studio are appended
 * to the list, tagged with the tool they came from. Those files are only
 * read; TNT never writes them.
 */

import fs from "fs";
import os from "os";
import path from "path";

import {
  discoverExternalAcpBackends,
  mergeDiscoveredKernels,
} from "core/acp/externalDiscovery.js";
import {
  parseKernelRegistry,
  type KernelConfig,
} from "core/meeting/node/index.js";
import { globalDir } from "core/util/globalDir.js";

interface SettingsKernels {
  kernels: KernelConfig[];
  errors: string[];
  discoverExternal?: boolean;
}

function readKernelsFrom(file: string): SettingsKernels {
  let parsed: unknown;
  try {
    parsed = JSON.parse(fs.readFileSync(file, "utf8"));
  } catch {
    return { kernels: [], errors: [] }; // No file, no kernels; not an error.
  }
  const acp = (
    parsed as { acp?: { kernels?: unknown; discoverExternal?: unknown } }
  )?.acp;
  const result = parseKernelRegistry(acp?.kernels);
  return {
    kernels: result.kernels,
    errors: result.errors,
    ...(typeof acp?.discoverExternal === "boolean"
      ? { discoverExternal: acp.discoverExternal }
      : {}),
  };
}

export function loadMeetingKernels(
  cwd: string = process.cwd(),
  options: { homeDir?: string } = {},
): {
  kernels: KernelConfig[];
  errors: string[];
} {
  const home = options.homeDir ?? os.homedir();
  const user = readKernelsFrom(path.join(globalDir(home), "settings.json"));
  const project = readKernelsFrom(path.join(cwd, ".tnt", "settings.json"));
  const byId = new Map<string, KernelConfig>();
  for (const kernel of [...user.kernels, ...project.kernels]) {
    byId.set(kernel.id, kernel);
  }
  const configured = [...byId.values()];
  const errors = [...user.errors, ...project.errors];
  const discoverExternal =
    project.discoverExternal ?? user.discoverExternal ?? true;
  if (!discoverExternal) {
    return { kernels: configured, errors };
  }
  const discovery = discoverExternalAcpBackends({ homeDir: home });
  const merged = mergeDiscoveredKernels({
    configured,
    discovered: discovery.backends,
  });
  return {
    kernels: merged.kernels,
    errors: [...errors, ...discovery.warnings],
  };
}
