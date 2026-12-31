import { existsSync, mkdirSync, readFileSync, writeFileSync } from "node:fs"
import { dirname, isAbsolute, join, resolve } from "node:path"
import type { AgentInfo, Locale } from "../../shared/protocol"
import { translate } from "../i18n"

interface RawCustomAgent {
  id?: unknown
  name?: unknown
  description?: unknown
  command?: unknown
  args?: unknown
  env?: unknown
  cwd?: unknown
}

function asString(value: unknown): string | undefined {
  return typeof value === "string" && value.trim() ? value.trim() : undefined
}

function asStringArray(value: unknown): string[] {
  return Array.isArray(value) ? value.filter((item): item is string => typeof item === "string") : []
}

function asEnv(value: unknown): Record<string, string> {
  if (!value || typeof value !== "object" || Array.isArray(value)) return {}
  const env: Record<string, string> = {}
  for (const [key, raw] of Object.entries(value)) {
    if (typeof raw === "string") env[key] = raw
  }
  return env
}

function slugify(input: string): string {
  const slug = input
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "")
  return slug || "agent"
}

function expand(value: string, workspaceRoot: string | null): string {
  return workspaceRoot ? value.replaceAll("${workspaceFolder}", workspaceRoot) : value
}

export interface AcpConfigResult {
  agents: AgentInfo[]
  error?: string
}

export function parseAcpConfig(
  text: string,
  workspaceRoot: string | null,
  usedIds: Set<string> = new Set(),
  locale: Locale = "en",
): AcpConfigResult {
  try {
    const parsed = JSON.parse(text.replace(/^\uFEFF/, "")) as { agents?: unknown }
    if (!parsed || typeof parsed !== "object" || !Array.isArray(parsed.agents)) {
      return { agents: [], error: translate(locale, "error.acpShape") }
    }
    const agents: AgentInfo[] = []
    const ids = new Set(usedIds)
    parsed.agents.forEach((raw: RawCustomAgent, index) => {
      const command = asString(raw?.command)
      if (!raw || typeof raw !== "object" || !command) return
      const name = asString(raw.name) ?? command
      let id = asString(raw.id) ?? slugify(name)
      while (ids.has(id)) id = `${id}-${index + 1}`
      ids.add(id)
      const rawCwd = asString(raw.cwd)
      const cwd = rawCwd
        ? resolve(workspaceRoot ?? process.cwd(), expand(rawCwd, workspaceRoot))
        : undefined
      const env = asEnv(raw.env)
      for (const key of Object.keys(env)) env[key] = expand(env[key], workspaceRoot)
      agents.push({
        id,
        name,
        description: asString(raw.description) ?? translate(locale, "config.customAgentDescription"),
        source: "custom",
        command: expand(command, workspaceRoot),
        args: asStringArray(raw.args).map((arg) => expand(arg, workspaceRoot)),
        env,
        cwd: cwd && isAbsolute(cwd) ? cwd : undefined,
      })
    })
    return { agents }
  } catch (error) {
    return { agents: [], error: translate(locale, "error.parseAcp", { error: (error as Error).message }) }
  }
}

export function acpConfigPath(workspaceRoot: string | null, globalStoragePath: string): string {
  return workspaceRoot ? join(workspaceRoot, "acp.json") : join(globalStoragePath, "acp.json")
}

export function ensureAcpConfigFile(path: string): void {
  if (existsSync(path)) return
  mkdirSync(dirname(path), { recursive: true })
  writeFileSync(
    path,
    `${JSON.stringify(
      {
        agents: [
          {
            id: "my-agent",
            name: "My Agent",
            description: "Example custom ACP agent",
            command: "my-agent",
            args: ["--acp"],
            env: {},
          },
        ],
      },
      null,
      2,
    )}\n`,
    "utf8",
  )
}

export function readAcpConfig(
  path: string,
  workspaceRoot: string | null,
  usedIds?: Set<string>,
  locale: Locale = "en",
): AcpConfigResult & { exists: boolean } {
  if (!existsSync(path)) return { agents: [], exists: false }
  try {
    return { ...parseAcpConfig(readFileSync(path, "utf8"), workspaceRoot, usedIds, locale), exists: true }
  } catch (error) {
    return {
      agents: [],
      exists: true,
      error: translate(locale, "error.couldNotReadAcp", { error: (error as Error).message }),
    }
  }
}
