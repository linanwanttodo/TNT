import { existsSync } from "node:fs"
import { basename, join } from "node:path"
import { REGISTRY_AGENTS, type RegistryEntry } from "./registry.generated"
import type { AgentInfo } from "../../shared/protocol"

export const DEFAULT_ENABLED_AGENTS = ["claude-acp", "opencode", "pi-acp"]
export const DEFAULT_AGENT_ID = "opencode"

export function platformKey(): string {
  const os = process.platform === "win32" ? "windows" : process.platform
  const arch = process.arch === "x64" ? "x86_64" : process.arch === "arm64" ? "aarch64" : process.arch
  return `${os}-${arch}`
}

export type RegistryBinaryTarget = NonNullable<RegistryEntry["distribution"]["binary"]>[string]

export function binaryTarget(entry: RegistryEntry): RegistryBinaryTarget | undefined {
  const key = platformKey()
  return entry.distribution.binary?.[key] ?? entry.distribution.binary?.[`${key}-musl`]
}

export function binaryFileName(target: RegistryBinaryTarget): string {
  return basename(target.cmd.replace(/\\/g, "/"))
}

export function binaryInstallPath(root: string, entry: RegistryEntry, target: RegistryBinaryTarget): string {
  return join(root, entry.id, entry.version || "latest", binaryFileName(target))
}

export function registryEntry(id: string): RegistryEntry | undefined {
  return REGISTRY_AGENTS.find((entry) => entry.id === id)
}

/**
 * Resolves a registry agent into a spawnable command. Binary agents prefer the
 * copy installed under `binariesRoot`; otherwise they resolve to the binary
 * name on PATH and the controller downloads them on first use.
 */
export function resolveRegistryAgent(id: string, binariesRoot?: string): AgentInfo | undefined {
  const entry = registryEntry(id)
  if (!entry) return undefined
  const dist = entry.distribution
  const base = {
    id: entry.id,
    name: entry.name,
    description: entry.description,
    source: "registry" as const,
    repository: entry.repository,
  }

  if (dist.npx) {
    return {
      ...base,
      command: process.platform === "win32" ? "npx.cmd" : "npx",
      args: ["-y", dist.npx.package, ...dist.npx.args],
      env: dist.npx.env,
    }
  }

  if (dist.uvx) {
    return {
      ...base,
      command: "uvx",
      args: [dist.uvx.package, ...dist.uvx.args],
      env: dist.uvx.env,
    }
  }

  if (dist.binary) {
    const target = binaryTarget(entry)
    if (target) {
      const installed = binariesRoot ? binaryInstallPath(binariesRoot, entry, target) : undefined
      return {
        ...base,
        command: installed && existsSync(installed) ? installed : binaryFileName(target),
        args: target.args,
      }
    }
  }

  return {
    ...base,
    command: entry.id,
    args: [],
  }
}

export function allRegistryAgentsInfo(): { id: string; name: string; description: string }[] {
  return REGISTRY_AGENTS.map(({ id, name, description }) => ({ id, name, description }))
}
