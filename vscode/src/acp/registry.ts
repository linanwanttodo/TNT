import { REGISTRY_AGENTS, type RegistryEntry } from "./registry.generated"
import type { AgentInfo } from "../../shared/protocol"

export const DEFAULT_ENABLED_AGENTS = ["claude-acp", "opencode", "pi-acp"]
export const DEFAULT_AGENT_ID = "opencode"

function platformKey(): string {
  const os = process.platform === "win32" ? "windows" : process.platform
  const arch = process.arch === "x64" ? "x86_64" : process.arch === "arm64" ? "aarch64" : process.arch
  return `${os}-${arch}`
}

export function registryEntry(id: string): RegistryEntry | undefined {
  return REGISTRY_AGENTS.find((entry) => entry.id === id)
}

/**
 * Resolves a registry agent into a spawnable command. Binary agents assume the
 * binary is already on PATH (or that the user points acp.json at it); download
 * installation comes with the relay phase.
 * shortcut: binary presets don't auto-download yet, add installer later.
 */
export function resolveRegistryAgent(id: string): AgentInfo | undefined {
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
    const key = platformKey()
    const target = dist.binary[key] ?? dist.binary[`${key}-musl`]
    if (target) {
      const command = target.cmd.replace(/^\.\//, "").split(/[\\/]/).pop() ?? target.cmd
      return {
        ...base,
        command,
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
