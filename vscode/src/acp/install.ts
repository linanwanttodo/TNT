import { spawn } from "node:child_process"
import { createHash } from "node:crypto"
import { chmodSync, copyFileSync, createWriteStream, existsSync, mkdirSync, readdirSync, renameSync, rmSync } from "node:fs"
import { mkdtemp } from "node:fs/promises"
import { tmpdir } from "node:os"
import { basename, dirname, join } from "node:path"
import { binaryInstallPath, binaryTarget } from "./registry"
import type { RegistryEntry } from "./registry.generated"

function run(command: string, args: string[]): Promise<void> {
  return new Promise((resolve, reject) => {
    const child = spawn(command, args, { stdio: ["ignore", "ignore", "pipe"], windowsHide: true })
    let stderr = ""
    child.stderr.setEncoding("utf8")
    child.stderr.on("data", (chunk: string) => {
      stderr += chunk
    })
    child.once("error", reject)
    child.once("exit", (code) => {
      if (code === 0) resolve()
      else reject(new Error(`${command} exited with code ${code}${stderr.trim() ? `: ${stderr.trim()}` : ""}`))
    })
  })
}

async function download(url: string, file: string, expectedSha256: string): Promise<void> {
  const response = await fetch(url)
  if (!response.ok || !response.body) {
    throw new Error(`Download failed (${response.status}) for ${url}`)
  }
  const hash = createHash("sha256")
  const out = createWriteStream(file)
  const done = new Promise<void>((resolve, reject) => {
    out.once("finish", () => resolve())
    out.once("error", reject)
  })
  for await (const chunk of response.body as unknown as AsyncIterable<Uint8Array>) {
    const buffer = Buffer.from(chunk)
    hash.update(buffer)
    if (!out.write(buffer)) await new Promise<void>((resolve) => out.once("drain", () => resolve()))
  }
  out.end()
  await done
  const digest = hash.digest("hex")
  if (!expectedSha256 || digest.toLowerCase() !== expectedSha256.toLowerCase()) {
    throw new Error(`Checksum mismatch for ${url}: expected ${expectedSha256}, got ${digest}`)
  }
}

async function extract(archive: string, destination: string): Promise<void> {
  const name = archive.toLowerCase()
  if (/\.(tar\.gz|tgz)$/.test(name)) return run("tar", ["-xzf", archive, "-C", destination])
  if (/\.tar\.bz2$/.test(name)) return run("tar", ["-xjf", archive, "-C", destination])
  if (/\.zip$/.test(name)) {
    try {
      await run("tar", ["-xf", archive, "-C", destination])
    } catch {
      await run("unzip", ["-o", archive, "-d", destination])
    }
    return
  }
  if (/\.tar\.xz$/.test(name)) return run("tar", ["-xJf", archive, "-C", destination])
  throw new Error(`Unsupported archive format: ${archive}`)
}

function findFile(directory: string, name: string): string | undefined {
  const direct = join(directory, name)
  if (existsSync(direct)) return direct
  for (const entry of readdirSync(directory, { withFileTypes: true })) {
    if (!entry.isDirectory()) continue
    const found = findFile(join(directory, entry.name), name)
    if (found) return found
  }
  return undefined
}

export function isCommandOnPath(command: string): boolean {
  if (!command || command.includes("/") || command.includes("\\")) return false
  const path = process.env.PATH ?? ""
  const separator = process.platform === "win32" ? ";" : ":"
  return path.split(separator).some((directory) => directory && existsSync(join(directory, command)))
}

/**
 * Downloads, verifies and installs a registry agent's platform binary under
 * the given storage root, returning the executable path.
 */
export async function ensureBinaryAgentInstalled(entry: RegistryEntry, root: string): Promise<string> {
  const target = binaryTarget(entry)
  if (!target) {
    throw new Error(`${entry.name} has no binary for ${process.platform}-${process.arch}`)
  }
  const destination = binaryInstallPath(root, entry, target)
  if (existsSync(destination)) return destination

  const url = new URL(target.archive)
  if (url.protocol !== "https:" && url.protocol !== "http:") {
    throw new Error(`Unsupported archive URL: ${target.archive}`)
  }

  const work = await mkdtemp(join(tmpdir(), "tnt-agent-"))
  try {
    const archive = join(work, basename(url.pathname) || "archive")
    await download(target.archive, archive, target.sha256)

    let source: string | undefined
    if (/\.(tar\.gz|tgz|tar\.bz2|tar\.xz|zip)$/i.test(url.pathname)) {
      const staging = join(work, "extract")
      mkdirSync(staging, { recursive: true })
      await extract(archive, staging)
      source = findFile(staging, basename(target.cmd.replace(/\\/g, "/")))
    } else {
      source = archive
    }
    if (!source) throw new Error(`Executable ${target.cmd} not found in ${target.archive}`)

    mkdirSync(dirname(destination), { recursive: true })
    try {
      renameSync(source, destination)
    } catch {
      copyFileSync(source, destination)
    }
    if (process.platform !== "win32") chmodSync(destination, 0o755)
    return destination
  } finally {
    rmSync(work, { recursive: true, force: true })
  }
}
