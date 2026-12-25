/**
 * ACP kernel registry: the native TNT kernel, shipped external presets, and
 * user-defined kernels from the `tnt.acp.kernels` VS Code setting.
 *
 * This module is deliberately free of `vscode` imports so it can be unit
 * tested; `VsCodeMessenger` injects configuration accessors backed by
 * `vscode.workspace.getConfiguration`.
 *
 * Honesty rules: `installed` only means the launch command was found on
 * PATH. The `npx`-launched presets report `installed` when `npx` exists,
 * with an `installHint` stating the agent package downloads on first run
 * and the underlying CLI still needs its own login. Nothing here pretends
 * an agent is installed or authenticated when it is not.
 */

import fs from "fs";
import path from "path";

import {
  discoverExternalAcpBackends,
  mergeDiscoveredKernels,
  type ExternalDiscoveryResult,
} from "core/acp/externalDiscovery";
import type { AcpKernelInfo } from "core/acp/types";

/** Must match the GUI's NATIVE_KERNEL_ID (gui acpTypes.ts). */
export const NATIVE_KERNEL_ID = "tnt";

export interface UserKernelConfig {
  id: string;
  name: string;
  command: string;
  args?: string[];
  env?: Record<string, string>;
}

interface PresetKernel {
  id: string;
  name: string;
  command: string;
  args: string[];
  /** Hint shown while the launch command is present on PATH. */
  presentHint: string;
  /** Hint shown when the launch command is missing from PATH. */
  missingHint: string;
}

/**
 * Shipped external kernels and how they are actually launched. Two
 * presets are reached through published ACP adapters via `npx`; the
 * third speaks ACP itself behind a flag.
 */
export const PRESET_KERNELS: readonly PresetKernel[] = [
  {
    id: "claude-code",
    name: "Claude Code",
    command: "npx",
    args: ["-y", "@zed-industries/claude-code-acp"],
    presentHint:
      "Runs via npx (@zed-industries/claude-code-acp); the package " +
      "downloads on first use and Claude Code must be logged in.",
    missingHint:
      "npx was not found on PATH. Install Node.js (which provides npx); " +
      "the Claude Code ACP adapter then downloads on first use and " +
      "Claude Code must be logged in.",
  },
  {
    id: "codex",
    name: "Codex",
    command: "npx",
    args: ["-y", "@zed-industries/codex-acp"],
    presentHint:
      "Runs via npx (@zed-industries/codex-acp); the package downloads " +
      "on first use and Codex must be logged in.",
    missingHint:
      "npx was not found on PATH. Install Node.js (which provides npx); " +
      "the Codex ACP adapter then downloads on first use and Codex must " +
      "be logged in.",
  },
  {
    id: "gemini",
    name: "Gemini CLI",
    command: "gemini",
    args: ["--experimental-acp"],
    presentHint:
      "Runs the Gemini CLI with --experimental-acp; it must be logged in.",
    missingHint:
      "The gemini command was not found on PATH. Install the Gemini CLI " +
      "and log in, then reopen the kernel list.",
  },
];

/**
 * Whether `command` resolves to an executable: an explicit path is checked
 * directly, a bare name is searched on PATH (with PATHEXT on Windows).
 */
export function probeCommandOnPath(
  command: string,
  env: NodeJS.ProcessEnv = process.env,
  platform: NodeJS.Platform = process.platform,
): boolean {
  if (!command) {
    return false;
  }
  // "" first on Windows: a path that already carries its extension
  // (`C:\Tools\agent.exe`) has to be probed as typed, not only with the
  // PATHEXT suffixes appended to it.
  const extensions =
    platform === "win32"
      ? [
          "",
          ...(env.PATHEXT ?? ".EXE;.CMD;.BAT;.COM").split(";").filter(Boolean),
        ]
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

export interface KernelRegistryDeps {
  getUserKernels: () => UserKernelConfig[];
  getDisabledKernelIds: () => string[];
  saveUserKernels: (kernels: UserKernelConfig[]) => Promise<void>;
  saveDisabledKernelIds: (ids: string[]) => Promise<void>;
  /** Injectable for tests; defaults to a real PATH probe. */
  probeCommand?: (command: string) => boolean;
  /** Whether to scan other tools' ACP configs. Defaults to true. */
  getDiscoverExternal?: () => boolean;
  /** Injectable for tests; defaults to the real local config scan. */
  discoverExternal?: () => ExternalDiscoveryResult;
}

const KERNEL_ID_PATTERN = /^[a-zA-Z0-9][a-zA-Z0-9._-]*$/;

export function validateUserKernel(kernel: UserKernelConfig): UserKernelConfig {
  if (!kernel || typeof kernel !== "object") {
    throw new Error("Kernel definition is missing.");
  }
  const { id, name, command, args, env } = kernel;
  if (typeof id !== "string" || !KERNEL_ID_PATTERN.test(id)) {
    throw new Error(
      `Invalid kernel id "${String(id)}": use letters, digits, ".", "_" or "-".`,
    );
  }
  if (id === NATIVE_KERNEL_ID || PRESET_KERNELS.some((p) => p.id === id)) {
    throw new Error(`Kernel id "${id}" is reserved by a built-in kernel.`);
  }
  if (typeof name !== "string" || !name.trim()) {
    throw new Error("Kernel name must not be empty.");
  }
  if (typeof command !== "string" || !command.trim()) {
    throw new Error("Kernel command must not be empty.");
  }
  if (
    args !== undefined &&
    (!Array.isArray(args) || args.some((arg) => typeof arg !== "string"))
  ) {
    throw new Error("Kernel args must be an array of strings.");
  }
  if (
    env !== undefined &&
    (typeof env !== "object" ||
      env === null ||
      Array.isArray(env) ||
      Object.values(env).some((value) => typeof value !== "string"))
  ) {
    throw new Error("Kernel env must be an object of string values.");
  }
  return {
    id,
    name: name.trim(),
    command: command.trim(),
    ...(args && args.length > 0 ? { args: [...args] } : {}),
    ...(env && Object.keys(env).length > 0 ? { env: { ...env } } : {}),
  };
}

/** Host-only launch view: like AcpKernelInfo plus the kernel's env.
 * Never send this to the webview - env values may be secrets. */
export interface KernelLaunchInfo extends AcpKernelInfo {
  env?: Record<string, string>;
}

export class KernelRegistry {
  constructor(private readonly deps: KernelRegistryDeps) {}

  private probe(command: string): boolean {
    return (this.deps.probeCommand ?? probeCommandOnPath)(command);
  }

  /** GUI-facing list. Env is stripped: it may hold secrets and the
   * webview has no need for it. */
  list(): AcpKernelInfo[] {
    return this.buildList(false);
  }

  private buildList(includeEnv: boolean): KernelLaunchInfo[] {
    const disabled = new Set(this.deps.getDisabledKernelIds());
    const kernels: KernelLaunchInfo[] = [
      {
        id: NATIVE_KERNEL_ID,
        name: "TNT",
        kind: "bundled",
        enabled: true,
        installed: true,
        builtin: true,
      },
    ];

    for (const preset of PRESET_KERNELS) {
      const installed = this.probe(preset.command);
      kernels.push({
        id: preset.id,
        name: preset.name,
        kind: "external",
        command: preset.command,
        args: [...preset.args],
        enabled: !disabled.has(preset.id),
        installed,
        installHint: installed ? preset.presentHint : preset.missingHint,
        builtin: true,
      });
    }

    const configuredKernels: UserKernelConfig[] = [];
    for (const raw of this.deps.getUserKernels()) {
      let kernel: UserKernelConfig;
      try {
        kernel = validateUserKernel(raw);
        configuredKernels.push(kernel);
      } catch {
        // A malformed settings entry must not break the whole list; it is
        // surfaced as a disabled, not-installed kernel with the reason.
        kernels.push({
          id: typeof raw?.id === "string" ? raw.id : "(invalid)",
          name: typeof raw?.name === "string" ? raw.name : "(invalid kernel)",
          kind: "external",
          command: typeof raw?.command === "string" ? raw.command : undefined,
          enabled: false,
          installed: false,
          installHint:
            "This tnt.acp.kernels entry is invalid; fix it in settings.",
          builtin: false,
        });
        continue;
      }
      const installed = this.probe(kernel.command);
      kernels.push({
        id: kernel.id,
        name: kernel.name,
        kind: "external",
        command: kernel.command,
        args: kernel.args ? [...kernel.args] : undefined,
        ...(includeEnv && kernel.env ? { env: { ...kernel.env } } : {}),
        enabled: !disabled.has(kernel.id),
        installed,
        installHint: installed
          ? undefined
          : `The command "${kernel.command}" was not found on PATH.`,
        builtin: false,
      });
    }

    const discoverExternal = this.deps.getDiscoverExternal?.() ?? true;
    if (discoverExternal) {
      const discovery = (
        this.deps.discoverExternal ?? (() => discoverExternalAcpBackends())
      )();
      const merged = mergeDiscoveredKernels({
        configured: configuredKernels,
        discovered: discovery.backends,
        reservedIds: [
          NATIVE_KERNEL_ID,
          ...PRESET_KERNELS.map((preset) => preset.id),
        ],
      });
      for (const kernel of merged.kernels.slice(configuredKernels.length)) {
        const installed = this.probe(kernel.command);
        kernels.push({
          id: kernel.id,
          name: kernel.name,
          kind: "external",
          command: kernel.command,
          args: kernel.args ? [...kernel.args] : undefined,
          ...(includeEnv && kernel.env ? { env: { ...kernel.env } } : {}),
          enabled: !disabled.has(kernel.id),
          installed,
          installHint: installed
            ? undefined
            : `The command "${kernel.command}" was not found on PATH.`,
          builtin: false,
          source: kernel.source,
        });
      }
    }

    return kernels;
  }

  /** Host-only lookup including env, for spawning. Do not forward the
   * result to the webview; use list() for anything GUI-facing. */
  getLaunchInfo(kernelId: string): KernelLaunchInfo | undefined {
    return this.buildList(true).find((kernel) => kernel.id === kernelId);
  }

  get(kernelId: string): AcpKernelInfo | undefined {
    return this.list().find((kernel) => kernel.id === kernelId);
  }

  async manage(request: {
    action: "add" | "remove" | "setEnabled";
    kernel?: UserKernelConfig;
    kernelId?: string;
    enabled?: boolean;
  }): Promise<AcpKernelInfo[]> {
    switch (request.action) {
      case "add": {
        if (!request.kernel) {
          throw new Error("add requires a kernel definition.");
        }
        const kernel = validateUserKernel(request.kernel);
        const existing = this.deps.getUserKernels();
        if (existing.some((candidate) => candidate.id === kernel.id)) {
          throw new Error(
            `A user kernel with id "${kernel.id}" already exists; remove it first.`,
          );
        }
        await this.deps.saveUserKernels([...existing, kernel]);
        break;
      }
      case "remove": {
        const kernelId = request.kernelId;
        if (!kernelId) {
          throw new Error("remove requires kernelId.");
        }
        if (
          kernelId === NATIVE_KERNEL_ID ||
          PRESET_KERNELS.some((preset) => preset.id === kernelId)
        ) {
          throw new Error(
            `Built-in kernel "${kernelId}" cannot be removed; disable it instead.`,
          );
        }
        const existing = this.deps.getUserKernels();
        if (!existing.some((candidate) => candidate.id === kernelId)) {
          const discovered = this.list().find(
            (candidate) => candidate.id === kernelId && candidate.source,
          );
          if (discovered) {
            throw new Error(
              `Kernel "${kernelId}" was discovered from ${discovered.source}; ` +
                "edit that tool's config or disable discovery instead.",
            );
          }
          throw new Error(`No user kernel with id "${kernelId}".`);
        }
        await this.deps.saveUserKernels(
          existing.filter((candidate) => candidate.id !== kernelId),
        );
        const disabled = this.deps.getDisabledKernelIds();
        if (disabled.includes(kernelId)) {
          await this.deps.saveDisabledKernelIds(
            disabled.filter((id) => id !== kernelId),
          );
        }
        break;
      }
      case "setEnabled": {
        const kernelId = request.kernelId;
        if (!kernelId || typeof request.enabled !== "boolean") {
          throw new Error("setEnabled requires kernelId and enabled.");
        }
        if (kernelId === NATIVE_KERNEL_ID) {
          throw new Error("The native TNT kernel cannot be disabled.");
        }
        if (!this.get(kernelId)) {
          throw new Error(`Unknown kernel "${kernelId}".`);
        }
        const disabled = new Set(this.deps.getDisabledKernelIds());
        if (request.enabled) {
          disabled.delete(kernelId);
        } else {
          disabled.add(kernelId);
        }
        await this.deps.saveDisabledKernelIds([...disabled]);
        break;
      }
      default:
        throw new Error(
          `Unknown manageKernel action "${String(request.action)}".`,
        );
    }
    return this.list();
  }
}
